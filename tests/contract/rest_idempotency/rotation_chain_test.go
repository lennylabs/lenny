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
// it as the gateway mounts it, and returns the server, the signer of
// Lenny-issued tokens it accepts, and the signer of an identity provider it
// trusts. The bearer verifier tags each member with its principal source,
// as the gateway's composition does.
func bearerTestServer(t *testing.T) (*httptest.Server, *jwt.HMACSigner, *jwt.HMACSigner) {
	t.Helper()
	signer := jwt.NewHMACSigner("contract", []byte("rotation-chain-contract-secret"))
	idp := jwt.NewHMACSigner("idp", []byte("rotation-chain-idp-secret"))
	srv := sessionserver.New(memstore.New(), sessionserver.Options{})
	idem := idempotencymw.Wrap(apifront.Handler(srv), idempotencymw.NewMemoryStore(),
		idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope})
	verifier := jwt.NewMultiVerifier(jwt.Tagged(signer, auth.SourceLenny), jwt.IdPMember(idp))
	ts := httptest.NewServer(authmw.Wrap(idem, authmw.Options{Verifier: verifier}))
	t.Cleanup(ts.Close)
	return ts, signer, idp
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
// diagnosis: a credential of alice on another rotation chain received the
// 201 stored for alice's own bearer under the same Idempotency-Key and
// body, or a self-rotation of her bearer did not replay it. Each of the
// delegation child, the sibling child, the impersonation bearer, the
// playground bearer, the token bob narrowed for alice, and the re-narrowed
// token carries a chain of its own; the self-rotation carries alice's. The
// record scope must include the chain: check the PrincipalFromRequest
// resolver, idempotency.Key.Digest, and the chain the auth middleware
// derives from the verifier member's source and the rch claim.
func TestEachCredentialChainOfTheUserCreatesItsOwnSessionAndARotationReplays(t *testing.T) {
	ts, signer, _ := bearerTestServer(t)
	withChain := func(jti, chain string, edit func(*jwt.Claims)) string {
		return signBearer(t, signer, func(c *jwt.Claims) {
			c.JWTID, c.RotationChain = jti, chain
			if edit != nil {
				edit(c)
			}
		})
	}
	own := withChain("j-own", "chain-alice", nil)
	rotated := withChain("j-rotated", "chain-alice", nil)
	child := func(jti, parent string) string {
		return withChain(jti, jti, func(c *jwt.Claims) {
			c.Typ, c.DelegationDepth = auth.TokenA2ADelegation, 1
			c.Act = &jwt.ActorClaim{Subject: ownerprincipal.Alice, TenantID: "default", SessionID: parent}
		})
	}
	others := []struct{ name, bearer string }{
		{"delegation child", child("j-child", "sess_parent")},
		{"sibling child", child("j-sibling", "sess_parent")},
		{"self-relabelled child", child("j-relabel", "")},
		{"impersonation bearer", withChain("imp-1", "imp-1", nil)},
		{"playground bearer", withChain("pg-1", "pg:0123", func(c *jwt.Claims) { c.Typ, c.Origin = auth.TokenSessionCapability, "playground" })},
		{"token bob narrowed for alice", withChain("j-narrow-bob", "j-narrow-bob", nil)},
		{"re-narrowed token", withChain("j-renarrow", "j-renarrow", nil)},
	}
	body := map[string]any{"runtimeRef": "claude-code"}

	code, out := postWithBearer(t, ts, own, "k1", body)
	ownID, _ := out["id"].(string)
	if code != http.StatusCreated || ownID == "" {
		t.Fatalf("user: status %d body %v, want 201 with a session id", code, out)
	}
	if _, out := postWithBearer(t, ts, rotated, "k1", body); out["id"] != ownID {
		t.Errorf("self-rotated bearer replayed %v, want the user's session %s", out["id"], ownID)
	}
	ids := map[string]string{"user": ownID}
	for _, o := range others {
		code, out := postWithBearer(t, ts, o.bearer, "k1", body)
		id, _ := out["id"].(string)
		if code != http.StatusCreated || id == "" {
			t.Fatalf("%s: status %d body %v, want 201 with a session id", o.name, code, out)
		}
		for other, otherID := range ids {
			if id == otherID {
				t.Fatalf("%s received the session %s stored for %s", o.name, id, other)
			}
		}
		ids[o.name] = id
	}
	for _, o := range others {
		if _, out := postWithBearer(t, ts, o.bearer, "k1", body); out["id"] != ids[o.name] {
			t.Errorf("%s retry replayed %v, want its own session %s", o.name, out["id"], ids[o.name])
		}
	}
}

// spec: §11.5 (Idempotency)
// diagnosis: a retry with a refreshed identity-provider token of the same
// client did not replay the stored response, or a token of another client
// did. The chain of an idp token is its issuer with its azp, client_id, or
// sorted audiences, read through the verifier member that accepted it; the
// tokens here carry audiences only, in either order, and a forged rch the
// member clears.
func TestAnIdPRefreshReplaysAndAnotherClientRunsAgain(t *testing.T) {
	ts, _, idp := bearerTestServer(t)
	sign := func(jti string, aud ...string) string {
		c := jwt.Claims{
			Issuer: "https://idp.example", Subject: ownerprincipal.Alice, TenantID: "default",
			Audience: aud, JWTID: jti, Roles: []auth.Role{"user"},
			Expiry: time.Now().Add(time.Hour).Unix(), RotationChain: "forged",
		}
		tok, err := idp.Sign(c)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return tok
	}
	body := map[string]any{"runtimeRef": "claude-code"}
	code, first := postWithBearer(t, ts, sign("idp-1", "lenny", "cli"), "k1", body)
	if code != http.StatusCreated {
		t.Fatalf("first: status %d body %v", code, first)
	}
	if _, out := postWithBearer(t, ts, sign("idp-2", "cli", "lenny"), "k1", body); out["id"] != first["id"] {
		t.Errorf("refreshed token replayed %v, want %v", out["id"], first["id"])
	}
	if _, out := postWithBearer(t, ts, sign("idp-3", "lenny", "other-app"), "k1", body); out["id"] == first["id"] {
		t.Errorf("a token of another client received the stored session %v", out["id"])
	}
}
