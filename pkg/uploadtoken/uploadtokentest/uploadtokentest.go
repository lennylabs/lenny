// SPDX-License-Identifier: MIT

// Package uploadtokentest gives tests a client side of the §7.1 upload
// token: it generates tokens and their digests, and it wraps a gateway
// handler so that a test which is not about the upload token creates,
// uploads, and finalizes as a client does. The wrapper adds a fresh
// uploadTokenDigest to the body of each request that opens an upload phase
// and carries none, keeps the token for the session the 201 response names,
// and presents it on that session's upload, upload-archive, and finalize
// requests that carry no X-Lenny-Upload-Token header. A test of the upload
// token itself sends its own digest and header and does not use the
// wrapper.
package uploadtokentest

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
)

// Header is the request header that carries the upload token.
const Header = "X-Lenny-Upload-Token"

// NewSecret returns a fresh upload token, 32 random bytes as base64url
// without padding, and its digest, the lowercase hexadecimal SHA-256 of
// the token.
//
// spec: §7.1 (uploadToken format and security properties)
func NewSecret() (secret, digest string) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("uploadtokentest: crypto/rand: " + err.Error())
	}
	secret = base64.RawURLEncoding.EncodeToString(b[:])
	return secret, Digest(secret)
}

// Digest returns the §7.1 digest of secret.
func Digest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// WithDigest returns body, a JSON object, with uploadTokenDigest set to a
// fresh token's digest, and the token. A body that is empty is taken as
// the empty object.
func WithDigest(body []byte) ([]byte, string) {
	secret, digest := NewSecret()
	m := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &m); err != nil {
			return body, ""
		}
	}
	d, _ := json.Marshal(digest)
	m["uploadTokenDigest"] = d
	out, _ := json.Marshal(m)
	return out, secret
}

var (
	opensUpload = regexp.MustCompile(`^(/v1/sessions|/v1/environments/[^/]+/sessions|/v1/sessions/[^/]+/(derive|replay))$`)
	usesUpload  = regexp.MustCompile(`^/v1/sessions/([^/]+)/(upload|upload-archive|finalize)$`)
)

// Handler wraps a gateway handler as a client of the upload token. Use
// Wrap.
type Handler struct {
	next http.Handler
	kept *keeper
}

// keeper holds the tokens of one client, which the handlers Share returns
// have in common.
type keeper struct {
	mu      sync.Mutex
	secrets map[string]string
}

// Wrap returns next behind a client of the §7.1 upload token.
func Wrap(next http.Handler) *Handler {
	return &Handler{next: next, kept: &keeper{secrets: map[string]string{}}}
}

// Share returns next behind the same client as h: the two handlers keep and
// present one set of tokens, as one client that talks to several gateway
// replicas does.
func (h *Handler) Share(next http.Handler) *Handler {
	return &Handler{next: next, kept: h.kept}
}

// Secret returns the upload token the wrapper keeps for sessionID, or "".
func (h *Handler) Secret(sessionID string) string {
	h.kept.mu.Lock()
	defer h.kept.mu.Unlock()
	return h.kept.secrets[sessionID]
}

// Keep records secret as the upload token of sessionID, for a session the
// test created through another path.
func (h *Handler) Keep(sessionID, secret string) {
	h.kept.mu.Lock()
	defer h.kept.mu.Unlock()
	h.kept.secrets[sessionID] = secret
}

// ServeHTTP adds the digest or the token the request lacks, serves it, and
// keeps the token of a session a 201 response creates.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.next.ServeHTTP(w, r)
		return
	}
	if m := usesUpload.FindStringSubmatch(r.URL.Path); m != nil {
		if r.Header.Get(Header) == "" {
			if tok := h.Secret(m[1]); tok != "" {
				r.Header.Set(Header, tok)
			}
		}
		h.next.ServeHTTP(w, r)
		return
	}
	if !opensUpload.MatchString(r.URL.Path) {
		h.next.ServeHTTP(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	secret := ""
	if !hasDigest(body) {
		body, secret = WithDigest(body)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	if secret == "" {
		h.next.ServeHTTP(w, r)
		return
	}
	rec := httptest.NewRecorder()
	h.next.ServeHTTP(rec, r)
	if rec.Code == http.StatusCreated {
		var resp struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &resp) == nil && resp.ID != "" {
			h.Keep(resp.ID, secret)
		}
	}
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

// hasDigest reports whether body is a JSON object that carries
// uploadTokenDigest.
func hasDigest(body []byte) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	_, ok := m["uploadTokenDigest"]
	return ok
}
