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
// verifier reports no source carries none and no chain; a service account
// carries "svc:" and its username, so two accounts have two chains; and every
// request on the dev-header path carries the fixed chain "dev", whatever
// subject it names.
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

	for _, sa := range []string{"system:serviceaccount:lenny-system:lenny-ops-sa", "system:serviceaccount:lenny-system:other-sa"} {
		t.Run("service identity "+sa, func(t *testing.T) {
			inner, got := captureHandler()
			h := Wrap(inner, Options{
				Verifier: rejectingVerifier{}, MultiTenant: true,
				ServiceIdentity: &stubServiceIdentity{token: "sa", id: ServiceIdentity{Subject: sa, TenantID: "platform"}},
			})
			if rec := serviceRequest(h, "sa"); rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d", rec.Code)
			}
			if got.Source != pkgauth.SourceService || got.Chain != "svc:"+sa {
				t.Errorf("source %q chain %q, want service and svc:%s", got.Source, got.Chain, sa)
			}
		})
	}

	for _, user := range []string{"alice", "bob"} {
		t.Run("dev headers "+user, func(t *testing.T) {
			inner, got := captureHandler()
			h := Wrap(inner, Options{AllowDevHeaders: true})
			req := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
			req.Header.Set("X-Lenny-Tenant-ID", "default")
			req.Header.Set("X-Lenny-User-ID", user)
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusNoContent {
				t.Fatalf("status = %d; body=%s", rr.Code, rr.Body.String())
			}
			if got.Source != pkgauth.SourceDev || got.Chain != "dev" || got.Subject != user {
				t.Errorf("source %q chain %q subject %q, want dev, dev, %s", got.Source, got.Chain, got.Subject, user)
			}
		})
	}
}

// TestServiceChainOfAnEmptyUsernameIsEmpty checks that a service principal
// with no username gets no chain, so a keyed request is refused rather than
// filed under the bare prefix.
//
// spec: §11.5 (Idempotency)
func TestServiceChainOfAnEmptyUsernameIsEmpty(t *testing.T) {
	if got := serviceChain(""); got != "" {
		t.Errorf("serviceChain(\"\") = %q, want empty", got)
	}
	if got := serviceChain("system:serviceaccount:ns:a"); got != "svc:system:serviceaccount:ns:a" {
		t.Errorf("serviceChain = %q", got)
	}
}
