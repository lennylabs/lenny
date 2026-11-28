// SPDX-License-Identifier: MIT

package uploadhandler_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/blobstore"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/uploadhandler"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/uploadwire"
)

// blobURL builds a /v1/blobs/{ref} URL by URL-encoding the
// lenny-blob:// URI into the path so the doubled slash in the
// scheme does not collide with http.ServeMux path normalisation.
func blobURL(ref string) string {
	return "/v1/blobs/" + url.PathEscape(ref)
}

// spec: §7.1 uploadToken, §4.5 blob URI, §15.1 upload + blobs.

func newUploadServer(t *testing.T) (*sessionserver.Server, *secretIssuer, *uploadtoken.Verifier, blobstore.Store, sessionstore.Store, time.Time) {
	t.Helper()
	store := memstore.New()
	blobs := blobstore.NewMemoryStore(nil)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return t0 }
	issuer := newSecretIssuer()

	srv := sessionserver.New(store, sessionserver.Options{
		DevTenantHeader: true,
		Clock:           clock,
		IDFunc:          func() string { return "sess_upload" },
		Blobs:           blobs,
	})
	uploadwire.Attach(t, srv, uploadhandler.Options{Blobs: blobs})
	return srv, issuer, nil, blobs, store, t0
}

// secretIssuer stands in for a client that generates upload tokens: Issue
// returns a token in the §7.1 format determined by the session id, so a test
// that issues twice for one session presents the token whose digest
// recordIssuedToken recorded.
type secretIssuer struct{}

func newSecretIssuer() *secretIssuer { return &secretIssuer{} }

// Issue returns the session's upload token. The lifetime is ignored: the
// row records the token's expiry.
func (*secretIssuer) Issue(sessionID string, _ time.Duration) (string, error) {
	sum := sha256.Sum256([]byte("uploadhandler-test/" + sessionID))
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

func seedCreatedSession(t *testing.T, store sessionstore.Store, id, tenant string) {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	row := sessionstore.Session{
		UserID:    testOwner,
		ID:        id,
		TenantID:  tenant,
		State:     session.StateCreated,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.Create(context.Background(), row); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// recordIssuedToken records tok's digest, the upload phase marker, and an
// expiry far ahead on the session row, as session creation does for the
// digest a client sends, so the gateway accepts tok as the session's upload
// token. A session the store does not hold is left alone.
func recordIssuedToken(t *testing.T, store sessionstore.Store, tenant, id, tok string) {
	t.Helper()
	sum := sha256.Sum256([]byte(tok))
	ctx := context.Background()
	// The upload phase marker is written only at insert (§7.1), so the row
	// is inserted again with the marker, the digest, and an expiry.
	row, err := store.Get(ctx, tenant, id)
	if errors.Is(err, sessionstore.ErrNotFound) {
		return
	}
	if err != nil {
		t.Fatalf("read the session row: %v", err)
	}
	if err := store.Delete(ctx, tenant, id); err != nil {
		t.Fatalf("delete the session row: %v", err)
	}
	row.UploadPhase = sessionstore.UploadPhaseSecret
	row.UploadTokenDigest = hex.EncodeToString(sum[:])
	row.UploadTokenExpiry = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.Create(ctx, row); err != nil {
		t.Fatalf("record the issued token: %v", err)
	}
}

func uploadRequest(t *testing.T, h http.Handler, id, tenant, token string, body []byte, mime string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+id+"/upload", bytes.NewReader(body))
	req.Header.Set("X-Lenny-Tenant-ID", tenant)
	if token != "" {
		req.Header.Set("X-Lenny-Upload-Token", token)
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestUploadHappyPath(t *testing.T) {
	srv, issuer, _, blobs, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	tok, _ := issuer.Issue("sess_upload", 0)
	recordIssuedToken(t, store, "acme", "sess_upload", tok)

	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", tok, []byte("hello world"), "text/plain")
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: got %d, want 201; body=%s", rr.Code, rr.Body.String())
	}

	var resp uploadhandler.UploadResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// spec: §12.5 ll. 295 — upload emits a 4-segment URI with the
	// canonical `upload` object_type segment.
	if !strings.HasPrefix(resp.UploadRef, "lenny-blob://acme/upload/sess_upload/") {
		t.Errorf("uploadRef: got %q", resp.UploadRef)
	}
	if resp.Size != 11 {
		t.Errorf("size: got %d, want 11", resp.Size)
	}
	// spec: §4.5 ll. 311 — content-addressed identity (SHA-256 of
	// the uploaded bytes). The hash of "hello world" is the
	// well-known value:
	const wantHash = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
	if resp.ContentHash != wantHash {
		t.Errorf("contentHash: got %q, want %q (spec §4.5)", resp.ContentHash, wantHash)
	}

	// Blob should be retrievable from the store.
	uri, err := blobstore.ParseURI(resp.UploadRef)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	info, _, err := blobs.Get(uri)
	if err != nil {
		t.Fatalf("Get blob: %v", err)
	}
	if info.MimeType != "text/plain" {
		t.Errorf("mimeType: got %q", info.MimeType)
	}
}

func TestUploadRejectsMissingToken(t *testing.T) {
	srv, _, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", "", []byte("data"), "text/plain")
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rr.Code)
	}
}

func TestUploadRejectsInvalidToken(t *testing.T) {
	srv, _, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", "not-a-token", []byte("data"), "text/plain")
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rr.Code)
	}
}

// spec: §7.1 — "Clients MUST treat `uploadToken` as a secret
// credential: it MUST NOT be logged, embedded in URLs, or included in
// client-side error reports." The client-side rules bind the caller;
// the gateway-side companion is that the server response never
// echoes the supplied token. This test sends a deliberately
// recognisable token string and verifies the §15.1 error envelope
// (message, details, code, category) does not contain it.
func TestUploadResponseNeverEchoesToken_spec_7_1_15(t *testing.T) {
	srv, _, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	// A clearly-marked sentinel: if the gateway logs or echoes the
	// supplied token bytes anywhere, this exact string will surface in
	// the response body.
	sentinel := "SECRET-uploadToken-DO-NOT-LEAK-9c0ffee"
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", sentinel, []byte("data"), "text/plain")
	body := rr.Body.String()
	if strings.Contains(body, sentinel) {
		t.Errorf("response body echoed the supplied uploadToken; §7.1 redaction violated. body=%s", body)
	}
	for k, vs := range rr.Header() {
		for _, v := range vs {
			if strings.Contains(v, sentinel) {
				t.Errorf("response header %s echoed the supplied uploadToken; §7.1 violation. value=%s", k, v)
			}
		}
	}
}

// TestUploadRejectsSessionMismatch pins that a token whose digest the
// session's row does not record, such as another session's token, is
// refused with 401 UPLOAD_TOKEN_INVALID.
//
// spec: §7.1 (Normal Flow)
func TestUploadRejectsSessionMismatch(t *testing.T) {
	srv, issuer, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	own, _ := issuer.Issue("sess_upload", 0)
	recordIssuedToken(t, store, "acme", "sess_upload", own)
	other, _ := issuer.Issue("sess_other", 0)
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", other, []byte("data"), "text/plain")
	if rr.Code != http.StatusUnauthorized || !strings.Contains(rr.Body.String(), "UPLOAD_TOKEN_INVALID") {
		t.Errorf("status: got %d %s, want 401 UPLOAD_TOKEN_INVALID", rr.Code, rr.Body.String())
	}
}

func TestUploadRejectsWrongState(t *testing.T) {
	srv, issuer, _, _, store, _ := newUploadServer(t)
	// Session is `ready` — not in upload's precondition table.
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.Create(context.Background(), sessionstore.Session{
		UserID: testOwner,
		ID:     "sess_upload", TenantID: "acme", State: session.StateReady,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	tok, _ := issuer.Issue("sess_upload", 0)
	recordIssuedToken(t, store, "acme", "sess_upload", tok)
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", tok, []byte("data"), "text/plain")
	if rr.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409 (INVALID_STATE_TRANSITION); body=%s", rr.Code, rr.Body.String())
	}
}

func TestUploadRejectsMissingSession(t *testing.T) {
	srv, issuer, _, _, _, _ := newUploadServer(t)
	tok, _ := issuer.Issue("sess_upload", 0)
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", tok, []byte("data"), "text/plain")
	if rr.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rr.Code)
	}
}

func TestUploadDefaultsMimeTypeWhenAbsent(t *testing.T) {
	srv, issuer, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	tok, _ := issuer.Issue("sess_upload", 0)
	recordIssuedToken(t, store, "acme", "sess_upload", tok)
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", tok, []byte("data"), "")
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: got %d, want 201", rr.Code)
	}
	var resp uploadhandler.UploadResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.MimeType != "application/octet-stream" {
		t.Errorf("default mimeType: got %q", resp.MimeType)
	}
}

func TestUploadDisabledWhenBlobsUnavailable(t *testing.T) {
	store := memstore.New()
	seedCreatedSession(t, store, "sess_upload", "acme")
	srv := sessionserver.New(store, sessionserver.Options{
		DevTenantHeader: true,
		IDFunc:          func() string { return "sess_upload" },
	})
	uploadwire.Attach(t, srv, uploadhandler.Options{})
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", "ignored", []byte("data"), "text/plain")
	if rr.Code != http.StatusServiceUnavailable {
		t.Errorf("status: got %d, want 503 (BLOBSTORE_UNAVAILABLE)", rr.Code)
	}
}

func TestBlobGetHappyPath(t *testing.T) {
	srv, _, _, blobs, _, _ := newUploadServer(t)
	u := blobstore.URI{TenantID: "acme", SessionID: "sess_upload", PartID: "part_1", TTL: time.Hour}
	if _, err := blobs.Put(u, "text/plain", strings.NewReader("blob-bytes")); err != nil {
		t.Fatalf("seed blob: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, blobURL(u.String()), nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(apifront.Handler(srv)).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); got != "text/plain" {
		t.Errorf("Content-Type: got %q", got)
	}
	bs, _ := io.ReadAll(rr.Body)
	if string(bs) != "blob-bytes" {
		t.Errorf("body: got %q", string(bs))
	}
}

func TestBlobGetRejectsCrossTenant(t *testing.T) {
	// Per §15.1: 403 when the caller's tenant_id does not match the
	// URI's tenant_id.
	srv, _, _, blobs, _, _ := newUploadServer(t)
	u := blobstore.URI{TenantID: "globex", SessionID: "sess_upload", PartID: "part_1", TTL: time.Hour}
	_, _ = blobs.Put(u, "text/plain", strings.NewReader("foreign"))

	req := httptest.NewRequest(http.MethodGet, blobURL(u.String()), nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(apifront.Handler(srv)).ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("status: got %d, want 403", rr.Code)
	}
}

func TestBlobGetReturns404ForUnknown(t *testing.T) {
	srv, _, _, _, _, _ := newUploadServer(t)
	u := blobstore.URI{TenantID: "acme", SessionID: "sess_upload", PartID: "part_missing", TTL: time.Hour}

	req := httptest.NewRequest(http.MethodGet, blobURL(u.String()), nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(apifront.Handler(srv)).ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rr.Code)
	}
}

func TestBlobGetReturns400ForMalformedURI(t *testing.T) {
	srv, _, _, _, _, _ := newUploadServer(t)
	req := httptest.NewRequest(http.MethodGet, "/v1/blobs/not-a-blob-uri", nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(apifront.Handler(srv)).ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rr.Code)
	}
}

func TestUploadRejectsOversizedBody(t *testing.T) {
	srv, issuer, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	tok, _ := issuer.Issue("sess_upload", 0)
	recordIssuedToken(t, store, "acme", "sess_upload", tok)

	// One byte past the platform cap.
	body := bytes.Repeat([]byte("x"), int(uploadhandler.UploadMaxBodyBytes)+1)
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", tok, body, "application/octet-stream")
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status: got %d, want 413; body=%s", rr.Code, rr.Body.String())
	}
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &env)
	if env.Error.Code != "PAYLOAD_TOO_LARGE" {
		t.Errorf("error code: got %q, want PAYLOAD_TOO_LARGE", env.Error.Code)
	}
}

func TestUploadAdmitsBodyAtCap(t *testing.T) {
	srv, issuer, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	tok, _ := issuer.Issue("sess_upload", 0)
	recordIssuedToken(t, store, "acme", "sess_upload", tok)

	body := bytes.Repeat([]byte("x"), int(uploadhandler.UploadMaxBodyBytes))
	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", tok, body, "application/octet-stream")
	if rr.Code != http.StatusCreated {
		t.Errorf("at-cap upload should be admitted: status=%d", rr.Code)
	}
}

func TestUploadRoundTripsThroughBlobGet(t *testing.T) {
	// Upload a file, then GET it back via the blob endpoint.
	srv, issuer, _, _, store, _ := newUploadServer(t)
	seedCreatedSession(t, store, "sess_upload", "acme")
	tok, _ := issuer.Issue("sess_upload", 0)
	recordIssuedToken(t, store, "acme", "sess_upload", tok)

	rr := uploadRequest(t, asOwner(apifront.Handler(srv)), "sess_upload", "acme", tok, []byte("round-trip"), "text/plain")
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload: status %d", rr.Code)
	}
	var up uploadhandler.UploadResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &up)

	req := httptest.NewRequest(http.MethodGet, blobURL(up.UploadRef), nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr2 := httptest.NewRecorder()
	asOwner(apifront.Handler(srv)).ServeHTTP(rr2, req)
	if rr2.Code != http.StatusOK {
		t.Fatalf("blob get: status %d, body=%s", rr2.Code, rr2.Body.String())
	}
	body, _ := io.ReadAll(rr2.Body)
	if string(body) != "round-trip" {
		t.Errorf("round-trip body: got %q", string(body))
	}
}
