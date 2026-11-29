// SPDX-License-Identifier: MIT

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/lennylabs/lenny/pkg/environment/environmentmw"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
)

// StoredTools is the §11.5 storage allow-list of /mcp: the tools whose
// tools/call requests the MCP idempotency hook and the REST middleware's
// JSON-RPC path store, the session-creating tools.
//
// spec: §11.5 (Idempotency)
var StoredTools = map[string]bool{
	"lenny/create_session":           true,
	"lenny/create_and_start_session": true,
	"lenny/delegate_task":            true,
}

// IdempotencyConfig wires the §11.5 idempotency primitives onto MCP
// tool calls so a client supplying `idempotencyKey` inside a tool's
// arguments collapses retries to a single execution, mirroring the
// REST `Idempotency-Key` header path. spec: §11.5; F-11.5.1,
// F-11.5.6.
//
// The MCP transport uses the same Postgres-backed Store as the REST
// middleware so a §11.5 row reclaims the same way regardless of which
// surface the client used. Keys are namespaced by tool name
// ("mcp/<tool-name>/<caller-key>") so the same caller key on REST
// (HTTP header) and MCP (tool arg) does not collide — the cached
// response shapes differ between transports and a cross-transport
// replay would deliver a malformed payload.
type IdempotencyConfig struct {
	// Store is the §11.5 cache. Required for MCP idempotency.
	Store idempotencymw.Store
	// Callers resolves the request's authenticated caller through
	// GWSEAM-RequestCaller. The record scope is the caller's tenant, its
	// subject, its source, and its session dimension, with the tool's
	// route, and the row records the caller's jti and client. The gateway
	// wires the same caller resolution the REST idempotency middleware's
	// resolver reads, so the REST and MCP paths file records under one
	// scope. A nil Callers resolves no caller, and every keyed call is
	// refused.
	Callers seam.CallerIdentity
	// Tools is the set of tool names whose arguments admit an
	// idempotencyKey field, the §11.5 storage allow-list of tools/call.
	// Calls to tools outside this set ignore the field and store nothing.
	// The REST middleware's JSON-RPC path reads the same set through
	// StoresJSONRPC.
	Tools map[string]bool
	// Admission runs the replay admission of the tool calls
	// (GWSEAM-AdmitToolReplay): before the hook returns a stored result, it
	// asks Admission with the tool's name and stored arguments, and a
	// refusal ends the call with the tool error the tool itself would have
	// answered and leaves the record in place. A nil Admission replays
	// without a check.
	Admission seam.ReplayAdmission
	// Metrics counts a replay by another credential
	// (lenny_idempotency_replay_other_credential_total). Nil counts nothing.
	Metrics idempotencymw.Metrics
	// Logger receives the info line of a replay by another credential. Nil
	// uses log.Default().
	Logger *log.Logger
	// FinalWriteTimeout bounds the final store or release of a record after
	// the tool ran, which runs without the request's cancellation. Zero
	// means idempotencymw.DefaultFinalWriteTimeout.
	FinalWriteTimeout time.Duration
	// Now overrides time.Now in tests.
	Now func() time.Time
}

func (c IdempotencyConfig) logger() *log.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return log.Default()
}

func (c IdempotencyConfig) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now().UTC()
}

// scope resolves the record scope of a keyed tool call from the request's
// principal: its tenant, its subject, its source, and its session
// dimension, with the method POST and the route mcp:<tool>, so a key sent to
// two tools files two records, and the environment of the
// explicit-environment endpoint as a path parameter. It also returns the
// caller's credential for the row's attribution. A call with no tenant
// reached the MCP server outside the auth chain and is refused; a call with
// no subject is refused with UNAUTHORIZED, reason principal_subject_required,
// as the REST middleware refuses it; and a call whose principal has no
// source is refused with INTERNAL_ERROR, reason principal_source_required.
// No refusal claims the key.
//
// spec: §11.5 (Idempotency)
func (c IdempotencyConfig) scope(r *http.Request, tool string) (idempotency.Key, idempotency.Credential, *ToolError) {
	var caller seam.Caller
	if c.Callers != nil {
		caller, _ = c.Callers.RequestCaller(r.Context())
	}
	if caller.TenantID == "" {
		return idempotency.Key{}, idempotency.Credential{}, NewToolError("UNAUTHORIZED",
			"idempotency: tenant could not be resolved for MCP tool call; auth chain must precede MCP dispatch", nil)
	}
	if caller.Subject == "" {
		return idempotency.Key{}, idempotency.Credential{}, NewToolError("UNAUTHORIZED",
			"request requires an authenticated principal with a subject",
			map[string]any{"reason": "principal_subject_required"})
	}
	if caller.Source == "" {
		return idempotency.Key{}, idempotency.Credential{}, NewToolError("INTERNAL_ERROR",
			"idempotency: the principal carries no source; the verifier that admitted it must report one",
			map[string]any{"reason": "principal_source_required"})
	}
	key := idempotency.Key{
		TenantID: caller.TenantID, Subject: caller.Subject, Source: caller.Source, SessionID: caller.SessionID,
		Method: http.MethodPost, Route: mcpRoute(tool),
	}
	// A call through the explicit-environment endpoint is scoped by the
	// environment its path names, as a REST path parameter is.
	if env := environmentmw.ExplicitEnvironmentFromContext(r.Context()); env != "" {
		key.PathParams = map[string]string{"environment": env}
	}
	return key, idempotency.Credential{JTI: caller.JTI, Client: caller.Client}, nil
}

// admit runs the replay admission of tool and returns the tool error of a
// refusal, or nil when the replay may proceed: a creating-caller refusal is
// FORBIDDEN, a user lifecycle refusal keeps its code, message, and details,
// and a check that could not run is INTERNAL_ERROR.
//
// spec: GWSEAM-AdmitToolReplay, §11.5 (Idempotency)
func (c IdempotencyConfig) admit(ctx context.Context, tool string, arguments json.RawMessage) *ToolError {
	if c.Admission == nil {
		return nil
	}
	err := c.Admission.AdmitToolReplay(ctx, tool, arguments)
	if err == nil {
		return nil
	}
	var caller *seam.CallerRefusal
	if errors.As(err, &caller) {
		return NewToolError("FORBIDDEN", "the presented bearer cannot create sessions: "+caller.Reason, nil)
	}
	if ref, ok := seam.IsRefusal(err); ok {
		return NewToolError(ref.Code, ref.Message, ref.Details)
	}
	if errors.Is(err, seam.ErrSessionNotFound) {
		return NewToolError("RESOURCE_NOT_FOUND", "session not found", nil)
	}
	return NewToolError("INTERNAL_ERROR", "replay admission failed: "+err.Error(), nil)
}

// SetIdempotency installs the §11.5 idempotency hook for tool calls.
// A zero IdempotencyConfig (Store == nil) disables the path; the
// server behaves exactly as it did before. spec: §11.5.
func (s *Server) SetIdempotency(cfg IdempotencyConfig) {
	s.idem = cfg
}

// extractIdempotencyKey reads the `idempotencyKey` string from an
// arguments JSON blob, returning "" when the field is absent or the
// blob is not a JSON object. Decoding errors are not surfaced — they
// will be reported by the tool handler's normal validation path when
// it attempts its own json.Unmarshal.
func extractIdempotencyKey(arguments json.RawMessage) string {
	if len(arguments) == 0 {
		return ""
	}
	var probe struct {
		Key string `json:"idempotencyKey"`
	}
	if err := json.Unmarshal(arguments, &probe); err != nil {
		return ""
	}
	return strings.TrimSpace(probe.Key)
}

// mcpRoute is the route of a tool call in the record scope. The REST and
// MCP paths never share a record, because no REST route pattern has this
// form, and two tools never share one, because the route names the tool.
//
// spec: §11.5 (Idempotency)
func mcpRoute(tool string) string {
	return "mcp:" + tool
}

// dispatchIdempotent runs the tool's normal handler under the §11.5
// claim/replay/finalize flow. The replay path returns the cached
// ToolResult directly to the client; the in-flight path returns a
// transient IDEMPOTENCY_KEY_IN_FLIGHT ToolError. The contract caps the
// stored payload at the configured Tools allow-list and namespaces
// keys per tool. The record is filed under scope, the record scope of the
// call, so a caller never replays a result stored for another principal or
// another session dimension, and the row records cred, the caller's
// credential. The final store and release run without the request's
// cancellation. spec: §11.5; F-11.5.1, F-11.5.2, F-11.5.6.
func (s *Server) dispatchIdempotent(ctx context.Context, scope idempotency.Key, cred idempotency.Credential, tool, callerKey string, arguments json.RawMessage, run func(context.Context, json.RawMessage) (ToolResult, error)) (ToolResult, bool, error) {
	if s.idem.Store == nil || tool == "" || callerKey == "" {
		return ToolResult{}, false, nil
	}
	key := scope
	key.Value = callerKey
	if err := key.Validate(); err != nil {
		return ToolResult{}, true, NewToolError("INVALID_IDEMPOTENCY_KEY", err.Error(), nil)
	}
	bodyHash := idempotency.HashBody(arguments)
	now := s.idem.now()

	existing, claimed, err := s.idem.Store.Claim(ctx, key, bodyHash, now)
	if err != nil {
		return ToolResult{}, true, NewToolError("INTERNAL_ERROR", "idempotency claim: "+err.Error(), nil)
	}
	if !claimed {
		// Either pending (concurrent retry), replay (same body), or
		// 422 reuse (different body).
		if existing.Response.StatusCode == 0 {
			return ToolResult{}, true, NewToolError("IDEMPOTENCY_KEY_IN_FLIGHT",
				"a request with this idempotency key is currently in flight; retry after the original completes",
				map[string]any{"key": callerKey, "tool": tool})
		}
		action, derr := idempotency.DetectReuse(existing, bodyHash, now)
		if derr != nil {
			return ToolResult{}, true, NewToolError("IDEMPOTENCY_KEY_REUSED",
				derr.Error(),
				map[string]any{"key": callerKey, "tool": tool})
		}
		if action == idempotency.ActionReplay {
			// The replay admission checks run before a
			// stored result is returned; a refusal is not stored.
			if te := s.idem.admit(ctx, tool, arguments); te != nil {
				return ToolResult{}, true, te
			}
			idempotencymw.AttributeReplay(s.idem.Metrics, s.idem.logger(), key, cred, existing.StoredBy)
			var cached ToolResult
			if uerr := json.Unmarshal(existing.Response.Body, &cached); uerr != nil {
				return ToolResult{}, true, NewToolError("INTERNAL_ERROR",
					"idempotency cache decode: "+uerr.Error(), nil)
			}
			return cached, true, nil
		}
		// action == StoreNew implies expired-between-Claim-and-DetectReuse;
		// re-claim and continue to execution below.
		_, claimed, err = s.idem.Store.Claim(ctx, key, bodyHash, now)
		if err != nil {
			return ToolResult{}, true, NewToolError("INTERNAL_ERROR", "idempotency re-claim: "+err.Error(), nil)
		}
		if !claimed {
			return ToolResult{}, true, NewToolError("INTERNAL_ERROR", "idempotency re-claim returned not-claimed", nil)
		}
	}

	// We won the slot; execute and persist (or release on tool error).
	res, runErr := run(ctx, arguments)
	finalCtx, cancel := idempotencymw.FinalContext(ctx, s.idem.FinalWriteTimeout)
	defer cancel()
	if runErr != nil {
		// spec: §11.5 — a tool error is the MCP analogue of a
		// 5xx: do not cache, release the pending row so a retry can
		// re-execute. The caller sees the ToolError directly.
		if relErr := s.idem.Store.Release(finalCtx, key); relErr != nil {
			// Release failure is non-fatal; log via the caller path.
			_ = relErr
		}
		return ToolResult{}, true, runErr
	}
	payload, merr := json.Marshal(res)
	if merr != nil {
		// Cannot serialise the result; treat as a runtime error and
		// release the pending row so a retry re-executes.
		_ = s.idem.Store.Release(finalCtx, key)
		return ToolResult{}, true, NewToolError("INTERNAL_ERROR",
			fmt.Sprintf("idempotency: serialize ToolResult: %v", merr), nil)
	}
	fresh := idempotency.Record{
		Key:      key,
		BodyHash: bodyHash,
		StoredBy: cred,
		Response: idempotency.Response{
			StatusCode: http.StatusOK,
			Body:       payload,
		},
		StoredAt: now,
	}
	if perr := s.idem.Store.Put(finalCtx, fresh); perr != nil {
		// Put failure leaves the pending row in place (within TTL); a
		// retry sees IDEMPOTENCY_KEY_IN_FLIGHT until GC reclaims the row.
		// The caller has already received the result; the operator sees
		// the failure via the wrapped store's own observability path.
		_ = perr
	}
	return res, true, nil
}

// AdmitJSONRPCReplay is the replay admission hook of a JSON-RPC POST that
// carries the REST Idempotency-Key header, for the REST idempotency
// middleware's Admit map: it reads the tool the stored call named and runs
// the tool's replay admission (IdempotencyConfig.Admit). A refusal is
// written as the tool error the call itself would have answered, as an MCP
// result with isError and the error envelope. A body that is not a
// tools/call request, which the middleware hashed and matched to the stored
// record, needs no admission. The body is decoded as handleRPC decodes it,
// reading the first JSON value and ignoring what follows, so no body the
// server runs as a tool call escapes the hook; a body that cannot be read
// refuses the replay.
//
// spec: §11.5 (Idempotency)
func (s *Server) AdmitJSONRPCReplay(w http.ResponseWriter, r *http.Request) bool {
	if s.idem.Admission == nil || r.Body == nil {
		return true
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.WriteLennyError(w, nil, errInternal, "INTERNAL_ERROR", "idempotency: the replayed request body could not be read", nil)
		return false
	}
	var call jsonRPCRequest
	if json.NewDecoder(bytes.NewReader(body)).Decode(&call) != nil || call.Method != "tools/call" {
		return true
	}
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(call.Params, &params) != nil {
		return true
	}
	te := s.idem.admit(r.Context(), params.Name, params.Arguments)
	if te == nil {
		return true
	}
	s.writeResult(w, call.ID, toolErrorResult("INTERNAL_ERROR", te))
	return false
}

// StoresJSONRPC reports whether a JSON-RPC POST that carries the REST
// Idempotency-Key header is stored: only a tools/call request whose tool is
// on the storage allow-list (IdempotencyConfig.Tools). Any other method,
// such as initialize or tools/list, and a call of any other tool, runs and
// is not stored. A body that is not a JSON-RPC request is not stored. The
// body is decoded as handleRPC decodes it, reading the first JSON value.
// It is the REST idempotency middleware's Options.Stored for /mcp.
//
// spec: §11.5 (Idempotency)
func (s *Server) StoresJSONRPC(_ *http.Request, body []byte) bool {
	var call jsonRPCRequest
	if json.NewDecoder(bytes.NewReader(body)).Decode(&call) != nil || call.Method != "tools/call" {
		return false
	}
	var params struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(call.Params, &params) != nil {
		return false
	}
	return s.idem.Tools[params.Name]
}
