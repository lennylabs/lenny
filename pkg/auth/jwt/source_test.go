// SPDX-License-Identifier: MIT

package jwt_test

import (
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	kmsstub "github.com/lennylabs/lenny/tests/testinfra/stubs/kms"
)

// TestOIDCNormalizationClearsAct checks that an IdP token that names an
// acting party reaches the caller without it, from the typed field or from
// the raw payload, because only a Lenny mint writes it.
//
// spec: §10.2 (Authentication)
func TestOIDCNormalizationClearsAct(t *testing.T) {
	idp := newTestIdP(t)
	idp.addRSA("k1")
	clock := &oidcClock{now: time.Now()}
	v := newOIDCVerifier(t, idp, clock)
	p := idp.idTokenClaims(clock.Now())
	p["act"] = map[string]any{"sub": "mallory", "tenant_id": "acme", "session_id": "s1", "delegation_depth": 0}
	claims, err := v.Verify(idp.sign("RS256", "k1", "", p))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if claims.Act != nil {
		t.Fatalf("act %+v, want it cleared", claims.Act)
	}
	if claims.ClaimString("act") != "" {
		t.Fatalf("raw payload still names act %q", claims.ClaimString("act"))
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

// TestIdPMemberNormalizesAndReportsIdP checks that a member trusting an
// identity provider's key directly clears the claims only a Lenny mint
// writes and reports the idp source.
//
// spec: §10.2 (Authentication), §11.5 (Idempotency)
func TestIdPMemberNormalizesAndReportsIdP(t *testing.T) {
	hmac := jwt.NewHMACSigner("dev", []byte("dev-secret"))
	tok, err := hmac.Sign(jwt.Claims{
		Subject: "dave", Expiry: time.Now().Add(time.Hour).Unix(),
		SessionID: "s1", Typ: auth.TokenA2ADelegation, Act: &jwt.ActorClaim{Subject: "mallory"},
	})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	claims, src, err := jwt.VerifyWithSource(jwt.IdPMember(hmac), tok)
	if err != nil {
		t.Fatalf("VerifySource: %v", err)
	}
	if src != auth.SourceIdP || claims.Act != nil || claims.SessionID != "" || claims.Typ != auth.TokenUserBearer {
		t.Fatalf("source %q claims %+v, want idp and a normalized user_bearer", src, claims)
	}
	if _, err := jwt.IdPMember(hmac).Verify("bad"); err == nil {
		t.Fatal("IdPMember accepted a malformed token")
	}
}
