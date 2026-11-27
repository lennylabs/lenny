// SPDX-License-Identifier: MIT

package sessionserver

import (
	"context"
	"net/http"

	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
)

// testOwner is the subject the tests in this package authenticate as when a
// test sets no principal of its own, and therefore the owner of every
// session such a test creates.
//
// spec: §10.2 (Session ownership) rules 1 and 3.
const testOwner = "alice@acme.com"

// asOwner wraps h so that a request reaching it with no principal carries a
// principal whose Subject is testOwner. The session server binds a new
// session's owner from the principal and refuses a create with no principal
// subject, so a test that mounts the handler without the auth middleware
// authenticates through this wrapper. A request that already carries a
// principal keeps it, so a test that sets its own principal, including one
// with an empty Subject, is unaffected. The principal carries no tenant, so
// the tenant still resolves from the request's X-Lenny-Tenant-ID dev header.
//
// spec: §10.2 (Session ownership) rules 1 and 3.
func asOwner(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authmw.FromContext(r.Context()); !ok {
			r = r.WithContext(ownerCtx(r.Context()))
		}
		h.ServeHTTP(w, r)
	})
}

// ownerCtx returns ctx carrying a principal whose Subject is testOwner, for
// a test that calls CreateSessionService or CreateAndStartService directly.
//
// spec: §10.2 (Session ownership) rules 1 and 3.
func ownerCtx(ctx context.Context) context.Context {
	return authmw.WithPrincipal(ctx, authmw.Principal{Subject: testOwner})
}

// ownerIdempotencyOptions returns idempotency middleware options whose
// record scope is the principal the auth middleware attached: its tenant,
// its subject or testOwner when the dev-header request names no user, its
// source, and a rotation chain per subject, which stands in for the chain
// of a bearer because the dev-header path carries none. Every request
// resolves to one route, so a test can find a record by its key alone. The
// tests mount the middleware inside authmw, as the gateway does.
func ownerIdempotencyOptions() idempotencymw.Options {
	return idempotencymw.Options{
		PrincipalFromRequest: func(r *http.Request) idempotency.Key {
			p, _ := authmw.FromContext(r.Context())
			subject := p.Subject
			if subject == "" {
				subject = testOwner
			}
			return idempotency.Key{TenantID: p.TenantID, Subject: subject, Source: string(p.Source), Chain: "chain:" + subject}
		},
		Route: func(*http.Request) (string, map[string]string) { return ownerTestRoute, nil },
	}
}

// ownerTestRoute is the one route ownerIdempotencyOptions resolves.
const ownerTestRoute = "test-route"

// ownerIdempotencyKey is the record key a dev-header POST from testOwner in
// acme files value under.
func ownerIdempotencyKey(value string) idempotency.Key {
	return idempotency.Key{
		TenantID: "acme", Subject: testOwner, Source: "dev", Chain: "chain:" + testOwner,
		Method: http.MethodPost, Route: ownerTestRoute, Value: value,
	}
}
