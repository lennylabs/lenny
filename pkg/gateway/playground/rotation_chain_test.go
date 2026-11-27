// SPDX-License-Identifier: MIT

package playground

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/tests/testinfra/jwtsign"
)

// mintChain posts one playground mint with the given material and returns
// the minted bearer's rch and jti claims.
func mintChain(t *testing.T, srv *httptest.Server, bearer, cookie string) (rch, jti string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/playground/token", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST token: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mint status = %d, want 200", resp.StatusCode)
	}
	var body tokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode mint: %v", err)
	}
	claims := decodeJWTPayload(t, body.BearerToken)
	rch, _ = claims["rch"].(string)
	jti, _ = claims["jti"].(string)
	if rch == "" || jti == "" {
		t.Fatalf("minted bearer rch %q jti %q, want both", rch, jti)
	}
	return rch, jti
}

// TestOIDCModeBearersCarryTheSessionRecordsRandomChain checks that every
// bearer minted against one oidc-mode session record carries the record's
// rotation chain, that the chain is not the cookie value, and that a second
// login gets a chain of its own.
//
// spec: §27.3.1 (OIDC cookie-to-MCP-bearer exchange)
func TestOIDCModeBearersCarryTheSessionRecordsRandomChain(t *testing.T) {
	store := NewMemorySessionStore()
	oidc := &fakeOIDC{subject: OIDCSubject{UserID: "alice", TenantID: "acme", Scope: "tools:sessions:read"}}
	h := New(Config{Enabled: true, AuthMode: AuthModeOIDC, OIDCSessionTTL: time.Hour, CapabilityTokenTTL: 900 * time.Second}, Options{
		Signer: jwtsign.HMAC(devSigner()), Verifier: devSigner(), Sessions: store, OIDC: oidc,
		Tenants: fakeTenants{registered: map[string]bool{"acme": true}},
	})
	pgSrv := httptest.NewServer(h.PlaygroundRoutes())
	defer pgSrv.Close()
	tokSrv := httptest.NewServer(h.TokenRoutes())
	defer tokSrv.Close()

	cookie := completeOIDCLogin(t, h, pgSrv, oidc)
	rec, err := store.GetSession(context.Background(), "acme", cookie)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if rec.RotationChain == "" || rec.RotationChain == cookie {
		t.Fatalf("record chain %q, want a random value distinct from the cookie", rec.RotationChain)
	}
	first, jti1 := mintChain(t, tokSrv, "", cookie)
	second, jti2 := mintChain(t, tokSrv, "", cookie)
	if first != rec.RotationChain || second != rec.RotationChain {
		t.Errorf("bearer chains %q and %q, want the record's %q", first, second, rec.RotationChain)
	}
	if jti1 == jti2 {
		t.Error("two mints share a jti")
	}
	other := completeOIDCLogin(t, h, pgSrv, oidc)
	if third, _ := mintChain(t, tokSrv, "", other); third == first {
		t.Error("a second login shares the first login's chain")
	}
}

// TestAPIKeyModeChainDigestsThePastedSubjectsChain checks that an apiKey-mode
// bearer carries `pg:` and the SHA-256 digest of the pasted token's chain
// under the verifier's source, that two mints from one pasted token share
// it, that it differs from the pasted token's own chain, and that a pasted
// token whose verifier reports no source starts a new chain on each mint.
//
// spec: §27.3.1 (OIDC cookie-to-MCP-bearer exchange)
func TestAPIKeyModeChainDigestsThePastedSubjectsChain(t *testing.T) {
	signer := devSigner()
	pasted, err := signer.Sign(jwt.Claims{
		Subject: "bob", TenantID: "acme", Typ: auth.TokenUserBearer, JWTID: "pasted-1",
		RotationChain: "chain-bob", Audience: []string{"lenny-gateway"},
		Expiry: time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign pasted: %v", err)
	}
	serve := func(v jwt.Verifier) *httptest.Server {
		h := New(Config{Enabled: true, AuthMode: AuthModeAPIKey, CapabilityTokenTTL: 900 * time.Second}, Options{
			Signer: jwtsign.HMAC(signer), Verifier: v,
		})
		return httptest.NewServer(h.TokenRoutes())
	}

	tagged := serve(jwt.Tagged(signer, auth.SourceLenny))
	defer tagged.Close()
	sum := sha256.Sum256([]byte("chain-bob"))
	want := "pg:" + hex.EncodeToString(sum[:])
	a, _ := mintChain(t, tagged, pasted, "")
	b, _ := mintChain(t, tagged, pasted, "")
	if a != want || b != want {
		t.Errorf("chains %q and %q, want %q", a, b, want)
	}

	untagged := serve(signer)
	defer untagged.Close()
	c, jti := mintChain(t, untagged, pasted, "")
	if c != jti {
		t.Errorf("untagged verifier: chain %q, want a new chain equal to the jti %q", c, jti)
	}
}

// TestDevModeEachMintStartsANewChain checks that every dev-mode mint starts
// a rotation chain of its own, the bearer's jti.
//
// spec: §27.3.1 (OIDC cookie-to-MCP-bearer exchange)
func TestDevModeEachMintStartsANewChain(t *testing.T) {
	h := New(Config{Enabled: true, AuthMode: AuthModeDev, DevTenantID: "default", CapabilityTokenTTL: 900 * time.Second}, Options{
		Signer: jwtsign.HMAC(devSigner()),
	})
	srv := httptest.NewServer(h.TokenRoutes())
	defer srv.Close()
	a, jtiA := mintChain(t, srv, "", "")
	b, jtiB := mintChain(t, srv, "", "")
	if a != jtiA || b != jtiB || a == b {
		t.Errorf("chains %q, %q with jtis %q, %q; want each mint's own jti", a, b, jtiA, jtiB)
	}
}

// TestAPIKeyModeChainOfAnIdPTokenReadsTheConfiguredClientClaim checks that
// the apiKey-mode chain of a pasted identity-provider token digests the chain
// the auth middleware computes for it, so the client claim the IdP member
// recorded separates two client applications of one user here too.
//
// spec: §27.3.1 (OIDC cookie-to-MCP-bearer exchange); §10.2 (Authentication) "Client claim of an identity-provider token."
func TestAPIKeyModeChainOfAnIdPTokenReadsTheConfiguredClientClaim(t *testing.T) {
	pasted := func(client string) jwt.Claims {
		raw, _ := json.Marshal(client)
		return jwt.Claims{
			Issuer: "https://idp.example", Subject: "alice", Audience: []string{"lenny-gateway"},
			Extras: map[string]json.RawMessage{"cid": raw}, ClientIDClaim: "cid",
		}
	}
	a, b := apiKeyChain(pasted("app-a"), auth.SourceIdP), apiKeyChain(pasted("app-b"), auth.SourceIdP)
	if a == b {
		t.Errorf("two client applications share the playground chain %q", a)
	}
	sum := sha256.Sum256([]byte(jwt.ChainOf(pasted("app-a"), auth.SourceIdP)))
	if want := "pg:" + hex.EncodeToString(sum[:]); a != want {
		t.Errorf("chain %q, want %q", a, want)
	}
}
