// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
	oidcstub "github.com/lennylabs/lenny/tests/testinfra/stubs/oidc"
)

// TestClientIDClaimFlagReachesTheUpstreamIdPMember drives the gateway startup
// step with --oidc-client-id-claim set and the IdP keys pointed at an OIDC
// stub. Two tokens of one user from two client applications, which name the
// client only in the configured claim and carry the same audience, get
// different chains; a token without the claim falls back to azp. With the flag
// unset, the two tokens share the audience chain. A Lenny-issued token keeps
// its rch chain whatever the flag says.
//
// spec: §10.2 (Authentication) "Client claim of an identity-provider token."; §11.5 (Idempotency)
func TestClientIDClaimFlagReachesTheUpstreamIdPMember(t *testing.T) {
	idp := oidcstub.New(t)
	master := filepath.Join(t.TempDir(), "master.key")

	build := func(clientClaim string) *gatewayWiring {
		f := tokenSigningFlags(master, "", "", "")
		issuer, clientID := idp.Issuer(), "lenny-gateway"
		f.oidcIssuerURL = &issuer
		f.oidcClientID = &clientID
		f.oidcClientIDClaim = &clientClaim
		w := &gatewayWiring{f: f}
		w.buildTokenSigningStores(nil, uploadtoken.DefaultTTL)
		return w
	}
	token := func(extra map[string]any) string {
		return idp.MintToken(oidcstub.MintOptions{Subject: "alice@acme.com", Audience: "lenny-gateway", Extra: extra})
	}
	chain := func(t *testing.T, v jwt.Verifier, tok string) string {
		t.Helper()
		c, src, err := jwt.VerifyWithSource(v, tok)
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		return jwt.ChainOf(c, src)
	}
	appA := token(map[string]any{"cid": "app-a"})
	appB := token(map[string]any{"cid": "app-b"})
	noClaim := token(map[string]any{"azp": "cli"})

	configured := build("cid").bearerVerifier
	if a, b := chain(t, configured, appA), chain(t, configured, appB); a == b {
		t.Errorf("with the client claim configured, two client applications share the chain %q", a)
	}
	if got, want := chain(t, configured, appA), `["`+idp.Issuer()+`","cid","app-a"]`; got != want {
		t.Errorf("configured claim: chain %q, want %q", got, want)
	}
	if got, want := chain(t, configured, noClaim), `["`+idp.Issuer()+`","azp","cli"]`; got != want {
		t.Errorf("a token without the configured claim: chain %q, want the azp fallback %q", got, want)
	}

	unset := build("").bearerVerifier
	if a, b := chain(t, unset, appA), chain(t, unset, appB); a != b {
		t.Errorf("with the setting unset, the audience fallback gives two chains %q and %q", a, b)
	}

	w := build("cid")
	lenny, err := w.jwtSigner.Sign(context.Background(), jwt.Claims{
		Subject: "alice@acme.com", TenantID: auth.DefaultTenantID, Typ: auth.TokenUserBearer,
		JWTID: "j-1", RotationChain: "c-1", Expiry: time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if got := chain(t, w.bearerVerifier, lenny); got != "c-1" {
		t.Errorf("a Lenny-issued token: chain %q, want its rch c-1", got)
	}
}

// TestClientIDClaimReachesTheEmbeddedIdPMember checks that the embedded OIDC
// provider's member, an identity-provider member of the §17.4 development
// install, reads the configured client claim as the upstream member does.
//
// spec: §10.2 (Authentication) "Client claim of an identity-provider token."; §11.5 (Idempotency)
func TestClientIDClaimReachesTheEmbeddedIdPMember(t *testing.T) {
	embeddedSecret := []byte("embedded-signing-secret-0123456789")
	keySet, _ := gatewaySigning(t, localSigningProvider(t, 0x45, "local-key-1"))
	embedded := jwt.NewHMACSigner("embedded-kid", embeddedSecret)
	v := embeddedBearerVerifier(keySet, embedded, idpClaimNames{tenant: "tenant_id", client: "cid"})
	tok := hs256(t, embeddedSecret, "embedded-kid", map[string]any{
		"iss": "https://embedded.local", "sub": "alice@acme.com", "exp": time.Now().Add(time.Hour).Unix(),
		"aud": []string{embeddedOIDCAudience}, "tenant_id": "default", "cid": "app-a",
	})
	c, src, err := jwt.VerifyWithSource(v, tok)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if src != auth.SourceIdP {
		t.Fatalf("source %q, want idp", src)
	}
	if got, want := jwt.ChainOf(c, src), `["https://embedded.local","cid","app-a"]`; got != want {
		t.Errorf("chain %q, want %q", got, want)
	}
}
