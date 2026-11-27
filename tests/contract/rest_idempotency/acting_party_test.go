// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// bearerTestServer serves the session surface behind the auth middleware's
// bearer path in single-tenant mode, with the idempotency middleware inside
// it as the gateway mounts it, and returns the server and the signer whose
// tokens it accepts.
func bearerTestServer(t *testing.T) (*httptest.Server, *jwt.HMACSigner) {
	t.Helper()
	signer := jwt.NewHMACSigner("contract", []byte("acting-party-contract-secret"))
	srv := sessionserver.New(memstore.New(), sessionserver.Options{})
	idem := idempotencymw.Wrap(apifront.Handler(srv), idempotencymw.NewMemoryStore(),
		idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope})
	ts := httptest.NewServer(authmw.Wrap(idem, authmw.Options{Verifier: signer}))
	t.Cleanup(ts.Close)
	return ts, signer
}

// signBearer signs claims for alice in the default tenant with the user role
// and a one-hour expiry, after edit adjusts them.
func signBearer(t *testing.T, signer *jwt.HMACSigner, edit func(*jwt.Claims)) string {
	t.Helper()
	c := jwt.Claims{
		Subject: ownerprincipal.Alice, TenantID: "default", CallerType: "human",
		Roles: []auth.Role{"user"}, Typ: auth.TokenUserBearer,
		Expiry: time.Now().Add(time.Hour).Unix(),
	}
	if edit != nil {
		edit(&c)
	}
	tok, err := signer.Sign(c)
	if err != nil {
		t.Fatalf("sign bearer: %v", err)
	}
	return tok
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

// spec: §11.5 (Idempotency)
// diagnosis: an a2a_delegation bearer of alice, whose act claim names a
// delegating party, received the 201 stored for alice's own bearer under
// the same Idempotency-Key and body, or alice received the delegate's, or a
// delegate from another parent session received the first delegate's.
// The record scope must include the act claim's sub and session_id: check
// the PrincipalFromRequest resolver, idempotency.Key, and the act claim the
// auth middleware copies onto authmw.Principal.Act.
func TestADelegateOfTheUserWithTheUsersKeyAndBodyCreatesItsOwnSession(t *testing.T) {
	ts, signer := bearerTestServer(t)
	own := signBearer(t, signer, nil)
	delegate := func(parentSession string) string {
		return signBearer(t, signer, func(c *jwt.Claims) {
			c.Typ = auth.TokenA2ADelegation
			c.DelegationDepth = 1
			c.Act = &jwt.ActorClaim{Subject: ownerprincipal.Alice, TenantID: "default", SessionID: parentSession}
		})
	}
	fromParent, fromOtherParent := delegate("sess_parent"), delegate("sess_other_parent")
	body := map[string]any{"runtimeRef": "claude-code"}

	ids := map[string]string{}
	for _, b := range []struct{ name, bearer string }{
		{"delegate", fromParent}, {"user", own}, {"delegate of another parent session", fromOtherParent},
	} {
		code, out := postWithBearer(t, ts, b.bearer, "k1", body)
		id, _ := out["id"].(string)
		if code != http.StatusCreated || id == "" {
			t.Fatalf("%s: status %d body %v, want 201 with a session id", b.name, code, out)
		}
		for other, otherID := range ids {
			if id == otherID {
				t.Fatalf("%s received the session %s stored for %s", b.name, id, other)
			}
		}
		ids[b.name] = id
	}

	for name, bearer := range map[string]string{"user": own, "delegate": fromParent, "delegate of another parent session": fromOtherParent} {
		if _, out := postWithBearer(t, ts, bearer, "k1", body); out["id"] != ids[name] {
			t.Errorf("%s retry replayed %v, want its own session %s", name, out["id"], ids[name])
		}
	}
}
