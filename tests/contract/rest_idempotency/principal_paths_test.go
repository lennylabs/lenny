// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// replayMetrics records the replays by another credential the lookup
// counts.
type replayMetrics struct {
	mu     sync.Mutex
	labels [][2]string
}

func (*replayMetrics) IncIdempotencyCacheWriteFailure(string)    {}
func (*replayMetrics) IncIdempotencyCacheSkipped(string, string) {}
func (m *replayMetrics) IncIdempotencyReplayOtherCredential(tenantID, source string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.labels = append(m.labels, [2]string{tenantID, source})
}

func (m *replayMetrics) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.labels)
}

// pipelineSurface is the session surface as the gateway mounts it: the
// auth middleware under opts, and the request pipeline whose stored routes
// run the idempotency lookup after their access checks, over store, with
// the session core's replay admission. It returns the server and the
// metrics the lookup counts.
func pipelineSurface(t *testing.T, srv *sessionserver.Server, store idempotencymw.Store, opts authmw.Options) (*httptest.Server, *replayMetrics) {
	t.Helper()
	m := &replayMetrics{}
	idem := apifront.IdempotentHandler(srv, srv, store, idempotencymw.Options{
		PrincipalFromRequest:  ownerprincipal.Scope,
		CredentialFromRequest: ownerprincipal.Credential,
		Metrics:               m,
	})
	ts := httptest.NewServer(authmw.Wrap(idem, opts))
	t.Cleanup(ts.Close)
	return ts, m
}

// sessionSurface is pipelineSurface over a fresh session server and store.
func sessionSurface(t *testing.T, opts authmw.Options) *httptest.Server {
	t.Helper()
	ts, _ := pipelineSurface(t, sessionserver.New(memstore.New(), sessionserver.Options{}), idempotencymw.NewMemoryStore(), opts)
	return ts
}

// createBodyWithDigest is a create body carrying the digest of a fresh
// upload secret.
func createBodyWithDigest() map[string]any {
	_, digest := uploadtokentest.NewSecret()
	return map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest}
}

// postKeyed sends POST /v1/sessions with key and body after header sets the
// credential, and returns the status and the created session's id.
func postKeyed(t *testing.T, ts *httptest.Server, header func(*http.Request), key string, body map[string]any) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions", bytes.NewReader(mustJSON(body)))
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

// withBearer sets the Authorization header to tok.
func withBearer(tok string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

// spec: §11.5 (Idempotency)
// diagnosis: a retry of alice's create with the same key and body under a
// refreshed Lenny token (another jti) ran the create again, or the replay was
// not counted on lenny_idempotency_replay_other_credential_total. The record
// scope names no credential, and the lookup compares the request's jti with
// the row's stored_by_jti (AttributeReplay in
// pkg/idempotency/idempotencymw).
func TestARetryAfterATokenRefreshReplaysAndIsAttributed(t *testing.T) {
	signer := jwt.NewHMACSigner("contract", []byte("scope-contract-secret"))
	ts, m := pipelineSurface(t, sessionserver.New(memstore.New(), sessionserver.Options{}), idempotencymw.NewMemoryStore(),
		authmw.Options{Verifier: jwt.Tagged(signer, auth.SourceLenny)})
	body := createBodyWithDigest()
	code, first := postKeyed(t, ts, withBearer(signBearer(t, signer, func(c *jwt.Claims) { c.JWTID = "j1" })), "k1", body)
	if code != http.StatusCreated || first == "" {
		t.Fatalf("first: status %d id %q", code, first)
	}
	if _, id := postKeyed(t, ts, withBearer(signBearer(t, signer, func(c *jwt.Claims) { c.JWTID = "j1" })), "k1", body); id != first || m.count() != 0 {
		t.Fatalf("retry under the storing jti replayed %q with %d counted, want %q and 0", id, m.count(), first)
	}
	if _, id := postKeyed(t, ts, withBearer(signBearer(t, signer, func(c *jwt.Claims) { c.JWTID = "j2" })), "k1", body); id != first {
		t.Errorf("retry after a refresh received %q, want the stored %q", id, first)
	}
	if m.count() != 1 || m.labels[0] != [2]string{"default", "lenny"} {
		t.Errorf("counted replays %v, want one default/lenny", m.labels)
	}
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

// spec: §11.5 (Idempotency)
// diagnosis: a retry of a platform service account with a refreshed
// projected token did not replay the stored response, or another service
// account received it. A service principal files its records under its
// subject and the source service, so every token of one account shares a
// scope and two accounts never do.
func TestAServiceAccountReplaysAcrossATokenRefreshAndAnotherAccountRunsAgain(t *testing.T) {
	ts := sessionSurface(t, authmw.Options{
		Verifier: rejectAll{},
		ServiceIdentity: stubServiceAccounts{
			"ops-token-1":   "system:serviceaccount:lenny-system:lenny-ops-sa",
			"ops-token-2":   "system:serviceaccount:lenny-system:lenny-ops-sa",
			"other-token-1": "system:serviceaccount:lenny-system:other-sa",
		},
	})
	body := createBodyWithDigest()
	code, first := postKeyed(t, ts, withBearer("ops-token-1"), "k1", body)
	if code != http.StatusCreated || first == "" {
		t.Fatalf("first: status %d id %q, want 201 with a session id", code, first)
	}
	if _, id := postKeyed(t, ts, withBearer("ops-token-2"), "k1", body); id != first {
		t.Errorf("the refreshed token of the same account replayed %q, want %q", id, first)
	}
	if _, id := postKeyed(t, ts, withBearer("other-token-1"), "k1", body); id == first || id == "" {
		t.Errorf("another service account received %q, want a session of its own", id)
	}
}

// spec: §11.5 (Idempotency)
// diagnosis: two keyed requests of one subject on the development header
// path did not replay as one record, or a request of another subject
// received the first subject's stored response. A dev-header principal files
// its records under its subject and the source dev.
func TestTwoDevHeaderRequestsWithOneKeyReplayAsOneRecord(t *testing.T) {
	ts := sessionSurface(t, authmw.Options{AllowDevHeaders: true})
	as := func(user string) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Set("X-Lenny-Tenant-ID", "default")
			r.Header.Set("X-Lenny-User-ID", user)
		}
	}
	body := createBodyWithDigest()
	code, first := postKeyed(t, ts, as(ownerprincipal.Alice), "k1", body)
	if code != http.StatusCreated || first == "" {
		t.Fatalf("first: status %d id %q, want 201 with a session id", code, first)
	}
	if code, id := postKeyed(t, ts, as(ownerprincipal.Alice), "k1", body); code != http.StatusCreated || id != first {
		t.Errorf("the retry replayed status %d id %q, want 201 %q", code, id, first)
	}
	if _, id := postKeyed(t, ts, as("bob"), "k1", body); id == first || id == "" {
		t.Errorf("another subject received %q, want a session of its own", id)
	}
}

// spec: §11.5 (Idempotency)
// diagnosis: a keyed finalize without the upload secret stored its 401
// UPLOAD_TOKEN_INVALID refusal, so the owner's retry with the secret
// replayed the refusal, or a keyed finalize of a session the caller no longer
// owns, or that was deleted, returned the stored response instead of the
// ownership check's 404. The lookup of a stored route runs after the
// route's access check (pkg/gateway/api/pipeline) and the middleware stores
// no 401 (refusalCanClear in pkg/idempotency/idempotencymw).
func TestAFinalizeReplayAnswersTheOwnershipCheckAndAPredicted401IsNotStored(t *testing.T) {
	sessions := memstore.New()
	srv := sessionserver.New(sessions, sessionserver.Options{DevTenantHeader: true})
	store := idempotencymw.NewMemoryStore()
	ts, _ := pipelineSurface(t, srv, store, authmw.Options{AllowDevHeaders: true})
	as := func(user string) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Set("X-Lenny-Tenant-ID", "default")
			r.Header.Set("X-Lenny-User-ID", user)
		}
	}
	secret, digest := uploadtokentest.NewSecret()
	code, id := postKeyed(t, ts, as(ownerprincipal.Alice), "create", map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest})
	if code != http.StatusCreated {
		t.Fatalf("create: status %d", code)
	}
	finalize := func(token, key string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions/"+id+"/finalize", bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(idempotencymw.HeaderName, key)
		if token != "" {
			req.Header.Set(uploadtokentest.Header, token)
		}
		as(ownerprincipal.Alice)(req)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("finalize: %v", err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := finalize("", "fin"); code != http.StatusUnauthorized {
		t.Fatalf("finalize without the secret: status %d, want 401", code)
	}
	key := idempotency.Key{
		TenantID: "default", Subject: ownerprincipal.Alice, Source: "dev",
		Method: http.MethodPost, Route: "POST /v1/sessions/{id}/finalize", PathParams: map[string]string{"id": id}, Value: "fin",
	}
	if _, found, _ := store.Get(context.Background(), key); found {
		t.Fatal("the 401 refusal was stored")
	}
	first := finalize(secret, "fin")
	if first == http.StatusUnauthorized {
		t.Fatalf("finalize with the secret: status %d, want the operation's own answer", first)
	}
	if err := sessions.Delete(context.Background(), "default", id); err != nil {
		t.Fatalf("delete the session: %v", err)
	}
	if code := finalize(secret, "fin"); code != http.StatusNotFound {
		t.Errorf("replay of a deleted session's finalize: status %d, want the ownership check's 404", code)
	}
}
