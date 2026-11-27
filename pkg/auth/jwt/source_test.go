// SPDX-License-Identifier: MIT

package jwt_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	kmsstub "github.com/lennylabs/lenny/tests/testinfra/stubs/kms"
)

// TestOIDCNormalizationClearsActAndRotationChain checks that an IdP token
// that names an acting party and a rotation chain reaches the caller with
// neither, from the typed fields or from the raw payload, because only a
// Lenny mint writes them.
//
// spec: §10.2 (Authentication), §13.3 (Credential Flow)
func TestOIDCNormalizationClearsActAndRotationChain(t *testing.T) {
	idp := newTestIdP(t)
	idp.addRSA("k1")
	clock := &oidcClock{now: time.Now()}
	v := newOIDCVerifier(t, idp, clock)
	p := idp.idTokenClaims(clock.Now())
	p["act"] = map[string]any{"sub": "mallory", "tenant_id": "acme", "session_id": "s1", "delegation_depth": 0}
	p["rch"] = "forged-chain"
	claims, err := v.Verify(idp.sign("RS256", "k1", "", p))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if claims.Act != nil || claims.RotationChain != "" {
		t.Fatalf("act %+v rch %q, want both cleared", claims.Act, claims.RotationChain)
	}
	if claims.ClaimString("rch") != "" || claims.ClaimString("act") != "" {
		t.Fatalf("raw payload still names rch %q or act %q", claims.ClaimString("rch"), claims.ClaimString("act"))
	}
	if _, ok := claims.Extras["act"]; ok {
		t.Fatal("Extras still holds act")
	}
}

// TestEachVerifierReportsTheSourceOfTheMemberThatAccepted checks that the
// key set reports lenny, the OIDC verifier idp, a tagged verifier its tag, a
// verifier with no source the empty source, and that MultiVerifier,
// ClaimChecker, and TenantClaimVerifier report the source of the member or
// inner verifier that accepted the token.
//
// spec: §11.5 (Idempotency)
func TestEachVerifierReportsTheSourceOfTheMemberThatAccepted(t *testing.T) {
	stub := kmsstub.New(t)
	ks := loadStubKeySet(t, stub, nil)
	lennyTok := remoteSign(t, stub.AsProvider(), ks, ksClaims("alice@acme.com"))

	idp := newTestIdP(t)
	idp.addRSA("k1")
	clock := &oidcClock{now: time.Now()}
	oidc := newOIDCVerifier(t, idp, clock)
	idpTok := idp.sign("RS256", "k1", "", idp.idTokenClaims(clock.Now()))

	hmac := jwt.NewHMACSigner("dev", []byte("dev-secret"))
	hmacTok, err := hmac.Sign(jwt.Claims{Subject: "dave", Audience: []string{"dev.local"}, Expiry: time.Now().Add(time.Hour).Unix()})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	multi := jwt.NewMultiVerifier(
		jwt.NewClaimChecker(ks, jwt.ExpectedClaims{Issuer: "https://lenny.example/gateway"}),
		jwt.NewTenantClaimVerifier(oidc, "tenant_id"),
		jwt.Tagged(hmac, auth.SourceIdP),
	)
	cases := []struct {
		name  string
		v     jwt.Verifier
		token string
		want  auth.PrincipalSource
	}{
		{"key set", ks, lennyTok, auth.SourceLenny},
		{"oidc verifier", oidc, idpTok, auth.SourceIdP},
		{"untagged hmac", hmac, hmacTok, ""},
		{"tagged hmac", jwt.Tagged(hmac, auth.SourceDev), hmacTok, auth.SourceDev},
		{"multi, first member", multi, lennyTok, auth.SourceLenny},
		{"multi, second member", multi, idpTok, auth.SourceIdP},
		{"multi, tagged member", multi, hmacTok, auth.SourceIdP},
	}
	for _, c := range cases {
		claims, src, err := jwt.VerifyWithSource(c.v, c.token)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if src != c.want {
			t.Errorf("%s: source %q, want %q", c.name, src, c.want)
		}
		if claims.Subject == "" {
			t.Errorf("%s: no claims returned", c.name)
		}
	}
	// A rejected token reports no source.
	if _, src, err := jwt.VerifyWithSource(multi, "not.a.token"); err == nil || src != "" {
		t.Errorf("malformed token: source %q err %v, want an error and no source", src, err)
	}
	// The claim checker refuses before reporting a source.
	strict := jwt.NewClaimChecker(ks, jwt.ExpectedClaims{Issuer: "https://elsewhere"})
	if _, src, err := jwt.VerifyWithSource(strict, lennyTok); err == nil || src != "" {
		t.Errorf("issuer mismatch: source %q err %v, want an error and no source", src, err)
	}
}

// TestChainOfEachTokenSource checks the rotation chain of a verified token
// under each source: a Lenny token's rch claim or its jti, none for a Lenny
// token with neither, an IdP token's issuer with its azp, else its
// client_id, else its sorted audiences, and none for a source that yields
// no chain from a token.
//
// spec: §11.5 (Idempotency)
func TestChainOfEachTokenSource(t *testing.T) {
	idpBase := jwt.Claims{Issuer: "https://idp.example", Audience: []string{"b-app", "a-app"}}
	azp := idpBase
	azp.Extras = rawExtras(map[string]string{"azp": "cli", "client_id": "other"})
	clientID := idpBase
	clientID.Extras = rawExtras(map[string]string{"client_id": "svc"})
	reordered := idpBase
	reordered.Audience = []string{"a-app", "b-app"}

	cases := []struct {
		name string
		c    jwt.Claims
		src  auth.PrincipalSource
		want string
	}{
		{"lenny with rch", jwt.Claims{JWTID: "j1", RotationChain: "c1"}, auth.SourceLenny, "c1"},
		{"lenny without rch", jwt.Claims{JWTID: "j1"}, auth.SourceLenny, "j1"},
		{"lenny with neither", jwt.Claims{}, auth.SourceLenny, ""},
		{"idp with azp", azp, auth.SourceIdP, `["https://idp.example","azp","cli"]`},
		{"idp with client_id", clientID, auth.SourceIdP, `["https://idp.example","client_id","svc"]`},
		{"idp with audiences", idpBase, auth.SourceIdP, `["https://idp.example","aud","a-app","b-app"]`},
		{"idp ignores rch", jwt.Claims{Issuer: "https://idp.example", RotationChain: "c1", Audience: []string{"x"}}, auth.SourceIdP, `["https://idp.example","aud","x"]`},
		{"unknown source", jwt.Claims{JWTID: "j1", RotationChain: "c1"}, "", ""},
		{"service", jwt.Claims{JWTID: "j1"}, auth.SourceService, ""},
	}
	for _, c := range cases {
		if got := jwt.ChainOf(c.c, c.src); got != c.want {
			t.Errorf("%s: chain %q, want %q", c.name, got, c.want)
		}
	}
	if jwt.ChainOf(idpBase, auth.SourceIdP) != jwt.ChainOf(reordered, auth.SourceIdP) {
		t.Error("the audience chain depends on the order of aud")
	}
}

// rawExtras encodes string claims as the raw payload values Verify stores.
func rawExtras(kv map[string]string) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(kv))
	for k, v := range kv {
		b, _ := json.Marshal(v)
		out[k] = b
	}
	return out
}

// TestIdPMemberNormalizesAndReportsIdP checks that a member trusting an
// identity provider's key directly clears the claims only a Lenny mint
// writes and reports the idp source.
//
// spec: §10.2 (Authentication), §11.5 (Idempotency)
func TestIdPMemberNormalizesAndReportsIdP(t *testing.T) {
	hmac := jwt.NewHMACSigner("dev", []byte("dev-secret"))
	tok, err := hmac.Sign(jwt.Claims{
		Subject: "dave", Expiry: time.Now().Add(time.Hour).Unix(), RotationChain: "forged",
		SessionID: "s1", Typ: auth.TokenA2ADelegation, Act: &jwt.ActorClaim{Subject: "mallory"},
	})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	claims, src, err := jwt.VerifyWithSource(jwt.IdPMember(hmac), tok)
	if err != nil {
		t.Fatalf("VerifySource: %v", err)
	}
	if src != auth.SourceIdP || claims.Act != nil || claims.RotationChain != "" || claims.SessionID != "" || claims.Typ != auth.TokenUserBearer {
		t.Fatalf("source %q claims %+v, want idp and a normalized user_bearer", src, claims)
	}
	if _, err := jwt.IdPMember(hmac).Verify("bad"); err == nil {
		t.Fatal("IdPMember accepted a malformed token")
	}
}
