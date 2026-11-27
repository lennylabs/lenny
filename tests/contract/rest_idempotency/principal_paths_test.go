// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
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

// sessionSurface returns the session surface with the idempotency middleware
// inside the auth middleware, as the gateway mounts them, under opts.
func sessionSurface(t *testing.T, opts authmw.Options) *httptest.Server {
	t.Helper()
	srv := sessionserver.New(memstore.New(), sessionserver.Options{})
	idem := idempotencymw.Wrap(apifront.Handler(srv), idempotencymw.NewMemoryStore(),
		idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope})
	ts := httptest.NewServer(authmw.Wrap(idem, opts))
	t.Cleanup(ts.Close)
	return ts
}

// postKeyed sends POST /v1/sessions with key and body after header sets the
// credential, and returns the status and the created session's id.
func postKeyed(t *testing.T, ts *httptest.Server, header func(*http.Request), key string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions", bytes.NewReader(mustJSON(map[string]any{"runtimeRef": "claude-code"})))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(idempotencymw.HeaderName, key)
	header(req)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	id, _ := out["id"].(string)
	return resp.StatusCode, id
}

// spec: §11.5 (Idempotency); §10.2 (Authentication) "Client claim of an identity-provider token."
// diagnosis: with auth.oidc.clientIdClaim configured, a token of another
// client application of the user, which names its client only in the
// configured claim and carries the same audience, received the stored
// session, or a refreshed token of the same client did not replay it. The
// identity-provider member must record the configured claim
// (jwt.ClientClaimVerifier) and jwt.ChainOf must read it ahead of azp.
func TestAConfiguredClientClaimKeepsTwoClientApplicationsApart(t *testing.T) {
	secret := []byte("client-claim-idp-secret")
	idp := jwt.NewHMACSigner("idp", secret)
	ts := sessionSurface(t, authmw.Options{Verifier: jwt.NewClientClaimVerifier(jwt.IdPMember(idp), "cid")})
	bearer := func(jti, client string) func(*http.Request) {
		c := jwt.Claims{
			Issuer: "https://idp.example", Subject: ownerprincipal.Alice, TenantID: "default",
			Audience: []string{"lenny"}, JWTID: jti, Roles: []auth.Role{"user"},
			Expiry: time.Now().Add(time.Hour).Unix(),
		}
		raw, _ := json.Marshal(client)
		c.Extras = map[string]json.RawMessage{"cid": raw}
		tok, err := signWithExtras(secret, "idp", c)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	code, first := postKeyed(t, ts, bearer("t-1", "app-a"), "k1")
	if code != http.StatusCreated || first == "" {
		t.Fatalf("first: status %d id %q", code, first)
	}
	if _, id := postKeyed(t, ts, bearer("t-2", "app-a"), "k1"); id != first {
		t.Errorf("a refreshed token of app-a replayed %q, want %q", id, first)
	}
	if _, id := postKeyed(t, ts, bearer("t-3", "app-b"), "k1"); id == first || id == "" {
		t.Errorf("a token of app-b received %q, want a session of its own", id)
	}
}

// signWithExtras signs c under HS256 with secret and kid, with its Extras
// merged into the payload, as an identity provider writes a claim Lenny has
// no typed field for.
func signWithExtras(secret []byte, kid string, c jwt.Claims) (string, error) {
	extras := c.Extras
	c.Extras = nil
	base, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	var payload map[string]any
	if err := json.Unmarshal(base, &payload); err != nil {
		return "", err
	}
	for k, v := range extras {
		payload[k] = v
	}
	header, err := json.Marshal(map[string]any{"alg": "HS256", "typ": "JWT", "kid": kid})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// stubServiceAccounts admits each token it maps to a service-account
// username, as the TokenReview-backed resolver does.
type stubServiceAccounts map[string]string

func (s stubServiceAccounts) ResolveService(_ context.Context, token string) (authmw.ServiceIdentity, bool, error) {
	user, ok := s[token]
	if !ok {
		return authmw.ServiceIdentity{}, false, nil
	}
	return authmw.ServiceIdentity{Subject: user, TenantID: "default", Roles: []auth.Role{"user"}}, true, nil
}

// rejectAll refuses every token, so every bearer reaches the service-identity
// resolver.
type rejectAll struct{}

func (rejectAll) Verify(string) (jwt.Claims, error) {
	return jwt.Claims{}, &jwt.VerifyError{Reason: "malformed", Detail: "not a Lenny token"}
}

// spec: §11.5 (Idempotency); §25.4 (The lenny-ops Service) "Calling the Gateway"
// diagnosis: a retry of a platform service account with a refreshed
// projected token did not replay the stored response, or another service
// account received it. The service principal's chain is "svc:" and the
// service-account username (serviceChain in pkg/auth/authmw), so every token
// of one account shares it and two accounts never do.
func TestAServiceAccountReplaysAcrossATokenRefreshAndAnotherAccountRunsAgain(t *testing.T) {
	ts := sessionSurface(t, authmw.Options{
		Verifier: rejectAll{},
		ServiceIdentity: stubServiceAccounts{
			"ops-token-1":   "system:serviceaccount:lenny-system:lenny-ops-sa",
			"ops-token-2":   "system:serviceaccount:lenny-system:lenny-ops-sa",
			"other-token-1": "system:serviceaccount:lenny-system:other-sa",
		},
	})
	bearer := func(tok string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	code, first := postKeyed(t, ts, bearer("ops-token-1"), "k1")
	if code != http.StatusCreated || first == "" {
		t.Fatalf("first: status %d id %q, want 201 with a session id", code, first)
	}
	if _, id := postKeyed(t, ts, bearer("ops-token-2"), "k1"); id != first {
		t.Errorf("the refreshed token of the same account replayed %q, want %q", id, first)
	}
	if _, id := postKeyed(t, ts, bearer("other-token-1"), "k1"); id == first || id == "" {
		t.Errorf("another service account received %q, want a session of its own", id)
	}
}

// spec: §11.5 (Idempotency); §17.4 (Local Development Mode) "Development header path."
// diagnosis: two keyed requests of one subject on the development header
// path did not replay as one chain, or a request of another subject received
// the first subject's stored response. Every dev-header principal carries
// the fixed chain "dev" (devChain in pkg/auth/authmw), and the subject still
// separates two users.
func TestTwoDevHeaderRequestsWithOneKeyReplayAsOneChain(t *testing.T) {
	ts := sessionSurface(t, authmw.Options{AllowDevHeaders: true})
	as := func(user string) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Set("X-Lenny-Tenant-ID", "default")
			r.Header.Set("X-Lenny-User-ID", user)
		}
	}
	code, first := postKeyed(t, ts, as(ownerprincipal.Alice), "k1")
	if code != http.StatusCreated || first == "" {
		t.Fatalf("first: status %d id %q, want 201 with a session id", code, first)
	}
	if code, id := postKeyed(t, ts, as(ownerprincipal.Alice), "k1"); code != http.StatusCreated || id != first {
		t.Errorf("the retry replayed status %d id %q, want 201 %q", code, id, first)
	}
	if _, id := postKeyed(t, ts, as("bob"), "k1"); id == first || id == "" {
		t.Errorf("another subject received %q, want a session of its own", id)
	}
}
