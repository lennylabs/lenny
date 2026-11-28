// SPDX-License-Identifier: MIT

package pipeline

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/lennylabs/lenny/pkg/api/errorclassify"
)

// uploadDigestField is the §7.1 body field that carries the digest of the
// upload token a client generated.
const uploadDigestField = "uploadTokenDigest"

// uploadDigestRoutes are the mux patterns of the routes that open an upload
// phase and take uploadTokenDigest. Every other route refuses a body that
// carries the field.
//
// spec: §7.1 (uploadToken format and security properties) Upload phase;
// §15.1 (REST API) Upload token digest.
var uploadDigestRoutes = map[string]bool{
	"POST /v1/sessions":                     true,
	"POST /v1/environments/{name}/sessions": true,
	"POST /v1/sessions/{id}/derive":         true,
	"POST /v1/sessions/{id}/replay":         true,
}

// maxDigestScanBytes bounds the body the check reads ahead of the handler.
// A body longer than this reaches the handler unchecked; the routes that
// create a session decode their bodies under their own limits, and the one
// among them that opens no upload phase, POST /v1/sessions/start, refuses
// the field itself.
const maxDigestScanBytes = 1 << 20

// refuseUploadDigest wraps the handler of a route that opens no upload
// phase so that a JSON object body with a top-level member named
// uploadTokenDigest, compared without case as encoding/json matches a field
// name, is refused with 400 VALIDATION_ERROR naming the field. A route in
// uploadDigestRoutes is returned unwrapped.
//
// spec: §7.1 (uploadToken format and security properties) Upload phase
func refuseUploadDigest(pattern string, next http.Handler) http.Handler {
	if uploadDigestRoutes[pattern] || rawBodyRoute(pattern) {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !jsonBodyMethod(r) {
			next.ServeHTTP(w, r)
			return
		}
		head, err := io.ReadAll(io.LimitReader(r.Body, maxDigestScanBytes+1))
		if err != nil {
			errorclassify.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "request body could not be read", nil)
			return
		}
		if len(head) <= maxDigestScanBytes && carriesUploadDigest(head) {
			errorclassify.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR",
				"uploadTokenDigest is accepted only by the operations that open an upload phase",
				map[string]any{"fields": []map[string]string{{"field": uploadDigestField}}})
			return
		}
		r.Body = readCloser{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
		next.ServeHTTP(w, r)
	})
}

// rawBodyRoute reports whether pattern is an upload route, whose body is
// file content that the route reads only after it has verified the upload
// token.
func rawBodyRoute(pattern string) bool {
	return strings.HasSuffix(pattern, "/upload") || strings.HasSuffix(pattern, "/upload-archive")
}

// jsonBodyMethod reports whether r is a POST, PUT, or PATCH whose body is
// JSON, or whose content type is unset.
func jsonBodyMethod(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		return false
	}
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(ct)
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
}

// carriesUploadDigest reports whether body starts with a JSON object with a
// top-level member named uploadTokenDigest, compared without case. It reads
// the first JSON value only, as the handlers' decoders do, so bytes after
// the object do not hide the member.
func carriesUploadDigest(body []byte) bool {
	var m map[string]json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&m); err != nil {
		return false
	}
	for k := range m {
		if strings.EqualFold(k, uploadDigestField) {
			return true
		}
	}
	return false
}

// readCloser reads from r and closes c.
type readCloser struct {
	io.Reader
	c io.Closer
}

// Close closes the original body.
func (rc readCloser) Close() error { return rc.c.Close() }
