// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
)

// TestAReplayRunsTheAdmitHookOfItsRouteAndARefusalKeepsTheRecord checks
// that the admit hook of a route runs before a replay and not before the
// first execution, that a refused replay returns the hook's refusal and is
// not stored, and that once the hook admits again the same key replays the
// stored response without running the operation.
//
// spec: §11.5 (Idempotency)
func TestAReplayRunsTheAdmitHookOfItsRouteAndARefusalKeepsTheRecord(t *testing.T) {
	inner, calls := countingCreate()
	var refuse atomic.Bool
	var hookCalls atomic.Int64
	hook := func(w http.ResponseWriter, r *http.Request) bool {
		hookCalls.Add(1)
		if refuse.Load() {
			writeError(w, http.StatusForbidden, "USER_INVALIDATED", "invalidated", nil)
			return false
		}
		return true
	}
	h := Wrap(inner, NewMemoryStore(), testOptions(Options{Admit: map[string]AdmitFunc{"/v1/sessions": hook}}))
	first := scopedRequest(t, h, "alice", "", "k1", `{}`)
	if first.Code != http.StatusCreated || hookCalls.Load() != 0 {
		t.Fatalf("first request: status %d hook calls %d, want 201 and no hook", first.Code, hookCalls.Load())
	}
	refuse.Store(true)
	for i := 0; i < 2; i++ {
		rec := scopedRequest(t, h, "alice", "", "k1", `{}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("refused replay %d: status %d, want 403", i, rec.Code)
		}
	}
	refuse.Store(false)
	again := scopedRequest(t, h, "alice", "", "k1", `{}`)
	if again.Code != http.StatusCreated || again.Body.String() != first.Body.String() {
		t.Errorf("admitted replay = %d %s, want the stored %s", again.Code, again.Body.String(), first.Body.String())
	}
	if calls.Load() != 1 || hookCalls.Load() != 3 {
		t.Errorf("operation ran %d times and the hook %d times, want 1 and 3", calls.Load(), hookCalls.Load())
	}
	// Another route has no hook and replays without one.
	other := Wrap(inner, NewMemoryStore(), testOptions(Options{Admit: map[string]AdmitFunc{"/v1/other": hook}}))
	refuse.Store(true)
	_ = scopedRequest(t, other, "alice", "", "k2", `{}`)
	if rec := scopedRequest(t, other, "alice", "", "k2", `{}`); rec.Code != http.StatusCreated {
		t.Errorf("replay on a route with no hook: status %d, want 201", rec.Code)
	}
}

// TestRefusalsThatCanClearAreNotStored checks that a 403 refusal of the
// creating-caller check, the user-invalidation gate, or the Article 18
// restriction, a refusal of the operation check, a 429 QUOTA_EXCEEDED, any
// 401, and an upload-token refusal at any status are not stored, so a retry
// with the same key runs the operation and, after the condition clears,
// succeeds, and a refusal provoked with a predicted key does not occupy the
// key; and that another 4xx is stored.
//
// spec: §11.5 (Idempotency)
func TestRefusalsThatCanClearAreNotStored(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		stored bool
	}{
		{http.StatusForbidden, "FORBIDDEN", false},
		{http.StatusForbidden, "USER_INVALIDATED", false},
		{http.StatusForbidden, "ERASURE_IN_PROGRESS", false},
		{http.StatusForbidden, "OPERATION_NOT_PERMITTED_FOR_RESOURCE", false},
		{http.StatusTooManyRequests, "QUOTA_EXCEEDED", false},
		{http.StatusUnauthorized, "UNAUTHORIZED", false},
		{http.StatusUnauthorized, "ANY_401", false},
		{http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID", false},
		{http.StatusForbidden, "UPLOAD_TOKEN_EXPIRED", false},
		{http.StatusGone, "UPLOAD_TOKEN_CONSUMED", false},
		{http.StatusConflict, "UPLOAD_TOKEN_CONSUMED", false},
		{http.StatusForbidden, "TENANT_SUSPENDED", true},
		{http.StatusTooManyRequests, "RATE_LIMITED", true},
		{http.StatusNotFound, "NOT_FOUND", true},
	} {
		t.Run(fmt.Sprintf("%d %s", tc.status, tc.code), func(t *testing.T) {
			var calls atomic.Int64
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					writeError(w, tc.status, tc.code, "refused", nil)
					return
				}
				w.WriteHeader(http.StatusCreated)
			})
			h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
			first := scopedRequest(t, h, "alice", "", "k1", `{}`)
			second := scopedRequest(t, h, "alice", "", "k1", `{}`)
			if first.Code != tc.status {
				t.Fatalf("first status %d, want %d", first.Code, tc.status)
			}
			if tc.stored {
				if second.Code != tc.status || calls.Load() != 1 {
					t.Errorf("stored refusal: retry %d after %d calls, want the replayed %d after 1", second.Code, calls.Load(), tc.status)
				}
				return
			}
			if second.Code != http.StatusCreated || calls.Load() != 2 {
				t.Errorf("refusal that can clear: retry %d after %d calls, want 201 after 2", second.Code, calls.Load())
			}
		})
	}
}

// TestRefusalCanClearReadsTheEnvelopeCode checks the classifier on bodies
// that are not an error envelope and on statuses below 400.
//
// spec: §11.5 (Idempotency)
func TestRefusalCanClearReadsTheEnvelopeCode(t *testing.T) {
	env, _ := json.Marshal(map[string]any{"error": map[string]any{"code": "QUOTA_EXCEEDED"}})
	if refusalCanClear(http.StatusOK, env) {
		t.Error("a 200 response was classed as a refusal")
	}
	if refusalCanClear(http.StatusTooManyRequests, []byte("not json")) {
		t.Error("a body that is not an envelope was classed as a refusal")
	}
	if !refusalCanClear(http.StatusTooManyRequests, env) {
		t.Error("429 QUOTA_EXCEEDED was not classed as a refusal that can clear")
	}
	if !refusalCanClear(http.StatusUnauthorized, []byte("not json")) {
		t.Error("a 401 whose body is not an envelope was stored")
	}
}

// TestAJSONRPCToolErrorIsNotStored checks that a JSON-RPC POST carrying the
// REST Idempotency-Key header does not store a tool result with isError or
// a JSON-RPC error, which the MCP server answers with HTTP 200, so a retry
// runs the call; and that a successful JSON-RPC result is stored.
//
// spec: §11.5 (Idempotency)
func TestAJSONRPCToolErrorIsNotStored(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		stored     bool
	}{
		{"tool error", `{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[]}}`, false},
		{"json-rpc error", `{"jsonrpc":"2.0","id":1,"error":{"code":-32600,"message":"refused"}}`, false},
		{"result", `{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			})
			h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
			_ = scopedPost(t, h, "/mcp", "alice", "", "k1", `{"jsonrpc":"2.0"}`)
			_ = scopedPost(t, h, "/mcp", "alice", "", "k1", `{"jsonrpc":"2.0"}`)
			want := int64(2)
			if tc.stored {
				want = 1
			}
			if calls.Load() != want {
				t.Errorf("the call ran %d times, want %d", calls.Load(), want)
			}
		})
	}
}
