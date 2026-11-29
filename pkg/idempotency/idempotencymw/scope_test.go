// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/idempotency"
)

// Test request headers that carry the principal in this package's unit
// tests. The gateway resolves the principal from the auth middleware; these
// tests stand in for it with headers so each request names its own.
const (
	testSubjectHeader = "X-Test-Subject"
	testSourceHeader  = "X-Test-Source"
	testSessionHeader = "X-Test-Session"
	testJTIHeader     = "X-Test-JTI"
	testClientHeader  = "X-Test-Client"
)

// testOptions returns opts with a principal resolver that reads the tenant
// from X-Lenny-Tenant-ID, the subject from X-Test-Subject (alice when the
// header is absent), the source from X-Test-Source (lenny when absent), and
// the session dimension from X-Test-Session, and a credential resolver that
// reads the jti from X-Test-JTI and the client from X-Test-Client.
func testOptions(opts Options) Options {
	opts.PrincipalFromRequest = func(r *http.Request) idempotency.Key {
		subject := r.Header.Get(testSubjectHeader)
		if subject == "" {
			subject = "alice"
		}
		source := r.Header.Get(testSourceHeader)
		if source == "" {
			source = "lenny"
		}
		return idempotency.Key{
			TenantID: r.Header.Get("X-Lenny-Tenant-ID"), Subject: subject, Source: source,
			SessionID: r.Header.Get(testSessionHeader),
		}
	}
	opts.CredentialFromRequest = func(r *http.Request) idempotency.Credential {
		return idempotency.Credential{JTI: r.Header.Get(testJTIHeader), Client: r.Header.Get(testClientHeader)}
	}
	return opts
}

// aliceKey is the record key a POST /v1/sessions from alice's Lenny token,
// bound to no session, in acme files key under when the middleware has no
// route resolver.
func aliceKey(key string) idempotency.Key {
	return idempotency.Key{
		TenantID: "acme", Subject: "alice", Source: "lenny",
		Method: http.MethodPost, Route: "/v1/sessions", Value: key,
	}
}

// principal names the principal and credential of one test request: its
// subject, source, session dimension, jti, and client. An empty field takes
// the default of testOptions.
type principal struct {
	subject, source, session, jti, client string
}

// scopedRequest sends one keyed POST /v1/sessions with body to h as subject
// in acme, bound to session when it is not empty, and returns the recorder.
func scopedRequest(t *testing.T, h http.Handler, subject, session, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	return scopedPost(t, h, "/v1/sessions", subject, session, key, body)
}

// scopedPost is scopedRequest on path.
func scopedPost(t *testing.T, h http.Handler, path, subject, session, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	return principalPost(t, h, path, principal{subject: subject, session: session}, key, body)
}

// principalPost sends one keyed POST to path with body to h in acme as p.
func principalPost(t *testing.T, h http.Handler, path string, p principal, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(HeaderName, key)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	for h, v := range map[string]string{
		testSubjectHeader: p.subject, testSourceHeader: p.source, testSessionHeader: p.session,
		testJTIHeader: p.jti, testClientHeader: p.client,
	} {
		if v != "" {
			req.Header.Set(h, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// countingCreate returns a handler that answers each call with 201 and a
// body naming the call's ordinal and the caller's subject, and the counter
// it increments.
func countingCreate() (http.Handler, *atomic.Int64) {
	var calls atomic.Int64
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"call": n, "owner": r.Header.Get(testSubjectHeader),
		})
	})
	return h, &calls
}

// TestTwoSubjectsOfOneTenantEachRunTheOperationAndReplayTheirOwnResponse
// sends alice's key and body from bob: bob's request runs the operation
// rather than receiving alice's stored response, and each user's retry
// replays that user's own response.
//
// spec: §11.5 (Idempotency)
func TestTwoSubjectsOfOneTenantEachRunTheOperationAndReplayTheirOwnResponse(t *testing.T) {
	inner, calls := countingCreate()
	h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
	const body = `{"runtime":"echo"}`

	alice1 := scopedRequest(t, h, "alice", "", "k1", body)
	bob1 := scopedRequest(t, h, "bob", "", "k1", body)
	if alice1.Code != http.StatusCreated || bob1.Code != http.StatusCreated {
		t.Fatalf("first requests: alice %d, bob %d, want 201 each", alice1.Code, bob1.Code)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("operation ran %d times for two users, want 2", got)
	}
	if alice1.Body.String() == bob1.Body.String() {
		t.Fatalf("bob received alice's stored response %s", bob1.Body.String())
	}

	alice2 := scopedRequest(t, h, "alice", "", "k1", body)
	bob2 := scopedRequest(t, h, "bob", "", "k1", body)
	if got := calls.Load(); got != 2 {
		t.Fatalf("retries ran the operation again: %d calls, want 2", got)
	}
	if alice2.Body.String() != alice1.Body.String() {
		t.Errorf("alice's retry = %s, want her stored response %s", alice2.Body.String(), alice1.Body.String())
	}
	if bob2.Body.String() != bob1.Body.String() {
		t.Errorf("bob's retry = %s, want his stored response %s", bob2.Body.String(), bob1.Body.String())
	}
}

// TestARetryAfterAnyRefreshOfTheCredentialReplays checks that the scope
// names no identity of the credential: alice's retry with the same key and
// body under another jti, as after a rotation, a narrowing, or a new login,
// and under another identity-provider client and jti, replays her stored
// response rather than running the operation again.
//
// spec: §11.5 (Idempotency)
func TestARetryAfterAnyRefreshOfTheCredentialReplays(t *testing.T) {
	inner, calls := countingCreate()
	h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
	const body = `{"runtime":"echo"}`
	first := principalPost(t, h, "/v1/sessions", principal{subject: "alice", jti: "j1"}, "k1", body)
	for _, p := range []principal{
		{subject: "alice", jti: "j2"},
		{subject: "alice", jti: "j3"},
		{subject: "alice"},
	} {
		if rec := principalPost(t, h, "/v1/sessions", p, "k1", body); rec.Body.String() != first.Body.String() {
			t.Errorf("retry as %+v = %s, want the stored %s", p, rec.Body.String(), first.Body.String())
		}
	}
	idp := principal{subject: "alice", source: "idp", jti: "i1", client: "cli"}
	idpFirst := principalPost(t, h, "/v1/sessions", idp, "k1", body)
	idp.jti, idp.client = "i2", "other-cli"
	if rec := principalPost(t, h, "/v1/sessions", idp, "k1", body); rec.Body.String() != idpFirst.Body.String() {
		t.Errorf("IdP retry after refresh = %s, want %s", rec.Body.String(), idpFirst.Body.String())
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("operation ran %d times, want 2 (one per source)", got)
	}
}

// TestTheSourceAndTheSessionDimensionSeparateRecords sends one key and body
// from alice under her top-level Lenny token, a delegation child bound to
// session s0, a second child bound to s1, the pod's own platform tool call
// under s0 (source agent), and an identity-provider token: each runs the
// operation once and each retry replays its own response. Removing the
// source or the session from the scope merges two of them.
//
// spec: §11.5 (Idempotency)
func TestTheSourceAndTheSessionDimensionSeparateRecords(t *testing.T) {
	inner, calls := countingCreate()
	h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
	const body = `{"task":"child"}`
	principals := []principal{
		{subject: "alice"},
		{subject: "alice", session: "s0"},
		{subject: "alice", session: "s1"},
		{subject: "alice", source: "agent", session: "s0"},
		{subject: "alice", source: "idp"},
	}
	first := map[principal]string{}
	for _, p := range principals {
		rec := principalPost(t, h, "/v1/sessions", p, "k1", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%+v: status %d, want 201", p, rec.Code)
		}
		first[p] = rec.Body.String()
	}
	if got := calls.Load(); got != int64(len(principals)) {
		t.Fatalf("operation ran %d times for %d scopes", got, len(principals))
	}
	for _, p := range principals {
		if rec := principalPost(t, h, "/v1/sessions", p, "k1", body); rec.Body.String() != first[p] {
			t.Errorf("%+v retry = %s, want %s", p, rec.Body.String(), first[p])
		}
	}
	if got := calls.Load(); got != int64(len(principals)) {
		t.Errorf("retries ran the operation again: %d calls", got)
	}
}

// TestAPendingRecordOfOneSessionDoesNotBlockAnother checks that a request
// bound to a second session, sent while the first session's request with
// the same key and body is still running, runs the operation rather than
// receiving IDEMPOTENCY_KEY_IN_FLIGHT, and that a different body under a
// third session is not IDEMPOTENCY_KEY_REUSED.
//
// spec: §11.5 (Idempotency)
func TestAPendingRecordOfOneSessionDoesNotBlockAnother(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	var calls atomic.Int64
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			entered <- struct{}{}
			<-release
		}
		w.WriteHeader(http.StatusCreated)
	})
	h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
	done := make(chan int, 1)
	go func() { done <- scopedRequest(t, h, "alice", "s1", "k1", `{}`).Code }()
	<-entered
	if rec := scopedRequest(t, h, "alice", "s2", "k1", `{}`); rec.Code != http.StatusCreated {
		t.Errorf("second session during the first's run: status %d, want 201", rec.Code)
	}
	if rec := scopedRequest(t, h, "alice", "s3", "k1", `{"other":true}`); rec.Code != http.StatusCreated {
		t.Errorf("third session with another body: status %d, want 201", rec.Code)
	}
	if rec := scopedRequest(t, h, "alice", "s1", "k1", `{}`); rec.Code != http.StatusConflict {
		t.Errorf("first session during its own run: status %d, want 409 in flight", rec.Code)
	}
	close(release)
	if code := <-done; code != http.StatusCreated {
		t.Errorf("first request: status %d, want 201", code)
	}
}

// TestOneKeyOnTwoRoutesOrTwoSessionsRunsEachOperation checks that the route
// and the path parameters are part of the scope: one key with an empty body
// on POST /v1/sessions/A/finalize, on POST /v1/sessions/B/finalize, and on
// POST /v1/sessions/A/start runs each operation, and a retry on each path
// replays that path's response.
//
// spec: §11.5 (Idempotency)
func TestOneKeyOnTwoRoutesOrTwoSessionsRunsEachOperation(t *testing.T) {
	var calls atomic.Int64
	op := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"call": n, "path": r.URL.Path})
	})
	mux := http.NewServeMux()
	mux.Handle("POST /v1/sessions/{id}/finalize", op)
	mux.Handle("POST /v1/sessions/{id}/start", op)
	h := Wrap(mux, NewMemoryStore(), testOptions(Options{Route: RouteOf(mux)}))
	paths := []string{"/v1/sessions/A/finalize", "/v1/sessions/B/finalize", "/v1/sessions/A/start"}
	first := map[string]string{}
	for _, p := range paths {
		first[p] = scopedPost(t, h, p, "alice", "", "k1", "").Body.String()
	}
	if calls.Load() != 3 {
		t.Fatalf("operation ran %d times for three paths, want 3", calls.Load())
	}
	for _, p := range paths {
		if got := scopedPost(t, h, p, "alice", "", "k1", "").Body.String(); got != first[p] {
			t.Errorf("%s retry = %s, want %s", p, got, first[p])
		}
	}
	if calls.Load() != 3 {
		t.Errorf("retries ran the operation again: %d calls", calls.Load())
	}
}

// TestAKeyedRequestWithNoSourceIsRefusedBeforeAnyClaim checks that a
// request whose principal has a subject and no source, which a verifier
// path that reports no source yields, receives 500 INTERNAL_ERROR with
// reason principal_source_required, and that the store sees no claim and
// the operation does not run.
//
// spec: §11.5 (Idempotency)
func TestAKeyedRequestWithNoSourceIsRefusedBeforeAnyClaim(t *testing.T) {
	inner, calls := countingCreate()
	store := &countingStore{inner: NewMemoryStore()}
	h := Wrap(inner, store, Options{
		PrincipalFromRequest: func(*http.Request) idempotency.Key {
			return idempotency.Key{TenantID: "acme", Subject: "alice"}
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{}`))
	req.Header.Set(HeaderName, "k1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if code, reason := envelopeCodeAndReason(t, rec.Body); code != "INTERNAL_ERROR" || reason != "principal_source_required" {
		t.Errorf("envelope = %s/%s, want INTERNAL_ERROR/principal_source_required", code, reason)
	}
	if calls.Load() != 0 || store.claims.Load() != 0 {
		t.Errorf("operation ran %d times and the store saw %d claims, want 0 and 0", calls.Load(), store.claims.Load())
	}
}

// TestAKeyedRequestWithNoSubjectIsRefusedBeforeAnyClaim checks that a
// request whose principal has a tenant and no subject receives
// 401 UNAUTHORIZED with reason principal_subject_required, and that the
// store sees no claim and the operation does not run.
//
// spec: §11.5 (Idempotency)
func TestAKeyedRequestWithNoSubjectIsRefusedBeforeAnyClaim(t *testing.T) {
	inner, calls := countingCreate()
	store := &countingStore{inner: NewMemoryStore()}
	h := Wrap(inner, store, Options{
		PrincipalFromRequest: func(*http.Request) idempotency.Key {
			return idempotency.Key{TenantID: "acme", Source: "lenny"}
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{}`))
	req.Header.Set(HeaderName, "k1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	code, reason := envelopeCodeAndReason(t, rec.Body)
	if code != "UNAUTHORIZED" || reason != "principal_subject_required" {
		t.Errorf("envelope = %s/%s, want UNAUTHORIZED/principal_subject_required", code, reason)
	}
	if calls.Load() != 0 {
		t.Errorf("operation ran %d times, want 0", calls.Load())
	}
	if store.claims.Load() != 0 {
		t.Errorf("store saw %d claims, want 0", store.claims.Load())
	}
}

// TestARequestWithNoSubjectAndNoKeyPassesThrough checks that the subject
// refusal applies only to a keyed request: a request without an
// Idempotency-Key reaches the handler, which applies its own checks.
//
// spec: §11.5 (Idempotency)
func TestARequestWithNoSubjectAndNoKeyPassesThrough(t *testing.T) {
	inner, calls := countingCreate()
	h := Wrap(inner, NewMemoryStore(), Options{
		PrincipalFromRequest: func(*http.Request) idempotency.Key { return idempotency.Key{TenantID: "acme"} },
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{}`)))
	if rec.Code != http.StatusCreated || calls.Load() != 1 {
		t.Errorf("status %d with %d calls, want 201 with 1", rec.Code, calls.Load())
	}
}

// TestWrapWithoutAResolverRefusesAKeyedRequestEvenWithATenantHeader checks
// that the middleware has no resolver that reads a header by default: with
// no PrincipalFromRequest, a keyed request carrying X-Lenny-Tenant-ID is
// refused with 500, reason tenant_required, and the operation does not run.
//
// spec: §11.5 (Idempotency)
func TestWrapWithoutAResolverRefusesAKeyedRequestEvenWithATenantHeader(t *testing.T) {
	inner, calls := countingCreate()
	h := Wrap(inner, NewMemoryStore(), Options{})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{}`))
	req.Header.Set(HeaderName, "k1")
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	req.Header.Set("X-Lenny-User-ID", "alice")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if _, reason := envelopeCodeAndReason(t, rec.Body); reason != "tenant_required" {
		t.Errorf("reason = %q, want tenant_required", reason)
	}
	if calls.Load() != 0 {
		t.Errorf("operation ran %d times, want 0", calls.Load())
	}
}

// TestTheCredentialWrapperPassesTheScopeThrough checks that a store wrapped
// by WithCredentials files and finds records under the full scope: a record
// put under alice's scope is found under it and not under bob's or under
// a session of alice's, and Claim and Release address the same scope.
//
// spec: §11.5 (Idempotency)
func TestTheCredentialWrapperPassesTheScopeThrough(t *testing.T) {
	ctx := context.Background()
	inner := NewMemoryStore()
	store := WithCredentials(inner, passthroughRedactor{})
	alice := aliceKey("k1")
	bob := alice
	bob.Subject = "bob"
	aliceS1 := alice
	aliceS1.SessionID = "s1"

	if err := store.Put(ctx, idempotency.Record{Key: alice, BodyHash: "h", Response: idempotency.Response{StatusCode: 201, Body: []byte(`{}`)}}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, found, err := store.Get(ctx, alice); err != nil || !found {
		t.Fatalf("Get(alice) found=%v err=%v, want found", found, err)
	}
	for _, other := range []idempotency.Key{bob, aliceS1} {
		if _, found, err := store.Get(ctx, other); err != nil || found {
			t.Errorf("Get(%+v) found=%v err=%v, want not found", other, found, err)
		}
		if _, claimed, err := store.Claim(ctx, other, "h", time.Now().UTC()); err != nil || !claimed {
			t.Errorf("Claim(%+v) claimed=%v err=%v, want claimed", other, claimed, err)
		}
	}
	if _, claimed, err := store.Claim(ctx, alice, "h", time.Now().UTC()); err != nil || claimed {
		t.Errorf("Claim(alice) claimed=%v err=%v, want the stored record", claimed, err)
	}
	if err := store.Release(ctx, bob); err != nil {
		t.Fatalf("Release(bob): %v", err)
	}
	if _, found, _ := inner.Get(ctx, alice); !found {
		t.Error("releasing bob's record removed alice's")
	}
	if _, found, _ := inner.Get(ctx, aliceS1); !found {
		t.Error("releasing bob's record removed the record of alice's session")
	}
}

// TestTheMemoryStoreRefusesAKeyWithNoSubject checks that the in-memory
// store, like the Postgres store, files no record under an empty subject.
//
// spec: §11.5 (Idempotency)
func TestTheMemoryStoreRefusesAKeyWithNoSubject(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	key := idempotency.Key{TenantID: "acme", Source: "lenny", Value: "k1"}
	if _, _, err := store.Claim(ctx, key, "h", time.Now().UTC()); err == nil {
		t.Error("Claim with no subject succeeded, want an error")
	}
	if err := store.Put(ctx, idempotency.Record{Key: key, BodyHash: "h"}); err == nil {
		t.Error("Put with no subject succeeded, want an error")
	}
}

// TestTheMemoryStoreDeletesOneUsersRecordsUnderEverySession checks that
// DeleteByUser removes every record of one subject in one tenant, whatever
// its session and route, and leaves the records of other subjects and other
// tenants; that DeleteByTenant removes one tenant's records; and that both
// refuse an empty scope.
//
// spec: §12.8 (Compliance Interfaces)
func TestTheMemoryStoreDeletesOneUsersRecordsUnderEverySession(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	alice := aliceKey("k1")
	aliceS1 := alice
	aliceS1.SessionID = "s1"
	aliceS2 := alice
	aliceS2.Route, aliceS2.PathParams, aliceS2.Value = "POST /v1/sessions/{id}/start", map[string]string{"id": "s2"}, "k2"
	bob := alice
	bob.Subject = "bob"
	globexAlice := alice
	globexAlice.TenantID = "globex"
	for _, k := range []idempotency.Key{alice, aliceS1, aliceS2, bob, globexAlice} {
		if err := store.Put(ctx, idempotency.Record{Key: k, BodyHash: "h", Response: idempotency.Response{StatusCode: 201}}); err != nil {
			t.Fatalf("Put(%+v): %v", k, err)
		}
	}

	n, err := store.DeleteByUser(ctx, "acme", "alice")
	if err != nil || n != 3 {
		t.Fatalf("DeleteByUser = %d, %v; want 3, nil", n, err)
	}
	for _, gone := range []idempotency.Key{alice, aliceS1, aliceS2} {
		if _, found, _ := store.Get(ctx, gone); found {
			t.Errorf("%+v survived DeleteByUser", gone)
		}
	}
	for _, kept := range []idempotency.Key{bob, globexAlice} {
		if _, found, _ := store.Get(ctx, kept); !found {
			t.Errorf("DeleteByUser removed %+v", kept)
		}
	}
	if n, err := store.DeleteByUser(ctx, "acme", "alice"); err != nil || n != 0 {
		t.Errorf("second DeleteByUser = %d, %v; want 0, nil", n, err)
	}

	if n, err := store.DeleteByTenant(ctx, "acme"); err != nil || n != 1 {
		t.Errorf("DeleteByTenant = %d, %v; want 1, nil", n, err)
	}
	if _, found, _ := store.Get(ctx, globexAlice); !found {
		t.Error("DeleteByTenant(acme) removed globex's record")
	}

	if _, err := store.DeleteByUser(ctx, "acme", ""); err == nil {
		t.Error("DeleteByUser with no subject succeeded, want an error")
	}
	if _, err := store.DeleteByUser(ctx, "", "alice"); err == nil {
		t.Error("DeleteByUser with no tenant succeeded, want an error")
	}
	if _, err := store.DeleteByTenant(ctx, ""); err == nil {
		t.Error("DeleteByTenant with no tenant succeeded, want an error")
	}
	if _, found, _ := store.Get(ctx, globexAlice); !found {
		t.Error("a refused deletion removed a record")
	}
}

// passthroughRedactor is a CredentialRedactor that changes nothing.
type passthroughRedactor struct{}

func (passthroughRedactor) Strip(b []byte) []byte  { return b }
func (passthroughRedactor) Remint(b []byte) []byte { return b }

// envelopeCodeAndReason decodes a §15.1 error envelope and returns its code
// and details.reason.
func envelopeCodeAndReason(t *testing.T, body io.Reader) (string, string) {
	t.Helper()
	var env struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.NewDecoder(body).Decode(&env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	reason, _ := env.Error.Details["reason"].(string)
	return env.Error.Code, reason
}

// TestTheRowRecordsTheStoringCredentialAndAReplayByAnotherIsCounted checks
// the attribution of a record: the stored record names the jti and client
// of the credential that stored it; a replay under another jti, and one
// under another client, are counted on
// lenny_idempotency_replay_other_credential_total with the tenant and the
// source; a replay under the same credential is not counted; and a replay
// between two credentials that carry neither value is not counted. The
// replay is returned in each case.
//
// spec: §11.5 (Idempotency)
func TestTheRowRecordsTheStoringCredentialAndAReplayByAnotherIsCounted(t *testing.T) {
	inner, calls := countingCreate()
	store := NewMemoryStore()
	m := &recordingMetrics{}
	h := Wrap(inner, store, testOptions(Options{Metrics: m}))
	const body = `{}`
	storer := principal{subject: "alice", source: "idp", jti: "j1", client: "cli"}
	principalPost(t, h, "/v1/sessions", storer, "k1", body)
	rec, found, err := store.Get(context.Background(), idempotency.Key{
		TenantID: "acme", Subject: "alice", Source: "idp", Method: http.MethodPost, Route: "/v1/sessions", Value: "k1",
	})
	if err != nil || !found || rec.StoredBy != (idempotency.Credential{JTI: "j1", Client: "cli"}) {
		t.Fatalf("stored record found=%v err=%v storedBy=%+v, want j1/cli", found, err, rec.StoredBy)
	}
	for _, tc := range []struct {
		name string
		p    principal
		want int
	}{
		{"same credential", storer, 0},
		{"another jti", principal{subject: "alice", source: "idp", jti: "j2", client: "cli"}, 1},
		{"another client", principal{subject: "alice", source: "idp", jti: "j1", client: "other"}, 2},
	} {
		if got := principalPost(t, h, "/v1/sessions", tc.p, "k1", body); got.Code != http.StatusCreated {
			t.Fatalf("%s: status %d, want the replayed 201", tc.name, got.Code)
		}
		if n := m.otherCredentialCount(); n != tc.want {
			t.Errorf("%s: %d counted replays, want %d", tc.name, n, tc.want)
		}
	}
	// Two credentials with neither value compare equal.
	principalPost(t, h, "/v1/sessions", principal{subject: "bob", source: "dev"}, "k2", body)
	principalPost(t, h, "/v1/sessions", principal{subject: "bob", source: "dev"}, "k2", body)
	if n := m.otherCredentialCount(); n != 2 {
		t.Errorf("a replay between two empty credentials was counted: %d", n)
	}
	if got := m.otherCredentialLabels(); len(got) < 1 || got[0] != [2]string{"acme", "idp"} {
		t.Errorf("labels %v, want acme/idp", got)
	}
	if calls.Load() != 2 {
		t.Errorf("operation ran %d times, want 2", calls.Load())
	}
}

// TestReplayAttributionCountsForAnotherPath checks that a ReplayAttribution
// counts a replay by another credential on its metrics, counts nothing for
// the storing credential, and that a nil ReplayAttribution counts nothing
// without failing.
//
// spec: §11.5 (Idempotency)
func TestReplayAttributionCountsForAnotherPath(t *testing.T) {
	m := &recordingMetrics{}
	a := NewReplayAttribution(m, nil)
	key := aliceKey("k1")
	stored := idempotency.Credential{JTI: "j1"}
	a.Attribute(key, stored, stored)
	a.Attribute(key, idempotency.Credential{JTI: "j2"}, stored)
	if got := m.otherCredentialLabels(); len(got) != 1 || got[0] != [2]string{"acme", "lenny"} {
		t.Errorf("counted %v, want one acme/lenny", got)
	}
	var none *ReplayAttribution
	none.Attribute(key, idempotency.Credential{JTI: "j2"}, stored)
}
