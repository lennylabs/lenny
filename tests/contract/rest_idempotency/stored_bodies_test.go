// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcptools"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
	"github.com/lennylabs/lenny/tests/testinfra/storedcredential"
)

// recordingStore is an idempotency store that records every record put
// into it.
type recordingStore struct {
	*idempotencymw.MemoryStore
	mu   sync.Mutex
	puts []idempotency.Record
}

func (s *recordingStore) Put(ctx context.Context, rec idempotency.Record) error {
	s.mu.Lock()
	s.puts = append(s.puts, rec)
	s.mu.Unlock()
	return s.MemoryStore.Put(ctx, rec)
}

func (s *recordingStore) records() []idempotency.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]idempotency.Record(nil), s.puts...)
}

// spec: §11.5 (Idempotency)
// diagnosis: a stored response of a stored REST route or of a tool of the
// /mcp storage allow-list held a JSON key that names a credential, or a
// keyed call of a tool outside the allow-list, or a keyed tools/list, was
// stored. A handler whose response carries a credential calls
// idempotencymw.DoNotStoreCredential and its route leaves the stored
// routes; the MCP hook and the JSON-RPC path store only the tools of
// mcp.StoredTools.
func TestNoStoredBodyHoldsACredentialKeyAndOnlyTheAllowListIsStored(t *testing.T) {
	sessions := memstore.New()
	srv := sessionserver.New(sessions, sessionserver.Options{DevTenantHeader: true})
	store := &recordingStore{MemoryStore: idempotencymw.NewMemoryStore()}
	ts, _ := pipelineSurface(t, srv, store, authmw.Options{AllowDevHeaders: true})
	keyedPost := func(path, key string, body any) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(mustJSON(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Lenny-Tenant-ID", "default")
		req.Header.Set("X-Lenny-User-ID", ownerprincipal.Alice)
		req.Header.Set(idempotencymw.HeaderName, key)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	_, digest := uploadtokentest.NewSecret()
	created := keyedPost("/v1/sessions", "create", map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest})
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("create: %v", created)
	}
	_, envDigest := uploadtokentest.NewSecret()
	keyedPost("/v1/environments/dev/sessions", "env-create", map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": envDigest})
	keyedPost("/v1/sessions/start", "create-and-start", map[string]any{"runtimeRef": "claude-code"})
	for _, route := range []string{"finalize", "start", "resume", "derive", "tool-use/c1/approve", "tool-use/c1/deny"} {
		keyedPost("/v1/sessions/"+id+"/"+route, "k-"+route, map[string]any{})
	}

	mcpSrv := mcp.NewServer()
	mcptools.Register(mcpSrv, mcptools.Deps{
		Callers: pipeline.Callers{}, DevTenantFallback: true, Store: sessions,
		SessionCreator: srv.ToolsSeam(), SessionService: srv.ToolsSeam(), SessionAccess: srv.ToolsSeam(),
	})
	mcpSrv.SetIdempotency(mcp.IdempotencyConfig{Store: store, Callers: pipeline.Callers{}, Tools: mcp.StoredTools, Admission: srv})
	// The MCP hook reads the caller's tenant from the principal, so the
	// principal names the tenant the REST calls used.
	mcpTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := authmw.Principal{Subject: ownerprincipal.Alice, TenantID: "default", Source: auth.SourceLenny}
		mcpSrv.Handler().ServeHTTP(w, r.WithContext(authmw.WithPrincipal(r.Context(), p)))
	}))
	t.Cleanup(mcpTS.Close)
	call := func(tool string, args map[string]any) {
		t.Helper()
		body := mustJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		req, _ := http.NewRequest(http.MethodPost, mcpTS.URL+"/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Lenny-Tenant-ID", "default")
		resp, err := mcpTS.Client().Do(req)
		if err != nil {
			t.Fatalf("tools/call %s: %v", tool, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Logf("%s: %s", tool, raw)
	}
	call("lenny/create_session", map[string]any{"runtimeRef": "claude-code", "idempotencyKey": "mcp-create"})
	call("lenny/create_and_start_session", map[string]any{"runtimeRef": "claude-code", "idempotencyKey": "mcp-cas"})
	call("lenny/delegate_task", map[string]any{"parentSessionId": id, "target": "claude-code", "idempotencyKey": "mcp-delegate"})
	before := len(store.records())
	call("lenny/get_session_status", map[string]any{"sessionId": id, "idempotencyKey": "mcp-read"})
	if got := len(store.records()); got != before {
		t.Errorf("a keyed call of a tool outside the allow-list stored %d records", got-before)
	}

	recs := store.records()
	if len(recs) == 0 {
		t.Fatal("no response was stored")
	}
	routes := map[string]bool{}
	for _, rec := range recs {
		routes[rec.Key.Route] = true
		if keys := storedcredential.CredentialKeys(rec.Response.Body); len(keys) > 0 {
			t.Errorf("the stored response of %s holds credential keys %v: %s", rec.Key.Route, keys, rec.Response.Body)
		}
	}
	for _, want := range []string{"POST /v1/sessions", "mcp:lenny/create_session"} {
		if !routes[want] {
			t.Errorf("no record of %s was stored, so its body was not checked (stored: %v)", want, routes)
		}
	}
}

// spec: §11.5 (Idempotency)
// diagnosis: a JSON-RPC POST to /mcp that carries the REST Idempotency-Key
// header stored a tools/list result or the result of a tool outside the
// storage allow-list. The outer middleware's Options.Stored is
// mcp.Server.StoresJSONRPC.
func TestTheJSONRPCPathStoresOnlyTheToolsCallOfTheAllowList(t *testing.T) {
	mcpSrv := mcp.NewServer()
	mcpSrv.RegisterTool(mcp.Tool{Name: "lenny/get_session_status", InputSchema: json.RawMessage(`{}`)},
		func(context.Context, json.RawMessage) (mcp.ToolResult, error) {
			return mcp.ToolResult{Content: []mcp.ToolContent{{Type: "text", Text: `{"state":"running"}`}}}, nil
		})
	mcpSrv.SetIdempotency(mcp.IdempotencyConfig{Store: idempotencymw.NewMemoryStore(), Tools: mcp.StoredTools})
	store := &recordingStore{MemoryStore: idempotencymw.NewMemoryStore()}
	h := ownerprincipal.Wrap(idempotencymw.Wrap(mcpSrv.Handler(), store, idempotencymw.Options{
		PrincipalFromRequest: ownerprincipal.Scope, Stored: mcpSrv.StoresJSONRPC, AllowedPaths: []string{"/mcp"},
	}), ownerprincipal.Alice)
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"lenny/get_session_status","arguments":{}}}`,
	} {
		for i := 0; i < 2; i++ {
			req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(body)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Lenny-Tenant-ID", "acme")
			req.Header.Set(idempotencymw.HeaderName, "k1")
			h.ServeHTTP(httptest.NewRecorder(), req)
		}
	}
	if n := len(store.records()); n != 0 {
		t.Errorf("the JSON-RPC path stored %d records, want none", n)
	}
}
