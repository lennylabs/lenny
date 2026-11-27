// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"net/http"
	"net/url"
	"strings"
)

// MuxUnwrapper is a handler that serves a mux of its own behind a check,
// such as the request pipeline's handler of the session paths. RouteOf
// descends into it, so the route of a request is the pattern of the inner
// mux that serves it rather than the session-path prefix the outer mux
// mounted the handler under.
type MuxUnwrapper interface {
	Mux() *http.ServeMux
}

// RouteOf returns a route resolver over mux for Options.Route: the pattern
// of the route mux.Handler matches for the request, descending through each
// handler that exposes its own mux, and the values the pattern's wildcards
// match in the request path. A request no route matches resolves to its
// literal path, so it never shares a scope with another path.
//
// spec: §11.5 (Idempotency)
func RouteOf(mux *http.ServeMux) func(*http.Request) (string, map[string]string) {
	return func(r *http.Request) (string, map[string]string) {
		pattern := ""
		for m := mux; m != nil; {
			h, p := m.Handler(r)
			if p == "" {
				break
			}
			pattern = p
			u, ok := h.(MuxUnwrapper)
			if !ok {
				break
			}
			m = u.Mux()
		}
		if pattern == "" {
			return r.URL.Path, nil
		}
		return pattern, PathParams(pattern, r.URL.EscapedPath())
	}
}

// PathParams returns the values the wildcards of a net/http.ServeMux pattern
// match in path, by wildcard name. path is the escaped path, which the mux
// matches segment by segment, and each value is unescaped as the mux
// unescapes it, so an encoded slash stays inside its segment. A leading
// method and a host are skipped; a `{name...}` wildcard takes the rest of
// the path; `{$}` matches nothing.
// A path the pattern does not match, segment for segment, yields the values
// matched up to the mismatch, which RouteOf never meets because it reads the
// pattern the mux matched.
//
// spec: §11.5 (Idempotency)
func PathParams(pattern, path string) map[string]string {
	if i := strings.IndexByte(pattern, ' '); i >= 0 {
		pattern = strings.TrimLeft(pattern[i+1:], " ")
	}
	if i := strings.IndexByte(pattern, '/'); i > 0 {
		pattern = pattern[i:]
	}
	patSegs := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	pathSegs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	var out map[string]string
	for i, seg := range patSegs {
		if !strings.HasPrefix(seg, "{") || !strings.HasSuffix(seg, "}") || seg == "{$}" {
			continue
		}
		if i >= len(pathSegs) {
			break
		}
		name := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
		value := pathSegs[i]
		if rest, ok := strings.CutSuffix(name, "..."); ok {
			name = rest
			value = strings.Join(pathSegs[i:], "/")
		}
		if unescaped, err := url.PathUnescape(value); err == nil {
			value = unescaped
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = value
	}
	return out
}
