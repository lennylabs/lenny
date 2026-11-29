// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/callercheck"
	"github.com/lennylabs/lenny/pkg/environment"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/runtime/runtimestore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/tenancy/environmentstore"
	"github.com/lennylabs/lenny/pkg/tenancy/tenantstore"
	"github.com/lennylabs/lenny/pkg/tenancy/userstore"
)

// replayServer returns a session server whose replay admission reads the
// issued-token rows of callerCheckTokens, records rejection rows in rec, and
// reads alice's user row from users.
func replayServer(rec *callerAudit, tokens callercheck.IssuedTokenReader, users userstore.Store) *sessionserver.Server {
	return sessionserver.New(memstore.New(), sessionserver.Options{
		DevTenantHeader: true,
		Users:           users,
		CallerCheck:     callercheck.Deps{IssuedTokens: tokens, Audit: rec},
	})
}

// replayPrincipal is alice in acme holding jti.
func replayPrincipal(jti string) authmw.Principal {
	return authmw.Principal{Subject: "alice@acme.com", TenantID: "acme", JTI: jti, Source: "lenny"}
}

// replayRequest returns a request whose principal is alice holding jti.
func replayRequest(jti string) *http.Request {
	return replayRequestWith(replayPrincipal(jti), "/v1/sessions", "")
}

// replayRequestWith returns a POST to path with body whose principal is p.
func replayRequestWith(p authmw.Principal, path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	return r.WithContext(authmw.WithPrincipal(r.Context(), p))
}

// usersWith returns a user store holding alice with edit applied.
func usersWith(t *testing.T, edit func(*userstore.User)) userstore.Store {
	t.Helper()
	users := userstore.NewMemory()
	u := userstore.User{Subject: "alice@acme.com", TenantID: "acme"}
	if edit != nil {
		edit(&u)
	}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return users
}

// TestTheCreateReplayAdmissionRunsTheCreatingChecks checks the replay
// admission of each session-creating route: a live bearer of an active user
// is admitted; an impersonation or revoked bearer is refused with 403
// FORBIDDEN after a token.exchanged row is written; a disabled user is
// refused with USER_INVALIDATED and a restricted one with
// ERASURE_IN_PROGRESS; and a failed issued-token read refuses with 500.
//
// spec: GWSEAM-AdmitRouteReplay, §11.5 (Idempotency)
func TestTheCreateReplayAdmissionRunsTheCreatingChecks(t *testing.T) {
	for _, pattern := range []string{"POST /v1/sessions", "POST /v1/environments/{name}/sessions", "POST /v1/sessions/start"} {
		for _, tc := range []struct {
			name       string
			jti        string
			user       func(*userstore.User)
			tokenErr   error
			wantStatus int
			wantCode   string
			wantRows   int
		}{
			{"live bearer", liveJTI, nil, nil, 0, "", 0},
			{"impersonation bearer", impersonationJTI, nil, nil, http.StatusForbidden, "FORBIDDEN", 1},
			{"revoked bearer", revokedJTI, nil, nil, http.StatusForbidden, "FORBIDDEN", 1},
			{"disabled user", liveJTI, func(u *userstore.User) { u.Disabled = true }, nil, http.StatusForbidden, "USER_INVALIDATED", 0},
			{"restricted user", liveJTI, func(u *userstore.User) { u.ProcessingRestricted, u.ErasureJobID = true, "job-1" }, nil, http.StatusForbidden, "ERASURE_IN_PROGRESS", 0},
			{"issued-token read fails", liveJTI, nil, errors.New("pg down"), http.StatusInternalServerError, "INTERNAL_ERROR", 0},
		} {
			t.Run(pattern+"/"+tc.name, func(t *testing.T) {
				rec := &callerAudit{}
				tokens := callerCheckTokens()
				tokens.err = tc.tokenErr
				srv := replayServer(rec, tokens, usersWith(t, tc.user))
				w := httptest.NewRecorder()
				admitted := srv.AdmitRouteReplay(w, replayRequest(tc.jti), pattern)
				if tc.wantStatus == 0 {
					if !admitted || w.Code != http.StatusOK || w.Body.Len() != 0 {
						t.Fatalf("admitted=%v status=%d body=%s, want admitted with nothing written", admitted, w.Code, w.Body)
					}
					return
				}
				if admitted || w.Code != tc.wantStatus {
					t.Fatalf("admitted=%v status=%d, want refused with %d", admitted, w.Code, tc.wantStatus)
				}
				if code := envelopeCode(t, w.Body.Bytes()); code != tc.wantCode {
					t.Errorf("code = %q, want %q", code, tc.wantCode)
				}
				if len(rec.events) != tc.wantRows {
					t.Errorf("audit rows = %v, want %d", rec.events, tc.wantRows)
				}
				for _, e := range rec.payloads {
					if !strings.Contains(e, `"session_mint_replay"`) {
						t.Errorf("rejection row %s does not name session_mint_replay", e)
					}
				}
			})
		}
	}
}

// TestTheCreateReplayAdmissionReadsTheStoredRequest checks that the replay
// admission of a session create runs the environment admission for the
// environment and the runtime the stored body names, the playground runtime
// boundary for a playground caller, and the creation fence for a suspended
// tenant; that a non-playground caller is not held to the playground
// boundary; and that a body that is not JSON is refused as the create
// refuses it.
//
// spec: GWSEAM-AdmitRouteReplay, §11.5 (Idempotency)
func TestTheCreateReplayAdmissionReadsTheStoredRequest(t *testing.T) {
	body := `{"runtimeRef":"claude-code"}`
	alice := authmw.Principal{Subject: "alice@acme.com", TenantID: "acme", Source: "lenny"}

	denied, _ := seedNoEnvServer(t, "s", tenantstore.NoEnvPolicyDenyAll, tenantstore.NoEnvPolicyDenyAll)
	w := httptest.NewRecorder()
	if denied.AdmitRouteReplay(w, replayRequestWith(alice, "/v1/sessions", body), "POST /v1/sessions") || w.Code != http.StatusForbidden {
		t.Errorf("deny-all tenant: status %d body %s, want the environment admission's 403", w.Code, w.Body)
	}

	allowed, _ := seedNoEnvServer(t, "s", tenantstore.NoEnvPolicyAllowAll, tenantstore.NoEnvPolicyDenyAll)
	allowed.SetPlaygroundCaps(playgroundCapsFake{idleSeconds: 300, sessionMins: 30, hidden: "claude-code"}, nil)
	if w := httptest.NewRecorder(); !allowed.AdmitRouteReplay(w, replayRequestWith(alice, "/v1/sessions", body), "POST /v1/sessions") {
		t.Errorf("allow-all tenant, non-playground caller: refused with %d %s", w.Code, w.Body)
	}
	pg := alice
	pg.Origin = "playground"
	w = httptest.NewRecorder()
	if allowed.AdmitRouteReplay(w, replayRequestWith(pg, "/v1/sessions", body), "POST /v1/sessions/start") ||
		!strings.Contains(w.Body.String(), "runtime_not_playground_visible") {
		t.Errorf("playground caller outside allowedRuntimes: status %d body %s, want the playground boundary's refusal", w.Code, w.Body)
	}
	if w := httptest.NewRecorder(); allowed.AdmitRouteReplay(w, replayRequestWith(alice, "/v1/sessions", "{"), "POST /v1/sessions") || w.Code != http.StatusBadRequest {
		t.Errorf("malformed stored body: status %d, want 400", w.Code)
	}

	ts := tenantstore.NewMemory()
	if err := ts.Create(context.Background(), tenantstore.Tenant{ID: "acme", Suspended: true}); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	fenced := sessionserver.New(memstore.New(), sessionserver.Options{DevTenantHeader: true, Tenants: ts})
	w = httptest.NewRecorder()
	if fenced.AdmitRouteReplay(w, replayRequestWith(alice, "/v1/sessions", body), "POST /v1/sessions") || envelopeCode(t, w.Body.Bytes()) != "TENANT_SUSPENDED" {
		t.Errorf("suspended tenant: status %d body %s, want the creation fence's TENANT_SUSPENDED", w.Code, w.Body)
	}
}

// TestTheSessionRouteReplayAdmissionRunsTheUserChecks checks that the
// replay admission of finalize, start, resume, and Approve/DenyDelegation
// refuses a disabled user and does not run the creating-caller check, so an
// impersonation bearer of an active user is admitted and writes no
// rejection row; that derive, which creates a session, also runs the
// creating-caller check; and that a pattern with no checks of its own is
// admitted.
//
// spec: GWSEAM-AdmitRouteReplay, §11.5 (Idempotency)
func TestTheSessionRouteReplayAdmissionRunsTheUserChecks(t *testing.T) {
	for _, pattern := range []string{
		"POST /v1/sessions/{id}/finalize", "POST /v1/sessions/{id}/start", "POST /v1/sessions/{id}/resume",
		"POST /v1/sessions/{id}/tool-use/{toolCallId}/approve", "POST /v1/sessions/{id}/tool-use/{toolCallId}/deny",
	} {
		rec := &callerAudit{}
		srv := replayServer(rec, callerCheckTokens(), usersWith(t, nil))
		if w := httptest.NewRecorder(); !srv.AdmitRouteReplay(w, replayRequest(impersonationJTI), pattern) || len(rec.events) != 0 {
			t.Errorf("%s, impersonation bearer of an active user: refused or rows %v, want admitted with no row", pattern, rec.events)
		}
		disabled := replayServer(rec, callerCheckTokens(), usersWith(t, func(u *userstore.User) { u.Disabled = true }))
		w := httptest.NewRecorder()
		if disabled.AdmitRouteReplay(w, replayRequest(liveJTI), pattern) || envelopeCode(t, w.Body.Bytes()) != "USER_INVALIDATED" {
			t.Errorf("%s, disabled user: status %d body %s, want USER_INVALIDATED", pattern, w.Code, w.Body)
		}
	}
	rec := &callerAudit{}
	srv := replayServer(rec, callerCheckTokens(), usersWith(t, nil))
	w := httptest.NewRecorder()
	if srv.AdmitRouteReplay(w, replayRequest(impersonationJTI), "POST /v1/sessions/{id}/derive") || w.Code != http.StatusForbidden || len(rec.events) != 1 {
		t.Errorf("derive with an impersonation bearer: status %d rows %v, want 403 with one row", w.Code, rec.events)
	}
	if w := httptest.NewRecorder(); !srv.AdmitRouteReplay(w, replayRequest(impersonationJTI), "POST /v1/sessions/{id}/interrupt") {
		t.Error("a pattern with no replay checks of its own was refused")
	}
}

// TestTheToolReplayAdmissionFollowsTheTool checks the replay admission of
// the MCP tools: both session-creating tools run the creating-caller check
// and the user checks of the REST create they reach; lenny/delegate_task runs the creating-caller check; and another
// tool none. A failed issued-token read is a transient error.
//
// spec: GWSEAM-AdmitToolReplay, §11.5 (Idempotency)
func TestTheToolReplayAdmissionFollowsTheTool(t *testing.T) {
	ctx := replayRequest(impersonationJTI).Context()
	liveCtx := replayRequest(liveJTI).Context()
	rec := &callerAudit{}
	srv := replayServer(rec, callerCheckTokens(), usersWith(t, func(u *userstore.User) { u.Disabled = true }))
	var caller *seam.CallerRefusal
	for _, tool := range []string{"lenny/create_session", "lenny/create_and_start_session", "lenny/delegate_task"} {
		if err := srv.AdmitToolReplay(ctx, tool, json.RawMessage(`{}`)); !errors.As(err, &caller) {
			t.Errorf("%s with an impersonation bearer = %v, want a caller refusal", tool, err)
		}
	}
	for _, tool := range []string{"lenny/create_session", "lenny/create_and_start_session"} {
		if ref, ok := seam.IsRefusal(srv.AdmitToolReplay(liveCtx, tool, json.RawMessage(`{"runtimeRef":"echo"}`))); !ok || ref.Code != "USER_INVALIDATED" {
			t.Errorf("%s of a disabled user = %+v, want USER_INVALIDATED", tool, ref)
		}
	}
	if err := srv.AdmitToolReplay(ctx, "lenny/cancel_session", nil); err != nil {
		t.Errorf("another tool = %v, want admitted", err)
	}
	if len(rec.events) != 3 {
		t.Errorf("rejection rows = %v, want 3", rec.events)
	}
	failing := callerCheckTokens()
	failing.err = errors.New("pg down")
	if err := replayServer(rec, failing, usersWith(t, nil)).AdmitToolReplay(ctx, "lenny/create_session", nil); err == nil || errors.As(err, &caller) {
		t.Errorf("failed issued-token read = %v, want a transient error", err)
	}
	if err := srv.AdmitToolReplay(liveCtx, "lenny/create_session", json.RawMessage(`{`)); err == nil {
		t.Error("malformed stored arguments were admitted")
	}
}

// TestTheDelegationReplayAdmissionChecksTheParentAndTheTarget checks the
// replay admission of lenny/delegate_task: a caller that owns the parent
// and may reach the target is admitted; a caller that does not own the
// parent receives ErrSessionNotFound; a parent whose owner is restricted is
// refused with the fence's ERASURE_IN_PROGRESS; and a target outside the
// caller's environments, reached by no cross-environment declaration, is
// refused with TARGET_NOT_IN_SCOPE.
//
// spec: GWSEAM-AdmitToolReplay, §11.5 (Idempotency)
func TestTheDelegationReplayAdmissionChecksTheParentAndTheTarget(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	for id, owner := range map[string]string{"parent": "alice@acme.com", "bobs": "bob@acme.com"} {
		if err := store.Create(ctx, sessionstore.Session{ID: id, TenantID: "acme", UserID: owner, State: session.StateRunning}); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	es := environmentstore.NewMemory()
	if err := es.Create(ctx, environmentstore.Environment{
		TenantID: "acme", Name: "dev",
		Members:         []environmentstore.Member{member("alice@acme.com", environment.RoleCreator)},
		RuntimeSelector: environment.Selector{MatchLabels: map[string]string{"team": "dev"}},
	}); err != nil {
		t.Fatalf("seed environment: %v", err)
	}
	ts := tenantstore.NewMemory()
	if err := ts.Create(ctx, tenantstore.Tenant{ID: "acme", NoEnvironmentPolicy: tenantstore.NoEnvPolicyDenyAll}); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	rts := runtimestore.NewMemory()
	for _, name := range []string{"echo", "other"} {
		labels := map[string]string{"team": "dev"}
		if name == "other" {
			labels = map[string]string{"team": "ops"}
		}
		if err := rts.Create(ctx, runtimestore.Runtime{Name: name, Labels: labels}); err != nil {
			t.Fatalf("seed runtime: %v", err)
		}
	}
	build := func(users userstore.Store) *sessionserver.Server {
		return sessionserver.New(store, sessionserver.Options{
			DevTenantHeader: true, Environments: es, Tenants: ts, Runtimes: rts, Users: users,
			DefaultNoEnvironmentPolicy: tenantstore.NoEnvPolicyDenyAll,
		})
	}
	aliceCtx := authmw.WithPrincipal(ctx, replayPrincipal(""))
	srv := build(usersWith(t, nil))
	if err := srv.AdmitToolReplay(aliceCtx, "lenny/delegate_task", json.RawMessage(`{"parentSessionId":"parent","target":"echo"}`)); err != nil {
		t.Errorf("owner of the parent, target in scope: %v, want admitted", err)
	}
	if err := srv.AdmitToolReplay(aliceCtx, "lenny/delegate_task", json.RawMessage(`{"parentSessionId":"bobs","target":"echo"}`)); !errors.Is(err, seam.ErrSessionNotFound) {
		t.Errorf("parent owned by another user: %v, want ErrSessionNotFound", err)
	}
	if ref, ok := seam.IsRefusal(srv.AdmitToolReplay(aliceCtx, "lenny/delegate_task", json.RawMessage(`{"parentSessionId":"parent","target":"other"}`))); !ok || ref.Code != "TARGET_NOT_IN_SCOPE" {
		t.Errorf("target outside the caller's environments: %+v, want TARGET_NOT_IN_SCOPE", ref)
	}
	restricted := build(usersWith(t, func(u *userstore.User) { u.ProcessingRestricted, u.ErasureJobID = true, "job-1" }))
	if ref, ok := seam.IsRefusal(restricted.AdmitToolReplay(aliceCtx, "lenny/delegate_task", json.RawMessage(`{"parentSessionId":"parent","target":"echo"}`))); !ok || ref.Code != "ERASURE_IN_PROGRESS" {
		t.Errorf("restricted owner of the parent: %+v, want ERASURE_IN_PROGRESS", ref)
	}
}

// envelopeCode returns the code of a §15.1 error envelope.
func envelopeCode(t *testing.T, body []byte) string {
	t.Helper()
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode envelope %s: %v", body, err)
	}
	return env.Error.Code
}
