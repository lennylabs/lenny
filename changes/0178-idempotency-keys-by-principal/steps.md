# Steps: 0178 Idempotency keys scoped by principal

## Validation owed

None.

## Steps

### 0178.S1 Records scoped by principal
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [APICONV-I1]

No open decision touches the step. §11.5 **Mechanism.**, as IP-4 in `change.md` states (decisions 1 and 3). Then the subject and the session id in `idempotency.Key` and the store interface (IP-1), the resolver for the REST middleware and the MCP hook (IP-2), the migration of `idempotency_keys` (IP-3), and the unit, component, contract, load_local, and security tests. Then the idempotency sections of `docs/api/rest.md` and `docs/api/mcp.md`. The step closes [APICONV-I1](../../issues/closed/APICONV/APICONV-I1-idempotency-key-scoped-per-tenant-only.md), which 0138.S1 closed before this change took it over.

### 0178.S2 User erasure deletes the user's idempotency records
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0178.S1]
- closes: [ERASE-I2]

§12.8 **Storage backends in erasure scope:** gains idempotency records, deleted by `(tenant_id, subject)`, and the **`DeleteByUser` dependency-ordered deletion sequence** and tenant deletion Phase 4 gain their steps, as IP-5 in `change.md` states (decision 2). Then `DeleteByUser` on the idempotency stores, the new store name in `pkg/storage/erasure/order.go`, the user eraser and the tenant eraser in the erasure wiring of `cmd/lenny-gateway`, and the tests: unit tests of the stores and the erasure orders, an integration test with a real erasure, and the erasure completeness check `TestErasureDeletesTheUsersRowsInEveryWiredStore_spec_12_8` extended to the new store. Then the GDPR erasure section of `docs/operator-guide/security.md`. The step depends on 0178.S1, because a record names no user until 0178.S1 adds the subject. It closes [ERASE-I2](../../issues/closed/ERASE/ERASE-I2-user-erasure-leaves-idempotency-records.md).

### 0178.S3 The idempotency scope by rotation chain
- status: Building
- lanes: [specification, code, documentation]
- depends-on: [0178.S1]
- closes: [APICONV-I2, APICONV-I3, APICONV-I5, APICONV-I7, APICONV-I12, AUTHN-I2, PLAY-I5]

Decision 8, except replay admission and the refusals that are not stored, which 0178.S4 builds, with decisions 10 and 11: the chains `svc:<service-account username>` and `dev` of the service identity and the development header path, and the operator setting `auth.oidc.clientIdClaim`, which names the client claim of an identity-provider token ahead of `azp` and `client_id` ([APICONV-I12](../../issues/APICONV/APICONV-I12-idp-tokens-without-azp-or-client-id-share-a-chain-across-clients.md)), with unit, contract, integration, and chart tests of both decisions. The branch first built decision 5's acting party with migration 0207; this step reworks it. First the specification: §11.5 **Mechanism.** states the scope by rotation chain, its values per source, and the retry cost; §13.3 defines the rotation chain under its own bold label and the `rch` claim; §10.2 states that boundary normalization clears `rch` and `act`; §27 states the playground chain per mode; §12.8 keeps the deletion of idempotency records by `(tenant_id, subject)`; and `GWSEAM-RequestCaller` names the chain and its source. Then the `rch` claim at every Lenny mint, with the self-rotation decision before signing in the Token Service and the bootstrap rotation copying the chain; the source tag on `authmw.Principal` and the member `MultiVerifier` reports; `normalizeUserBearer` clearing `rch` and `act`; the playground chain per mode; the scope in `idempotency.Key`, the REST middleware (the mux route pattern and path parameters) and the MCP hook (`POST`, `mcp:<tool>`); a store keyed by `tenant_id`, `subject`, and the digest of the scope tuple, with one migration, 0208, in place of the earlier build's 0207; and the refusal of a keyed request with no chain. The tests keep a delegate, siblings, a self-relabelled child, an impersonating admin, a playground bearer, and a token narrowed by another caller apart from the user, replay across a self-rotation and across an IdP refresh, execute again after a re-narrowing, and keep one key on two routes or two sessions apart, at the unit, component, contract, and security tiers. Then `docs/api/rest.md`, `docs/api/mcp.md`, `docs/client-guide/authentication.md` (the rotation example passes the full `audience`), and `docs/operator-guide/security.md`.

### 0178.S4 Replay admission and refusals that are not stored
- status: Building
- lanes: [specification, code, documentation]
- depends-on: [0178.S3]
- closes: [APICONV-I6, APICONV-I8]

Decision 8, replay admission and the refusals that are not stored. §11.5 states the closed list of checks a replay runs and the responses that are not stored. Then a per-route admit hook keyed by the mux pattern, and the MCP hook, run the creating-caller check on the session-creating routes and tools, the §11.4 gate and the Article 18 restriction where the handler runs them, and R5's operation check for a narrowed request; a refused replay is not stored and leaves the record in place, and a creating-caller refusal at replay writes an audit row with its own `exchange_type`; and the gate's `403` refusals, `OPERATION_NOT_PERMITTED_FOR_RESOURCE`, and `429 QUOTA_EXCEEDED` are not stored. The tests: an invalidated, restricted, or refused bearer's replay of a stored create is refused, a retry after quota recovers runs, and a replay that is admitted still returns the stored response, at the unit, contract, and security tiers.

### 0178.S5 Self-rotation in the client SDK and CLI
- status: Planned
- lanes: [code, documentation]
- depends-on: [0178.S3]
- closes: []

Decision 9. The Go SDK's token source (`sdks/client/go/lenny/auth.go`), every other client SDK under `sdks/`, and the CLI refresh a Lenny-issued token by self-rotation, an exchange of the token for itself with its full `audience` and `scope`, so a retry keeps its rotation chain and replays its stored result. The tests: a refresh issues a token of the same chain, a retry after a refresh replays the stored response, and a refresh after `exp` or at the lineage depth limit fails with the error the client reports. Then `docs/client-guide/authentication.md` states the refresh and its limits: before `exp` only, at most `auth.tokenLineageMaxDepth` links (TOKX-I26), and the revocation of the replaced token, so a token shared between processes cannot be rotated by one of them alone.
