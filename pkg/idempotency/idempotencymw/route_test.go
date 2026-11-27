// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// innerGate stands in for the request pipeline's handler of the session
// paths: it serves its own mux and exposes it.
type innerGate struct{ mux *http.ServeMux }

func (g innerGate) ServeHTTP(w http.ResponseWriter, r *http.Request) { g.mux.ServeHTTP(w, r) }
func (g innerGate) Mux() *http.ServeMux                              { return g.mux }

// TestRouteOfReachesThePatternOfTheInnerMux checks that the route of a
// request under the session paths is the pattern of the inner mux that
// serves it, with every wildcard, and its path parameters; that a route the
// outer mux serves directly resolves there; and that a path no route
// matches resolves to its literal path, so two unmatched paths never share
// a route.
//
// spec: §11.5 (Idempotency)
func TestRouteOfReachesThePatternOfTheInnerMux(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	inner := http.NewServeMux()
	inner.Handle("POST /v1/sessions/{id}/finalize", ok)
	inner.Handle("POST /v1/sessions/{id}/tool-use/{toolCallId}/approve", ok)
	inner.Handle("POST /v1/sessions", ok)
	outer := http.NewServeMux()
	outer.Handle("/v1/sessions", innerGate{inner})
	outer.Handle("/v1/sessions/", innerGate{inner})
	outer.Handle("POST /mcp", ok)
	route := RouteOf(outer)

	for _, tc := range []struct {
		method, path string
		wantRoute    string
		wantParams   map[string]string
	}{
		{http.MethodPost, "/v1/sessions/s1/finalize", "POST /v1/sessions/{id}/finalize", map[string]string{"id": "s1"}},
		{http.MethodPost, "/v1/sessions/s2/finalize", "POST /v1/sessions/{id}/finalize", map[string]string{"id": "s2"}},
		{http.MethodPost, "/v1/sessions/s1/tool-use/c9/approve", "POST /v1/sessions/{id}/tool-use/{toolCallId}/approve", map[string]string{"id": "s1", "toolCallId": "c9"}},
		{http.MethodPost, "/v1/sessions/s1/tool-use/c%2Fx/approve", "POST /v1/sessions/{id}/tool-use/{toolCallId}/approve", map[string]string{"id": "s1", "toolCallId": "c/x"}},
		{http.MethodPost, "/v1/sessions", "POST /v1/sessions", nil},
		{http.MethodPost, "/mcp", "POST /mcp", nil},
		{http.MethodPost, "/v1/unknown/x", "/v1/unknown/x", nil},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		gotRoute, gotParams := route(r)
		if gotRoute != tc.wantRoute || !reflect.DeepEqual(gotParams, tc.wantParams) {
			t.Errorf("%s %s: route %q params %v, want %q %v", tc.method, tc.path, gotRoute, gotParams, tc.wantRoute, tc.wantParams)
		}
	}
}

// TestPathParamsReadsEveryWildcardForm checks the wildcard forms of a
// net/http.ServeMux pattern: a single segment, a remainder, the end anchor,
// a host, and a method.
//
// spec: §11.5 (Idempotency)
func TestPathParamsReadsEveryWildcardForm(t *testing.T) {
	for _, tc := range []struct {
		pattern, path string
		want          map[string]string
	}{
		{"/v1/sessions/{id}", "/v1/sessions/abc", map[string]string{"id": "abc"}},
		{"GET example.com/v1/blobs/{key...}", "/v1/blobs/a/b/c", map[string]string{"key": "a/b/c"}},
		{"POST /v1/sessions/{$}", "/v1/sessions/", nil},
		{"/v1/sessions/{id}/x", "/v1", nil},
		{"/v1/static", "/v1/static", nil},
	} {
		if got := PathParams(tc.pattern, tc.path); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("PathParams(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}
