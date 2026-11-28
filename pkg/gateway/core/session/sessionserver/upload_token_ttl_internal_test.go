// SPDX-License-Identifier: MIT

package sessionserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/blobstore"
	"github.com/lennylabs/lenny/pkg/gateway/uploadhandler"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// jsonDecodeRaw decodes a JSON body into into.
func jsonDecodeRaw(b []byte, into any) error { return json.Unmarshal(b, into) }

// decodeJSON is a tiny JSON-decode helper used by tests in this package.
func decodeJSON(t *testing.T, b []byte, into any) error {
	t.Helper()
	return jsonDecodeRaw(b, into)
}

// createWithDigest posts a create carrying digest and returns the response.
func createWithDigest(t *testing.T, srv *Server, digest string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"runtimeRef":"claude-code","uploadTokenDigest":"` + digest + `"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	return rr
}

// TestCreateSessionUsesConfiguredUploadTokenTTL_spec_7_4_7 pins that the
// row a create writes records the client's digest, the upload phase marker
// secret, and the expiry at the creation time plus the configured
// lifetime, which the gateway sets to maxCreatedStateTimeoutSeconds.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// TTL and Upload phase. F-7.4.7.
func TestCreateSessionUsesConfiguredUploadTokenTTL_spec_7_4_7(t *testing.T) {
	store := memstore.New()
	at := time.Date(2026, 5, 26, 0, 0, 0, 0, time.UTC)
	const ttl = 600 * time.Second
	srv := New(store, Options{
		DevTenantHeader: true,
		Clock:           func() time.Time { return at },
		IDFunc:          func() string { return "sess_ttl" },
		UploadTokenTTL:  ttl,
	})
	_, digest := uploadtokentest.NewSecret()
	if rr := createWithDigest(t, srv, digest); rr.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	} else if strings.Contains(rr.Body.String(), "uploadToken") {
		t.Errorf("the create response carries an upload token field: %s", rr.Body.String())
	}
	stored, err := store.Get(context.Background(), "default", "sess_ttl")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if !stored.UploadTokenExpiry.Equal(at.Add(ttl)) {
		t.Errorf("UploadTokenExpiry = %v, want %v", stored.UploadTokenExpiry, at.Add(ttl))
	}
	if stored.UploadTokenDigest != digest || stored.UploadPhase != sessionstore.UploadPhaseSecret {
		t.Errorf("row digest=%q phase=%q, want the client digest and secret", stored.UploadTokenDigest, stored.UploadPhase)
	}
}

// TestCreateSessionDefaultUploadTokenTTL_spec_7_4_7 pins the 300 s default
// lifetime when none is configured.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// TTL. F-7.4.7.
func TestCreateSessionDefaultUploadTokenTTL_spec_7_4_7(t *testing.T) {
	store := memstore.New()
	at := time.Date(2026, 5, 26, 0, 0, 0, 0, time.UTC)
	srv := New(store, Options{
		DevTenantHeader: true,
		Clock:           func() time.Time { return at },
		IDFunc:          func() string { return "sess_def" },
	})
	_, digest := uploadtokentest.NewSecret()
	if rr := createWithDigest(t, srv, digest); rr.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	stored, _ := store.Get(context.Background(), "default", "sess_def")
	if !stored.UploadTokenExpiry.Equal(at.Add(uploadtoken.DefaultTTL)) {
		t.Errorf("UploadTokenExpiry = %v, want default %v", stored.UploadTokenExpiry, at.Add(uploadtoken.DefaultTTL))
	}
}

// TestUploadTokenExpiresPerConfiguredTTL_spec_7_4_7 pins that the right
// token is refused with 401 UPLOAD_TOKEN_EXPIRED once the clock passes the
// expiry the row records.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Verification. F-7.4.7.
func TestUploadTokenExpiresPerConfiguredTTL_spec_7_4_7(t *testing.T) {
	store := memstore.New()
	blobs := blobstore.NewMemoryStore(nil)
	at := time.Date(2026, 5, 26, 0, 0, 0, 0, time.UTC)
	current := at
	srv := New(store, Options{
		DevTenantHeader: true,
		Clock:           func() time.Time { return current },
		IDFunc:          func() string { return "sess_expiry" },
		Blobs:           blobs,
		UploadTokenTTL:  1 * time.Second,
	})
	attachUploads(t, srv, uploadhandler.Options{Blobs: blobs})
	secret, digest := uploadtokentest.NewSecret()
	if rr := createWithDigest(t, srv, digest); rr.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rr.Code, rr.Body.String())
	}
	current = at.Add(2 * time.Second)

	uploadReq := httptest.NewRequest(http.MethodPost, "/v1/sessions/sess_expiry/upload", bytes.NewBufferString("x"))
	uploadReq.Header.Set("X-Lenny-Upload-Token", secret)
	uploadReq.Header.Set("Content-Type", "text/plain")
	rr2 := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr2, uploadReq)
	if rr2.Code != http.StatusUnauthorized || !strings.Contains(rr2.Body.String(), "UPLOAD_TOKEN_EXPIRED") {
		t.Fatalf("expired upload status=%d body=%s, want 401 UPLOAD_TOKEN_EXPIRED", rr2.Code, rr2.Body.String())
	}
}

// TestUploadTokenTrackerSweep_spec_7_4_9 pins that MemoryTracker.Sweep, the
// consumed tracker of the signing-key ring's tests, drops expired digests
// and keeps live ones.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties.
// F-7.4.9.
func TestUploadTokenTrackerSweep_spec_7_4_9(t *testing.T) {
	tr := uploadtoken.NewMemoryTracker()
	now := time.Date(2026, 5, 26, 0, 0, 0, 0, time.UTC)
	if err := tr.MarkConsumed("d-expired", now.Add(-1*time.Minute)); err != nil {
		t.Fatalf("MarkConsumed expired: %v", err)
	}
	if err := tr.MarkConsumed("d-live", now.Add(1*time.Hour)); err != nil {
		t.Fatalf("MarkConsumed live: %v", err)
	}
	if dropped := tr.Sweep(now); dropped != 1 {
		t.Errorf("dropped = %d, want 1", dropped)
	}
	if tr.IsConsumed("d-expired") || !tr.IsConsumed("d-live") {
		t.Errorf("sweep kept the wrong digests")
	}
}
