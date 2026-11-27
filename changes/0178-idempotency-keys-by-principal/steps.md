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

### 0178.S3 The idempotency scope by subject, source, session, and route
- status: Building
- lanes: [specification, code, documentation]
- depends-on: [0178.S1, 0182.S1]
- closes: [APICONV-I2, APICONV-I3, APICONV-I5, APICONV-I7, APICONV-I12, AUTHN-I2, PLAY-I5]

Revision 11 reworks the branch's build of decisions 8, 10, and 11 to the record scope of IP-1, IP-2, IP-3, and IP-4, as IP-9 in `change.md` lists. The rework waits on open decisions O13, O14, O16, and O17; until the owner answers, the branch keeps the build of decisions 8, 10, and 11 and does not merge. The step merges to `main` only with or after step 0182.S1 ("Ordering" in `change.md`).

First the specification, as IP-5 states: §11.5 **Mechanism.** states the scope by subject, source, session dimension, route, path parameters, effective audience, and key, the attribution columns, and that the effective audience protects no credential of a subject from another, and drops **Retry across a credential refresh.**; §16.1 lists `lenny_idempotency_replay_other_credential_total`; `GWSEAM-RequestCaller` names the source and the session dimension; and the branch's edits of §13.3, §10.2, §17.4, §17.8.1, §25.4, and §27.3.1 for the rotation chain and the client claim are reverted, while §10.2 keeps the clearing of `act`. Then the code, mostly by deletion: the `rch` claim and its mint sites, `jwt.ChainOf`, the client-claim verifier, `authmw.Principal.Chain`, the flag `--oidc-client-id-claim`, the chart value `auth.oidc.clientIdClaim` and its schema, and `principal_chain_required` are removed with their tests; the session dimension is filled from the calling session of an `agent` call and from `Principal.SessionID` otherwise; migration 0208 gains `stored_by_jti` and `stored_by_client` in place; the stores write them, and the middleware and the MCP hook count a replay by another `jti`. The tests: a retry after any refresh replays; a delegation child with a session id and the pod's own call under that session file apart; one key on two routes or two sessions runs twice; the attribution and the metric, at the unit, component, contract, and security tiers, each isolation case with its mutation check. Then `docs/api/rest.md`, `docs/api/mcp.md`, `docs/client-guide/authentication.md`, `docs/operator-guide/security.md`, `docs/reference/configuration.md`, and `docs/reference/metrics.md`, as "Documentation" in `change.md` lists. APICONV-I3, APICONV-I7, and PLAY-I5 close because no stored response carries a credential once 0182.S1 has landed, APICONV-I12 closes as obsolete under O17 (a), and APICONV-I2, APICONV-I5, and AUTHN-I2 close as fixed.

### 0178.S4 Replay admission by the route's authorization checks, the stored routes, and the refusals not stored
- status: Building
- lanes: [specification, code, documentation]
- depends-on: [0178.S3]
- closes: [APICONV-I6, APICONV-I8, APICONV-I13, APICONV-I14]

IP-7 and IP-8 in `change.md`, which wait on open decision O19. §11.5 states the authorization checks a replay runs, the checks it does not run again (state, quota, body, and headers, so a finalize replay does not check the upload secret), the stored routes with the `/mcp` allow-list, and the responses that are not stored. Then the idempotency lookup of the pipeline's session routes moves inside `pkg/gateway/api/pipeline` after `guard`, with the middleware outside the mux no longer looking those routes up; the creating-caller check stays as a per-route admit hook of the session-creating routes and in the MCP hook through GWSEAM-AdmitToolReplay; the §11.4 gate and the Article 18 restriction run before every replay; the MCP hook and the JSON-RPC path of the middleware store only `lenny/create_session` and `lenny/delegate_task`; a static test fails on a credential field in a stored response type; and the middleware stores no `401`, no upload-token refusal, and none of the refusals of decision 8 that can clear. The tests: a replay on a session route by a caller whom the permission gate or the ownership check refuses receives the refusal and leaves the record; an invalidated or restricted bearer's replay of finalize, start, or resume is refused; a keyed call to a tool outside the allow-list stores nothing; a `401` provoked with a predicted key is not stored; a retry after a quota refusal runs; and an admitted replay returns the stored response, at the unit, contract, and security tiers. Then the replay and storage text of `docs/api/rest.md`, `docs/api/mcp.md`, and `docs/operator-guide/security.md`. The branch's build of decision 8's closed list, the refusals not stored, and GWSEAM-AdmitToolReplay is kept and extended.

### 0178.S5 Self-rotation in the client SDK and CLI
- status: Planned
- lanes: [code, documentation]
- depends-on: [0178.S3]
- closes: []

Decision 9, which open decision O15 asks the owner to withdraw. Under O15 (a), the recommendation, the step is cancelled, because a retry replays after any refresh once the scope names no rotation chain. Under O15 (b), the step is built as decision 9 states: the Go SDK's token source (`sdks/client/go/lenny/auth.go`), every other client SDK under `sdks/`, and the CLI refresh a Lenny-issued token by self-rotation, an exchange of the token for itself with its full `audience` and `scope`, with tests that a refresh issues a token of the same lineage and that a refresh after `exp` or at the lineage depth limit fails with the error the client reports, and `docs/client-guide/authentication.md` states the refresh and its limits: before `exp` only, at most `auth.tokenLineageMaxDepth` links (TOKX-I26), and the revocation of the replaced token.
