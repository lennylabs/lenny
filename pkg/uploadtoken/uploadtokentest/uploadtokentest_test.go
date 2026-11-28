// SPDX-License-Identifier: MIT

package uploadtokentest_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/uploadtoken"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// TestWrapAddsTheDigestAndPresentsTheKeptToken checks the test client: a
// create without a digest gains one, the token of the created session is
// kept, and a finalize without the header presents it. It tests test
// infrastructure, so it verifies no requirement.
func TestWrapAddsTheDigestAndPresentsTheKeptToken(t *testing.T) {
	var gotDigest, gotHeader string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sessions":
			var body map[string]string
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &body)
			gotDigest = body["uploadTokenDigest"]
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"s1"}`))
		default:
			gotHeader = r.Header.Get(uploadtokentest.Header)
		}
	})
	h := uploadtokentest.Wrap(inner)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{"runtimeRef":"r"}`)))
	secret := h.Secret("s1")
	if !uploadtoken.ValidSecret(secret) || uploadtoken.SecretDigest(secret) != gotDigest {
		t.Fatalf("kept token %q does not match the sent digest %q", secret, gotDigest)
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/sessions/s1/finalize", nil))
	if gotHeader != secret {
		t.Fatalf("finalize header = %q, want the kept token", gotHeader)
	}
}
