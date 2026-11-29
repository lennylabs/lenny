// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/tenancy/userstore"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// admissionServer serves the session surface behind the bearer path with
// the idempotency lookup of the stored routes inside the request pipeline,
// after their access checks, and the session core's replay admission, as
// the gateway wires them, over store and users.
func admissionServer(t *testing.T, store *memstore.Store, users userstore.Store, opts sessionserver.Options) (*httptest.Server, *jwt.HMACSigner) {
	t.Helper()
	signer := jwt.NewHMACSigner("contract", []byte("replay-admission-contract-secret"))
	opts.Users = users
	ts, _ := pipelineSurface(t, sessionserver.New(store, opts), idempotencymw.NewMemoryStore(),
		authmw.Options{Verifier: jwt.Tagged(signer, auth.SourceLenny)})
	return ts, signer
}

// spec: §11.5 (Idempotency)
// diagnosis: a replay of a stored create returned the stored 201 to a user
// whom an administrator disabled after the first request, or the refused
// replay removed the record, so the user's retry after re-enabling ran the
// create again. The replay admission hook of POST /v1/sessions must run the
// user-invalidation gate before the replay, and its refusal must not be
// stored.
func TestADisabledUsersReplayIsRefusedAndTheRecordStays(t *testing.T) {
	users := userstore.NewMemory()
	ctx := context.Background()
	if err := users.Create(ctx, userstore.User{Subject: ownerprincipal.Alice, TenantID: "default"}); err != nil {
		t.Fatal(err)
	}
	ts, signer := admissionServer(t, memstore.New(), users, sessionserver.Options{})
	bearer := signBearer(t, signer, func(c *jwt.Claims) { c.JWTID = "j1" })
	body := createBodyWithDigest()

	code, first := postWithBearer(t, ts, bearer, "k1", body)
	if code != http.StatusCreated {
		t.Fatalf("first create: %d %v", code, first)
	}
	setDisabled := func(disabled bool) {
		t.Helper()
		if _, err := users.Update(ctx, "default", ownerprincipal.Alice, func(u *userstore.User) error { u.Disabled = disabled; return nil }); err != nil {
			t.Fatalf("update user: %v", err)
		}
	}
	setDisabled(true)
	code, refused := postWithBearer(t, ts, bearer, "k1", body)
	if errObj, _ := refused["error"].(map[string]any); code != http.StatusForbidden || errObj["code"] != "USER_INVALIDATED" {
		t.Fatalf("replay for a disabled user: %d %v, want 403 USER_INVALIDATED", code, refused)
	}
	setDisabled(false)
	if code, again := postWithBearer(t, ts, bearer, "k1", body); code != http.StatusCreated || again["id"] != first["id"] {
		t.Errorf("replay after re-enabling: %d %v, want the stored session %v", code, again, first["id"])
	}
}

// spec: §11.5 (Idempotency)
// diagnosis: a create refused with 429 QUOTA_EXCEEDED was stored, so the
// user's retry with the same key after a session ended replayed the
// refusal instead of creating the session.
func TestARetryAfterTheQuotaRecoversCreatesTheSession(t *testing.T) {
	store := memstore.New()
	ctx := context.Background()
	if err := store.Create(ctx, sessionstore.Session{ID: "sess_busy", TenantID: "default", UserID: ownerprincipal.Alice, State: session.StateRunning}); err != nil {
		t.Fatal(err)
	}
	ts, signer := admissionServer(t, store, userstore.NewMemory(), sessionserver.Options{MaxConcurrentSessionsPerUser: 1})
	bearer := signBearer(t, signer, func(c *jwt.Claims) { c.JWTID = "j1" })
	body := createBodyWithDigest()

	code, out := postWithBearer(t, ts, bearer, "k1", body)
	if errObj, _ := out["error"].(map[string]any); code != http.StatusTooManyRequests || errObj["code"] != "QUOTA_EXCEEDED" {
		t.Fatalf("create at the cap: %d %v, want 429 QUOTA_EXCEEDED", code, out)
	}
	if _, err := store.Update(ctx, "default", "sess_busy", func(s *sessionstore.Session) error { s.State = session.StateCompleted; return nil }); err != nil {
		t.Fatalf("end the busy session: %v", err)
	}
	if code, out := postWithBearer(t, ts, bearer, "k1", body); code != http.StatusCreated || out["id"] == nil {
		t.Errorf("retry after the quota recovered: %d %v, want 201 with a session", code, out)
	}
}

// postWithBearer sends POST /v1/sessions with bearer, key, and body and
// returns the status and the decoded response.
func postWithBearer(t *testing.T, ts *httptest.Server, bearer, key string, body any) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions", bytes.NewReader(mustJSON(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set(idempotencymw.HeaderName, key)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp.StatusCode, out
}
