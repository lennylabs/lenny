// SPDX-License-Identifier: MIT

package pipeline_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/api/routetable"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
)

// admission is a GWSEAM-AdmitRouteReplay double: it refuses every replay
// while refuse is set, with 403 USER_INVALIDATED, and records the patterns
// it was asked about.
type admission struct {
	refuse   atomic.Bool
	patterns []string
}

func (a *admission) AdmitRouteReplay(w http.ResponseWriter, _ *http.Request, pattern string) bool {
	a.patterns = append(a.patterns, pattern)
	if a.refuse.Load() {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":"USER_INVALIDATED"}}`))
		return false
	}
	return true
}


// counting returns a handler that answers each call with 200 and a body
// naming the call's ordinal and the path values it saw, and its counter.
func counting() (http.Handler, *atomic.Int64) {
	var calls atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		_, _ = fmt.Fprintf(w, `{"call":%d,"id":%q,"name":%q}`, n, r.PathValue("id"), r.PathValue("name"))
	}), &calls
}

// idempotentPipeline builds a pipeline whose stored routes run the
// idempotency lookup over store, with the replay admission adm, and returns
// it with the handler counter of every route.
func idempotentPipeline(t *testing.T, checks *fakeChecks, store idempotencymw.Store, adm *admission) (*pipeline.Pipeline, *atomic.Int64) {
	t.Helper()
	h, calls := counting()
	table := routetable.New()
	access := map[string]seam.RouteAccess{
		"/v1/sessions":                                    seam.AccessSessionCreate,
		"/v1/environments/{name}/sessions":                seam.AccessSessionCreate,
		"/v1/sessions/{id}/finalize":                      seam.AccessSessionManage,
		"/v1/sessions/{id}/tool-use/{toolCallId}/approve": seam.AccessSessionManage,
	}
	for path, a := range access {
		for _, l := range []seam.Listener{seam.ListenerClient, seam.ListenerForward} {
			if l == seam.ListenerForward && !strings.HasPrefix(path, "/v1/sessions") {
				continue
			}
			if err := table.HandleRoute(seam.Route{Listener: l, Method: http.MethodPost, Pattern: path, Access: a, Handler: h}); err != nil {
				t.Fatalf("HandleRoute %s: %v", path, err)
			}
		}
	}
	p, err := pipeline.New(pipeline.Config{
		Table: table, Sessions: checks, Permissions: checks, DevTenantHeader: true,
		Idempotency: &pipeline.Idempotency{
			Store: store,
			Options: idempotencymw.Options{PrincipalFromRequest: func(r *http.Request) idempotency.Key {
				p, _ := authmw.FromContext(r.Context())
				return idempotency.Key{TenantID: "acme", Subject: p.Subject, Source: "lenny"}
			}},
			Routes:    pipeline.StoredRoutes,
			Admission: adm,
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p, calls
}

// keyed sends a keyed POST to path as subject through h.
func keyed(h http.Handler, path, subject, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(`{}`)))
	req.Header.Set(idempotencymw.HeaderName, key)
	req = req.WithContext(authmw.WithPrincipal(req.Context(), authmw.Principal{Subject: subject, TenantID: "acme"}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// TestAReplayRunsAfterTheRoutesAccessCheck checks that the lookup of a
// stored route runs behind the route's access check: once alice stored a
// finalize response, a replay by a caller the ownership check refuses
// receives the 404 of the check and leaves the record, a replay of a create
// by a caller the permission gate refuses receives its 403, and alice's own
// retry replays the stored response.
//
// spec: §11.5 (Idempotency)
func TestAReplayRunsAfterTheRoutesAccessCheck(t *testing.T) {
	checks := &fakeChecks{sessionErr: map[string]error{}, denied: map[auth.Permission]bool{}}
	store := idempotencymw.NewMemoryStore()
	p, calls := idempotentPipeline(t, checks, store, &admission{})
	h := p.Handler(seam.ListenerClient)

	first := keyed(h, "/v1/sessions/s1/finalize", "alice", "k1")
	if first.Code != http.StatusOK || calls.Load() != 1 {
		t.Fatalf("first finalize: status %d after %d calls", first.Code, calls.Load())
	}
	checks.sessionErr["s1"] = seam.ErrSessionNotFound
	if rr := keyed(h, "/v1/sessions/s1/finalize", "alice", "k1"); rr.Code != http.StatusNotFound {
		t.Errorf("replay refused by the ownership check: status %d, want 404", rr.Code)
	}
	delete(checks.sessionErr, "s1")
	if rr := keyed(h, "/v1/sessions/s1/finalize", "alice", "k1"); rr.Body.String() != first.Body.String() || calls.Load() != 1 {
		t.Errorf("replay after the check admits: %s after %d calls, want the stored %s", rr.Body.String(), calls.Load(), first.Body.String())
	}

	create := keyed(h, "/v1/sessions", "alice", "k2")
	checks.denied[auth.PermManageOwnSessions] = true
	if rr := keyed(h, "/v1/sessions", "alice", "k2"); rr.Code != http.StatusForbidden {
		t.Errorf("create replay without manage_own_sessions: status %d, want 403", rr.Code)
	}
	checks.denied[auth.PermManageOwnSessions] = false
	if rr := keyed(h, "/v1/sessions", "alice", "k2"); rr.Body.String() != create.Body.String() {
		t.Errorf("create replay after the gate admits: %s, want %s", rr.Body.String(), create.Body.String())
	}
}

// TestAReplayRunsTheSessionCoresAdmissionOfItsRoute checks that a replay
// runs GWSEAM-AdmitRouteReplay with the route's pattern, that a refusal
// answers the refusal and leaves the record, so the same key replays once
// the condition clears, and that the first request runs no admission.
//
// spec: §11.5 (Idempotency), GWSEAM-AdmitRouteReplay
func TestAReplayRunsTheSessionCoresAdmissionOfItsRoute(t *testing.T) {
	adm := &admission{}
	p, calls := idempotentPipeline(t, &fakeChecks{}, idempotencymw.NewMemoryStore(), adm)
	h := p.Handler(seam.ListenerClient)
	first := keyed(h, "/v1/sessions/s1/tool-use/c1/approve", "alice", "k1")
	if len(adm.patterns) != 0 {
		t.Fatalf("the first request ran the admission for %v", adm.patterns)
	}
	adm.refuse.Store(true)
	if rr := keyed(h, "/v1/sessions/s1/tool-use/c1/approve", "alice", "k1"); rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "USER_INVALIDATED") {
		t.Errorf("refused replay: status %d body %s, want the admission's refusal", rr.Code, rr.Body.String())
	}
	adm.refuse.Store(false)
	if rr := keyed(h, "/v1/sessions/s1/tool-use/c1/approve", "alice", "k1"); rr.Body.String() != first.Body.String() {
		t.Errorf("admitted replay: %s, want the stored %s", rr.Body.String(), first.Body.String())
	}
	if calls.Load() != 1 || len(adm.patterns) != 2 || adm.patterns[0] != "POST /v1/sessions/{id}/tool-use/{toolCallId}/approve" {
		t.Errorf("handler ran %d times; admission saw %v", calls.Load(), adm.patterns)
	}
}

// TestTheLookupScopesByThePathValuesAndTheForwardListenerClaimsNoKey checks
// that one key on two sessions' finalize, and on two environments' create,
// runs each operation, with the path values the mux populated; and that a
// keyed request on the forward listener runs every time and stores nothing.
//
// spec: §11.5 (Idempotency)
func TestTheLookupScopesByThePathValuesAndTheForwardListenerClaimsNoKey(t *testing.T) {
	store := idempotencymw.NewMemoryStore()
	p, calls := idempotentPipeline(t, &fakeChecks{}, store, &admission{})
	h := p.Handler(seam.ListenerClient)
	a := keyed(h, "/v1/sessions/A/finalize", "alice", "k1")
	b := keyed(h, "/v1/sessions/B/finalize", "alice", "k1")
	envA := keyed(h, "/v1/environments/a/sessions", "alice", "k1")
	envB := keyed(h, "/v1/environments/b/sessions", "alice", "k1")
	if calls.Load() != 4 {
		t.Fatalf("one key on four paths ran %d operations, want 4", calls.Load())
	}
	if !strings.Contains(a.Body.String(), `"id":"A"`) || !strings.Contains(b.Body.String(), `"id":"B"`) ||
		!strings.Contains(envA.Body.String(), `"name":"a"`) || !strings.Contains(envB.Body.String(), `"name":"b"`) {
		t.Errorf("the handlers saw no path values: %s %s %s %s", a.Body, b.Body, envA.Body, envB.Body)
	}

	fwd := p.Handler(seam.ListenerForward)
	keyed(fwd, "/v1/sessions/F/finalize", "alice", "kf")
	keyed(fwd, "/v1/sessions/F/finalize", "alice", "kf")
	if calls.Load() != 6 {
		t.Errorf("forward listener: %d operations after two keyed requests, want 6 in all", calls.Load())
	}
	route := "POST /v1/sessions/{id}/finalize"
	key := idempotency.Key{TenantID: "acme", Subject: "alice", Source: "lenny", Method: http.MethodPost, Route: route, PathParams: map[string]string{"id": "F"}, Value: "kf"}
	if _, found, _ := store.Get(context.Background(), key); found {
		t.Error("the forward listener stored a record")
	}
}

// TestTheOuterMiddlewareAndThePipelineComputeOneScopeDigest checks that
// for each stored route the route resolver of the middleware outside the
// mux, which descends into the pipeline's mux, and the pipeline's own
// lookup file one key under one record scope, so during a rolling upgrade a
// record one claimed is found by the other.
//
// spec: §11.5 (Idempotency)
func TestTheOuterMiddlewareAndThePipelineComputeOneScopeDigest(t *testing.T) {
	store := idempotencymw.NewMemoryStore()
	p, calls := idempotentPipeline(t, &fakeChecks{}, store, &admission{})
	inner := p.Handler(seam.ListenerClient)
	outer := idempotencymw.Wrap(inner, store, idempotencymw.Options{
		PrincipalFromRequest: func(r *http.Request) idempotency.Key {
			p, _ := authmw.FromContext(r.Context())
			return idempotency.Key{TenantID: "acme", Subject: p.Subject, Source: "lenny"}
		},
		Route: idempotencymw.RouteOf(inner.(idempotencymw.MuxUnwrapper).Mux()),
	})
	for _, path := range []string{"/v1/sessions", "/v1/environments/e/sessions", "/v1/sessions/s1/finalize", "/v1/sessions/s1/tool-use/c1/approve"} {
		before := calls.Load()
		first := keyed(inner, path, "bob", "k-"+path)
		if rr := keyed(outer, path, "bob", "k-"+path); rr.Body.String() != first.Body.String() || calls.Load() != before+1 {
			t.Errorf("%s: the outer middleware's retry = %s after %d calls, want the pipeline's stored %s after one", path, rr.Body.String(), calls.Load()-before, first.Body.String())
		}
	}
}

// TestNewRefusesAnIdempotencyLookupWithoutItsStoreOrAdmission checks that
// a pipeline configured with an idempotency lookup and no store or no
// replay admission fails at startup.
//
// spec: GWSEAM-AdmitRouteReplay
func TestNewRefusesAnIdempotencyLookupWithoutItsStoreOrAdmission(t *testing.T) {
	checks := &fakeChecks{}
	var typedNil *admission
	for name, idem := range map[string]*pipeline.Idempotency{
		"no store":            {Admission: &admission{}},
		"no admission":        {Store: idempotencymw.NewMemoryStore()},
		"typed-nil admission": {Store: idempotencymw.NewMemoryStore(), Admission: typedNil},
	} {
		if p, err := pipeline.New(pipeline.Config{Table: routetable.New(), Sessions: checks, Permissions: checks, Idempotency: idem}); err == nil || p != nil {
			t.Errorf("%s: New = %v, %v; want an error", name, p, err)
		}
	}
}
