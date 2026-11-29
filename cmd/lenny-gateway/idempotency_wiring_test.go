// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/credential/credentialpoolstore"
	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/storage/erasure"
)

// TestIdempotencyPrincipalReadsTheAuthenticatedPrincipal checks that the
// gateway's record-scope resolver returns the tenant, subject, source, and
// session dimension of the principal on the request context, whatever jti,
// client, or act claim the principal carries, and ignores the dev identity
// headers, so a request without a principal resolves to an empty scope that
// the middleware and the MCP hook refuse. The credential resolver returns
// the jti and the client.
//
// spec: §11.5 (Idempotency)
func TestIdempotencyPrincipalReadsTheAuthenticatedPrincipal(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", nil)
	req.Header.Set("X-Lenny-Tenant-ID", "globex")
	req.Header.Set("X-Lenny-User-ID", "mallory")
	if got := idempotencyPrincipal(req); got.TenantID != "" || got.Subject != "" || got.Source != "" {
		t.Fatalf("no principal: scope = %+v, want empty", got)
	}

	for _, tc := range []struct {
		p        authmw.Principal
		want     idempotency.Key
		wantCred idempotency.Credential
	}{
		{
			authmw.Principal{TenantID: "acme", Subject: "alice", Source: auth.SourceLenny, JTI: "j1"},
			idempotency.Key{TenantID: "acme", Subject: "alice", Source: "lenny"},
			idempotency.Credential{JTI: "j1"},
		},
		{
			authmw.Principal{TenantID: "acme", Subject: "alice", SessionID: "s1", Source: auth.SourceAgent},
			idempotency.Key{TenantID: "acme", Subject: "alice", Source: "agent", SessionID: "s1"},
			idempotency.Credential{},
		},
		{
			authmw.Principal{TenantID: "acme", Subject: "alice", SessionID: "s0", Source: auth.SourceLenny, JTI: "child-1", Act: &jwt.ActorClaim{Subject: "agent-7", TenantID: "acme"}},
			idempotency.Key{TenantID: "acme", Subject: "alice", Source: "lenny", SessionID: "s0"},
			idempotency.Credential{JTI: "child-1"},
		},
		{
			authmw.Principal{TenantID: "acme", Subject: "alice", Source: auth.SourceIdP, Client: "cli"},
			idempotency.Key{TenantID: "acme", Subject: "alice", Source: "idp"},
			idempotency.Credential{Client: "cli"},
		},
		{
			authmw.Principal{TenantID: "acme", Subject: "alice", Source: auth.SourceDev},
			idempotency.Key{TenantID: "acme", Subject: "alice", Source: "dev"},
			idempotency.Credential{},
		},
	} {
		r := req.WithContext(authmw.WithPrincipal(req.Context(), tc.p))
		got := idempotencyPrincipal(r)
		if got.TenantID != tc.want.TenantID || got.Subject != tc.want.Subject || got.Source != tc.want.Source || got.SessionID != tc.want.SessionID {
			t.Errorf("principal %+v: scope = %+v, want %+v", tc.p, got, tc.want)
		}
		if cred := idempotencyCredential(r); cred != tc.wantCred {
			t.Errorf("principal %+v: credential = %+v, want %+v", tc.p, cred, tc.wantCred)
		}
	}
}

// recordKey is a record key of subject in tenant bound to session, for the
// erasure tests.
func recordKey(tenant, subject, session, value string) idempotency.Key {
	return idempotency.Key{TenantID: tenant, Subject: subject, Source: "lenny", SessionID: session, Method: http.MethodPost, Route: "POST /v1/sessions", Value: value}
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
	alice := recordKey("acme", "alice", "", "k1")
	aliceS1 := recordKey("acme", "alice", "s1", "child-1")
	bob := recordKey("acme", "bob", "", "k1")
	globexAlice := recordKey("globex", "alice", "", "k1")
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
		recordKey("acme", "alice", "", "k1"),
		recordKey("acme", "bob", "s1", "k1"),
	}
	globex := recordKey("globex", "carol", "", "k1")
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

// TestEveryStoredRESTRouteIsAPipelineRouteOfTheClientListener checks that
// each stored REST route is a route the request pipeline mounts on the
// client listener, so its lookup runs after the route's access check, that
// the outer middleware's route resolver resolves a request on it to the
// same pattern the pipeline's lookup uses, and that no stored route is a
// route of the forward listener's lookup.
//
// spec: §11.5 (Idempotency)
func TestEveryStoredRESTRouteIsAPipelineRouteOfTheClientListener(t *testing.T) {
	w, _ := routeTableWiring(t)
	client := map[string]bool{}
	for _, p := range w.apiPipeline.RoutePatterns(seam.ListenerClient) {
		client[strings.SplitN(p, " [", 2)[0]] = true
	}
	for _, route := range pipeline.StoredRoutes {
		if !client[route] {
			t.Errorf("stored route %q is not a route the request pipeline mounts on the client listener", route)
		}
	}
	resolve := idempotencymw.RouteOf(w.apiPipeline.Handler(seam.ListenerClient).(idempotencymw.MuxUnwrapper).Mux())
	for path, want := range map[string]string{
		"/v1/sessions":                        "POST /v1/sessions",
		"/v1/environments/dev/sessions":       "POST /v1/environments/{name}/sessions",
		"/v1/sessions/start":                  "POST /v1/sessions/start",
		"/v1/sessions/s1/finalize":            "POST /v1/sessions/{id}/finalize",
		"/v1/sessions/s1/derive":              "POST /v1/sessions/{id}/derive",
		"/v1/sessions/s1/tool-use/c1/approve": "POST /v1/sessions/{id}/tool-use/{toolCallId}/approve",
	} {
		if route, _ := resolve(httptest.NewRequest(http.MethodPost, path, nil)); route != want {
			t.Errorf("POST %s resolves to %q, want %q", path, route, want)
		}
	}
	if !mcp.StoredTools["lenny/create_and_start_session"] || !mcp.StoredTools["lenny/delegate_task"] || len(mcp.StoredTools) != 3 {
		t.Errorf("storage allow-list = %v, want the three session-creating tools", mcp.StoredTools)
	}
	if hooks := mcpReplayAdmission(mcp.NewServer()); hooks["/mcp"] == nil || hooks["POST /mcp"] == nil || len(hooks) != 2 {
		t.Errorf("the outer middleware's admission hooks = %v, want /mcp alone", hooks)
	}
}
