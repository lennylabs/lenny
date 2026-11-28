// SPDX-License-Identifier: MIT

package pipeline_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
)

// bodyRecorder is a handler that records the body it receives.
type bodyRecorder struct{ got []byte }

func (b *bodyRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.got, _ = io.ReadAll(r.Body)
	w.WriteHeader(http.StatusNoContent)
}

// postBody serves a POST of body with contentType through h as alice.
func postBody(h http.Handler, path, contentType string, body []byte) (int, envelope) {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	alice := authmw.Principal{Subject: "alice@acme.com", TenantID: "acme", Roles: []auth.Role{auth.RoleUser}}
	req = req.WithContext(authmw.WithPrincipal(req.Context(), alice))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var env envelope
	_ = json.Unmarshal(rr.Body.Bytes(), &env)
	return rr.Code, env
}

// TestRoutesThatOpenNoUploadPhaseRefuseTheDigest pins that a JSON body
// carrying uploadTokenDigest, in any case, is refused with 400
// VALIDATION_ERROR naming the field on a route that opens no upload phase,
// after the route's access check; that the four routes that open one pass
// it to their handlers; and that a non-JSON body, a body without the field,
// and a body over the scan bound reach the handler intact.
//
// spec: §7.1 (Normal Flow), §15.1 (REST API)
func TestRoutesThatOpenNoUploadPhaseRefuseTheDigest(t *testing.T) {
	digest := `"` + strings.Repeat("a", 64) + `"`
	rec := &bodyRecorder{}
	open := []string{"/v1/sessions", "/v1/environments/{name}/sessions", "/v1/sessions/{id}/derive", "/v1/sessions/{id}/replay"}
	var routes []seam.Route
	for _, p := range open {
		routes = append(routes, seam.Route{Listener: seam.ListenerClient, Method: http.MethodPost, Pattern: p, Access: seam.AccessTenant, Handler: rec})
	}
	routes = append(routes,
		seam.Route{Listener: seam.ListenerClient, Method: http.MethodPost, Pattern: "/v1/sessions/start", Access: seam.AccessTenant, Handler: rec},
		seam.Route{Listener: seam.ListenerClient, Method: http.MethodPost, Pattern: "/v1/sessions/{id}/finalize", Access: seam.AccessSessionManage, Handler: rec})
	checks := &fakeChecks{}
	_, p := build(t, checks, false, routes...)
	h := p.Handler(seam.ListenerClient)

	for _, key := range []string{"uploadTokenDigest", "UPLOADTOKENDIGEST"} {
		body := []byte(`{"runtimeRef":"r","` + key + `":` + digest + `}`)
		for _, path := range []string{"/v1/sessions/start", "/v1/sessions/s1/finalize"} {
			rec.got = nil
			code, env := postBody(h, path, "application/json", body)
			fields, _ := env.Error.Details["fields"].([]any)
			first, _ := firstField(fields)
			if code != http.StatusBadRequest || env.Error.Code != "VALIDATION_ERROR" || first != "uploadTokenDigest" || rec.got != nil {
				t.Errorf("%s %s = %d %+v (handler ran: %v), want 400 naming uploadTokenDigest", key, path, code, env.Error, rec.got != nil)
			}
		}
	}
	// The session-manage check runs before the refusal.
	checks.calls = nil
	checks.sessionErr = map[string]error{"s2": seam.ErrForbidden}
	if code, _ := postBody(h, "/v1/sessions/s2/finalize", "application/json", []byte(`{"uploadTokenDigest":`+digest+`}`)); code != http.StatusForbidden || len(checks.calls) != 1 {
		t.Errorf("finalize of a forbidden session = %d (calls %v), want the access check's 403 first", code, checks.calls)
	}

	body := []byte(`{"runtimeRef":"r","uploadTokenDigest":` + digest + `}`)
	for _, path := range []string{"/v1/sessions", "/v1/environments/e1/sessions", "/v1/sessions/s1/derive", "/v1/sessions/s1/replay"} {
		rec.got = nil
		if code, _ := postBody(h, path, "application/json", body); code != http.StatusNoContent || !bytes.Equal(rec.got, body) {
			t.Errorf("%s = %d body %q, want the handler to receive the digest", path, code, rec.got)
		}
	}
	for name, tc := range map[string]struct {
		ct   string
		body []byte
	}{
		"non-JSON content type":  {"application/octet-stream", body},
		"JSON without the field": {"application/json", []byte(`{"workspacePlan":{"schemaVersion":1}}`)},
		"over the scan bound":    {"application/json", append([]byte(`{"uploadTokenDigest":`+digest+`,"pad":"`), append(bytes.Repeat([]byte("x"), 1<<20), '"', '}')...)},
	} {
		rec.got = nil
		if code, _ := postBody(h, "/v1/sessions/start", tc.ct, tc.body); code != http.StatusNoContent || !bytes.Equal(rec.got, tc.body) {
			t.Errorf("%s = %d, handler body intact = %v", name, code, bytes.Equal(rec.got, tc.body))
		}
	}
}

// firstField returns details.fields[0].field.
func firstField(fields []any) (string, bool) {
	if len(fields) == 0 {
		return "", false
	}
	m, _ := fields[0].(map[string]any)
	f, ok := m["field"].(string)
	return f, ok
}

// TestDigestRefusalReadsTheFirstValueAndSkipsUploadRoutes pins that bytes
// after the JSON object do not hide uploadTokenDigest from the refusal, as
// the handlers' decoders read only the first value, and that the upload
// routes, whose bodies are file content read after the upload token check,
// reach their handlers unread.
//
// spec: §7.1 (Normal Flow), §7.4 (Upload Safety)
func TestDigestRefusalReadsTheFirstValueAndSkipsUploadRoutes(t *testing.T) {
	rec := &bodyRecorder{}
	var routes []seam.Route
	for _, p := range []string{"/v1/sessions/{id}/eval", "/v1/sessions/{id}/upload", "/v1/sessions/{id}/upload-archive"} {
		routes = append(routes, seam.Route{Listener: seam.ListenerClient, Method: http.MethodPost, Pattern: p, Access: seam.AccessTenant, Handler: rec})
	}
	_, p := build(t, &fakeChecks{}, false, routes...)
	h := p.Handler(seam.ListenerClient)
	body := []byte(`{"uploadTokenDigest":"` + strings.Repeat("a", 64) + `"}`)

	rec.got = nil
	if code, env := postBody(h, "/v1/sessions/s1/eval", "application/json", append(append([]byte{}, body...), []byte(" trailing")...)); code != http.StatusBadRequest || env.Error.Code != "VALIDATION_ERROR" || rec.got != nil {
		t.Errorf("trailing bytes after the object = %d %+v, want 400 before the handler", code, env.Error)
	}
	for _, path := range []string{"/v1/sessions/s1/upload", "/v1/sessions/s1/upload-archive"} {
		rec.got = nil
		if code, _ := postBody(h, path, "", body); code != http.StatusNoContent || !bytes.Equal(rec.got, body) {
			t.Errorf("%s = %d, want the handler to receive the body unread", path, code)
		}
	}
}
