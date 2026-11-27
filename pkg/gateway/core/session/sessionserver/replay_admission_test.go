// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/callercheck"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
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

// replayRequest returns a request whose principal is alice holding jti.
func replayRequest(jti string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/sessions", nil)
	return r.WithContext(authmw.WithPrincipal(r.Context(), authmw.Principal{Subject: "alice@acme.com", TenantID: "acme", JTI: jti}))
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
// admission of the session-creating routes: a live bearer of an active user
// is admitted; an impersonation or revoked bearer is refused with 403
// FORBIDDEN after a token.exchanged row is written; a disabled user is
// refused with USER_INVALIDATED and a restricted one with
// ERASURE_IN_PROGRESS; and a failed issued-token read refuses with 500.
//
// spec: §11.5 (Idempotency)
func TestTheCreateReplayAdmissionRunsTheCreatingChecks(t *testing.T) {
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
		t.Run(tc.name, func(t *testing.T) {
			rec := &callerAudit{}
			tokens := callerCheckTokens()
			tokens.err = tc.tokenErr
			srv := replayServer(rec, tokens, usersWith(t, tc.user))
			w := httptest.NewRecorder()
			admitted := srv.AdmitCreateReplay(w, replayRequest(tc.jti))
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
		})
	}
}

// TestTheInteractionReplayAdmissionRunsOnlyTheUserChecks checks that the
// replay admission of Approve/DenyDelegation refuses a disabled user but
// does not run the creating-caller check, so an impersonation bearer of an
// active user is admitted and writes no rejection row.
//
// spec: §11.5 (Idempotency)
func TestTheInteractionReplayAdmissionRunsOnlyTheUserChecks(t *testing.T) {
	rec := &callerAudit{}
	srv := replayServer(rec, callerCheckTokens(), usersWith(t, nil))
	if w := httptest.NewRecorder(); !srv.AdmitInteractionReplay(w, replayRequest(impersonationJTI)) || len(rec.events) != 0 {
		t.Fatalf("impersonation bearer of an active user: admitted=false or rows %v, want admitted with no row", rec.events)
	}
	disabled := replayServer(rec, callerCheckTokens(), usersWith(t, func(u *userstore.User) { u.Disabled = true }))
	w := httptest.NewRecorder()
	if disabled.AdmitInteractionReplay(w, replayRequest(liveJTI)) || envelopeCode(t, w.Body.Bytes()) != "USER_INVALIDATED" {
		t.Fatalf("disabled user: status %d body %s, want USER_INVALIDATED", w.Code, w.Body)
	}
}

// TestTheToolReplayAdmissionFollowsTheTool checks the replay admission of
// the MCP tools: lenny/create_session runs the creating-caller check and the
// user checks, lenny/delegate_task the creating-caller check only, and
// another tool none.
//
// spec: §11.5 (Idempotency)
func TestTheToolReplayAdmissionFollowsTheTool(t *testing.T) {
	ctx := replayRequest(impersonationJTI).Context()
	liveCtx := replayRequest(liveJTI).Context()
	rec := &callerAudit{}
	srv := replayServer(rec, callerCheckTokens(), usersWith(t, func(u *userstore.User) { u.Disabled = true }))
	var caller *seam.CallerRefusal
	if err := srv.AdmitToolReplay(ctx, "lenny/create_session"); !errors.As(err, &caller) {
		t.Errorf("create_session with an impersonation bearer = %v, want a caller refusal", err)
	}
	if err := srv.AdmitToolReplay(ctx, "lenny/delegate_task"); !errors.As(err, &caller) {
		t.Errorf("delegate_task with an impersonation bearer = %v, want a caller refusal", err)
	}
	if ref, ok := seam.IsRefusal(srv.AdmitToolReplay(liveCtx, "lenny/create_session")); !ok || ref.Code != "USER_INVALIDATED" {
		t.Errorf("create_session of a disabled user = %+v, want USER_INVALIDATED", ref)
	}
	if err := srv.AdmitToolReplay(liveCtx, "lenny/delegate_task"); err != nil {
		t.Errorf("delegate_task of a disabled user = %v, want admitted: the tool runs no user check", err)
	}
	if err := srv.AdmitToolReplay(ctx, "lenny/cancel_session"); err != nil {
		t.Errorf("another tool = %v, want admitted", err)
	}
	if len(rec.events) != 2 {
		t.Errorf("rejection rows = %v, want 2", rec.events)
	}
	failing := callerCheckTokens()
	failing.err = errors.New("pg down")
	if err := replayServer(rec, failing, usersWith(t, nil)).AdmitToolReplay(ctx, "lenny/create_session"); err == nil || errors.As(err, &caller) {
		t.Errorf("failed issued-token read = %v, want a transient error", err)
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
