// SPDX-License-Identifier: MIT

package authmw

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	pkgauth "github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
)

// TestPrincipalSourceAndClientFollowTheVerifierPath checks the principal's
// source and client on each path: a Lenny bearer reports lenny and no client,
// whatever azp it names; a bearer an IdP member accepted reports idp and its
// azp, else its client_id; a bearer whose verifier reports no source carries
// none; a service account reports service; and the dev-header path reports
// dev. No path carries a value derived from the credential's identity into
// the source.
//
// spec: §11.5 (Idempotency)
func TestPrincipalSourceAndClientFollowTheVerifierPath(t *testing.T) {
	lenny := jwt.NewHMACSigner("lenny", []byte("lenny-secret"))
	exp := time.Now().Add(time.Hour).Unix()
	sign := func(s *jwt.HMACSigner, c jwt.Claims) string {
		t.Helper()
		c.TenantID, c.Expiry = "acme", exp
		tok, err := s.Sign(c)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return tok
	}
	extras := func(kv map[string]string) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		for k, v := range kv {
			b, _ := json.Marshal(v)
			out[k] = b
		}
		return out
	}
	lennyTok := sign(lenny, jwt.Claims{Subject: "alice", JWTID: "j1", Typ: pkgauth.TokenUserBearer, Extras: extras(map[string]string{"azp": "cli"})})
	idpClaims := func(kv map[string]string) jwt.Claims {
		return jwt.Claims{Subject: "alice", TenantID: "acme", Expiry: exp, Issuer: "https://idp.example", Audience: []string{"app"}, Extras: extras(kv)}
	}
	idp := fixedVerifier{
		"idp-azp":       idpClaims(map[string]string{"azp": "cli", "client_id": "other"}),
		"idp-client-id": idpClaims(map[string]string{"client_id": "svc"}),
		"idp-bare":      idpClaims(nil),
	}
	multi := jwt.NewMultiVerifier(jwt.Tagged(lenny, pkgauth.SourceLenny), jwt.Tagged(idp, pkgauth.SourceIdP))

	for _, tc := range []struct {
		name       string
		verifier   jwt.Verifier
		token      string
		wantSource pkgauth.PrincipalSource
		wantClient string
	}{
		{"lenny bearer", multi, lennyTok, pkgauth.SourceLenny, ""},
		{"idp bearer with azp", multi, "idp-azp", pkgauth.SourceIdP, "cli"},
		{"idp bearer with client_id", multi, "idp-client-id", pkgauth.SourceIdP, "svc"},
		{"idp bearer with neither", multi, "idp-bare", pkgauth.SourceIdP, ""},
		{"verifier with no source", lenny, lennyTok, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inner, got := captureHandler()
			h := Wrap(inner, Options{Verifier: tc.verifier, MultiTenant: true, Registry: permissiveRegistry{}})
			req := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusNoContent {
				t.Fatalf("status = %d; body=%s", rr.Code, rr.Body.String())
			}
			if got.Source != tc.wantSource || got.Client != tc.wantClient {
				t.Errorf("source %q client %q, want %q %q", got.Source, got.Client, tc.wantSource, tc.wantClient)
			}
		})
	}

	t.Run("service identity", func(t *testing.T) {
		inner, got := captureHandler()
		h := Wrap(inner, Options{
			Verifier: rejectingVerifier{}, MultiTenant: true,
			ServiceIdentity: &stubServiceIdentity{token: "sa", id: ServiceIdentity{Subject: "system:serviceaccount:lenny-system:lenny-ops-sa", TenantID: "platform"}},
		})
		if rec := serviceRequest(h, "sa"); rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d", rec.Code)
		}
		if got.Source != pkgauth.SourceService || got.Client != "" {
			t.Errorf("source %q client %q, want service and no client", got.Source, got.Client)
		}
	})

	t.Run("dev headers", func(t *testing.T) {
		inner, got := captureHandler()
		h := Wrap(inner, Options{AllowDevHeaders: true})
		req := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
		req.Header.Set("X-Lenny-Tenant-ID", "default")
		req.Header.Set("X-Lenny-User-ID", "bob")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d; body=%s", rr.Code, rr.Body.String())
		}
		if got.Source != pkgauth.SourceDev || got.Subject != "bob" {
			t.Errorf("source %q subject %q, want dev and bob", got.Source, got.Subject)
		}
	})
}

// fixedVerifier accepts each token it maps and returns its claims, so a test
// can present the raw claims an identity provider's token carries.
type fixedVerifier map[string]jwt.Claims

// Verify implements jwt.Verifier.
func (f fixedVerifier) Verify(token string) (jwt.Claims, error) {
	c, ok := f[token]
	if !ok {
		return jwt.Claims{}, &jwt.VerifyError{Reason: "unknown_token"}
	}
	return c, nil
}
