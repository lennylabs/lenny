// SPDX-License-Identifier: MIT

package mcp_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
)

// rpcAsCaller POSTs an MCP JSON-RPC request as caller.
func rpcAsCaller(t *testing.T, h http.Handler, caller seam.Caller, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req = withCaller(req, caller)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// TestMCPIdempotencyKeyFromADelegateOfTheSubjectDoesNotShareAResult checks
// that a lenny/create_session call with alice's idempotencyKey and
// arguments from a bearer of alice whose act claim names a delegating party
// runs the tool rather than replaying alice's result, that alice's call
// after the delegate's does not replay the delegate's result, and that each
// retry replays its own result. The record of the delegate is filed under
// the act claim's sub and session_id.
//
// spec: §11.5 (Idempotency)
func TestMCPIdempotencyKeyFromADelegateOfTheSubjectDoesNotShareAResult(t *testing.T) {
	s := mcp.NewServer()
	calls := countingTool(s, "lenny/create_session")
	store := idempotencymw.NewMemoryStore()
	s.SetIdempotency(mcp.IdempotencyConfig{
		Store:   store,
		Callers: headerPrincipal,
		Tools:   map[string]bool{"lenny/create_session": true},
	})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/create_session","arguments":{"runtimeRef":"echo","idempotencyKey":"k1"}}}`
	alice := seam.Caller{TenantID: "acme", Subject: "alice"}
	delegate := seam.Caller{TenantID: "acme", Subject: "alice", ActSubject: "agent-7", ActSessionID: "s-parent"}
	otherParent := seam.Caller{TenantID: "acme", Subject: "alice", ActSubject: "agent-7", ActSessionID: "s-other"}

	d := rpcAsCaller(t, s.Handler(), delegate, body)
	a := rpcAsCaller(t, s.Handler(), alice, body)
	o := rpcAsCaller(t, s.Handler(), otherParent, body)
	if calls.Load() != 3 {
		t.Fatalf("tool ran %d times for three acting parties, want 3", calls.Load())
	}
	if a.Body.String() == d.Body.String() || o.Body.String() == d.Body.String() || o.Body.String() == a.Body.String() {
		t.Fatalf("acting parties shared a result: alice %s, delegate %s, other parent session %s", a.Body.String(), d.Body.String(), o.Body.String())
	}
	for _, tc := range []struct {
		caller seam.Caller
		want   string
	}{{alice, a.Body.String()}, {delegate, d.Body.String()}, {otherParent, o.Body.String()}} {
		if retry := rpcAsCaller(t, s.Handler(), tc.caller, body); retry.Body.String() != tc.want {
			t.Errorf("retry of %+v = %s, want %s", tc.caller, retry.Body.String(), tc.want)
		}
	}
	if calls.Load() != 3 {
		t.Errorf("retries ran the tool again: %d calls, want 3", calls.Load())
	}

	stored := idempotency.Key{
		TenantID: "acme", Subject: "alice", ActSubject: "agent-7", ActSessionID: "s-parent",
		Value: "mcp/lenny/create_session/k1",
	}
	if _, found, err := store.Get(t.Context(), stored); err != nil || !found {
		t.Errorf("the delegate's record is not filed under %+v: found=%v err=%v", stored, found, err)
	}
}
