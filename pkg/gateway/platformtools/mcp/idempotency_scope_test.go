// SPDX-License-Identifier: MIT

package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
)

// callerKey is the context key the tests store the request's caller under.
type callerKey struct{}

// withCaller returns r carrying c as its authenticated caller.
func withCaller(r *http.Request, c seam.Caller) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), callerKey{}, c))
}

// contextCallers is the GWSEAM-RequestCaller double the tests wire: it
// returns the caller withCaller stored on the context. The gateway wires
// the API front's caller resolution instead.
type contextCallers struct{}

func (contextCallers) RequestCaller(ctx context.Context) (seam.Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(seam.Caller)
	return c, ok
}

// headerPrincipal is the caller resolution most tests wire.
var headerPrincipal = contextCallers{}

// aliceScope is the record key a call of tool from alice's Lenny token,
// bound to no session, in acme files value under.
func aliceScope(tool, value string) idempotency.Key {
	return idempotency.Key{
		TenantID: "acme", Subject: "alice", Source: "lenny",
		Method: http.MethodPost, Route: "mcp:" + tool, Value: value,
	}
}

// callerOf returns the lenny caller subject in acme, bound to session when
// it is not empty.
func callerOf(subject, session string) seam.Caller {
	return seam.Caller{TenantID: "acme", Subject: subject, Source: "lenny", SessionID: session}
}

// rpcAs POSTs an MCP JSON-RPC request in acme as subject, bound to session
// when it is not empty.
func rpcAs(t *testing.T, h http.Handler, subject, session, body string) *httptest.ResponseRecorder {
	t.Helper()
	return rpcAsCaller(t, h, callerOf(subject, session), body)
}

// rpcAsCaller POSTs an MCP JSON-RPC request as c.
func rpcAsCaller(t *testing.T, h http.Handler, c seam.Caller, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req = withCaller(req, c)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// countingTool registers name on s with a handler that answers each call
// with a distinct handle, and returns the call counter.
func countingTool(s *mcp.Server, name string) *atomic.Int32 {
	var calls atomic.Int32
	s.RegisterTool(mcp.Tool{Name: name, InputSchema: json.RawMessage(`{}`)},
		func(_ context.Context, _ json.RawMessage) (mcp.ToolResult, error) {
			n := calls.Add(1)
			return mcp.ToolResult{Content: []mcp.ToolContent{{Type: "text", Text: fmt.Sprintf(`{"handle":"h-%d"}`, n)}}}, nil
		})
	return &calls
}

// TestMCPIdempotencyKeyFromTwoSubjectsDoesNotShareAResult checks that bob's
// lenny/create_session call with alice's idempotencyKey and arguments runs
// the tool rather than replaying alice's result, and that alice's retry
// still replays hers.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyKeyFromTwoSubjectsDoesNotShareAResult(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"runtimeRef":"echo","idempotencyKey":"k1"}}}`

	alice := rpcAs(t, s.Handler(), "alice", "", body)
	bob := rpcAs(t, s.Handler(), "bob", "", body)
	if calls.Load() != 2 {
		t.Fatalf("tool ran %d times for two subjects, want 2", calls.Load())
	}
	if alice.Body.String() == bob.Body.String() {
		t.Fatalf("bob received alice's result %s", bob.Body.String())
	}
	if retry := rpcAs(t, s.Handler(), "alice", "", body); retry.Body.String() != alice.Body.String() || calls.Load() != 2 {
		t.Errorf("alice's retry = %s after %d calls, want her result %s after 2", retry.Body.String(), calls.Load(), alice.Body.String())
	}
}

// TestMCPDelegateTaskFromTwoSessionsOfOneSubjectDoesNotShareAChildHandle
// checks that lenny/delegate_task with one idempotencyKey and one set of
// arguments, called from alice's session s1 and from her session s2 over the
// pod path, whose session dimension is the calling session, creates a child for each
// session, and each session's retry replays its own child handle.
//
// spec: §11.5 (Idempotency)
func TestMCPDelegateTaskFromTwoSessionsOfOneSubjectDoesNotShareAChildHandle(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/delegate_task")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/delegate_task": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/delegate_task","arguments":{"runtimeRef":"echo","idempotencyKey":"child-1"}}}`

	s1 := rpcAs(t, s.Handler(), "alice", "s1", body)
	s2 := rpcAs(t, s.Handler(), "alice", "s2", body)
	if calls.Load() != 2 {
		t.Fatalf("tool ran %d times for two sessions, want 2", calls.Load())
	}
	if s1.Body.String() == s2.Body.String() {
		t.Fatalf("session s2 received session s1's child handle %s", s2.Body.String())
	}
	if retry := rpcAs(t, s.Handler(), "alice", "s1", body); retry.Body.String() != s1.Body.String() {
		t.Errorf("s1 retry = %s, want %s", retry.Body.String(), s1.Body.String())
	}
	if retry := rpcAs(t, s.Handler(), "alice", "s2", body); retry.Body.String() != s2.Body.String() {
		t.Errorf("s2 retry = %s, want %s", retry.Body.String(), s2.Body.String())
	}
	if calls.Load() != 2 {
		t.Errorf("retries ran the tool again: %d calls, want 2", calls.Load())
	}
}

// TestMCPIdempotencyClaimsUnderThePrincipalScope checks that the hook files
// the record under the principal's tenant, subject, source, and session
// dimension, with the method POST and the route mcp:<tool>, under no other
// session, source, or tool, and that the row records the caller's jti and
// client.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyClaimsUnderThePrincipalScope(t *testing.T) {
	store := idempotencymw.NewMemoryStore()
	s := mcp.NewServer()
	countingTool(s, "lenny/delegate_task")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   store,
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/delegate_task": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/delegate_task","arguments":{"idempotencyKey":"child-1"}}}`
	c := callerOf("alice", "s1")
	c.JTI, c.Client = "j-alice", "cli"
	_ = rpcAsCaller(t, s.Handler(), c, body)

	ctx := context.Background()
	want := idempotency.Key{
		TenantID: "acme", Subject: "alice", Source: "lenny", SessionID: "s1",
		Method: http.MethodPost, Route: "mcp:lenny/delegate_task", Value: "child-1",
	}
	rec, found, err := store.Get(ctx, want)
	if err != nil || !found {
		t.Fatalf("record under %+v: found=%v err=%v, want found", want, found, err)
	}
	if rec.StoredBy != (idempotency.Credential{JTI: "j-alice", Client: "cli"}) {
		t.Errorf("stored by %+v, want j-alice/cli", rec.StoredBy)
	}
	other := want
	other.SessionID = ""
	if _, found, _ := store.Get(ctx, other); found {
		t.Errorf("a record exists under alice's top-level scope, want none")
	}
	agent := want
	agent.Source = "agent"
	if _, found, _ := store.Get(ctx, agent); found {
		t.Errorf("a record exists under the agent source, want none")
	}
	otherTool := want
	otherTool.Route = "mcp:lenny/create_session"
	if _, found, _ := store.Get(ctx, otherTool); found {
		t.Errorf("a record exists under another tool, want none")
	}
}

// TestMCPIdempotencyRefusesAKeyedCallWithNoSubject checks that a keyed tool
// call whose principal has no subject is refused with UNAUTHORIZED, reason
// principal_subject_required, and that the tool does not run.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyRefusesAKeyedCallWithNoSubject(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: fixedCaller{TenantID: "acme"},
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"idempotencyKey":"k1"}}}`
	r := rpcAs(t, s.Handler(), "", "", body)

	if calls.Load() != 0 {
		t.Errorf("tool ran %d times, want 0", calls.Load())
	}
	if !bytes.Contains(r.Body.Bytes(), []byte(`"UNAUTHORIZED"`)) || !bytes.Contains(r.Body.Bytes(), []byte("principal_subject_required")) {
		t.Errorf("response = %s, want UNAUTHORIZED with reason principal_subject_required", r.Body.String())
	}
}

// TestMCPIdempotencyRefusesAKeyedCallWithNoSource checks that a keyed tool
// call whose principal has a subject and no source is refused with
// INTERNAL_ERROR, reason principal_source_required, and that the tool does
// not run.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyRefusesAKeyedCallWithNoSource(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"idempotencyKey":"k1"}}}`
	r := rpcAsCaller(t, s.Handler(), seam.Caller{TenantID: "acme", Subject: "alice"}, body)
	if calls.Load() != 0 {
		t.Errorf("tool ran %d times, want 0", calls.Load())
	}
	if !bytes.Contains(r.Body.Bytes(), []byte(`"INTERNAL_ERROR"`)) || !bytes.Contains(r.Body.Bytes(), []byte("principal_source_required")) {
		t.Errorf("response = %s, want INTERNAL_ERROR with reason principal_source_required", r.Body.String())
	}
}

// TestMCPIdempotencyRetryAfterARefreshReplaysAndIsAttributed checks that
// alice's lenny/create_session retry with the same key and arguments under
// another jti, as after any refresh of her token, replays her result, that
// the replay is counted on lenny_idempotency_replay_other_credential_total
// with the tenant and the source, and that a retry under the storing jti is
// not counted.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyRetryAfterARefreshReplaysAndIsAttributed(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	m := &otherCredentialMetrics{}
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:       idempotencymw.NewMemoryStore(),
		Callers:     headerPrincipal,
		Tools:       map[string]bool{"lenny/create_session": true},
		Attribution: idempotencymw.NewReplayAttribution(m, nil),
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"runtimeRef":"echo","idempotencyKey":"k1"}}}`
	c := callerOf("alice", "")
	c.JTI = "j1"
	first := rpcAsCaller(t, s.Handler(), c, body).Body.String()
	if again := rpcAsCaller(t, s.Handler(), c, body).Body.String(); again != first || len(m.labels) != 0 {
		t.Fatalf("retry under the storing jti = %s with %d counted, want %s and 0", again, len(m.labels), first)
	}
	c.JTI = "j2"
	if again := rpcAsCaller(t, s.Handler(), c, body).Body.String(); again != first {
		t.Errorf("retry after a refresh = %s, want the stored %s", again, first)
	}
	if calls.Load() != 1 {
		t.Errorf("tool ran %d times, want 1", calls.Load())
	}
	if len(m.labels) != 1 || m.labels[0] != [2]string{"acme", "lenny"} {
		t.Errorf("counted replays %v, want one acme/lenny", m.labels)
	}
}

// TestMCPIdempotencyTheSourceSeparatesThePodsCallsFromASessionBearer checks
// that one key and one set of arguments sent under session s0 by a Lenny
// token bound to s0 and by the pod's own call (source agent) runs the tool
// for each, so a holder of a token bound to a session neither replays nor
// claims first the keys of the pod's calls.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyTheSourceSeparatesThePodsCallsFromASessionBearer(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/delegate_task")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/delegate_task": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/delegate_task","arguments":{"target":"echo","idempotencyKey":"child-1"}}}`
	bearer := rpcAsCaller(t, s.Handler(), seam.Caller{TenantID: "acme", Subject: "alice", Source: "lenny", SessionID: "s0"}, body)
	pod := rpcAsCaller(t, s.Handler(), seam.Caller{TenantID: "acme", Subject: "alice", Source: "agent", SessionID: "s0"}, body)
	if calls.Load() != 2 || bearer.Body.String() == pod.Body.String() {
		t.Fatalf("tool ran %d times; bearer %s, pod %s; want two distinct results", calls.Load(), bearer.Body.String(), pod.Body.String())
	}
}

// otherCredentialMetrics records the replays by another credential.
type otherCredentialMetrics struct{ labels [][2]string }

func (*otherCredentialMetrics) IncIdempotencyCacheWriteFailure(string)    {}
func (*otherCredentialMetrics) IncIdempotencyCacheSkipped(string, string) {}
func (m *otherCredentialMetrics) IncIdempotencyReplayOtherCredential(tenantID, source string) {
	m.labels = append(m.labels, [2]string{tenantID, source})
}

// TestMCPReplayRunsTheAdmitHookAndARefusalKeepsTheResult checks that a
// replay of a stored tool result runs the replay admission hook with the
// tool's name, that a refusal answers the call with the hook's error and
// keeps the stored result, and that once admitted the same key replays it;
// and that the REST hook of a JSON-RPC POST runs the same admission for the
// tool the body names.
//
// spec: §11.5 (Idempotency)
func TestMCPReplayRunsTheAdmitHookAndARefusalKeepsTheResult(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	var refuse atomic.Bool
	var tools []string
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
		Admission: admissionFunc(func(_ context.Context, tool string, args json.RawMessage) error {
			tools = append(tools, tool)
			if !bytes.Contains(args, []byte(`"k1"`)) {
				t.Errorf("admission saw arguments %s, want the stored ones", args)
			}
			if refuse.Load() {
				return &seam.Refusal{Code: "USER_INVALIDATED", Message: "invalidated"}
			}
			return nil
		}),
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"idempotencyKey":"k1"}}}`
	first := rpcAs(t, s.Handler(), "alice", "", body)
	if len(tools) != 0 {
		t.Fatalf("the first call ran the admit hook for %v", tools)
	}
	refuse.Store(true)
	if r := rpcAs(t, s.Handler(), "alice", "", body); !bytes.Contains(r.Body.Bytes(), []byte("USER_INVALIDATED")) {
		t.Fatalf("refused replay = %s, want USER_INVALIDATED", r.Body.String())
	}
	refuse.Store(false)
	if r := rpcAs(t, s.Handler(), "alice", "", body); r.Body.String() != first.Body.String() {
		t.Errorf("admitted replay = %s, want %s", r.Body.String(), first.Body.String())
	}
	if calls.Load() != 1 || len(tools) != 2 || tools[0] != "lenny/create_session" {
		t.Errorf("tool ran %d times; hook saw %v", calls.Load(), tools)
	}

	refuse.Store(true)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(body)))
	w := httptest.NewRecorder()
	if s.AdmitJSONRPCReplay(w, req) || !bytes.Contains(w.Body.Bytes(), []byte("USER_INVALIDATED")) {
		t.Errorf("REST hook of a JSON-RPC POST: body %s, want a refusal naming USER_INVALIDATED", w.Body.String())
	}
	// Trailing data after the JSON value, which the server ignores, does
	// not let the call skip the admission.
	trailing := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(body+" x")))
	tw := httptest.NewRecorder()
	if s.AdmitJSONRPCReplay(tw, trailing) || !bytes.Contains(tw.Body.Bytes(), []byte("USER_INVALIDATED")) {
		t.Errorf("REST hook of a body with trailing data: body %s, want the refusal", tw.Body.String())
	}
	list := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)))
	if !s.AdmitJSONRPCReplay(httptest.NewRecorder(), list) {
		t.Error("REST hook refused a call that is not tools/call")
	}
}

// TestMCPIdempotencyScopesTheExplicitEnvironment checks that a tool call
// through the explicit-environment endpoint files its record under the
// environment its path names, so one key sent to two environments creates
// in each, and a retry to one environment replays its own result.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyScopesTheExplicitEnvironment(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"idempotencyKey":"k1"}}}`
	post := func(path string) string {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		req = withCaller(req, callerOf("alice", ""))
		rr := httptest.NewRecorder()
		s.EnvironmentHandler().ServeHTTP(rr, req)
		return rr.Body.String()
	}
	a := post("/mcp/environments/env-a")
	b := post("/mcp/environments/env-b")
	if calls.Load() != 2 || a == b {
		t.Fatalf("two environments: %d calls, results %s and %s; want two distinct results", calls.Load(), a, b)
	}
	if again := post("/mcp/environments/env-a"); again != a || calls.Load() != 2 {
		t.Errorf("retry to env-a = %s after %d calls, want %s after 2", again, calls.Load(), a)
	}
}

// TestMCPIdempotencyAdmitsAKeyOfTheFullLength checks that a caller key of
// the full 128 characters is admitted on the MCP path, because the tool
// lives in the record's route rather than in its capped key value, and that
// a 129-character key is refused.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyAdmitsAKeyOfTheFullLength(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	call := func(key string) string {
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"idempotencyKey":"` + key + `"}}}`
		return rpcAs(t, s.Handler(), "alice", "", body).Body.String()
	}
	full := strings.Repeat("k", 128)
	first := call(full)
	if strings.Contains(first, "INVALID_IDEMPOTENCY_KEY") || calls.Load() != 1 {
		t.Fatalf("128-character key: %s after %d calls, want the tool's result", first, calls.Load())
	}
	if again := call(full); again != first || calls.Load() != 1 {
		t.Errorf("retry with the 128-character key = %s, want the replay %s", again, first)
	}
	if over := call(full + "k"); !strings.Contains(over, "INVALID_IDEMPOTENCY_KEY") {
		t.Errorf("129-character key = %s, want INVALID_IDEMPOTENCY_KEY", over)
	}
}

// admissionFunc adapts a function to seam.ReplayAdmission.
type admissionFunc func(ctx context.Context, tool string, arguments json.RawMessage) error

func (f admissionFunc) AdmitToolReplay(ctx context.Context, tool string, arguments json.RawMessage) error {
	return f(ctx, tool, arguments)
}

// TestMCPReplayAdmissionMapsEachRefusalToItsToolError checks that a
// creating-caller refusal answers FORBIDDEN, a user lifecycle refusal keeps
// its code, and a check that could not run answers INTERNAL_ERROR, each
// leaving the stored result for a later admitted replay.
//
// spec: GWSEAM-AdmitToolReplay, §11.5 (Idempotency)
func TestMCPReplayAdmissionMapsEachRefusalToItsToolError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&seam.CallerRefusal{Reason: "subject_token_revoked"}, "FORBIDDEN"},
		{&seam.Refusal{Code: "ERASURE_IN_PROGRESS", Message: "restricted"}, "ERASURE_IN_PROGRESS"},
		{errors.New("pg down"), "INTERNAL_ERROR"},
		{seam.ErrSessionNotFound, "RESOURCE_NOT_FOUND"},
	} {
		s := mcp.NewServer()
		countingTool(s, "lenny/delegate_task")
		var refuse atomic.Bool
		s.SetIdempotency(mcp.IdempotencyConfig{
			Store:   idempotencymw.NewMemoryStore(),
			Callers: headerPrincipal,
			Tools:   map[string]bool{"lenny/delegate_task": true},
			Admission: admissionFunc(func(context.Context, string, json.RawMessage) error {
				if refuse.Load() {
					return tc.err
				}
				return nil
			}),
		})
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/delegate_task","arguments":{"idempotencyKey":"k1"}}}`
		first := rpcAs(t, s.Handler(), "alice", "", body)
		refuse.Store(true)
		if r := rpcAs(t, s.Handler(), "alice", "", body); !bytes.Contains(r.Body.Bytes(), []byte(tc.want)) {
			t.Errorf("%v: refused replay = %s, want %s", tc.err, r.Body.String(), tc.want)
		}
		refuse.Store(false)
		if r := rpcAs(t, s.Handler(), "alice", "", body); r.Body.String() != first.Body.String() {
			t.Errorf("%v: admitted replay = %s, want the stored %s", tc.err, r.Body.String(), first.Body.String())
		}
	}
}

// TestStoresJSONRPCStoresOnlyTheToolsCallOfTheAllowList checks the storage
// allow-list of a JSON-RPC POST that carries the REST Idempotency-Key
// header: a tools/call of an allow-listed tool is stored, and a tools/call
// of any other tool, tools/list, initialize, and a body that is not
// JSON-RPC are not.
//
// spec: §11.5 (Idempotency)
func TestStoresJSONRPCStoresOnlyTheToolsCallOfTheAllowList(t *testing.T) {
	s := mcp.NewServer()
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store: idempotencymw.NewMemoryStore(),
		Tools: map[string]bool{"lenny/create_session": true, "lenny/delegate_task": true},
	})
	for body, want := range map[string]bool{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session"}}`:    true,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/delegate_task"}} x`:   true,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/download_artifact"}}`: false,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/vcs_token"}}`:         false,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`:                                             false,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"name":"lenny/create_session"}}`:    false,
		`not json`: false,
	} {
		if got := s.StoresJSONRPC(nil, []byte(body)); got != want {
			t.Errorf("StoresJSONRPC(%s) = %v, want %v", body, got, want)
		}
	}
}
