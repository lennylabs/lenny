// SPDX-License-Identifier: MIT

package tokenservice

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/tests/testinfra/jwtsign"
)

// TestOnlyASelfRotationContinuesTheSubjectsRotationChain checks the rch
// claim of every exchange: a self-rotation copies the subject's chain, or
// the subject's jti when the subject carries no rch claim, and every other
// exchange (a narrowing, a lease issuance, an exchange by another caller, and
// a delegation child) starts a new chain whose value is the issued token's
// own jti, so none of them can replay the subject's idempotency records.
//
// spec: §13.3 (Credential Flow)
func TestOnlyASelfRotationContinuesTheSubjectsRotationChain(t *testing.T) {
	signer := jwt.NewHMACSigner("dev-1", []byte("dev-secret"))
	chained := lineageClaims("alice@acme.com", "alice-2", auth.TokenUserBearer)
	chained.RotationChain = "chain-alice"
	alice := mintToken(t, signer, chained)
	aliceNoChain := mintToken(t, signer, lineageClaims("alice@acme.com", "alice-1", auth.TokenUserBearer))
	bob := mintToken(t, signer, lineageClaims("bob@acme.com", "bob-1", auth.TokenUserBearer))
	capClaims := lineageClaims("alice@acme.com", "cap-1", auth.TokenSessionCapability)
	capClaims.RotationChain = "chain-cap"
	capability := mintToken(t, signer, capClaims)

	const fullScope = "tools:sessions:read tools:sessions:write"
	cases := []struct {
		name   string
		caller string
		req    Request
		// want is the expected chain; "" means a new chain, the issued jti.
		want string
	}{
		{name: "self rotation of a chained token", caller: alice, req: Request{SubjectToken: alice, Scope: fullScope, Audience: "lenny-gateway"}, want: "chain-alice"},
		{name: "self rotation with no audience parameter", caller: alice, req: Request{SubjectToken: alice, Scope: fullScope}, want: "chain-alice"},
		{name: "self rotation of a token with no rch", caller: aliceNoChain, req: Request{SubjectToken: aliceNoChain, Scope: fullScope}, want: "alice-1"},
		{name: "scope narrowing by the subject", caller: alice, req: Request{SubjectToken: alice, Scope: "tools:sessions:read"}},
		{name: "narrowing by another caller", caller: bob, req: Request{SubjectToken: alice, Scope: "tools:sessions:read"}},
		{name: "lease issuance", caller: bob, req: Request{SubjectToken: capability, Scope: "tools:sessions:read"}},
		{name: "delegation child", caller: alice, req: Request{SubjectToken: alice, ActorToken: alice, Scope: "tools:sessions:read"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := mustNewServer(t, Options{
				CapabilityTokenTTL: 15 * time.Minute,
				Signer:             jwtsign.HMAC(signer),
				Verifier:           signer,
				Issuer:             "https://lenny.dev.test/token",
			})
			c.req.GrantType = grantTypeExchange
			resp := doExchange(t, srv, c.caller, c.req)
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			var body Response
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			out, err := signer.Verify(body.AccessToken)
			if err != nil {
				t.Fatalf("verify issued token: %v", err)
			}
			want := c.want
			if want == "" {
				want = out.JWTID
			}
			if out.RotationChain != want {
				t.Errorf("rch = %q, want %q (issued jti %q)", out.RotationChain, want, out.JWTID)
			}
			if out.RotationChain == "" {
				t.Error("issued token carries no rch claim")
			}
		})
	}
}

// TestRotationChainSourceFollowsTheRotationDecision checks the helper that
// maps the rotation decision to the continued chain, including a subject
// with neither an rch claim nor a jti, which continues no chain.
//
// spec: §13.3 (Credential Flow)
func TestRotationChainSourceFollowsTheRotationDecision(t *testing.T) {
	cases := []struct {
		name     string
		rotation bool
		subject  jwt.Claims
		want     string
	}{
		{"not a rotation", false, jwt.Claims{JWTID: "j1", RotationChain: "c1"}, ""},
		{"rotation with a chain", true, jwt.Claims{JWTID: "j1", RotationChain: "c1"}, "c1"},
		{"rotation without a chain", true, jwt.Claims{JWTID: "j1"}, "j1"},
		{"rotation with neither", true, jwt.Claims{}, ""},
	}
	for _, c := range cases {
		if got := rotationChainSource(c.rotation, c.subject); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
