// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/credential/credentialpoolstore"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/storage/erasure"
)

// TestIdempotencyPrincipalReadsTheAuthenticatedPrincipal checks that the
// gateway's record-scope resolver returns the tenant, subject, source, and
// rotation chain of the principal on the request context, whatever bound
// session or act claim the principal carries, and ignores the dev identity
// headers, so a request without a principal resolves to an empty scope that
// the middleware and the MCP hook refuse.
//
// spec: §11.5 (Idempotency)
func TestIdempotencyPrincipalReadsTheAuthenticatedPrincipal(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", nil)
	req.Header.Set("X-Lenny-Tenant-ID", "globex")
	req.Header.Set("X-Lenny-User-ID", "mallory")
	if got := idempotencyPrincipal(req); got.TenantID != "" || got.Subject != "" || got.Chain != "" {
		t.Fatalf("no principal: scope = %+v, want empty", got)
	}

	for _, tc := range []struct {
		p    authmw.Principal
		want idempotency.Key
	}{
		{authmw.Principal{TenantID: "acme", Subject: "alice", Source: auth.SourceLenny, Chain: "c1"}, idempotency.Key{TenantID: "acme", Subject: "alice", Source: "lenny", Chain: "c1"}},
		{
			authmw.Principal{TenantID: "acme", Subject: "alice", SessionID: "s1", Source: auth.SourceAgent, Chain: "s1"},
			idempotency.Key{TenantID: "acme", Subject: "alice", Source: "agent", Chain: "s1"},
		},
		{
			authmw.Principal{TenantID: "acme", Subject: "alice", Source: auth.SourceLenny, Chain: "child-1", Act: &jwt.ActorClaim{Subject: "agent-7", TenantID: "acme"}},
			idempotency.Key{TenantID: "acme", Subject: "alice", Source: "lenny", Chain: "child-1"},
		},
		{authmw.Principal{TenantID: "acme", Subject: "alice", Source: auth.SourceDev, Chain: "dev"}, idempotency.Key{TenantID: "acme", Subject: "alice", Source: "dev", Chain: "dev"}},
		{
			authmw.Principal{TenantID: "platform", Subject: "system:serviceaccount:lenny-system:lenny-ops-sa", Source: auth.SourceService, Chain: "svc:system:serviceaccount:lenny-system:lenny-ops-sa"},
			idempotency.Key{TenantID: "platform", Subject: "system:serviceaccount:lenny-system:lenny-ops-sa", Source: "service", Chain: "svc:system:serviceaccount:lenny-system:lenny-ops-sa"},
		},
	} {
		r := req.WithContext(authmw.WithPrincipal(req.Context(), tc.p))
		got := idempotencyPrincipal(r)
		if got.TenantID != tc.want.TenantID || got.Subject != tc.want.Subject || got.Source != tc.want.Source || got.Chain != tc.want.Chain {
			t.Errorf("principal %+v: scope = %+v, want %+v", tc.p, got, tc.want)
		}
	}
}

// recordKey is a record key of subject in tenant under chain, for the
// erasure tests.
func recordKey(tenant, subject, chain, value string) idempotency.Key {
	return idempotency.Key{TenantID: tenant, Subject: subject, Source: "lenny", Chain: chain, Method: http.MethodPost, Route: "POST /v1/sessions", Value: value}
}

// seedIdempotencyRecords files one record under each key in store.
func seedIdempotencyRecords(t *testing.T, store idempotencymw.Store, keys ...idempotency.Key) {
	t.Helper()
	for _, k := range keys {
		rec := idempotency.Record{Key: k, BodyHash: "h", Response: idempotency.Response{StatusCode: 201}, StoredAt: time.Now().UTC()}
		if err := store.Put(context.Background(), rec); err != nil {
			t.Fatalf("seed %+v: %v", k, err)
		}
	}
}

// TestUserErasureDeletesTheUsersIdempotencyRecordsFromTheServedStore runs
// user erasure over the gateway's user-path builders and checks that the
// erased user's records under every bound session are gone from the store
// the HTTP surface serves, that another user's records and another tenant's
// remain, and that the receipt counts the deleted records.
//
// spec: §12.8 (Compliance Interfaces)
func TestUserErasureDeletesTheUsersIdempotencyRecordsFromTheServedStore(t *testing.T) {
	w := inMemoryEraserWiring()
	store := w.idempotencyStore()
	alice := recordKey("acme", "alice", "c1", "k1")
	aliceS1 := recordKey("acme", "alice", "child-1", "child-1")
	bob := recordKey("acme", "bob", "c2", "k1")
	globexAlice := recordKey("globex", "alice", "c3", "k1")
	seedIdempotencyRecords(t, store, alice, aliceS1, bob, globexAlice)

	cfg := erasure.Config{
		Sessions:      func(context.Context, string, string) ([]string, error) { return nil, nil },
		SessionScoped: w.buildSessionScopedErasers(),
		UserScoped:    w.buildUserErasers(nil, nil, credentialpoolstore.NewMemory(), nil),
	}
	if err := erasure.ValidateOrder(cfg); err != nil {
		t.Fatalf("ValidateOrder: %v", err)
	}
	res, err := erasure.New(cfg).DeleteByUser(context.Background(), "acme", "alice")
	if err != nil {
		t.Fatalf("DeleteByUser: %v", err)
	}
	if got := res.Deleted[idempotencyRecordName]; got != 2 {
		t.Errorf("receipt counts %d idempotency records, want 2", got)
	}
	ctx := context.Background()
	for _, gone := range []idempotency.Key{alice, aliceS1} {
		if _, found, _ := store.Get(ctx, gone); found {
			t.Errorf("record %+v survived the erasure", gone)
		}
	}
	for _, kept := range []idempotency.Key{bob, globexAlice} {
		if _, found, _ := store.Get(ctx, kept); !found {
			t.Errorf("record %+v was deleted, want it kept", kept)
		}
	}
}

// TestTenantDeletionDeletesTheTenantsIdempotencyRecords runs the gateway's
// Phase 4 idempotency entry and checks that it deletes the tenant's
// records and leaves another tenant's.
//
// spec: §12.8 (Compliance Interfaces)
func TestTenantDeletionDeletesTheTenantsIdempotencyRecords(t *testing.T) {
	w := inMemoryEraserWiring()
	store := w.idempotencyStore()
	acme := []idempotency.Key{
		recordKey("acme", "alice", "c1", "k1"),
		recordKey("acme", "bob", "child-1", "k1"),
	}
	globex := recordKey("globex", "carol", "c4", "k1")
	seedIdempotencyRecords(t, store, append(acme, globex)...)

	var entry namedTenantEraser
	for _, e := range w.buildTenantErasers(nil, nil, credentialpoolstore.NewMemory(), nil) {
		if e.name == idempotencyRecordName {
			entry = e
		}
	}
	if entry.fn == nil {
		t.Fatalf("Phase 4 has no %s entry with a function", idempotencyRecordName)
	}
	n, err := entry.fn(context.Background(), "acme")
	if err != nil || n != len(acme) {
		t.Fatalf("Phase 4 entry deleted %d (err %v), want %d", n, err, len(acme))
	}
	for _, k := range acme {
		if _, found, _ := store.Get(context.Background(), k); found {
			t.Errorf("record %+v survived tenant deletion", k)
		}
	}
	if _, found, _ := store.Get(context.Background(), globex); !found {
		t.Error("tenant deletion of acme deleted globex's record")
	}
}

// TestTheHTTPSurfaceAndTheErasersShareOneIdempotencyStore checks that the
// store is built once, so the erasers delete from the store the
// middleware and the MCP hook write.
//
// spec: §12.8 (Compliance Interfaces)
func TestTheHTTPSurfaceAndTheErasersShareOneIdempotencyStore(t *testing.T) {
	w := &gatewayWiring{}
	first := w.idempotencyStore()
	if first == nil || w.idempotencyStore() != first {
		t.Fatal("idempotencyStore built a second store")
	}
	if _, ok := first.(*idempotencymw.MemoryStore); !ok {
		t.Errorf("without Postgres the store is %T, want *idempotencymw.MemoryStore", first)
	}
}

// TestEveryReplayAdmissionRouteIsARouteTheGatewayResolves checks that each
// session-creating route, each interaction resolution route, and the
// JSON-RPC POST to /mcp of the assembled client surface resolves, through
// the idempotency middleware's route resolver, to a route that has a replay
// admission hook, so no admission check is keyed by a pattern the gateway
// never produces.
//
// spec: §11.5 (Idempotency)
func TestEveryReplayAdmissionRouteIsARouteTheGatewayResolves(t *testing.T) {
	w, sessionSrv := routeTableWiring(t)
	hooks := idempotencyReplayAdmission(sessionSrv, mcp.NewServer())
	resolve := idempotencymw.RouteOf(w.apiRoutes.Handler(seam.ListenerClient))
	for _, path := range []string{
		"/v1/sessions",
		// The environment-scoped create is keyed in the hooks but no
		// session path reaches it (GWSEAM-I1), so it is not listed here.
		"/v1/sessions/start",
		"/v1/sessions/s1/derive",
		"/v1/sessions/s1/tool-use/c1/approve",
		"/v1/sessions/s1/tool-use/c1/deny",
		"/mcp",
	} {
		route, _ := resolve(httptest.NewRequest(http.MethodPost, path, nil))
		if hooks[route] == nil {
			t.Errorf("POST %s resolves to route %q, which has no replay admission hook", path, route)
		}
	}
	for _, path := range []string{"/v1/sessions/s1/finalize", "/v1/sessions/s1/start", "/v1/sessions/s1/resume"} {
		route, _ := resolve(httptest.NewRequest(http.MethodPost, path, nil))
		if hooks[route] != nil {
			t.Errorf("POST %s resolves to route %q, which has a replay admission hook; its operation runs no check the list names", path, route)
		}
	}
}
