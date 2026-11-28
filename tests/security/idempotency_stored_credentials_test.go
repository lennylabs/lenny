// SPDX-License-Identifier: MIT

//go:build security

// The security tier probe for the idempotency store and the client-chosen
// upload token. No create response carries the upload token, so a stored
// record and a replay carry none; the 422 IDEMPOTENCY_KEY_REUSED refusal
// carries no hash of the stored body, which holds the first request's
// uploadTokenDigest; and the digest_in_use refusal is not stored, so it
// cannot occupy a key.
package security_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// postCreateAs posts a CreateSession body with an Idempotency-Key as user
// and returns the status and the raw response.
func postCreateAs(t *testing.T, ts *httptest.Server, user, key string, body map[string]any) (int, []byte) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	req.Header.Set(ownerprincipal.UserHeader, user)
	if key != "" {
		req.Header.Set(idempotencymw.HeaderName, key)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// createAs posts a create that must succeed and returns the decoded body.
func createAs(t *testing.T, ts *httptest.Server, user, key string, body map[string]any) map[string]any {
	t.Helper()
	status, out := postCreateAs(t, ts, user, key, body)
	if status != http.StatusCreated {
		t.Fatalf("create %s: status %d, body %s", key, status, out)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("create %s: %v", key, err)
	}
	return decoded
}

// scopedIdempotency mounts h behind the idempotency middleware over table,
// with the record scope of the caller's principal, which
// ownerprincipal.WrapFromHeader attaches from the X-Lenny-User-ID header
// before the middleware runs.
func scopedIdempotency(h http.Handler, table idempotencymw.Store) http.Handler {
	return ownerprincipal.WrapFromHeader(idempotencymw.Wrap(h, table,
		idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope}), ownerprincipal.Alice)
}

// spec: §11.5 (Idempotency), §7.1 (Normal Flow)
// diagnosis: A stored create record or its replay carried a credential, the
// 422 IDEMPOTENCY_KEY_REUSED refusal of a retry with another digest carried
// the stored body's hash or digest, or a digest_in_use refusal was stored
// and replayed after the other session left created. See
// writeCreateSessionResponse in pkg/gateway/core/session/sessionserver,
// and maybePersist and the reuse envelope in
// pkg/idempotency/idempotencymw/idempotency.go.
func TestStoredCreatesCarryNoCredentialAndRefusalsLeakNoDigest(t *testing.T) {
	srv := sessionserver.New(memstore.New(), sessionserver.Options{DevTenantHeader: true})
	table := idempotencymw.NewMemoryStore()
	ts := httptest.NewServer(scopedIdempotency(apifront.Handler(srv), table))
	t.Cleanup(ts.Close)

	secret, digest := uploadtokentest.NewSecret()
	body := map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest}
	first := createAs(t, ts, ownerprincipal.Alice, "k1", body)
	replay := createAs(t, ts, ownerprincipal.Alice, "k1", body)
	rec, found, err := table.Get(context.Background(), idempotency.Key{TenantID: "acme", Subject: ownerprincipal.Alice, Value: "k1"})
	if err != nil || !found {
		t.Fatalf("record: found=%v err=%v", found, err)
	}
	for name, raw := range map[string]string{"record": string(rec.Response.Body), "first": mustJSON(t, first), "replay": mustJSON(t, replay)} {
		if strings.Contains(raw, "uploadToken\"") || strings.Contains(raw, secret) || strings.Contains(raw, digest) {
			t.Fatalf("%s carries upload token material: %s", name, raw)
		}
	}
	if first["id"] != replay["id"] {
		t.Fatalf("replay id %v, want %v", replay["id"], first["id"])
	}

	// A playground bearer of alice sends k1 with a body carrying its own
	// digest: the refusal carries neither digest nor the stored body's hash.
	_, otherDigest := uploadtokentest.NewSecret()
	status, refused := postCreateAs(t, ts, ownerprincipal.Alice, "k1", map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": otherDigest})
	if status != http.StatusUnprocessableEntity || !bytes.Contains(refused, []byte("IDEMPOTENCY_KEY_REUSED")) {
		t.Fatalf("reuse: status %d body %s, want 422 IDEMPOTENCY_KEY_REUSED", status, refused)
	}
	if bytes.Contains(refused, []byte("storedHash")) || bytes.Contains(refused, []byte(rec.BodyHash)) || bytes.Contains(refused, []byte(digest)) {
		t.Fatalf("the 422 refusal carries the stored body's hash or digest: %s", refused)
	}

	// The digest of the live session is refused under a new key, and the
	// refusal is not stored: a retry with the same key runs again.
	status, inUse := postCreateAs(t, ts, ownerprincipal.Alice, "k2", body)
	if status != http.StatusBadRequest || !bytes.Contains(inUse, []byte(`"digest_in_use"`)) {
		t.Fatalf("second live create with the digest: status %d body %s, want 400 digest_in_use", status, inUse)
	}
	if _, found, _ := table.Get(context.Background(), idempotency.Key{TenantID: "acme", Subject: ownerprincipal.Alice, Value: "k2"}); found {
		t.Fatal("the digest_in_use refusal was stored")
	}
}

// mustJSON returns v encoded as JSON.
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// spec: §11.5 (Idempotency)
// diagnosis: bob, a user of alice's tenant, sent alice's Idempotency-Key
// and request body and received alice's stored create response, carrying
// her session id, or was refused because alice's live session records the
// same digest. The record scope must include the principal's subject
// (idempotency.Key in pkg/idempotency), and the digest_in_use index is per
// user (§7.1).
func TestAnotherUserReplayingAUsersKeyAndBodyReceivesNoneOfThatUsersSession(t *testing.T) {
	srv := sessionserver.New(memstore.New(), sessionserver.Options{DevTenantHeader: true})
	ts := httptest.NewServer(scopedIdempotency(apifront.Handler(srv), idempotencymw.NewMemoryStore()))
	t.Cleanup(ts.Close)

	_, digest := uploadtokentest.NewSecret()
	body := map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest}
	alice := createAs(t, ts, ownerprincipal.Alice, "shared-key", body)
	aliceID, _ := alice["id"].(string)
	if aliceID == "" {
		t.Fatal("alice's create returned no id")
	}

	bob := createAs(t, ts, "bob@acme.com", "shared-key", body)
	raw, _ := json.Marshal(bob)
	if strings.Contains(string(raw), aliceID) {
		t.Fatalf("bob's response carries alice's session id: %s", raw)
	}
	if id, _ := bob["id"].(string); id == "" || id == aliceID {
		t.Fatalf("bob's response id = %v, want a session of his own", bob["id"])
	}
}
