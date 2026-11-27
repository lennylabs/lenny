// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net/http"

	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	idempgstore "github.com/lennylabs/lenny/pkg/idempotency/idempotencymw/pgstore"
	"github.com/lennylabs/lenny/pkg/storage/erasure"
)

// idempotencyRecordName is the §12.8 erasure store name of the idempotency
// records on the user-erasure and tenant-deletion paths.
const idempotencyRecordName = "idempotency_records"

// idempotencyRecordStore is the §11.5 idempotency record store the gateway
// wires: the Store the REST middleware and the MCP hook drive, and the
// deletions the §12.8 erasers run. *idempotencymw.MemoryStore and
// *pgstore.Store satisfy it.
type idempotencyRecordStore interface {
	idempotencymw.Store
	DeleteByUser(ctx context.Context, tenantID, subject string) (int, error)
	DeleteByTenant(ctx context.Context, tenantID string) (int, error)
}

// idempotencyStore returns the gateway's one idempotency record store,
// building it on first use: the Postgres store under --postgres-dsn, and
// the in-memory store otherwise. The HTTP surface and the erasure wiring
// are built in different steps, and each reads the store here, so both
// address the same records whichever step runs first.
func (w *gatewayWiring) idempotencyStore() idempotencyRecordStore {
	if w.idempotencyRecords == nil {
		if w.pgPool != nil {
			w.idempotencyRecords = idempgstore.New(w.pgPool)
		} else {
			w.idempotencyRecords = idempotencymw.NewMemoryStore()
		}
	}
	return w.idempotencyRecords
}

// idempotencyUserEraser is the user-erasure entry that deletes the erased
// user's idempotency records, under every bound session, before the
// SessionStore entry.
//
// spec: §12.8 (Compliance Interfaces)
func (w *gatewayWiring) idempotencyUserEraser() erasure.Eraser {
	return erasure.Eraser{Name: idempotencyRecordName, DeleteByUser: w.idempotencyStore().DeleteByUser}
}

// idempotencyTenantEraser is the tenant-deletion Phase 4 entry that
// deletes the tenant's idempotency records.
//
// spec: §12.8 (Compliance Interfaces)
func (w *gatewayWiring) idempotencyTenantEraser() namedTenantEraser {
	return namedTenantEraser{idempotencyRecordName, w.idempotencyStore().DeleteByTenant}
}

// idempotencyPrincipal returns the principal part of the record scope of a
// request that carries an idempotency key: the tenant, the subject, the
// principal source, and the rotation chain of the caller the API front
// resolves from the principal the auth middleware attached
// (GWSEAM-RequestCaller). The REST idempotency middleware reads the scope
// through it, and the MCP idempotency hook through the same
// pipeline.Callers, so a key sent over either path is filed under one
// principal. The middleware adds the method, the route, and the path
// parameters. A request with no principal resolves to an empty scope, which
// both paths refuse.
//
// spec: §11.5 (Idempotency)
func idempotencyPrincipal(r *http.Request) idempotency.Key {
	c, ok := pipeline.Callers{}.RequestCaller(r.Context())
	if !ok {
		return idempotency.Key{}
	}
	return idempotency.Key{TenantID: c.TenantID, Subject: c.Subject, Source: c.Source, Chain: c.Chain}
}

// idempotencyReplayAdmission returns the replay admission hooks of the REST
// idempotency middleware, keyed by the route pattern its Route resolver
// returns: the session-creating routes run the session core's creating
// replay checks, the interaction resolution routes its user checks, and a
// JSON-RPC POST to /mcp the replay admission of the tool it calls. Every
// other route replays without a check.
//
// spec: §11.5 (Idempotency)
func idempotencyReplayAdmission(sessions *sessionserver.Server, mcpSrv *mcp.Server) map[string]idempotencymw.AdmitFunc {
	hooks := map[string]idempotencymw.AdmitFunc{}
	for _, route := range []string{
		"POST /v1/sessions",
		"POST /v1/environments/{name}/sessions",
		"POST /v1/sessions/start",
		"POST /v1/sessions/{id}/derive",
	} {
		hooks[route] = sessions.AdmitCreateReplay
	}
	for _, route := range []string{
		"POST /v1/sessions/{id}/tool-use/{toolCallId}/approve",
		"POST /v1/sessions/{id}/tool-use/{toolCallId}/deny",
	} {
		hooks[route] = sessions.AdmitInteractionReplay
	}
	// The MCP adapter is mounted at the exact path, and its server routes
	// POST /mcp itself; both patterns name the JSON-RPC endpoint.
	for _, route := range []string{"/mcp", "POST /mcp"} {
		hooks[route] = mcpSrv.AdmitJSONRPCReplay
	}
	return hooks
}

// mcpReplayAdmission adapts the session core's tool replay admission to
// the MCP idempotency hook.
//
// spec: §11.5 (Idempotency)
func mcpReplayAdmission(sessions *sessionserver.Server) func(context.Context, string) *mcp.ToolError {
	return func(ctx context.Context, tool string) *mcp.ToolError {
		ref := sessions.AdmitToolReplay(ctx, tool)
		if ref == nil {
			return nil
		}
		return mcp.NewToolError(ref.Code, ref.Message, ref.Details)
	}
}
