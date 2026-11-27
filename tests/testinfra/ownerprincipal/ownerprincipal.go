// SPDX-License-Identifier: MIT

// Package ownerprincipal gives a test that mounts a session surface without
// the gateway's auth middleware the authenticated principal that surface
// requires. The session server binds a new session's owner from the
// principal's subject and refuses a create with no principal subject, so a
// handler mounted with only the dev tenant header answers such a test 401.
//
// spec: §10.2 (Session ownership) rules 1 and 3.
package ownerprincipal

import (
	"context"
	"net/http"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
)

// Alice is the default owner subject the suites authenticate as.
const Alice = "alice@acme.com"

// Context returns ctx carrying a principal whose Subject is subject and
// whose tenant is empty, so the tenant still resolves from the caller's
// service tenant or the X-Lenny-Tenant-ID dev header. The principal stands
// for a Lenny bearer of the subject: its source is lenny and its rotation
// chain is Chain(subject), so a suite that keys requests sees one chain per
// subject.
func Context(ctx context.Context, subject string) context.Context {
	return authmw.WithPrincipal(ctx, authmw.Principal{Subject: subject, Source: auth.SourceLenny, Chain: Chain(subject)})
}

// Chain is the rotation chain of the bearer Context stands in for.
func Chain(subject string) string { return "chain:" + subject }

// Subject returns the Subject of the principal on ctx, or "" when ctx
// carries none. A fake session binder stamps it as the created row's owner,
// as the production binders do.
//
// spec: §10.2 (Session ownership) rule 1.
func Subject(ctx context.Context) string {
	p, _ := authmw.FromContext(ctx)
	return p.Subject
}

// Wrap returns h behind a layer that gives a request with no principal a
// principal whose Subject is subject. A request that already carries a
// principal keeps it, so a test that sets its own principal, including one
// with an empty Subject, is unaffected.
func Wrap(h http.Handler, subject string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authmw.FromContext(r.Context()); !ok {
			r = r.WithContext(Context(r.Context(), subject))
		}
		h.ServeHTTP(w, r)
	})
}

// Scope is the idempotency principal resolver for a suite that mounts the
// idempotency middleware or the MCP idempotency hook. It reads the caller
// through the API front's caller resolution (pipeline.Callers), as the
// gateway's resolver does: the subject, the principal source, and the
// rotation chain of the principal on the request context. The tenant is the
// principal's tenant, or the X-Lenny-Tenant-ID dev header when the principal
// carries none, because Context leaves the tenant empty. Mount the
// idempotency middleware inside Wrap or the auth middleware so the principal
// is on the context.
func Scope(r *http.Request) idempotency.Key {
	c, _ := pipeline.Callers{}.RequestCaller(r.Context())
	k := idempotency.Key{TenantID: c.TenantID, Subject: c.Subject, Source: c.Source, Chain: c.Chain}
	if k.TenantID == "" {
		k.TenantID = r.Header.Get("X-Lenny-Tenant-ID")
	}
	return k
}

// RecordKey is the idempotency record key a keyed POST to path from
// subject's Context principal in tenant files value under, when the
// idempotency middleware has no route resolver and so scopes the request by
// its literal path.
func RecordKey(tenant, subject, path, value string) idempotency.Key {
	return idempotency.Key{
		TenantID: tenant, Subject: subject, Source: string(auth.SourceLenny), Chain: Chain(subject),
		Method: http.MethodPost, Route: path, Value: value,
	}
}

// DevScope is Scope for a suite that authenticates through the auth
// middleware's dev-header path, whose principal carries no rotation chain
// (open decision O9 of change 0178): it gives such a principal the chain
// Chain(subject), so the suite's keyed requests are filed rather than
// refused.
func DevScope(r *http.Request) idempotency.Key {
	k := Scope(r)
	if k.Chain == "" && k.Subject != "" {
		k.Chain = Chain(k.Subject)
	}
	return k
}

// UserHeader is the request header WrapFromHeader reads the caller's subject
// from, the dev-header name the gateway's auth middleware reads.
const UserHeader = "X-Lenny-User-ID"

// WrapFromHeader is Wrap with the subject taken from the request's
// X-Lenny-User-ID header, and subject when the header is absent, so a suite
// can send requests as several users through one handler.
func WrapFromHeader(h http.Handler, subject string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authmw.FromContext(r.Context()); !ok {
			s := r.Header.Get(UserHeader)
			if s == "" {
				s = subject
			}
			r = r.WithContext(Context(r.Context(), s))
		}
		h.ServeHTTP(w, r)
	})
}

// SessionAccess is a session-service double for a suite that calls the MCP
// tools reading the session store directly. Its SessionAccessible grants
// the row's owner and nobody else, the owner half of the §10.2 ownership
// predicate, so a fixture that calls as the seeded owner reaches the tool
// body. Its ServiceCall refuses, because such a suite dispatches no
// client-facing tool through the shared service layer.
//
// spec: §10.2 (Session ownership) rules 4 and 5.
type SessionAccess struct{}

// ServiceCall refuses every call with INTERNAL_ERROR.
func (SessionAccess) ServiceCall(context.Context, string, string, string, []byte, string, map[string]string) (sessionserver.ServiceResult, *sessionserver.ServiceError) {
	return sessionserver.ServiceResult{}, &sessionserver.ServiceError{
		HTTPStatus: http.StatusInternalServerError, Code: "INTERNAL_ERROR",
		Message: "ownerprincipal.SessionAccess serves no client-facing tool",
	}
}

// SessionAccessible reports whether the principal on ctx owns row.
func (SessionAccess) SessionAccessible(ctx context.Context, row sessionstore.Session, _ bool) bool {
	p, ok := authmw.FromContext(ctx)
	return ok && p.Subject != "" && p.Subject == row.UserID
}

// ToolAccess is the session core double for a suite that calls the MCP
// tools reading the session store directly, through the platform tools
// seam. Its SessionAccessible grants the session's owner and nobody else,
// the owner half of the ownership rule, so a fixture that calls as the
// seeded owner reaches the tool body. Its InvokeClientAPI refuses, because
// such a suite dispatches no client-facing tool through the shared service
// layer.
type ToolAccess struct{}

// InvokeClientAPI refuses every call with INTERNAL_ERROR.
func (ToolAccess) InvokeClientAPI(context.Context, seam.ClientAPICall) (seam.ClientAPIResult, error) {
	return seam.ClientAPIResult{
		Status: http.StatusInternalServerError, ErrorCode: "INTERNAL_ERROR",
		ErrorMessage: "ownerprincipal.ToolAccess serves no client-facing tool",
	}, nil
}

// SessionAccessible reports whether the principal on ctx owns the session.
func (ToolAccess) SessionAccessible(ctx context.Context, s seam.Session, _ seam.SessionAction) bool {
	p, ok := authmw.FromContext(ctx)
	return ok && p.Subject != "" && p.Subject == s.UserID
}
