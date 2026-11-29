// SPDX-License-Identifier: MIT

package sessionserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/callercheck"
	"github.com/lennylabs/lenny/pkg/environment/environmentmw"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/runtime/runtimestore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
)

// replayEnvelope is the refusal a REST replay admission check writes: the status,
// code, message, and details of the envelope the operation itself would have
// written for the same refusal.
type replayEnvelope struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
}

// Replay admission actions, the clause each refusal message names, as the
// operations that run the same checks name it.
const (
	replayActionCreate   = "cannot create sessions"
	replayActionInteract = "cannot resolve interactions"
	replayActionSession  = "cannot act on sessions"
)

// The mux patterns of the stored REST routes whose replay admission
// AdmitRouteReplay runs.
const (
	replayRouteCreate         = "POST /v1/sessions"
	replayRouteEnvCreate      = "POST /v1/environments/{name}/sessions"
	replayRouteCreateAndStart = "POST /v1/sessions/start"
	replayRouteDerive         = "POST /v1/sessions/{id}/derive"
	replayRouteFinalize       = "POST /v1/sessions/{id}/finalize"
	replayRouteStart          = "POST /v1/sessions/{id}/start"
	replayRouteResume         = "POST /v1/sessions/{id}/resume"
	replayRouteApprove        = "POST /v1/sessions/{id}/tool-use/{toolCallId}/approve"
	replayRouteDeny           = "POST /v1/sessions/{id}/tool-use/{toolCallId}/deny"
)

// replayCheck runs the replay admission checks of the caller for the
// principal on ctx and returns the first refusal, or nil when the replay may
// proceed. With creating set it runs the creating-caller check, whose
// rejection row carries the exchange_type session_mint_replay, and returns a
// *seam.CallerRefusal; with a non-empty action it runs the user-invalidation
// gate and the Article 18 restriction and returns their *seam.Refusal. A
// failed read returns the error, so a replay is never returned on a check
// that could not run.
//
// spec: §11.5 (Idempotency)
func (s *Server) replayCheck(ctx context.Context, creating bool, action string) error {
	if creating {
		if p, ok := authmw.FromContext(ctx); ok {
			err := callercheck.CheckAs(ctx, s.callerCheck, p, s.clock(), callercheck.ExchangeTypeSessionMintReplay)
			var refused *callercheck.Refused
			switch {
			case errors.As(err, &refused):
				return &seam.CallerRefusal{Reason: refused.Reason}
			case err != nil:
				return fmt.Errorf("session-creation caller check failed: %w", err)
			}
		}
	}
	if action == "" {
		return nil
	}
	return s.activeUserRefusal(ctx, action)
}

// replayRefusal maps a replay check's error to the envelope the operation
// itself writes for the same refusal.
func replayRefusal(err error) *replayEnvelope {
	var caller *seam.CallerRefusal
	switch {
	case err == nil:
		return nil
	case errors.As(err, &caller):
		return &replayEnvelope{
			Status: http.StatusForbidden, Code: "FORBIDDEN",
			Message: "the presented bearer cannot create sessions: " + caller.Reason,
		}
	}
	if ref, ok := seam.IsRefusal(err); ok {
		return &replayEnvelope{Status: http.StatusForbidden, Code: ref.Code, Message: ref.Message, Details: ref.Details}
	}
	return &replayEnvelope{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: err.Error()}
}

// admitReplay writes the refusal of replayRefusal and reports whether the
// replay may proceed.
func (s *Server) admitReplay(w http.ResponseWriter, r *http.Request, creating bool, action string) bool {
	ref := replayRefusal(s.replayCheck(r.Context(), creating, action))
	if ref == nil {
		return true
	}
	s.writeError(w, ref.Status, ref.Code, ref.Message, ref.Details)
	return false
}

// AdmitRouteReplay is GWSEAM-AdmitRouteReplay: the replay admission checks
// the session core holds for the stored REST route named by its mux pattern,
// which the request pipeline runs after the route's access check and before
// it returns a stored response. On a route of a named session it runs the
// user-invalidation gate and the Article 18 restriction, with the
// creating-caller check on derive; on a session-creating route it runs the
// creating-caller check, those user checks, and the checks of
// admitCreateRequestReplay over the stored request. It writes the refusal the route itself would have
// written and returns false when a check refuses. A pattern with no checks
// of its own here admits the replay.
//
// spec: GWSEAM-AdmitRouteReplay, §11.5 (Idempotency)
func (s *Server) AdmitRouteReplay(w http.ResponseWriter, r *http.Request, pattern string) bool {
	switch pattern {
	case replayRouteCreate, replayRouteEnvCreate, replayRouteCreateAndStart:
		in, ok := s.replayCreateInput(w, r, pattern)
		if !ok {
			return false
		}
		return s.admitCreateReplay(w, r, in)
	case replayRouteDerive:
		return s.admitReplay(w, r, true, replayActionCreate)
	case replayRouteFinalize, replayRouteStart, replayRouteResume:
		return s.admitReplay(w, r, false, replayActionSession)
	case replayRouteApprove, replayRouteDeny:
		return s.admitReplay(w, r, false, replayActionInteract)
	default:
		return true
	}
}

// replayCreate is what the replay admission of a session create reads from
// the stored request: the environment and the runtime it names.
type replayCreate struct {
	Environment string `json:"environment,omitempty"`
	RuntimeRef  string `json:"runtimeRef"`
}

// replayCreateInput reads the environment and the runtime of a stored create
// request from the replayed body, which equals the stored one, and leaves
// the body readable. The explicit-environment route takes the environment
// from its path, as its handler does. A body that does not decode is
// refused as the create handler refuses it.
func (s *Server) replayCreateInput(w http.ResponseWriter, r *http.Request, pattern string) (replayCreate, bool) {
	var in replayCreate
	if r.Body != nil {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "request body could not be read", nil)
			return replayCreate{}, false
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if len(bytes.TrimSpace(raw)) > 0 && json.Unmarshal(raw, &in) != nil {
			s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "request body is not valid JSON", nil)
			return replayCreate{}, false
		}
	}
	if pattern == replayRouteEnvCreate {
		in.Environment = r.PathValue("name")
	}
	return in, true
}

// admitCreateReplay runs the replay admission of a session create for the
// caller and the stored request in: the creating-caller check, the
// user-invalidation gate, the Article 18 restriction, the early gate of the
// creation fence for the caller, the environment admission for the stored
// environment and runtime, and the playground runtime boundary for the
// stored runtime. It writes the refusal and returns false when a check
// refuses.
//
// spec: §11.5 (Idempotency)
func (s *Server) admitCreateReplay(w http.ResponseWriter, r *http.Request, in replayCreate) bool {
	if !s.admitReplay(w, r, true, replayActionCreate) {
		return false
	}
	return s.admitCreateRequestReplay(w, r, in)
}

// admitCreateRequestReplay runs the replay admission checks of a session
// create that read the stored request and the caller's tenant: the early
// gate of the creation fence, the environment admission, and the playground
// runtime boundary.
func (s *Server) admitCreateRequestReplay(w http.ResponseWriter, r *http.Request, in replayCreate) bool {
	if p, ok := getPrincipal(r); ok && p.Subject != "" {
		if !s.requireCreationAllowed(w, r, s.resolveTenant(r), p.Subject) {
			return false
		}
	}
	if !s.requireEnvironmentAdmission(w, r, in.Environment, in.RuntimeRef) {
		return false
	}
	return s.requirePlaygroundRuntimeVisible(w, r, in.RuntimeRef)
}

// Session-creating MCP tools whose replay admission AdmitToolReplay runs.
const (
	replayToolCreateSession         = "lenny/create_session"
	replayToolCreateAndStartSession = "lenny/create_and_start_session"
	replayToolDelegateTask          = "lenny/delegate_task"
)

// AdmitToolReplay is GWSEAM-AdmitToolReplay, the replay admission of an MCP
// tool call for the caller in ctx and the tool's stored arguments: for the
// two session-creating tools, what admitCreateReplay runs for the REST
// create each reaches; for the delegation tool, admitDelegationReplay; and
// no check for any other tool. A refusal is the error the tool itself would
// have answered.
//
// spec: GWSEAM-AdmitToolReplay, §11.5 (Idempotency)
func (s *Server) AdmitToolReplay(ctx context.Context, tool string, arguments json.RawMessage) error {
	switch tool {
	case replayToolCreateSession, replayToolCreateAndStartSession:
		var in replayCreate
		if len(bytes.TrimSpace(arguments)) > 0 && json.Unmarshal(arguments, &in) != nil {
			return &seam.Refusal{Code: "VALIDATION_ERROR", Message: "arguments are not valid JSON"}
		}
		if in.Environment == "" {
			in.Environment = environmentmw.ExplicitEnvironmentFromContext(ctx)
		}
		if err := s.replayCheck(ctx, true, replayActionCreate); err != nil {
			return err
		}
		return s.recordedRefusal(ctx, func(w http.ResponseWriter, r *http.Request) bool {
			return s.admitCreateRequestReplay(w, r, in)
		})
	case replayToolDelegateTask:
		return s.admitDelegationReplay(ctx, arguments)
	default:
		return nil
	}
}

// recordedRefusal runs a REST replay admission check for the caller in ctx
// against a request that carries ctx, and returns the refusal it wrote: a
// *seam.CallerRefusal for a creating-caller refusal, a *seam.Refusal with
// the envelope's code, message, and details for any other refusal, an
// error for a check that could not run, and nil when the check admits. The
// MCP replay admission reaches the REST checks through it, so both paths
// answer one refusal.
func (s *Server) recordedRefusal(ctx context.Context, check func(http.ResponseWriter, *http.Request) bool) error {
	rec := httptest.NewRecorder()
	r := (&http.Request{Method: http.MethodPost, Header: http.Header{}}).WithContext(ctx)
	if check(rec, r) {
		return nil
	}
	var env struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Code == "" {
		return fmt.Errorf("replay admission refused with status %d and no error envelope", rec.Code)
	}
	if rec.Code >= http.StatusInternalServerError {
		return errors.New(env.Error.Message)
	}
	return &seam.Refusal{Code: env.Error.Code, Message: env.Error.Message, Details: env.Error.Details}
}

// replayDelegation is what the replay admission of lenny/delegate_task
// reads from the stored arguments.
type replayDelegation struct {
	ParentSessionID string `json:"parentSessionId"`
	Target          string `json:"target"`
}

// admitDelegationReplay is the replay admission of the delegation tool: it
// runs the creating-caller check, then authorizes the named parent session, which answers ErrSessionNotFound for a parent the caller may not
// act on; the lifecycle check of the parent session's owner and the tenant
// that the tool runs; and the environment admission of the caller for the
// target runtime, which a bilateral cross-environment declaration from the
// parent's environment also admits.
//
// spec: §11.5 (Idempotency)
func (s *Server) admitDelegationReplay(ctx context.Context, arguments json.RawMessage) error {
	if err := s.replayCheck(ctx, true, ""); err != nil {
		return err
	}
	var in replayDelegation
	if len(bytes.TrimSpace(arguments)) > 0 && json.Unmarshal(arguments, &in) != nil {
		return &seam.Refusal{Code: "VALIDATION_ERROR", Message: "arguments are not valid JSON"}
	}
	p, _ := authmw.FromContext(ctx)
	if _, err := s.authorizeSeamSession(ctx, p.TenantID, in.ParentSessionID, seam.SessionManage); err != nil {
		return err
	}
	parent, err := s.accessRow(ctx, p.TenantID, in.ParentSessionID)
	if err != nil {
		return fmt.Errorf("delegation parent read failed: %w", err)
	}
	m, err := sessionstore.StoreMarkers(s.tenants, s.users)(ctx, p.TenantID, parent.UserID)
	if err != nil {
		return fmt.Errorf("delegation lifecycle check failed: %w", err)
	}
	m.IsDelegatedChild = true
	if ref := m.Refusal(p.TenantID, parent.UserID); ref != nil {
		return &seam.Refusal{Code: ref.Code, Message: ref.Message, Details: ref.Details}
	}
	return s.delegationTargetAdmitted(ctx, parent, in.Target)
}

// delegationTargetAdmitted applies the environment admission of the caller
// to the delegation target: the target runtime is admitted when the
// caller's environments authorize it, or when the parent session's
// environment, of which the caller is a member, reaches it through a
// bilateral cross-environment declaration. A target outside both answers
// TARGET_NOT_IN_SCOPE, as the tool answers it. With no environment or
// runtime registry wired, and for a target the registry does not hold, the
// check admits, as the tool's own check does, and the tool's validation of
// the target is not run again.
func (s *Server) delegationTargetAdmitted(ctx context.Context, parent sessionstore.Session, target string) error {
	if s.environments == nil || s.tenants == nil || s.runtimes == nil || target == "" {
		return nil
	}
	rt, err := runtimestore.Resolve(ctx, s.runtimes, target)
	if err != nil {
		return nil
	}
	r := (&http.Request{Header: http.Header{}}).WithContext(ctx)
	res, hasPrincipal, err := s.resolveEnvironmentForRequest(r)
	if err != nil {
		return fmt.Errorf("environment registry lookup failed: %w", err)
	}
	if !hasPrincipal || !res.Configured {
		return nil
	}
	if len(res.FilterRuntimes([]runtimestore.Runtime{rt})) > 0 {
		return nil
	}
	if parent.Environment != "" && memberOf(res, parent.Environment) && res.CrossEnvironmentReachable(parent.Environment, rt) {
		return nil
	}
	return &seam.Refusal{
		Code:    "TARGET_NOT_IN_SCOPE",
		Message: fmt.Sprintf("target_not_in_scope: delegation target %q is not within the caller's environment scope (§10.6)", target),
		Details: map[string]any{"target": target},
	}
}

// memberOf reports whether the caller of res is a member of the environment
// named env.
func memberOf(res environmentmw.Resolution, env string) bool {
	for _, e := range res.MemberEnvironments {
		if e.Name == env {
			return true
		}
	}
	return false
}

var (
	_ seam.ReplayAdmission      = (*Server)(nil)
	_ seam.RouteReplayAdmission = (*Server)(nil)
)
