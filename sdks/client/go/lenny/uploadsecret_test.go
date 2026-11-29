// SPDX-License-Identifier: MIT

package lenny

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
)

// uploadSecretVector is the shared reference vector of the seeded upload
// token derivation, read from sdks/client/testdata/upload-secret-v1.json.
type uploadSecretVector struct {
	SeedHex           string `json:"seedHex"`
	IdempotencyKey    string `json:"idempotencyKey"`
	UploadSecret      string `json:"uploadSecret"`
	UploadTokenDigest string `json:"uploadTokenDigest"`
}

func readUploadSecretVector(t *testing.T) (uploadSecretVector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/upload-secret-v1.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var v uploadSecretVector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	seed, err := hex.DecodeString(v.SeedHex)
	if err != nil {
		t.Fatalf("decode seed: %v", err)
	}
	return v, seed
}

var base64URLToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// TestDeriveUploadSecretMatchesReferenceVector checks the seeded
// derivation and the digest against the shared reference vector.
//
// spec: §7.1 (Normal Flow)
func TestDeriveUploadSecretMatchesReferenceVector(t *testing.T) {
	v, seed := readUploadSecretVector(t)
	got, err := DeriveUploadSecret(seed, v.IdempotencyKey)
	if err != nil {
		t.Fatalf("DeriveUploadSecret: %v", err)
	}
	if got != v.UploadSecret {
		t.Errorf("secret = %q, want %q", got, v.UploadSecret)
	}
	if d := UploadTokenDigest(got); d != v.UploadTokenDigest {
		t.Errorf("digest = %q, want %q", d, v.UploadTokenDigest)
	}
}

// TestNewUploadSecretFormat checks that a random upload token is 43
// base64url characters, that two draws differ, and that its digest is
// the lowercase hexadecimal SHA-256 of its bytes.
//
// spec: §7.1 (Normal Flow)
func TestNewUploadSecretFormat(t *testing.T) {
	a, err := NewUploadSecret()
	if err != nil {
		t.Fatalf("NewUploadSecret: %v", err)
	}
	b, _ := NewUploadSecret()
	if !base64URLToken.MatchString(a) {
		t.Errorf("secret %q is not 43 base64url characters", a)
	}
	if a == b {
		t.Error("two random secrets are equal")
	}
	sum := sha256.Sum256([]byte(a))
	if d := UploadTokenDigest(a); d != hex.EncodeToString(sum[:]) {
		t.Errorf("digest = %q, want the SHA-256 of the secret", d)
	}
}

// TestDeriveUploadSecretRefusesShortSeedAndNoKey checks the argument
// errors of the seeded derivation.
//
// spec: §7.1 (Normal Flow)
func TestDeriveUploadSecretRefusesShortSeedAndNoKey(t *testing.T) {
	if _, err := DeriveUploadSecret(make([]byte, 31), "k1"); err == nil {
		t.Error("31-byte seed: err = nil, want a refusal")
	}
	if _, err := DeriveUploadSecret(make([]byte, 32), ""); err == nil {
		t.Error("seed without a key: err = nil, want a refusal")
	}
}

// TestCreateSessionSendsDigestAndKeepsSecret checks that CreateSession
// sends uploadTokenDigest, reads no token from the response, returns the
// token it generated, and that Finalize presents that token.
//
// spec: §7.1 (Normal Flow), §7.4 (Upload Safety)
func TestCreateSessionSendsDigestAndKeepsSecret(t *testing.T) {
	var createBody map[string]any
	var finalizeToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/sessions":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &createBody)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"sess_1","state":"created","uploadToken":"server-value"}`))
		case "/v1/sessions/sess_1/finalize":
			finalizeToken = r.Header.Get("X-Lenny-Upload-Token")
			_, _ = w.Write([]byte(`{"id":"sess_1","state":"ready"}`))
		}
	}))
	defer srv.Close()
	c, _ := New(srv.URL)
	res, err := c.CreateSession(context.Background(), CreateSessionRequest{RuntimeRef: "echo"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if !base64URLToken.MatchString(res.UploadSecret) {
		t.Fatalf("UploadSecret %q is not a generated token", res.UploadSecret)
	}
	if createBody["uploadTokenDigest"] != UploadTokenDigest(res.UploadSecret) {
		t.Errorf("uploadTokenDigest = %v, want the digest of UploadSecret", createBody["uploadTokenDigest"])
	}
	if _, err := c.Finalize(context.Background(), "sess_1", res.UploadSecret); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if finalizeToken != res.UploadSecret {
		t.Errorf("finalize header = %q, want the kept secret", finalizeToken)
	}
}

// TestCreateSessionWithSeedDerivesTheVector checks that a keyed create
// with a seed sends the reference vector's digest and returns its secret,
// so a retry after a restart sends the same body.
//
// spec: §7.1 (Normal Flow)
func TestCreateSessionWithSeedDerivesTheVector(t *testing.T) {
	v, seed := readUploadSecretVector(t)
	var digests []any
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		digests = append(digests, body["uploadTokenDigest"])
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"sess_1","state":"created"}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL)
	for i := 0; i < 2; i++ {
		res, err := c.CreateSession(context.Background(), CreateSessionRequest{RuntimeRef: "echo"},
			WithIdempotencyKey(v.IdempotencyKey), WithUploadSecretSeed(seed))
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if res.UploadSecret != v.UploadSecret {
			t.Errorf("UploadSecret = %q, want %q", res.UploadSecret, v.UploadSecret)
		}
	}
	for i, d := range digests {
		if d != v.UploadTokenDigest || keys[i] != v.IdempotencyKey {
			t.Errorf("request %d: digest %v key %q, want %s %s", i, d, keys[i], v.UploadTokenDigest, v.IdempotencyKey)
		}
	}
}

// TestCreateSessionRefusesBadSeedBeforeAnyRequest checks that a short
// seed and a seed without an idempotency key fail before any request.
//
// spec: §7.1 (Normal Flow)
func TestCreateSessionRefusesBadSeedBeforeAnyRequest(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv.Close()
	c, _ := New(srv.URL)
	ctx := context.Background()
	if _, err := c.CreateSession(ctx, CreateSessionRequest{RuntimeRef: "echo"},
		WithIdempotencyKey("k1"), WithUploadSecretSeed(make([]byte, 16))); err == nil {
		t.Error("short seed: err = nil")
	}
	if _, err := c.CreateSession(ctx, CreateSessionRequest{RuntimeRef: "echo"},
		WithUploadSecretSeed(make([]byte, 32))); err == nil {
		t.Error("seed without key: err = nil")
	}
	if calls != 0 {
		t.Errorf("requests = %d, want 0", calls)
	}
}
