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

// aliceScope is the record key a call of tool from alice's default chain in
// acme files value under.
func aliceScope(tool, value string) idempotency.Key {
	return idempotency.Key{
		TenantID: "acme", Subject: "alice", Source: "lenny", Chain: "chain:alice",
		Method: http.MethodPost, Route: "mcp:" + tool, Value: value,
	}
}

// callerOf returns the lenny caller subject in acme under chain, or under
// `chain:` and the subject when chain is empty.
func callerOf(subject, chain string) seam.Caller {
	if chain == "" && subject != "" {
		chain = "chain:" + subject
	}
	return seam.Caller{TenantID: "acme", Subject: subject, Source: "lenny", Chain: chain}
}

// rpcAs POSTs an MCP JSON-RPC request in acme as subject, under chain when
// it is not empty.
func rpcAs(t *testing.T, h http.Handler, subject, chain, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req = withCaller(req, callerOf(subject, chain))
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
// pod path, whose chain is the calling session, creates a child for each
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
// the record under the principal's tenant, subject, source, and chain, with
// the method POST and the route mcp:<tool>, and under no other chain or
// tool.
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
	_ = rpcAs(t, s.Handler(), "alice", "s1", body)

	ctx := context.Background()
	want := idempotency.Key{
		TenantID: "acme", Subject: "alice", Source: "lenny", Chain: "s1",
		Method: http.MethodPost, Route: "mcp:lenny/delegate_task", Value: "child-1",
	}
	if _, found, err := store.Get(ctx, want); err != nil || !found {
		t.Fatalf("record under %+v: found=%v err=%v, want found", want, found, err)
	}
	other := want
	other.Chain = "chain:alice"
	if _, found, _ := store.Get(ctx, other); found {
		t.Errorf("a record exists under another chain of alice's, want none")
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

// TestMCPIdempotencyRefusesAKeyedCallWithNoChain checks that a keyed tool
// call whose principal has a subject and no rotation chain, such as one on
// the development header path, is refused with UNAUTHORIZED, reason
// principal_chain_required, and that the tool does not run.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyRefusesAKeyedCallWithNoChain(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"idempotencyKey":"k1"}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req = withCaller(req, seam.Caller{TenantID: "acme", Subject: "alice", Source: "dev"})
	r := httptest.NewRecorder()
	s.Handler().ServeHTTP(r, req)
	if calls.Load() != 0 {
		t.Errorf("tool ran %d times, want 0", calls.Load())
	}
	if !bytes.Contains(r.Body.Bytes(), []byte(`"UNAUTHORIZED"`)) || !bytes.Contains(r.Body.Bytes(), []byte("principal_chain_required")) {
		t.Errorf("response = %s, want UNAUTHORIZED with reason principal_chain_required", r.Body.String())
	}
}

// TestMCPIdempotencyKeyOnDifferentChainsOfOneSubjectDoesNotShareAResult
// checks that lenny/create_session with alice's idempotencyKey and arguments
// from credentials of alice on different rotation chains, such as a
// delegation child, a sibling, an impersonation bearer, a playground
// bearer, and a token another caller narrowed, each runs the tool, and each
// retry replays its own result.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyKeyOnDifferentChainsOfOneSubjectDoesNotShareAResult(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   idempotencymw.NewMemoryStore(),
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"runtimeRef":"echo","idempotencyKey":"k1"}}}`
	chains := []string{"chain:alice", "child-1", "child-2", "impersonation-1", "pg:abc", "narrowed-by-bob"}
	first := map[string]string{}
	for _, c := range chains {
		first[c] = rpcAs(t, s.Handler(), "alice", c, body).Body.String()
	}
	if calls.Load() != int32(len(chains)) {
		t.Fatalf("tool ran %d times for %d chains", calls.Load(), len(chains))
	}
	for _, c := range chains {
		if got := rpcAs(t, s.Handler(), "alice", c, body).Body.String(); got != first[c] {
			t.Errorf("chain %q retry = %s, want %s", c, got, first[c])
		}
	}
	if calls.Load() != int32(len(chains)) {
		t.Errorf("retries ran the tool again: %d calls", calls.Load())
	}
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
		Admission: admissionFunc(func(_ context.Context, tool string) error {
			tools = append(tools, tool)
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
type admissionFunc func(ctx context.Context, tool string) error

func (f admissionFunc) AdmitToolReplay(ctx context.Context, tool string) error { return f(ctx, tool) }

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
	} {
		s := mcp.NewServer()
		countingTool(s, "lenny/delegate_task")
		var refuse atomic.Bool
		s.SetIdempotency(mcp.IdempotencyConfig{
			Store:   idempotencymw.NewMemoryStore(),
			Callers: headerPrincipal,
			Tools:   map[string]bool{"lenny/delegate_task": true},
			Admission: admissionFunc(func(context.Context, string) error {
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
