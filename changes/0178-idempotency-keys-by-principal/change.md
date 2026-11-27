# Idempotency keys scoped by principal

Status: `In progress`, revision 10, 2026-11-27.

## Problem

The gateway keyed each stored idempotent response by tenant and key alone, so a second user of the same tenant who sent the same key with the same body received the first user's stored response. That response can hold the first user's session id and, since change [0173](../archive/2026-11-25-0173-idempotency-stored-credentials/change.md), an upload token that the replay rebuilds from its redaction reference.

Steps 0178.S1 and 0178.S2 landed the scope by tenant, subject, and bound session, and the deletion of a user's records by user erasure. The reviews of open decisions O4 and O8 then found that a scope built from claims a bearer carries leaves bearers that other parties hold inside the user's scope:

- The platform-admin impersonation bearer and the playground bearer carry no `act` claim and no `session_id` claim, so they share the user's records ([APICONV-I3](../../issues/APICONV/APICONV-I3-impersonation-and-playground-bearers-share-the-users-idempotency-scope.md)).
- A token that another caller narrows for the user carries nothing the scope separates ([APICONV-I7](../../issues/APICONV/APICONV-I7-token-narrowed-by-another-caller-shares-the-subjects-idempotency-scope.md)).
- Two delegation tokens that name the same acting party share a scope, including a child whose holder relabels itself as the actor (open decision O6).
- An IdP token keeps its `act` claim through normalization, so an IdP can name an acting party that no Lenny mint wrote ([AUTHN-I2](../../issues/AUTHN/AUTHN-I2-idp-act-claim-survives-normalization.md)).
- The REST key ignores the route, so one key with equal bodies on two routes or two sessions replays one operation's response for the other ([APICONV-I5](../../issues/APICONV/APICONV-I5-rest-idempotency-key-ignores-the-route.md)).
- A replay returns a stored response without the checks the operation runs before it executes ([APICONV-I6](../../issues/APICONV/APICONV-I6-idempotency-replay-skips-the-handler-gates.md)), and the middleware stores refusals whose condition can clear ([APICONV-I8](../../issues/APICONV/APICONV-I8-idempotency-stores-refusals-that-can-clear.md)).
- The playground bearers of the `apiKey` and `dev` modes have no stable identity across re-mints ([PLAY-I5](../../issues/PLAY/PLAY-I5-playground-bearers-have-no-stable-identity-across-re-mints.md)).

The owner settled the remedy as decision 8: a record is scoped by the rotation chain of the bearer, a value that only the bearer's own self-rotation carries forward, with the route, its path parameters, and the effective audience in the scope, a closed list of checks before a replay, and no storage of refusals that can clear.

## Scope

The change covers the idempotency records of the §11.5 critical operations on the REST `Idempotency-Key` path and the MCP `idempotencyKey` path: the store's key and the table, the scope the middleware and the MCP hook resolve, the rotation chain claim that every Lenny mint writes, the source of the principal that the verifier records, the playground chain per mode, the replay admission, and the responses that are not stored. It also covers the deletion of a user's records by user erasure (steps 0178.S1 and 0178.S2).

It leaves out:

- The `lenny-ops` idempotency records of [§25.4](../../spec/25_agent-operability.md#254-the-lenny-ops-service) (`ops_idempotency_keys`, `pkg/ops/opsidem`).
- The effective audience and the operation check of 0138's narrowing ("RO-4" of [0138](../0138-rest-only-client-api/change.md)), which do not exist in the tree. The scope carries an effective audience that is empty for a request that is not narrowed, so step 0138.S2 sets it without changing the record scope's layout, and 0138.S2 adds the operation check to the replay admission as a hook of the idempotency middleware that runs on every route, beside the per-route hooks this change adds.
- The metrics of the middleware, which keep the tenant as their only identity label.

## Terms

| Term | Meaning |
| :-- | :-- |
| Idempotency record | A row of `idempotency_keys`, or an entry of the in-memory store: the scope, the key, the request hash, and the stored response ([§11.5](../../spec/11_policy-and-controls.md#115-idempotency)). |
| Principal | The authenticated caller the auth middleware attaches to the request (`authmw.Principal`): its tenant, its subject, its source, and its rotation chain. |
| Principal source | The verifier path that authenticated the principal: `lenny` (a token the Lenny key set verified), `idp` (a token the upstream IdP's keys verified), `agent` (a platform tool call from a session's pod over `LNK-GWCONTROL`), `service` (a platform service account's token), or `dev` (the development header path). The verifier member that accepted the token sets it. |
| Rotation chain | The value that identifies a bearer and its self-rotations. A Lenny-signed token carries it in its `rch` claim. A self-rotation copies the subject's chain, and every other mint starts a new one. It differs from the `parent_jti` lineage of [§13.3](../../spec/13_security-model.md#133-credential-flow) **Lineage of derived tokens.**: a child and a narrowing are lineage descendants of their parent and start their own chain. |
| Record scope | The values that identify an idempotency record: the tenant, the subject, the principal source and the chain, the method, the mux route pattern, the path parameters, the effective audience, and the key. |
| Scope digest | The SHA-256 digest of the canonical encoding of the record scope without the tenant and the subject. The table keys a row by the tenant, the subject, and the digest. |
| Replay admission | The closed list of checks the gateway runs before it returns a stored response. |

## High-level design

The gateway files each idempotency record under the caller's tenant and subject, and under the rotation chain of the credential that sent the request, the operation's route with its path parameters, and the key. A credential replays a stored response only when it belongs to the chain that stored it: the same token, or a token the holder obtained by rotating it with the same scope and audience. Any other credential of the same user, such as a delegated child, a narrowed token, an impersonation bearer, a playground bearer, or a new login, runs the operation and receives its own response. A key reused on another route or for another session runs that operation. Before a replay, the gateway runs the checks of a closed list again, such as the creating-caller check, so a credential the operation would refuse receives the refusal. Refusals that can clear, such as a quota refusal, are not stored, so a retry after the condition clears runs the operation.

## Requirements

None by identifier. §11.5 is content of the placeholder page APICONV, and §13.3, §10.2, and §27 are numbered sections.

## Current state

As "Problem" states, on `main` at `1e274ac5e`. Steps 0178.S1 and 0178.S2 landed migration 0206, which keys `idempotency_keys` by `(tenant_id, subject, session_id, idempotency_key)`. The branch's earlier build of decision 5 added migration 0207 with the acting-party columns; 0207 never merged, so this revision rewrites it in place.

The auth middleware wraps the idempotency middleware (`cmd/lenny-gateway/httpsurface.go`), so the principal is on the request context when the idempotency middleware and the MCP hook run. The idempotency middleware wraps the client listener's mux, whose session paths the request pipeline's own mux serves (`pkg/gateway/api/pipeline`), so the route pattern of a session route is the pattern of the inner mux.

## Detailed design

### IP-1 The record scope

`idempotency.Key` holds the tenant, the subject, the source, the chain, the method, the route, the path parameters, the effective audience, and the key string. `Validate` refuses an empty tenant, subject, chain, or key. `Digest` returns the SHA-256 digest of the length-prefixed encoding of the source, the chain, the method, the route, the path parameters sorted by name, the audience, and the key. The `Store` methods take an `idempotency.Key`, and the stores key a record by the tenant, the subject, and the digest.

### IP-2 Resolving the scope

`idempotencymw.Options.PrincipalFromRequest` returns the tenant, subject, source, and chain of the request's principal, which `cmd/lenny-gateway` reads from `authmw.FromContext` through GWSEAM-RequestCaller, and `Options.Route` returns the request's mux route pattern and path parameters. The gateway resolves the route from `mux.Handler(r)` and, for a handler that exposes its own mux, such as the request pipeline's handler of the session paths, from that mux, so the pattern keeps every wildcard of the registered route. The path parameters are the values the pattern's wildcards match. The MCP hook resolves the same principal through GWSEAM-RequestCaller and maps a tool call to the method `POST` and the route `mcp:<tool>`, with no path parameters. A keyed request whose principal has no subject is refused with `401 UNAUTHORIZED`, reason `principal_subject_required`, and one whose principal has no chain with `401 UNAUTHORIZED`, reason `principal_chain_required`, before any claim.

### IP-3 The table

Migration 0208 empties `idempotency_keys`, drops `session_id`, adds `scope_digest BYTEA NOT NULL DEFAULT '\x'`, and makes the primary key `(tenant_id, subject, scope_digest)`. The `idempotency_key` column stays as data. The rows are a 24-hour cache and no deployment exists, so the migration discards them. Its down migration restores the key of migration 0206. The tenant guard trigger, the row-level security policy, and the `(tenant_id, stored_at)` index of migration 0082 are unchanged.

### IP-4 The specification

- §11.5 **Mechanism.** states the record scope, the chain of each principal source, the refusal of a key with no subject or no chain, the MCP mapping, the table key, and the retry cost.
- §13.3 defines the rotation chain under the bold label **Rotation chain.** and adds the `rch` row to the claim table.
- §10.2 states that boundary normalization of an IdP token clears `rch` and `act`.
- §27.3.1 states the playground chain per mode.
- §12.8 keeps the deletion of idempotency records by `(tenant_id, subject)`, whatever their scope digest.
- `GWSEAM-RequestCaller` names the chain and its source.

### IP-5 Erasure of a user's records

§12.8 **Storage backends in erasure scope:** has a row for idempotency records in Postgres, whose erased data is the user's records, found by `(tenant_id, subject)` with the subject equal to the erased user's id. The **`DeleteByUser` dependency-ordered deletion sequence** has a step that deletes them, and tenant deletion Phase 4 deletes the tenant's records by `tenant_id`. The Postgres store and `MemoryStore` carry `DeleteByUser(ctx, tenantID, subject)` and `DeleteByTenant(ctx, tenantID)`, which the erasure wiring in `cmd/lenny-gateway` registers under the `IdempotencyStore` name of `pkg/storage/erasure/order.go`. The 24-hour garbage-collection sweep stays. Under decision 8 a record names only its own subject, so erasure deletes every record that holds the erased user's identity.

### IP-6 The rotation chain and the principal source

Every Lenny mint writes the `rch` claim:

- The Token Service decides before it signs whether the exchange is a self-rotation, the decision that sets the claim, the audit `exchange_type` `admin_rotation`, and the revocation of the replaced token. A self-rotation copies the subject's chain, which is the subject's `rch` claim, or its `jti` when the claim is absent. Every other exchange starts a new chain, whose value is the issued token's `jti`.
- The bootstrap admin-credential rotation copies the chain of the token in the `lenny-admin-token` Secret, and the first bootstrap mint starts a new chain.
- An impersonation bearer starts a new chain.
- A playground bearer carries the chain of its mode (IP-7).

`jwt.Claims` carries `rch` as `RotationChain`. The gateway's `--oidc-client-id-claim` flag (`LENNY_OIDC_CLIENT_ID_CLAIM`, Helm `auth.oidc.clientIdClaim`, default unset) names the client claim of decision 11; `jwt.ClientClaimVerifier` wraps each IdP-key member of the bearer verifier and records the configured name on the verified claims, and `ChainOf` reads the named claim from the token's raw payload, never from a typed field that a verifier wrapper rewrites, so the auth middleware and the playground's `apiKey` mint compute one chain. `normalizeUserBearer` clears `rch` and `act`, because a token an IdP signed can carry any payload. The key set and the OIDC verifier report their source, `lenny` and `idp`; `MultiVerifier`, `ClaimChecker`, and `TenantClaimVerifier` report the source of the member or the inner verifier that accepted the token; and the gateway tags the embedded OIDC member of §17.4 as `idp`. `authmw.Principal` gains `Source` and `Chain`:

| Source | Chain |
| :-- | :-- |
| `lenny` | The token's `rch` claim, or its `jti` when the claim is absent. A token with neither has no chain. |
| `idp` | The token's `iss` with the claim that `auth.oidc.clientIdClaim` names, when the setting is set and the token carries that claim (decision 11); else its `iss` with its `azp`; else its `iss` with its `client_id` (RFC 9068); else its `iss` with its `aud` values, sorted. |
| `agent` | The calling session's id, which does not change for the life of the session, so a pod-path call keeps replay across a retry. |
| `service` | `svc:` followed by the service-account username that the resolver authenticated, `system:serviceaccount:<namespace>:<name>` (decision 10). Every token of one account shares the chain, so a retry across the kubelet's token refresh replays. |
| `dev` | The fixed value `dev` (decision 10). Every development request of one subject shares the chain; the path authenticates nothing, so a chain there would separate nothing. |

Nothing infers the source from the principal's `JTI`, `CallerType`, or `SessionID`. `seam.Caller` (GWSEAM-RequestCaller) carries the source and the chain, which `pipeline.Callers` copies from the principal, and drops the acting-party fields of the earlier build.

### IP-7 The playground chain

- `oidc` mode: `/playground/auth/callback` generates a 256-bit random chain with the playground session record and stores it in the record, and every bearer minted against the record carries it. The cookie value is never the chain.
- `apiKey` mode: the bearer's chain is `pg:` followed by the hexadecimal SHA-256 digest of the pasted subject token's chain, computed as the auth middleware computes the chain for the subject's source.
- `dev` mode: each mint starts a new chain, the bearer's `jti`.

### IP-8 The retry cost

A key replays only for a bearer of the chain that stored it. A holder of a Lenny-issued token keeps replay across a refresh only by self-rotation with the subject's full `audience` and the same `scope`. A re-narrowing, a new mint, or a retry after the token's `exp` runs the operation again, and a pending original does not block it, because the retry's scope differs. An IdP-direct client keeps replay across a refresh, because the chain of an IdP token names the issuer and the client rather than the token, and so does a pod-path call. §11.5 and `docs/client-guide/authentication.md` state the cost, and the rotation example of the client guide passes the full `audience`.

### IP-9 Replay admission (step 0178.S4)

Before a replay, the gateway runs a closed list of checks:

- The creating-caller check of §10.2 **Signing topology** runs on the routes and MCP tools that create sessions: `POST /v1/sessions`, `POST /v1/environments/{name}/sessions`, `POST /v1/sessions/start`, `POST /v1/sessions/{id}/derive`, `lenny/create_session`, and `lenny/delegate_task`.
- The §11.4 gate and the Article 18 restriction run where the handler runs them: on the session-creating REST routes and `lenny/create_session`, and on `POST /v1/sessions/{id}/tool-use/{toolCallId}/approve` and `.../deny`.
- The operation check of 0138's narrowing runs for a narrowed request. It does not exist in the tree, and no request is narrowed, so this change adds no hook for it; step 0138.S2 adds it as a hook that runs on every route.

Resource-state, quota, and body-dependent capability checks are not rerun. A refused replay returns the check's refusal, is not stored, and leaves the record in place. A creating-caller refusal at replay writes its `token.exchanged` rejection row with the `exchange_type` `session_mint_replay`. The checks run as a per-route admit hook of the REST middleware keyed by the mux pattern, which the composition root fills from the session core and the platform tools seam, and in the MCP hook through GWSEAM-AdmitToolReplay, which the session core serves to the platform tools seam. A REST `Idempotency-Key` on a `POST /mcp` JSON-RPC call runs the admit hook of the tool the call names.

### IP-10 Refusals that are not stored (step 0178.S4)

The middleware does not store a `403` response whose code is `FORBIDDEN`, `USER_INVALIDATED`, or `ERASURE_IN_PROGRESS`, the refusals of the creating-caller check, the §11.4 gate, and the Article 18 restriction; a response whose code is `OPERATION_NOT_PERMITTED_FOR_RESOURCE`; or a `429` response whose code is `QUOTA_EXCEEDED`. It releases the pending claim, as it does for a `5xx`, so a retry after the condition clears runs the operation. An MCP tool error is not stored already.

## Overlaps with other changes

- **0166 DP-1.** A `session.create` that a runtime calls with an idempotency key under DP-1 is deduplicated by the child row the gateway stores under the parent's session (DPR-9), and files no §11.5 record. A pod-path call to a §11.5 operation, such as `lenny/delegate_task` over `LNK-GWCONTROL` today, files a §11.5 record under the `agent` source and the calling session's chain. The two mechanisms do not read each other's records, so a parent that sends one key through both runs the operation once on each. DP-1 gives `session.send` an `idempotencyKey` as well, which 0166 dedupes by the first send's outcome as a client's send under 0138 R5 is deduped; a pod-path send that reaches the REST message route with the `Idempotency-Key` header files a §11.5 record under the `agent` source and the calling session's chain, and one that passes DP-1's key is deduped by 0166's own record, so the two do not read each other's records either.
- **0138's removal of the MCP `idempotencyKey`.** When 0138 removes the MCP API, the `idempotencyKey` tool argument and the MCP hook leave with it, and the pod-path platform tools lose §11.5 deduplication. A runtime then deduplicates child creation through DP-1's `session.create` key, and a client through the REST `Idempotency-Key`. The `agent` source and its chain stay for any pod-path call that reaches a REST route with the header.
- **0138 R5.** R5's scope lists give way to this record scope: the bound session and the acting party (decisions 3, 5, and 6) are replaced by the chain, the token's `azp` or `client_id` enters through the IdP chain, and R5 keeps its effective audience, for which IP-1 leaves the scope a field, and its operation check, which 0138.S2 adds as a replay admission hook on every route.

## Worked example

`alice` and `bob`, two users of tenant `acme`, each send `POST /v1/sessions` with `Idempotency-Key: k1` and the same body through their own Lenny tokens. `alice`'s token carries `rch: c-a`, so her record is filed under `acme`, `alice`, and the digest of `(lenny, c-a, POST, POST /v1/sessions, {}, "", k1)`; `bob`'s under his own subject and chain, so he creates his own session. `alice` rotates her token with `audience=lenny-gateway` and the same scope, and the new token carries `rch: c-a`; her retry with `k1` replays her stored response. A delegation child minted from `alice`'s token, an impersonation bearer for `alice`, and a playground bearer minted from her token each carry their own chain, so each creates its own session with `k1`. `alice` then sends `POST /v1/sessions/s1/finalize` and `POST /v1/sessions/s2/finalize` with one key and empty bodies, and each runs, because the path parameter differs. An hour later a tenant admin erases `alice`; the erasure job deletes every record under `(acme, alice)` and leaves `bob`'s.

## Limits, and alternatives rejected

- Two IdP tokens of one subject that name the same client, or name none and carry the same audiences, share a scope. §11.5 states the limit. An operator whose identity provider names the client in another claim sets `auth.oidc.clientIdClaim` (decision 11).
- Every token of one platform service account shares a rotation chain, and every development-header request of one subject shares a rotation chain (decision 10).
- A Lenny-token holder that refreshes by anything other than a self-rotation loses replay, and its retry runs the operation again (IP-8).
- Option (b) of decision 1, keeping per-tenant scoping, was not taken. Decisions 3, 5, and 6 gave way to decision 8.
- The simpler alternative of decision 8, deduplicating by subject, route, path parameters, and key, and releasing a stored credential only to the chain that stored it, was not taken.

## Specification and non-specification changes

- `spec/11_policy-and-controls.md`: §11.5, **Mechanism.**, the replay admission, and the responses that are not stored.
- `spec/13_security-model.md`: §13.3, **Rotation chain.** and the `rch` row of the claim table.
- `spec/10_gateway-internals.md`: §10.2, the `user_bearer` normalization, and **Client claim of an identity-provider token.** for `auth.oidc.clientIdClaim` (decision 11).
- `spec/17_deployment-topology.md`: §17.4, the chain of the development header path, and §17.8.1, the `auth.oidc.clientIdClaim` row (decisions 10 and 11).
- `spec/25_agent-operability.md`: §25.4 "Calling the Gateway", the chain of a service account's call (decision 10).
- `spec/27_web-playground.md`: §27.3.1, the playground chain.
- `spec/12_storage-architecture.md`: §12.8, the erasure-scope row and `DeleteByUser` step 17.
- `spec/16_observability.md`: §16.7, the `session_mint_replay` value of `exchange_type` (step 0178.S4).
- `spec/interfaces/gateway-seams.md`: the summary of GWSEAM-RequestCaller, and GWSEAM-AdmitToolReplay, through which the platform tools seam's idempotency hook runs the replay admission the session core owns (step 0178.S4).
- `migrations/`: 0206 (steps 0178.S1 and 0178.S2), and 0208 for the scope digest, which replaces the 0207 of the earlier build because change 0177 took the number 0207 on `main`.
- `pkg/auth/jwt`: the `rch` claim, the source each verifier reports, and the normalization.
- `pkg/auth`: the principal source values.
- `pkg/auth/authmw`: `Principal.Source` and `Principal.Chain`.
- `pkg/tokenservice`, `pkg/gateway/api/admintoken`, `pkg/credential/impersonation`, and `pkg/gateway/playground`: the `rch` claim at each mint.
- `pkg/idempotency`, `pkg/idempotency/idempotencymw`, and `pkg/idempotency/idempotencymw/pgstore`: the scope, its digest, the stores, the route resolution, the admit hook, and the refusals that are not stored.
- `pkg/gateway/platformtools/mcp`: the MCP scope and admit hook.
- `pkg/gateway/seam` and `pkg/gateway/api/pipeline`: the caller's source and chain.
- `pkg/auth/callercheck` and `pkg/gateway/core/session/sessionserver`: the replay checks.
- `cmd/lenny-gateway`: the verifier tags, the resolvers, the admit hooks, and the `--oidc-client-id-claim` flag.
- `charts/lenny` and `pkg/chart/values`: the `auth.oidc.clientIdClaim` value, its schema (generated from `values.AuthOIDC`), and the flag the gateway Deployment renders from it.

## Documentation

- `docs/api/rest.md` (client developer): the idempotency section states the scope by credential chain, route, and path parameters, the chains of an identity-provider token under `auth.oidc.clientIdClaim`, of a platform service account, and of the development header path, the refusals `principal_subject_required` and `principal_chain_required`, the checks a replay runs, and the responses that are not stored.
- `docs/reference/configuration.md` (operator): the `auth.oidc.clientIdClaim` row with its default and fallback, and the OIDC rows named by their chart keys.
- `docs/api/mcp.md` (client developer): the same for `idempotencyKey`.
- `docs/client-guide/authentication.md` (client developer): the retry cost of a refresh, and the rotation example passes the full `audience`.
- `docs/operator-guide/security.md` (operator): the `idempotency_keys` key, migration 0208 and its upgrade window, the erasure of a user's records, the chains of the service-account and development header paths, and `auth.oidc.clientIdClaim` with its default, its effect, and the behavior when a token lacks the claim.
- No reader-facing behavior changes: GWSEAM.

## Tests

- Unit, `pkg/idempotency`: validation refuses an empty chain; the digest separates every scope dimension and is stable under path-parameter order. Cites §11.5 (Idempotency).
- Unit, `pkg/tokenservice`: a self-rotation copies the subject's chain, or its `jti` when the subject has none; a narrowing, a child, and an exchange by another caller start a new chain; the rotation decision precedes the signature. Cites §13.3 (Credential Flow).
- Unit, `pkg/gateway/api/admintoken`, `pkg/credential/impersonation`, and `pkg/gateway/playground`: the bootstrap rotation copies the chain, an impersonation bearer starts one, and the playground chain per mode. Cites §13.3 and §27.3.1.
- Unit, `pkg/auth/jwt` and `pkg/auth/authmw`: normalization clears `rch` and `act`; each verifier and `MultiVerifier` report the source; the principal's chain per source, including an IdP token with `azp`, with `client_id`, and with audiences only, a configured client claim read first, and a configured claim the token lacks falling back to `azp`; a service-account principal's chain is `svc:` and its username, and a development-header principal's chain is `dev`. Cites §10.2 and §11.5.
- Unit, `cmd/lenny-gateway` and the chart: the flag reaches the IdP members of the bearer verifier, and the chart renders `--oidc-client-id-claim` only when the value is set. Cites §10.2.
- Integration, `tests/integration`: two development-header requests with one key replay as one chain, and the development-header integration tests that send `Idempotency-Key` pass. Cites §11.5.
- Unit, `pkg/idempotency/idempotencymw`, `pkg/gateway/platformtools/mcp`, and `cmd/lenny-gateway`: a delegate, siblings, a self-relabelled child, an impersonating admin, a playground bearer, and a token narrowed by another caller each run the operation apart from the user; a self-rotation and an IdP refresh replay; a re-narrowing runs again; one key on two routes or two sessions runs twice; a keyed request with no chain is refused with `401` before any claim; the route resolver reaches the inner mux. Cites §11.5.
- Component, `tests/component/stores` and `tests/component/migrations`: the Postgres store keys rows by tenant, subject, and scope digest, and migration 0208 empties the table, drops `session_id`, keys the table by the digest, and rolls back to the key of 0206. Cites §11.5.
- Contract, `tests/contract/rest_idempotency`: through the auth middleware's bearer path, the cases above that a credential's claims decide; two client applications kept apart by a configured client claim; a service account that replays across a token refresh while another account runs again; and two development-header requests of one subject that replay while another subject runs again. Cites §11.5 and §10.2.
- Unit, `pkg/gateway/playground`: the `apiKey`-mode chain of a pasted identity-provider token reads the configured client claim. Cites §27.3.1 and §10.2.
- Security, `tests/security`: an impersonation bearer, a playground bearer, a delegation child, and a narrowed token that reuse the user's key and body receive none of the user's stored responses, and the user receives none of theirs. Cites §11.5.
- Unit, contract, and security (step 0178.S4): an invalidated, restricted, or refused bearer's replay of a stored create is refused and leaves the record; a refused replay writes the `session_mint_replay` row; a retry after a quota refusal runs; an admitted replay returns the stored response. Cites §11.5.
- Each isolation case has a mutation check: the test fails when the dimension that separates it is removed from the scope.
