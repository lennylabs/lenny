// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net/http"

	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	idempgstore "github.com/lennylabs/lenny/pkg/idempotency/idempotencymw/pgstore"
	"github.com/lennylabs/lenny/pkg/storage/erasure"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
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

// idempotencyRequestStore returns the store the REST idempotency lookup and
// the MCP idempotency hook drive: the gateway's idempotency record store
// behind the upload-token redactor over the signing-key ring, so a stored
// response holds no uploadToken on either path.
//
// spec: §11.5 (Idempotency)
func (w *gatewayWiring) idempotencyRequestStore() idempotencymw.Store {
	return idempotencymw.WithCredentials(w.idempotencyStore(), uploadtoken.NewRedactor(w.uploadKeys))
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
// principal source, and the session dimension of the caller the API front
// resolves from the principal the auth middleware attached
// (GWSEAM-RequestCaller). The session dimension is the caller's session: the
// calling session of an agent call, and the session_id claim of any other
// bearer. The REST idempotency lookup reads the scope through it, and the
// MCP idempotency hook through the same pipeline.Callers, so a key sent over
// either path is filed under one principal. The lookup adds the method, the
// route, and the path parameters. A request with no principal resolves to an
// empty scope, which both paths refuse.
//
// spec: §11.5 (Idempotency)
func idempotencyPrincipal(r *http.Request) idempotency.Key {
	c, ok := pipeline.Callers{}.RequestCaller(r.Context())
	if !ok {
		return idempotency.Key{}
	}
	return idempotency.Key{TenantID: c.TenantID, Subject: c.Subject, Source: c.Source, SessionID: c.SessionID}
}

// idempotencyCredential returns the credential of a keyed request's caller,
// its jti and the client of an identity-provider token, which a stored
// record names and a replay compares.
//
// spec: §11.5 (Idempotency)
func idempotencyCredential(r *http.Request) idempotency.Credential {
	c, _ := pipeline.Callers{}.RequestCaller(r.Context())
	return idempotency.Credential{JTI: c.JTI, Client: c.Client}
}

// mcpReplayAdmission returns the replay admission hook of a JSON-RPC POST to
// /mcp that carries the REST Idempotency-Key header, keyed by the route
// patterns the outer middleware's route resolver returns: the MCP adapter
// is mounted at the exact path, and its server routes POST /mcp itself, so
// both patterns name the JSON-RPC endpoint.
//
// spec: §11.5 (Idempotency)
func mcpReplayAdmission(mcpSrv *mcp.Server) map[string]idempotencymw.AdmitFunc {
	return map[string]idempotencymw.AdmitFunc{
		"/mcp":      mcpSrv.AdmitJSONRPCReplay,
		"POST /mcp": mcpSrv.AdmitJSONRPCReplay,
	}
}
