// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/idempotency"
)

// sendKeyed posts body to /v1/sessions under key k1 through h.
func sendKeyed(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(body))
	req.Header.Set(HeaderName, "k1")
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestReuseRefusalCarriesNoStoredBodyHash pins that the 422
// IDEMPOTENCY_KEY_REUSED envelope carries no hash of the stored body, in
// its details or its message, because the stored body holds the
// uploadTokenDigest of the request that created the record.
//
// spec: §11.5 (Idempotency)
func TestReuseRefusalCarriesNoStoredBodyHash(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"s1"}`))
	})
	store := NewMemoryStore()
	h := Wrap(inner, store, testOptions(Options{}))
	first := `{"runtimeRef":"r","uploadTokenDigest":"` + strings.Repeat("a", 64) + `"}`
	if r := sendKeyed(h, first); r.Code != http.StatusCreated {
		t.Fatalf("first status = %d", r.Code)
	}
	r := sendKeyed(h, `{"runtimeRef":"r","uploadTokenDigest":"`+strings.Repeat("b", 64)+`"}`)
	if r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reuse status = %d, want 422", r.Code)
	}
	storedHash := idempotency.HashBody([]byte(first))
	if strings.Contains(r.Body.String(), "storedHash") || strings.Contains(r.Body.String(), storedHash) {
		t.Fatalf("422 envelope carries the stored body hash: %s", r.Body)
	}
}

// TestDigestInUseRefusalIsNotStored pins that a 400 VALIDATION_ERROR whose
// details.reason is digest_in_use releases the key, so a retry runs the
// operation again, while another 400 VALIDATION_ERROR is stored and
// replayed.
//
// spec: §11.5 (Idempotency), §7.1 (Normal Flow)
func TestDigestInUseRefusalIsNotStored(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		wantCalls int
	}{
		{"digest in use", `{"error":{"code":"VALIDATION_ERROR","details":{"fields":[{"field":"uploadTokenDigest"}],"reason":"digest_in_use"}}}`, 2},
		{"other validation error", `{"error":{"code":"VALIDATION_ERROR","details":{"fields":[{"field":"runtimeRef"}]}}}`, 1},
	} {
		calls := 0
		inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(tc.body))
		})
		metrics := &recordingMetrics{}
		h := Wrap(inner, NewMemoryStore(), testOptions(Options{Metrics: metrics}))
		for i := 0; i < 2; i++ {
			if r := sendKeyed(h, `{"runtimeRef":"r"}`); r.Code != http.StatusBadRequest {
				t.Fatalf("%s: status = %d", tc.name, r.Code)
			}
		}
		if calls != tc.wantCalls {
			t.Errorf("%s: handler ran %d times, want %d", tc.name, calls, tc.wantCalls)
		}
	}
}

// TestCreateReplayReturnsTheStoredResponse pins that a replay of a create
// returns the stored status and body byte for byte, which hold no
// credential once the client chooses the upload token.
//
// spec: §11.5 (Idempotency)
func TestCreateReplayReturnsTheStoredResponse(t *testing.T) {
	calls := 0
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"s1","state":"created","sessionIsolationLevel":{"executionMode":"session"}}` + "\n"))
	})
	h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
	body := `{"runtimeRef":"r","uploadTokenDigest":"` + strings.Repeat("c", 64) + `"}`
	first := sendKeyed(h, body)
	second := sendKeyed(h, body)
	if calls != 1 || second.Code != first.Code || !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatalf("replay differs (calls=%d):\nfirst:  %d %s\nreplay: %d %s", calls, first.Code, first.Body, second.Code, second.Body)
	}
}
