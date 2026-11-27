// SPDX-License-Identifier: MIT

package authmw

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	pkgauth "github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
)

// TestPrincipalSourceAndChainFollowTheVerifierPath checks the principal's
// source and rotation chain on each path: a Lenny bearer takes its rch
// claim, or its jti when it has none; a bearer an IdP member accepted takes
// the issuer and client of the token, whatever rch it names; a bearer whose
// verifier reports no source carries none and no chain; the service
// identity and the dev-header path carry their source and, pending open
// decision O9 of change 0178, no chain.
//
// spec: §11.5 (Idempotency)
func TestPrincipalSourceAndChainFollowTheVerifierPath(t *testing.T) {
	lenny := jwt.NewHMACSigner("lenny", []byte("lenny-secret"))
	idp := jwt.NewHMACSigner("idp", []byte("idp-secret"))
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
	chained := sign(lenny, jwt.Claims{Subject: "alice", JWTID: "j1", RotationChain: "c1", Typ: pkgauth.TokenUserBearer})
	unchained := sign(lenny, jwt.Claims{Subject: "alice", JWTID: "j2", Typ: pkgauth.TokenUserBearer})
	idpTok := sign(idp, jwt.Claims{Subject: "alice", Issuer: "https://idp.example", Audience: []string{"app"}, RotationChain: "forged"})
	multi := jwt.NewMultiVerifier(jwt.Tagged(lenny, pkgauth.SourceLenny), jwt.Tagged(idp, pkgauth.SourceIdP))

	for _, tc := range []struct {
		name       string
		verifier   jwt.Verifier
		token      string
		wantSource pkgauth.PrincipalSource
		wantChain  string
	}{
		{"lenny bearer with rch", multi, chained, pkgauth.SourceLenny, "c1"},
		{"lenny bearer without rch", multi, unchained, pkgauth.SourceLenny, "j2"},
		{"idp bearer", multi, idpTok, pkgauth.SourceIdP, `["https://idp.example","aud","app"]`},
		{"verifier with no source", lenny, chained, "", ""},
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
			if got.Source != tc.wantSource || got.Chain != tc.wantChain {
				t.Errorf("source %q chain %q, want %q %q", got.Source, got.Chain, tc.wantSource, tc.wantChain)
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
		if got.Source != pkgauth.SourceService || got.Chain != "" {
			t.Errorf("source %q chain %q, want service and no chain", got.Source, got.Chain)
		}
	})

	t.Run("dev headers", func(t *testing.T) {
		inner, got := captureHandler()
		h := Wrap(inner, Options{AllowDevHeaders: true})
		req := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
		req.Header.Set("X-Lenny-Tenant-ID", "default")
		req.Header.Set("X-Lenny-User-ID", "alice")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d; body=%s", rr.Code, rr.Body.String())
		}
		if got.Source != pkgauth.SourceDev || got.Chain != "" {
			t.Errorf("source %q chain %q, want dev and no chain", got.Source, got.Chain)
		}
	})
}
