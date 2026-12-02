# Move the web playground out of Lenny

Status: `Draft`, revision 2, 2026-12-01. Program: [v1](../programs/v1.md), proposed.

## Problem

The web playground of [§27](../../spec/27_web-playground.md) is a browser client of the client API. Most of what it adds to Lenny is a second authentication system inside the gateway, written for one client: a browser login with a server-side session record in Redis and a cookie, a token mint at `POST /v1/playground/token` that issues its own token type (`session_capability`) carrying its own claim (`origin: "playground"`), a scope ceiling with an intersection rule, a revocation store with a pub/sub fan-out and a 500 ms propagation target, session caps keyed on the claim, and refusals in the Token Service, token exchange, and `lenny-ops` that exist to contain that bearer. Review 4 of "Reviews before sequencing" in [`changes/programs/v1.md`](../programs/v1.md), copied to [`evidence/review-4-playground.md`](evidence/review-4-playground.md), inventoried it: about 12,100 lines in files that exist for the playground, 24 files under `spec/`, 25 documentation pages, the formal models of the token rules, the open PLAY issues and F-27 findings, and 45 open T-27 test findings, 13 of them High.

`.claude/rules/design-principles.md` ("Keep the core small") prefers an integration outside Lenny's core, reached through small protocol-neutral hooks, and the owner moved the client protocol adapters to their own repositories on 2026-11-14 ([`0138-rest-only-client-api`](../0138-rest-only-client-api/change.md)). Several unbuilt steps would add more playground code before it could be removed: 0149.S6 and 0149.S7 build a per-tenant playground login, cookie, chooser, and mint, and 0138.S4 rewrites the playground's UI.

The review recommends removing the playground from Lenny and making it a separate first-party repository. Under the recommended timing, v1 ships no browser UI and the repository has no owner until a later program takes it up, so in v1 the recommendation removes the playground and records the repository as a backlog item. The owner's direction of 2026-12-01, quoted in `review-history.md`, is to draft this change and review it adversarially before any other change is edited. Every question of the review stays open in `decisions.md`, with the questions the reviews of this draft raised, and the design is written on the recommended options.

## Scope

The change covers:

- The removal of the web playground from the specification, the gateway, the chart, the preflight checks, and the documentation, with every mechanism that exists only for it ("WP-1"; O1 and O2).
- What stays in Lenny for browser clients and who owns it: the shared browser login of [`0149-tenant-scoping-identity`](../0149-tenant-scoping-identity/change.md) TS-6, a statement in §15.1 on browser clients, and the `BROWSER` page ("WP-2", "WP-4"; O8).
- One revocation path for every bearer Lenny issues, AZ-2 of review 3 ("WP-3"), and what revokes a token a browser holds (O15).
- How a browser application's token is limited on the server (O9), the absence of CORS in v1 (O3), and the trust a deployer gives an application served on the gateway's origin (O10) ("WP-4", "WP-6").
- What a post-v1 repository would need from Lenny, recorded as a backlog item ("WP-5"; O4, O5, O6).
- The order of this change against 0138 and 0149 ("WP-7"; O7), and the update of the formal models `tests/formal/tokens` and `tests/formal/tokenconcurrency` ("WP-8"; O13).
- The edits this change would make to other changes, staged in "Edits to other changes" at the owner's instruction.

It leaves out:

- Building the separate repository, which no program owns under O1 (a) and O2 (a).
- The browser login of 0149 TS-6, which stays in 0149 for the sign-in proof of an identity source and the account-link start page of [`0151-user-credential-delivery`](../0151-user-credential-delivery/change.md) UC-2 and [`0123-connector-authorization-and-external-memory`](../0123-connector-authorization-and-external-memory/change.md) CA-0.
- `lenny-ops`. [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) proposes to retire it. Rule 7 of §25.4 "Authentication" (`lenny-ops` refuses every playground token) is removed by this change, and 0195 removes the whole section; whichever change lands second has nothing of rule 7 left to remove.
- The spelling disagreement between the scope domains of §25.1 and §15.1 (AUTHZ-I1), which stays with AZ-3 of review 3 (O14). This change removes only the domains `runtimes` and `pools`.
- The meaning of `exchange_type: lease_issue` in `token.exchanged`, which the Token Service keys on the `session_capability` type today. This change removes the branch keyed on the removed type, and "Issues to file" records the question.

## Terms

| Term | Meaning |
| :-- | :-- |
| Web playground | The browser UI of §27 that the gateway serves at `/playground` from files embedded in its binary. It lets a user pick a runtime, configure a session, and chat with it. |
| Origin | The scheme, host, and port of a URL, such as `https://lenny.acme.com:443`. A browser treats two pages as the same site only when their origins are equal. |
| Same origin | Two URLs with the same origin. A page loaded from `https://lenny.acme.com/playground` and the API at `https://lenny.acme.com/v1/sessions` share an origin, so the browser lets the page's scripts call the API and read the responses. |
| CORS (Cross-Origin Resource Sharing) | The rule by which a server tells a browser that a page from another origin may read its responses. The server answers with `Access-Control-Allow-Origin` and related headers naming the page's origin. Without them, a browser refuses to give a page from another origin the response of a request it sent. |
| Bearer, bearer token | A token that authorizes whoever presents it, sent in the `Authorization: Bearer <token>` request header. Lenny's client API authenticates every request this way. |
| Cookie session | A login that a server keeps in its own store and names with a cookie, which the browser sends on every request to the cookie's path. The playground's `oidc` mode keeps one in Redis under the cookie `lenny_playground_session`. |
| OIDC authorization code flow with PKCE | The browser login of OpenID Connect. The application sends the browser to the identity provider, the user signs in there, and the provider sends the browser back with a one-time code; the application exchanges the code at the provider's token endpoint for an ID token. PKCE (Proof Key for Code Exchange) binds the code to a secret the application chose at the start, so a code stolen in transit is useless to anyone else. |
| Public client | An OIDC client that holds no secret, such as an application that runs in a browser, where any secret would be readable. PKCE protects its code exchange. The playground's `oidc` mode signs in as the public client `auth.oidc.clientId` (`cmd/lenny-gateway/playground_oidc.go`, `buildPlaygroundOIDC`). |
| ID token | The signed token an OIDC provider returns at sign-in, naming the user and the client it was issued to in `aud`. §10.2 accepts it on the client API and normalizes it to `typ: user_bearer`. It carries the user's roles as the provider asserts them. |
| Revocation | Ending a token's validity before its expiry. Lenny records the tokens it issues in the `issued_tokens` table of §12.2, and a revocation stamps `revoked_at` there; each gateway replica learns of it through the `token.revoked` event and a periodic re-read (§13.3). |
| Recursive-revocation request | The request of §13.3 **Recursive-revocation request authorization.** that revokes a `subject_token` and every token derived from it. It accepts a subject with no `issued_tokens` row, such as an upstream ID token, and inserts its row as revoked. |
| Adapter registration, audience alias | An entry of `auth.adapters[]` under [0138 "RO-4"](../0138-rest-only-client-api/change.md#ro-4-authorization-of-adapter-requests). It names the operations, capabilities, and `roleCeiling` that a request narrowed to it may use; an `audienceAliases` entry is a client ID whose tokens the gateway accepts only on such a narrowed request. |
| Playground mint | `POST /v1/playground/token`, which issues the playground bearer in the modes `oidc`, `apiKey`, and `dev` under §10.2 **Playground mint invariants**. |
| `session_capability` | The value of the `typ` claim on a playground bearer. The playground mint alone writes it (`pkg/gateway/playground/token.go`). |
| `origin` claim | The claim `origin: "playground"` the playground mint stamps on its bearer. Every check keyed on it exists for the playground. |
| `playground_allowed_scope` | The scope ceiling of §25.1 **Playground-allowed scope set.** that the playground mint intersects with the subject's scope. |
| Playground revocation store | The Redis keys `t:{tenant_id}:pg:revoked:{jti}`, the channel `t:{tenant_id}:pg:revocations`, and the in-process negative cache of §27.3.1 **Session record backing store**, which the auth middleware reads for a bearer carrying the `origin` claim. |
| Shared browser login | The browser login of [0149 TS-6](../0149-tenant-scoping-identity/change.md#browser-login-ts-6): per-source callbacks at `/auth/callback/{source_id}`, a server-side state record, and the registry's resolver. The sign-in proof and the account-link start page use it. |
| Umbrella chart | The `lenny` Helm chart, which under [0138 "RO-5"](../0138-rest-only-client-api/change.md#ro-5-packaging-versioning-and-deployment) lists each first-party adapter's chart as an optional dependency, a subchart, enabled by a value such as `adapters.mcp.enabled`. |
| First-party repository | A repository the Lenny project maintains outside Lenny's own, as 0138 does for each adapter, such as `lenny-adapter-mcp`. |
| Backlog item | An entry of "Planned after v1" in `docs/about/status.md`, which "leaves it when a program takes it up". |
| Development bearer | The short-lived token the `lenny` CLI mints from a persisted local key in Embedded Mode (`pkg/embedded/devauth`, `lenny token print`). It carries `aud: dev.local` and the `platform-admin` role, and the in-cluster gateway accepts it in development mode alone (§17.4 **Production warning banner.**). |
| URL fragment | The part of a URL after `#`. A browser keeps it and never sends it to the server. |
| XSS (cross-site scripting) | A defect through which an attacker's script runs inside a page. The script then acts with the page's origin and can read what the page holds in memory. |
| `PLAY`, `BROWSER` | The placeholder specification pages `spec/components/web-playground.md` and `spec/capabilities/tenancy-and-access/browser-sessions.md`. |
| P1 to P7 | The questions of review 4, recorded as open decisions O1 to O7 in `decisions.md`. |
| AZ-2, AZ-3 | Proposals of review 3 ([`evidence/review-3-section-5-authentication.md`](evidence/review-3-section-5-authentication.md)): one revocation mechanism for the bearers Lenny issues, and one narrowing model with one spelling of the scope domains. |

## High-level design

Lenny stops serving the web playground. The gateway serves the client API, and a browser application reaches it the way any other client does: it obtains a bearer, puts it in the `Authorization` header, and calls the REST routes and the event stream. In v1 no browser UI ships; the quickstart and the tutorials use the `lenny session` commands, and a first-party browser application is a backlog item after v1.

A browser application obtains a bearer by signing the user in at the deployment's identity provider with the OIDC authorization code flow with PKCE, as a public client, and holds the ID token the provider returns. Lenny's token exchange does not narrow such a token: §13.3 **Recursive-revocation request authorization.** states that every exchange that mints a token accepts only a Lenny-issued `subject_token`, and the Token Service verifies a mint's subject with the Lenny key set alone (`verifyExchangeTokens` in `pkg/tokenservice/tokenservice.go`, pinned by `pkg/tokenservice/caller_idp_test.go`). Without more, the browser would hold a token with the user's full roles, where the playground's `oidc` mode gives the page a 15-minute bearer under a scope ceiling. O9 decides how the server limits such a token. The recommendation reuses the audience narrowing of 0138: the application has its own client ID, registered as an audience alias of an adapter registration with an `operations` list and a `roleCeiling`, so the gateway caps what its tokens can do.

With the playground gone, Lenny holds no cookie session for API callers, no in-gateway mint for browsers, no `session_capability` type, no `origin` claim, no scope ceiling for one client, and no second revocation store. Every bearer Lenny issues is revoked through `issued_tokens`, which is AZ-2 of review 3, and an identity provider's token is revoked through the same table by the recursive-revocation request. The browser login that 0149 builds stays, because the sign-in proof of an identity source and the account-link start page need it.

A browser lets a page read the responses of an API on another origin only when the API answers with CORS headers naming the page's origin, and it sends a request that carries an `Authorization` header to another origin only after the API has granted it the same way. An application served at a path of the gateway's host shares the API's origin and needs no CORS. CORS matters for a browser application served from another origin, such as a deployer's own domain or a content delivery network, or a third party's browser client; without CORS, such an application needs a server of its own that forwards its calls. Lenny serves no CORS headers in v1, and an operator setting `auth.cors.allowedOrigins` can be added later without changing anything else. An application served on the gateway's origin runs with the authority of every visitor who opens it, so O10 states that the deployer routes only an application it trusts that far, and that the route sets the page's security headers.

The removal lands in steps: the formal models first, then the onboarding documentation and the CLI flag that replaces the playground's options form, then the playground with the token rules that existed to contain its bearer.

## Requirements

The placeholder pages `PLAY` and `BROWSER` carry no requirement, and most statements this change removes or adds sit in the numbered sections §6.2, §10.2, §10.3, §11.4, §11.5, §12.2, §12.4, §13.3, §15.1, §16.7, §17.6, §17.8.2, §25.1, §25.4, and §27. It edits these identified statements:

- **GW-R2** (`spec/components/gateway/index.md`): the sentence that lets the web playground import the JWT package, the issued-token store, and the tenant store leaves.
- **`GWSEAM-AdmitRouteReplay`**: the playground runtime boundary leaves its checks.
- **`GWSEAM-IsBearerRevoked`**: served from the gateway's revocation cache, failing closed while that cache is stale ("WP-3").
- **`GWSEAM-RequestCaller`**: "the identifier and origin of the bearer it presented" loses the origin.

## Current state

On `main` at `47afad196`, checked on 2026-12-01.

**Specification.** §27 holds 269 lines (56,839 bytes). §10.2 holds the `session_capability` value of `typ` with the **Session capability context:** label, the playground expiry rule under **JWT claims**, the playground bearer under **Signing topology** and in step 3 of key rotation, **Playground auth paths and `origin: "playground"` JWT claim.**, **Playground mint invariants** 1 to 6 with the rejected-mint audit event and metric, and **Playground mint failure modes**. The `playground.devTenantId` row of the startup-configuration validation table sits in §10.3 "mTLS PKI". §25.1 **Playground-allowed scope set.** pins the ceiling; §25.4 "Authentication" rule 7 refuses every playground token at `lenny-ops`, and rules 4 and 5 refer to it. §13.3 names the playground bearer in **Lineage of derived tokens.**, **Client authentication on `/v1/oauth/token`.** (the caller refusal), and **Token rule properties.** 1 to 6; **Recursive-revocation request authorization.** states that every exchange that mints a token accepts only a Lenny-issued `subject_token`. §12.2 names the playground bearer in the `parent_jti` column of `issued_tokens`. §11.4's propagation note revokes "the user's playground sessions". §11.5 lists "a playground bearer" among the credentials that share a request's record and the `playground.allowedRuntimes` boundary among the replay checks, text that 0178 landed. §12.4 lists the playground's Redis keys. §15.1 holds **Web playground auth endpoints.**, the `LENNY_PLAYGROUND_*` codes, and a sentence in the `SCOPE_FORBIDDEN` row. §17.6 holds the `playground.devTenantId` schema entry, the bootstrap ordering paragraph, and the preflight rows `playground.devTenantId format and presence` and `playground.apiKeyMode`. §17.8.2 names the playground bearer's 60-second refresh lead. §6.2 holds the idle clock's **Origin-scoped override**. §16.7 names playground bearers in `token.revoked`. The structure pages `PLAY` and `BROWSER`, GW-R2, `GWSEAM-AdmitRouteReplay`, `GWSEAM-RequestCaller`, and the route note in `spec/interfaces/gateway-seams.md`, `spec/catalogs/api-operations.md`, the `AUTHN` summary, and the index rows in `spec/README.md`, `spec/conventions.md`, and `spec/registry.json` name the playground. In all, 24 files under `spec/` name it, and 113 tracked files outside the playground's own cite `§27`.

**Code.** `pkg/gateway/playground` holds 3,859 lines of non-test Go, 4,232 lines of tests, and 1,232 lines of UI under `ui/`. Files dedicated to the playground elsewhere: `pkg/gateway/core/session/sessionserver/playground_caps.go`, `pkg/preflight/playground.go`, `cmd/lenny-gateway/playground_oidc.go`, `cmd/lenny-gateway/playground_seams.go`, and `pkg/gateway/platformtools/mcp/playground_redact.go`, 526 lines together. The shared code it reaches:

- `pkg/auth/authmw/auth.go`: the `PlaygroundRevocations` option, read for a bearer whose `origin` is the playground, which answers `503 REDIS_UNAVAILABLE` when Redis fails.
- `pkg/gateway/seam` `BearerRevocations` (`GWSEAM-IsBearerRevoked`): its one server is the playground's store (`pkg/gateway/playground/auth.go`, `IsBearerRevoked`), and its one caller is the MCP WebSocket's watcher in `pkg/gateway/platformtools/mcp/websocket.go`, which polls it for playground-origin bearers alone.
- `pkg/gateway/api/wsbearer`, whose `doc.go` cites `GWAPI, PLAY`: the gateway-wide stage that promotes a bearer sent in the WebSocket sub-protocol header, a carrier that §27.3.1 alone specifies and that only the playground's browser page uses.
- `pkg/auth/jwt/jwt.go`: `OriginPlayground` and the `Origin` claim. `pkg/auth/auth.go`: `TokenSessionCapability`, whose one minter is `pkg/gateway/playground/token.go`.
- The origin carried past the auth middleware: `seam.Caller.Origin` (`pkg/gateway/seam/tools_policy.go`) and `pkg/gateway/api/pipeline/callers.go`, the session response field `origin` (`sessionserver/session_response.go`), the stored envelope `Origin` (`pkg/session/sessionstore/pgstore/pgstore.go`), and the upload-secret holder's origin (`pkg/gateway/platformtools/mcptools/upload_secrets.go`).
- The `playground_client_closed` cancel reason in `pkg/gateway/platformtools/mcptools/mcptools_register.go` and `sdks/client/go/lenny/mcp.go`.
- `pkg/tokenexchange/tokenexchange.go`: `TypeSessionCapability`, `OriginPlayground`, and `refusePlaygroundSources`, which 0164.S1 built (closed issue TOKX-I4).
- `pkg/tokenservice/tokenservice.go`: the caller refusal ("a playground-origin token is not a caller credential"), `verifyExchangeTokens`, which verifies a mint's subject with the Lenny key set alone, and `classifyExchangeType` and `classifyRejectedExchangeType`, which report `lease_issue` for a `session_capability` token.
- `cmd/lenny-ops/revocation.go`: `playgroundRefusal`, rule 7 of §25.4.
- `pkg/common/scopes/scopes.go`: the domains `runtimes` and `pools`, which exist so the ceiling parses, and `Set.Intersect`, whose one caller is `pkg/gateway/playground/token.go`.
- `pkg/storage/issuedtokenstore`: `RecordWithSources`, whose one caller is the playground mint.
- `pkg/gateway/api/admin/users_invalidate.go` and `users.go`: `UserPlaygroundRevoker` in the full revoke, and the response fields `playgroundSessionsRevoked` and `playgroundRevocationError`.
- The session server (`create.go`, `create_and_start.go`, `runtimes.go`, `replay_admission.go`, `envelope.go`, `sessionserver.go`), `sessionidle`, `sessionage`, `watchdog`, and `pkg/session/sessionrow` (`Origin`): the caps, the runtime boundary, the origin label, and the idle override. `requireActiveUser` (`sessionserver/user_gate.go`), the §11.4 check of the user row, runs only on create, create-and-start, derive, and replay, and `pkg/auth/authmw` reads no user row.
- `cmd/lenny-gateway`: `httpsurface.go`, `authposture.go`, `startupgates.go`, `flags.go`, and the goldens `testdata/flag-surface.golden`, `route-table.golden`, and `startup-order.golden`. The gateway's `--capability-token-ttl-seconds` feeds only the playground's configuration (`httpsurface.go`, `pgFlags.Config`).
- `tests/static/lint/gatewaylayout`: `PartPlayground` in `layout.go` and the `Playground` mark of `confined.go` (0117 decision 22). `.gitleaks.toml` allows `playground_redact_internal_test.go`.

**Chart.** `charts/lenny/values.yaml` (the `playground:` block), `values.schema.json` (whose root has `additionalProperties: false`), `templates/gateway-deployment.yaml`, `templates/preflight-job.yaml`, and their tests. Inside `{{- if .Values.playground.enabled }}` the gateway template renders the playground flags and also `--capability-token-ttl-seconds` and `--token-revocation-timeout-ms`; the gateway reads the second for the full revoke whether or not the playground runs (TOKX-I23).

**CLI.** `lenny session new` sends no `runtimeOptions` (`pkg/embedded/localcli/session.go`), so the playground's form, generated from `runtimeOptionsSchema`, is the one first-party client that sets them.

**Formal models.** `tests/formal/tokens/tokens.als` models the playground mint as the operation `pgMint`. Its properties `P1_playground_never_unrestricted` and `P6_playground_never_a_source` have the commands `_built` and `L_..._built`, and `P3_derived_playground` has `_built`, `_cut`, and `_edge`. Base-scope `_edge` commands exist only for the P3 family, the P4 pair, and the O3 and O4 checks. Its README states that the predicates keep the rules of change 0164. `tests/formal/tokenconcurrency/TokenConcurrency.tla` defines the operation `Pg(s)`, which `cascade_issuance`, `fullrevoke`, and the `FreeOps` of `free` include.

**Embedded Mode.** `pkg/embedded` and `cmd/lenny` set no playground value, so `lenny up` does not enable the playground that the quickstart advertises (T-27.2.3). `lenny token print` prints the development bearer, which carries `platform-admin` (`pkg/embedded/devauth/devauth.go`). In development mode the gateway also accepts requests that carry no credential, with the development identity headers (`AllowDevHeaders` in `cmd/lenny-gateway/authposture.go`).

**Records.** Open: PLAY-I1, PLAY-I2, PLAY-I3, PLAY-I4, and PLAY-I6; planned: PLAY-I7 in 0149.S6. TOKX-I21 and TOKX-I23 name the playground; AUTHZ-I1, REDIS-I2, REDIS-I3, APICONV-I29, TOKX-I15, and GATE-I1 name it in their evidence. `BUILD-GAPS.md` has 6 open F-27 findings (F-27.3.12, F-27.3.13, F-27.3.16, F-27.3.17, and both under F-27.3.18), the open F-10.2.28 on the playground mint, and the open F-13.3.27, whose fix 0164.S1 built (TOKX-I4). `TEST-GAPS.md` has 45 open T-27 findings and T-10.2.5, T-10.2.6, T-10.2.10, and T-DOC-GS.6 on the playground.

## Detailed design

### WP-1 What leaves Lenny

Every item of review 4's "Complexity that exists only because of the playground" leaves:

1. **The browser session of the playground.** `GET /playground/auth/login`, `GET /playground/auth/callback`, `GET /playground/auth/error`, and `POST /playground/auth/logout`; the cookies `lenny_playground_session` and `lenny_playground_oidc_state`; the CSRF token; and the Redis keys `t:{tenant_id}:pg:sess:{session_id}`, `t:{tenant_id}:pg:user:{user_id}`, and the platform-scoped `pg:sess-tenant:{session_id}`.
2. **The mint.** `POST /v1/playground/token` in its `oidc`, `apiKey`, and `dev` modes, its wrong-material refusals, **Playground mint invariants** 1 to 6, its lineage row, the audit events `playground.bearer_minted`, `playground.bearer_revoked`, and `playground.bearer_mint_rejected`, the metric `lenny_playground_bearer_mint_rejected_total`, and **Playground mint failure modes**. **Signing topology** afterwards names the bootstrap admin credential and impersonation as the gateway's in-process mints.
3. **The token type and the claim.** `session_capability` leaves the `typ` values of §10.2 and §13.3, the **Session capability context:** label of §10.2 is renamed for what it describes, and the `origin` claim leaves the claim set with the clearing of it in the boundary normalization, `seam.Caller.Origin`, the caller pipeline, the session response field `origin`, the stored envelope's `Origin`, the upload-secret holder's origin, and "and origin" of `GWSEAM-RequestCaller`. A Lenny-signed token carries neither; an identity provider's token that carries an `origin` claim has it ignored, as any claim Lenny does not read.
4. **The scope ceiling.** `playground_allowed_scope`, the intersection rule, the refusal reasons `subject_scope_invalid` and `scope_intersection_empty`, the `SCOPE_FORBIDDEN` sentence of §15.1, the domains `runtimes` and `pools` of `scopes.Domains`, and `Set.Intersect`.
5. **The revocation store.** The keys `pg:revoked:{jti}`, the channel `pg:revocations`, the negative cache, the per-request read in the auth middleware with its fail-closed `503 REDIS_UNAVAILABLE`, the 500 ms propagation target, the metrics `lenny_playground_session_revocations_total` and `lenny_playground_session_revocation_propagation_seconds`, `TestPlaygroundSessionRevocationCrossReplica`, and the WebSocket's playground watcher ("WP-3").
6. **Containment rules elsewhere.** The Token Service's caller refusal, `refusePlaygroundSources`, §13.3 property 6 and the playground clauses of properties 1 to 5, rule 7 of §25.4 "Authentication" with the references to it in rules 4 and 5, the full revoke's playground fan-out, `UserPlaygroundRevoker`, and the response fields `playgroundSessionsRevoked` and `playgroundRevocationError`, and the classification of `session_capability` in `classifyExchangeType` and `classifyRejectedExchangeType`.
7. **Session policy keyed on the claim.** `playground.allowedRuntimes` and `requirePlaygroundRuntimeVisible`, `playground.maxSessionMinutes`, `playground.maxIdleTimeSeconds` with the **Origin-scoped override** of §6.2, `playground.sessionLabels` and the `origin=playground` label, `sessionrow.Origin`, `playground_caps.go`, the runtime boundary in §11.5 replay admission and `GWSEAM-AdmitRouteReplay`, and the cancel reason `playground_client_closed`. A client that wants shorter sessions sets `timeouts.maxSessionAgeSeconds`, `timeouts.maxIdleSeconds`, and `labels` in the create envelope (§14), as every client can today; a deployment that limits the runtimes a group of users sees uses environments (§10.6).
8. **Development mode and install checks.** `playground.devTenantId` with its schema entry, its preflight row, its startup codes `LENNY_PLAYGROUND_DEV_TENANT_INVALID` and `LENNY_PLAYGROUND_DEV_TENANT_REQUIRED`, the Ready-gate and `LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED` with its metric, the §10.3 table row, and the §17.6 bootstrap ordering paragraph; `playground.acknowledgeApiKeyMode` and the preflight row `playground.apiKeyMode`; and the server-sourced banners.
9. **UI-only gateway behavior.** The embedded assets and their cache headers, the CSP and headers of §27.7, the metrics `lenny_playground_page_views_total`, `lenny_playground_sessions_created_total`, and `lenny_playground_ws_connect_total`, the frame redaction of `pkg/gateway/platformtools/mcp/playground_redact.go`, and, under O11 (a), the WebSocket bearer carrier `pkg/gateway/api/wsbearer`.

The settings that leave are `playground.enabled`, `playground.authMode`, `playground.devTenantId`, `playground.allowedRuntimes`, `playground.maxSessionMinutes`, `playground.maxIdleTimeSeconds`, `playground.oidcSessionTtlSeconds`, `playground.sessionLabels`, `playground.acknowledgeApiKeyMode`, and the chart-only `playground.gatewayHost`, with the gateway flags that carry them and the gateway's `--capability-token-ttl-seconds`. The error codes that leave are the `LENNY_PLAYGROUND_*` codes of §15.1 and the code-only `LENNY_PLAYGROUND_OIDC_UNAVAILABLE`, `LENNY_PLAYGROUND_CONFIG_INVALID`, and `LENNY_PLAYGROUND_DEV_MODE_FORBIDDEN`, and the reasons `bearer_revoked` and `playground_session_expired`. The chart's values schema refuses a `playground:` key from then on, because its root admits no unknown key; Lenny keeps no compatibility path for a values file that still sets it (`.claude/rules/design-principles.md`, "No compatibility machinery").

**§27 and `PLAY`.** Under O12 (a), §27 and each of §27.1 to §27.10 and §27.3.1 keep their headings and anchors as full successor stubs, as "Successor stubs" in `spec/conventions.md` requires of a numbered heading that section citations still name. Each stub's list names the `BROWSER` page, which holds the browser login that remains; the rest of the content is removed, as this change records. The `spec/README.md` entries stay, because the headings stay. `spec/components/web-playground.md` (`PLAY`) is deleted, and its code is retired with a `retired` front-matter entry `PLAY: removed by change 0196` on the page that owns the shared browser login, which `scripts/specshift/ref/registry.go` (`Retired`, `Removed`) records; an alias to that page is the fallback if the reference tool refuses a retired page code ("Validation owed").

**§27.1's purposes and what replaces them.** §27.1 names the playground's purposes. A zero-install way to create a session and exchange messages, and a runtime author's smoke test after `lenny-ctl runtime publish`, move to the `lenny session` commands; 0196.S2 adds `--options <json>` to `lenny session new` and the `RuntimeOptions` field to the Go client SDK's create call, so a runtime's options can be set without the form. The UI for security reviewers to exercise the policy and audit pipeline has no replacement in v1: reviewers drive the same pipeline through the CLI, the SDKs, and the REST API, as every other client does.

### WP-2 What stays in Lenny and who owns it

These stay under every option, as review 4's keep list states:

- **The shared browser login of 0149 TS-6.** Its per-source callbacks, its server-side state record, its resolver, and the bound on anonymous writes that PLAY-I7 asks for stay in 0149.S6, for the sign-in proof and the account-link start page. The `BROWSER` page owns it **[design]**. Its summary becomes "States the browser login that the sign-in proof of an identity source and the account-link start page use: the per-source callbacks, the server-side state record, and the resolver call." Its "Content today" list loses §27.3 and §27.3.1 and names 0149 TS-6 as the change whose content lands there. O8 asks whether `AUTHN` takes this content instead. PLAY-I7 moves to the page that owns the login and stays planned in 0149.S6.
- **Token exchange at `/v1/oauth/token`**, its narrowing of a Lenny-issued subject by `scope` and `expires_in`, its recording in `issued_tokens`, and its revocation. It does not narrow an identity provider's token (O9).
- **`auth.capabilityTokenTtlSeconds`**, which the Token Service reads for a token requested without `expires_in`. The chart renders it on the Token Service alone; the gateway's `--capability-token-ttl-seconds` leaves, because the gateway reads it for the playground alone.
- **`auth.tokenRevocationTimeoutMs`**, which the chart renders as `--token-revocation-timeout-ms` on the gateway outside any condition, because the full revoke on `POST /v1/admin/users/{userId}/invalidate` reads it (`cmd/lenny-gateway/adminrouter.go`). This fixes TOKX-I23.
- **The event stream** read with `fetch` and the `Authorization` header (0138 "RO-1" and "RO-7"), the client-chosen upload secret of [0182](../0182-client-chosen-upload-secret/change.md), and runtime discovery with `runtimeOptionsSchema` ([0140](../0140-runtime-revisions/change.md)), which any client, a browser application included, uses.
- **A statement on browser clients** in §15.1 ("WP-4").

### WP-3 Revocation

After the removal, every bearer Lenny issues has an `issued_tokens` row and is revoked there: the tokens of `/v1/oauth/token`, the impersonation bearers, and the bootstrap admin credential. A gateway replica refuses a revoked token through its revocation cache, which `token.revoked` updates and the periodic re-read rebuilds. The auth middleware reads no Redis key for revocation.

The playground bearer is already recorded in `issued_tokens` under invariant 6 of **Playground mint invariants**, which change 0167 added; its second store disagreed with the first after a logout (PLAY-I2). Removing the second store leaves the authoritative one, which is what AZ-2 of review 3 proposes and PLAY-I2 asks for.

An identity provider's ID token that a browser application holds is revocable through the same table: the recursive-revocation request of §13.3 accepts a subject with no `issued_tokens` row and inserts its row as revoked, and every replica then refuses it. A browser application's logout therefore revokes the token it holds, besides ending the identity provider's session. §11.4's hard disable and full revoke do not reach such a token on most routes: the user-row check `requireActiveUser` runs on create, create-and-start, derive, and replay alone (`sessionserver/user_gate.go`), and the auth middleware reads no user row. That gap exists today for every client that presents an identity provider's token; O15 (a) states it as a limit of this change and files it as an issue.

The remaining path applies a revocation on each replica when the `token.revoked` event arrives, and a replica that misses the event applies it at its next periodic re-read, which §13.3 **Authoritative durability for revocation.** bounds at 30 seconds while the replica's re-reads succeed. The playground's own check promised 500 ms at P99 for playground bearers alone. No bearer that remains had that bound, so no remaining caller loses it.

**`GWSEAM-IsBearerRevoked` [design].** The seam operation through which a long-lived connection asks whether its bearer has been revoked is served from the same revocation cache, so the stream close of 0138 "RO-1" has a server for every bearer Lenny issues and for an identity provider's token revoked as above. The adapter fails closed: while the cache's `RevocationFreshness` reports it stale, it returns an error, and the caller closes the connection on an error, as the auth middleware refuses a request in that state. Between 0196.S3 and 0138.S1 the operation has no caller, because the WebSocket watcher leaves with the playground; whichever of the two steps lands first writes the adapter, and the other uses it.

### WP-4 Browser clients, their tokens, and CORS

§15.1 gains a paragraph **Browser clients.** **[design]** that states:

- A browser application calls the client API with a bearer in `Authorization`, as every client does, and reads the event stream with `fetch`, because `EventSource` cannot set the header.
- It obtains its bearer by the OIDC authorization code flow with PKCE at the deployment's identity provider, as a public client whose redirect URI the deployer registers. Under O9 (a), the application signs in with its own client ID, which the deployer lists as an `audienceAliases` entry of an adapter registration with `audienceRule: resource`, an `operations` list, and a `roleCeiling`; the client API refuses a token with that audience except on a request narrowed to that registration, and never accepts it as a `rest` audience. Under O9 (c), it signs in as `auth.oidc.clientId` and holds a token with the user's full authority.
- The token exchange at `/v1/oauth/token` accepts no identity provider's token as a mint's subject, so a browser application cannot narrow its token there.
- The gateway sends no CORS headers. An application served on the gateway's origin calls the client API on its own origin and needs none; an application served from another origin calls the client API through a server of its own.
- Only an application the deployer trusts with the authority of every user who opens it is routed on the gateway's origin (O10 (a), "WP-6").
- Lenny authorizes no client API request by a cookie. The cookies of the shared browser login and of the account-link flow of 0151 bind a login or a link flow to the browser that started it, on their own callback paths.

**The server-side cap (O9).** A narrowed request takes the intersection of the caller's roles, the token's `tools:` scopes, and the registration's `operations`, `capabilities`, and `roleCeiling`, and `platform-admin` is never honoured through it (0138 "RO-4" **Evaluation**). Under 0138 a request is narrowed either by an attested adapter hop, whose client certificate names the registration, or by a `Lenny-Resource` header, which ingress strips from a client's request (0138 open decision O16). A browser application under O9 (a) therefore reaches the gateway through its own small server registered as an attested peer, or through an ingress route that adds the header, whichever 0138 O16 settles. Option (b) instead lets the Token Service narrow an identity provider's token, which changes a §13.3 rule and the token models; option (c) keeps no cap. The playground's `oidc` mode capped its bearer at 15 minutes and `playground_allowed_scope`; option (c) is a regression from that, and (a) restores a cap in the gateway rather than in a mint.

**Why no CORS in v1 (O3).** A browser permits a page to read a response from an API on another origin only when the API answers with headers that name the page's origin. A first-party application routed at `/playground` on the gateway's host has the same origin as the API, so the browser applies no restriction to it. CORS is needed when a browser application is served from somewhere else: a deployer that hosts the playground on its own domain or a content delivery network, or a third-party browser client. Such an application can run a small server that forwards its calls to the client API, so nothing is blocked without CORS. If a deployer asks for it later, an operator list `auth.cors.allowedOrigins` on the client API and `/v1/oauth/token` adds it without changing anything else, as option (b) of O3 describes.

### WP-5 The post-v1 repository

Under O1 (a) and O2 (a), v1 ships no browser UI and the Lenny project records a first-party browser application as a backlog item in "Planned after v1" of `docs/about/status.md`. No program owns it, and this change builds nothing in it. The table records what such an application needs from Lenny and what v1 provides, so the change that takes up the item starts from it:

| Need | What v1 provides |
| :-- | :-- |
| A bearer the client API accepts, obtained in a browser | The OIDC authorization code flow with PKCE against the deployment's identity provider as a public client. The provider must allow a token request from a browser, which requires CORS at the provider's token endpoint; for a provider that refuses it, the application's own server performs the code exchange. |
| A cap on that bearer | Under O9 (a), an adapter registration whose audience alias is the application's client ID, with its requests narrowed through the application's server or an ingress route. Under O9 (b), a later Token Service exchange. Under O9 (c), none. |
| Sign-in at a tenant on a customer identity source (0149) | Under O4 (a), the application signs in at the deployment source or accepts a pasted bearer. A customer that wants it registers the application's redirect URI at its own provider and configures the client ID in the application. Lenny adds nothing. |
| Logout | The recursive-revocation request of §13.3 revokes the identity provider's token the application holds ("WP-3"); the identity provider's session ends at the provider. |
| Session defaults | `timeouts` and `labels` in the create envelope (§14). A runtime list becomes a filter in the UI; a deployment that needs a boundary uses environments (§10.6). |
| Workspace upload | The client-chosen upload secret of 0182, which the current UI already generates with `crypto.getRandomValues`. |
| A session configuration form | Discovery's `runtimeOptionsSchema` for the revision discovery reports to the caller (0140 "Discovery"). |
| Packaging and routing | A subchart of the umbrella chart with a condition such as `playground.enabled`, and a path route for `/playground` on the gateway's host beside the adapters' routes of 0138 "RO-5" **Routing**, carrying the headers of "WP-6". The change that takes up the item adds them; v1's chart carries neither. |
| Versions and tests | As 0138 "RO-5" **Versions** states for adapters: the application names the oldest Lenny release it supports and reads `info.version` from `GET /openapi.json`. Under O5 (a), Lenny's release runs no suite of the application, so Lenny's gate tests no browser-class client. |
| Development mode | Under O6, decided by the change that takes up the item. The development bearer exists (`lenny token print`) and carries `platform-admin` with no scope (`pkg/embedded/devauth/devauth.go`); a URL whose fragment carries it, review 4's option (a), would put that bearer in the browser's history, so that change states the bearer's authority and lifetime first. |

The T-27 findings that such an application wants as a test plan stay readable in `TEST-GAPS.md` at the commit before the triage deletes the record.

### WP-6 Same-origin trust

An application on the gateway's origin shares the origin with the client API, the shared browser login, and the account-link start page. A script running in it, an injected one included, reads the bearer the page holds, calls the client API with it, and drives the login and the link pages with the cookies the browser holds for their paths; 0149 and 0151 bind each flow to the login in that browser, so the script acts as the signed-in user. 0138 **Same-origin browser rules [design]** answers this for adapters: an adapter on the gateway's origin serves no HTML.

Under O10 (a) **[design]**, §15.1 **Browser clients.** states that a deployer routes on the gateway's origin only an application it trusts with the authority of every user who opens it, and that the route serving such an application sets `Content-Security-Policy` with `frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, and `Referrer-Policy: same-origin` itself, so a page served from the gateway's origin carries them whatever the application sends; the directives of §27.7 are the starting set. 0138's rule stays a requirement on every other subchart that serves HTML. Under O10 (b), a browser application lives on its own host and reaches the client API through the credential-less CORS of O3 (b).

### WP-7 Order against other changes

Under O7 (a), this is a new change of the v1 program. Its steps run in this order, each on its own branch, and the system works after each:

1. **0196.S1** updates the formal models and reruns them ("WP-8"), before the open decisions are recorded as decided, under the owner's ruling that O13 asks for.
2. **0196.S2** moves the quickstart and the tutorials to the CLI while the playground still exists, and adds the CLI's `--options` flag, so no page points at a removed route and no purpose of §27.1 that the CLI can serve is left without a path.
3. **0196.S3** removes the playground with the token rules that existed to contain its bearer: the specification first, then the gateway, chart, preflight, and token code with their tests, then the operator page, the tour, and the pages that name the playground bearer. One step carries both, so that the specification never names a bearer whose mint it has removed, or the reverse.

0138.S4 depends on 0196.S3. If 0138.S4 landed first with its playground part stripped, the playground would be the one client left on the WebSocket and MCP, and 0138.S6, which depends on 0138.S4 and removes the WebSocket, would break it; the edge keeps 0138.S6 behind the removal without an interim client. 0149.S6 and 0149.S7 take no edge: the records step strips their playground parts, so they build no playground code in any order, and an edge on 0149.S6 would also hold back 0143.S1, 0151.S2, 0149.S7, 0149.S8, and 0123.S1, which wait on it. 0149.S2 needs no edge: the refusal of a playground-origin `subject_token` it lists is already built (`refusePlaygroundSources`, 0164.S1), and the records step removes that item from it. 0141.S1, 0143, 0144, 0140, 0187, 0142, 0135, 0166, 0127, 0151, and 0123 take no edge either: each loses its playground clause in the records step, and whichever of their steps lands before 0196.S3 leaves the playground code as it finds it.

Rule 7 of §25.4 "Authentication" and `cmd/lenny-ops/revocation.go` `playgroundRefusal` leave in 0196.S3, because the authmw option that carries rule 7 leaves with the playground's store. If [0195](../0195-retire-lenny-ops/change.md) has removed `lenny-ops` first, 0196.S3 has nothing of rule 7 to remove; if 0196.S3 lands first, 0195 removes a §25.4 without rule 7.

**AUTHZ-I1 (O14).** 0195 states that "AZ-3 and change 0196 own" the scope-spelling disagreement that AUTHZ-I1 records. Under "Members that disagree" of the program's "Reading the program", this change records the question as O14 and stages the matching entry for 0195. The recommendation splits it: 0196 removes the domains `runtimes` and `pools` and edits the issue's evidence, and the disagreement between §25.1 and §15.1 stays with AZ-3 (review 3 Q9).

### WP-8 Formal models

"Formal models first" in `.claude/rules/working-practices.md` applies, because the removal edits rules that `tests/formal/tokens` and `tests/formal/tokenconcurrency` describe. Removing an operation removes behaviors, so a safety property that held before holds after; the reruns confirm it on the rebuilt models rather than test a new rule.

**`tests/formal/tokens` (Alloy).** The committed model still holds the rules of change 0164, as its README states. The rules as built are those of change 0167 with the rotation edge of 0164 decision 10, and of archived change 0168 ([`changes/archive/2026-11-24-0168-token-fixes/`](../archive/2026-11-24-0168-token-fixes/change.md)): F1 (TOKX-I22, a recursive-revocation request whose caller is an impersonation bearer its own lineage started), TOKX-I20, F2 (TOKX-I19, the full revoke's walk over children minted with an unrecorded token of the user as `actor_token`), and FM-16 (the Token Service reads the user's invalidation level), landed in the specification commits `f0dcf5b8a` and `268d73131`. 0167's digest records a rerun of an uncommitted copy changed to its rules. A rerun of the committed model without the playground would reproduce the counterexamples that 0167 fixed, which the rule against rerunning a known counterexample forbids and which would say nothing about the rules as built. So 0196.S1 first rewrites the predicates to the rules as built, with upstream ID-token roots and Lenny-issued roots as separate kinds, and then removes the playground. Review 1's question Q8 (a) asks for the same rebuild before 0142 and 0149; under O13 this step owns it, and 0142 and 0149 link to it.

The model loses:

- the kind `PgMint`, the function `PG`, the operation `OpPg` and its line in the step relation, the predicate `pgMint`, the ceiling `Allowed`, and the intersection helper that only `pgMint` uses;
- the playground clauses of the other predicates: the caller checks `c not in PG` in `exchange`, `childMint`, `revokeReq`, `impersonate`, and `fullRevoke`, the `s not in PG + IMP` and `no (s + a) & (PG + IMP)` source checks, and the `PgMint` exclusions of the depth properties;
- `Rowless` as the 0164 rules define it, `kind.(Root + PgMint)`, which becomes the upstream ID tokens alone;
- the edge `ePlayground` and its use in `P3_derived_playground`;
- the properties `P1_playground_never_unrestricted` (commands `_built` and `L_..._built`), `P6_playground_never_a_source` (`_built` and `L_..._built`), and `P3_derived_playground` (`_built`, `_cut`, and `_edge`), the witness `show_playground_mint`, and the playground clause of `P4_revocation_authority` (`h not in PG`);
- the README's `pgMint` row, its **Playground ceiling** paragraph, and the rows of the playground's properties.

It then reruns, at the base scope and under the built rotation rule `RotEdge`, the checks that held in 0167's copy less the playground's, with every witness. The existing `_edge` commands it reruns are `P3_cascade_reaches_lineage_edge`, `P3_nothing_outside_lineage_edge`, `P3_derived_sm9_edge`, `P3_derived_through_rotation_edge`, `P3_derived_impersonation_edge`, `P3_every_lineage_root_revocable_edge`, `P4_revocation_authority_edge`, `P4_revoked_caller_cannot_revoke_edge`, and `O4_revocation_bounded_by_holding_edge`. It writes and runs new `_edge` commands for `P1_rule_a`, `P1_no_broader_than_subject`, `P1_no_broader_than_lineage_parent`, `P2_tenant_preserved`, `P2_cross_tenant_only_by_impersonation`, `P5_no_identity_escalation`, `P7_depth_monotone_along_lineage`, `P7_delegated_token_names_actor`, `P8_revoked_caller_cannot_mint`, `P9_lifetime_bounded_by_subject_and_actor`, `P9_impersonation_bounded_by_caller`, `P9_lifetime_bounded_by_lineage_parent`, and `P10_full_revoke_reaches_delegations`. The checks whose counterexamples the owner decided (CX-7, CX-8 under its old reading, and CX-12) are not rerun. The large-scope `L_` commands are not rerun, because 0165 recorded runs of 45 minutes and 48 hours for some of them; they are listed for the owner's other machine.

**`tests/formal/tokenconcurrency` (TLA+).** The model loses the operator `Pg(s)`, the kind `"pg"` in the dispatch of the request process (`op[self].kind \in {"exch", "pg"}`) and in the comment of the issuance block, `Pg("L")` in the third process of `cascade_issuance`, `Pg("A")` in the third process of `fullrevoke`, `{Pg(t) : t \in Have}` in `FreeOps`, which `free` uses, the playground row of the README's process table, and the playground clauses of the comments of `cascade_issuance.cfg` and `fullrevoke.cfg` and of the configuration table. The PlusCal translation is regenerated and committed, because `run.sh` refuses a stale translation. The model describes the rules as built under the variant `TF` (change 0168), and the reruns are `cascade_issuance`, `fullrevoke`, and `free` under `TF`, without `ImpersonationEndedOrInWindow`, whose counterexample decision 10 of 0168 settled, and with `ImpersonationEndedOrInWindowExceptFailedStart`. The other configurations do not include the playground mint and are not rerun.

The removal leaves the generated property tests of `tests/component/tokenproperties`, which mirror the Alloy properties, without the playground operation and its properties; 0196.S3 edits them.

## Worked example

In v1, after 0196.S3: `alice` runs `lenny up` on her laptop. The output names the gateway at `https://localhost:8443` and no playground. She follows the quickstart: `lenny session new --runtime echo --attach "hello"` creates a session and streams the reply, and `lenny session send` continues it. For a runtime with options she runs `lenny session new --runtime claude-code --options '{"model":"..."}' --attach`. A request to `https://localhost:8443/playground` answers `404`. Her colleague `bob` asks for a browser UI; the documentation's status page lists a first-party browser application under "Planned after v1".

Later, if a change takes up that item under O9 (a) and O10 (a): on a cluster at `https://lenny.acme.com`, the deployer registers the client ID `lenny-browser` at the identity provider with the redirect URI `https://lenny.acme.com/playground/callback`, and lists it as the audience alias of a registration whose `operations` cover the session routes, whose `roleCeiling` is `user`, and whose peer is the application's server. `carol` opens `https://lenny.acme.com/playground`, signs in, and the page calls the client API through the application's server, so each request is narrowed to the registration; a call to an admin route answers `403 OPERATION_NOT_PERMITTED_FOR_RESOURCE`, although `carol` holds `tenant-admin`. When she signs out, the page sends her ID token as the `subject_token` of a recursive-revocation request, and every gateway replica refuses it afterwards.

## Limits, and alternatives rejected

- **No browser UI in v1.** Under O1 (a) the quickstart, the first-session tutorial, and the `lenny up` walkthrough lose their browser step, and no program owns the post-v1 application. The CLI covers a session's creation and a runtime author's smoke test of §27.1, with `--options` for runtime options. The zero-install path those pages advertise does not work today, because `lenny up` does not enable the playground (T-27.2.3).
- **No browser-class client in Lenny's gate.** Under O5 (a) and in v1, no test of Lenny's release exercises a client that reads the event stream with `fetch` from a page, sends the upload secret from `crypto.getRandomValues`, or signs in through a browser.
- **A token in browser memory.** An injected script in an application on the gateway's origin reads the token the page holds and acts as the user until it expires or is revoked ("WP-6"). Under O9 (c) that token carries the user's full roles. Under O9 (a) it is capped by its registration, and under O10 (a) the route sets the page's security headers. The playground's `apiKey` mode already kept a pasted bearer in `sessionStorage`.
- **User invalidation.** A §11.4 hard disable or full revoke does not stop an identity provider's token on the routes that do not read the user row, for any client (O15).
- **Identity provider compatibility.** A browser token request needs CORS at the provider's token endpoint. A provider that refuses it needs the application's own server, which is outside Lenny.
- **No session caps for browser users.** The playground's duration and idle caps and its runtime list leave. A browser application sets `timeouts` in the create envelope, which the user can change, because the caps acted on a bearer whose holder could reach the same routes with the identity provider's token. A deployment that needs a boundary uses environments.
- **Revocation latency.** "WP-3" states the bound of the remaining path.
- **Rejected for v1: keep the playground as specified** (O1 (d), review 4's (a)). It keeps every item of "WP-1", and 0149.S6, 0149.S7, and 0138.S4 build more of it: a per-tenant login, cookie, chooser, and mint, and a REST rewrite of the UI. The 45 open T-27 findings, 13 of them High, would need placing, and 0138 would owe a redaction of the event stream in the inspector, which "RO-7" states without one.
- **Rejected for v1: keep it embedded with a browser-side login** (O1 (c), review 4's (b)). It removes the mint, the token type, the claim, the ceiling, and the revocation store, and keeps the embedded assets, `playground.enabled`, the CSP of §27.7, a component page, the UI code, its documentation, and its tests in Lenny. Every change to the client API would keep editing `app.js` and its tests, as 0138, 0140, and 0182 do today, and it needs the cap of O9 as much as a separate application does.
- **Rejected for v1: build the repository in v1** (O1 (b), review 4's (c) with P2 (b)). It adds a repository, its release, and its tests to the v1 program, which the removal does not need.

## Specification and non-specification changes

### Specification

This draft edits no `spec/` file. The build steps edit these statements.

| Section | Statement | Step |
| :-- | :-- | :-- |
| §24.17 session operations, the `lenny session new` row | `[--options <json>]` added: the JSON object is sent as `runtimeOptions` of the create envelope (§14) and validated against the runtime's `runtimeOptionsSchema` as for any client. | 0196.S2 |
| §27 Web Playground, §27.1 to §27.10, §27.3.1 | Under O12 (a), each heading becomes a full successor stub whose list names the `BROWSER` page; the content is removed ("WP-1"). | 0196.S3 |
| `spec/components/web-playground.md` (`PLAY`) | Deleted, with its rows in `spec/conventions.md` and `spec/components/index.md`; the code retired by a `retired` front-matter entry `PLAY: removed by change 0196` on the page that owns the shared browser login, which `spec/registry.json` records. | 0196.S3 |
| `spec/capabilities/tenancy-and-access/browser-sessions.md` (`BROWSER`) | Summary and "Content today" rewritten for the shared browser login ("WP-2"), with the rows in `spec/conventions.md`, `spec/capabilities/tenancy-and-access/index.md`, and `spec/registry.json`. | 0196.S3 |
| `spec/capabilities/tenancy-and-access/authentication.md` (`AUTHN`) summary, with its rows in `spec/conventions.md` and the area index | "and the playground's session" removed. | 0196.S3 |
| §10.2 **Playground auth paths and `origin: "playground"` JWT claim.**, **Playground mint invariants**, **Playground mint failure modes**, and the playground bearer under **Signing topology** | Removed; **Signing topology** names the bootstrap admin credential and impersonation. | 0196.S3 |
| §10.3 startup-configuration validation table | The `playground.devTenantId` row removed. | 0196.S3 |
| §11.4 **Full revoke propagation mechanism:** note | "and revokes the user's playground sessions" removed. | 0196.S3 |
| §11.5 credential list and **Replay admission.** | "a playground bearer" and the `playground.allowedRuntimes` boundary removed, editing the text 0178 landed. | 0196.S3 |
| §12.4 key table and the exception paragraph | The `pg:*` rows and the `pg:sess-tenant:{session_id}` exception removed. | 0196.S3 |
| §15.1 **Web playground auth endpoints.**, `LENNY_PLAYGROUND_BEARER_TYPE_REJECTED`, `LENNY_PLAYGROUND_WRONG_AUTH_MATERIAL`, `LENNY_PLAYGROUND_DEV_TENANT_INVALID`, `LENNY_PLAYGROUND_DEV_TENANT_REQUIRED`, `LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED`, and the playground sentence of `SCOPE_FORBIDDEN` | Removed. | 0196.S3 |
| §15.1 **Browser clients.** | Added, as "WP-4" and "WP-6" state under O9 and O10. | 0196.S3 |
| §17.6 `playground.devTenantId` schema entry, **Ordering with `playground.devTenantId`.**, and the **Checks performed** rows `playground.devTenantId format and presence` and `playground.apiKeyMode` | Removed. | 0196.S3 |
| §6.2 **Origin-scoped override** | Removed. | 0196.S3 |
| §25.4 "Authentication" rule 7, and the references to it in rules 4 and 5 | Removed, unless 0195 has removed the section. | 0196.S3 |
| `spec/interfaces/gateway-seams.md` `GWSEAM-AdmitRouteReplay` and the route note on handlers that dispatch by method; `spec/catalogs/api-operations.md` | The playground runtime boundary and "as the playground's handlers" removed; the catalog regenerated. | 0196.S3 |
| `spec/interfaces/gateway-seams.md` `GWSEAM-IsBearerRevoked` | Kept, and stated as served from the gateway's revocation cache, returning an error while the cache is stale, on which the caller closes the connection ("WP-3"). | 0196.S3 |
| `spec/interfaces/gateway-seams.md` `GWSEAM-RequestCaller` | "the identifier and origin of the bearer it presented" loses "and origin". | 0196.S3 |
| `spec/components/gateway/index.md` GW-R2 | "The web playground may import the packages its token mint reads: the JWT package, the issued-token store, and the tenant store." removed. | 0196.S3 |
| `spec/cross-cutting/security-model.md`, `spec/capabilities/sessions/session-lifecycle/session-end.md`, `spec/interfaces/deployment-configuration/index.md` "Content today" lists | The §27 entries removed. | 0196.S3 |
| §10.2 **Session capability context:** (the label renamed for what the paragraph describes, the signer of every Lenny-issued JWT) and **JWT claims** (`expiry`, the `typ` values, the `session_capability` bullet, the normalization's clearing of `origin`, the validators that match on `typ`) and step 3 of key rotation | `session_capability` and `origin` removed; the playground expiry rule removed; the statement that a pod holds no client bearer and authenticates as the boundary table states is kept. | 0196.S3 |
| §13.3 **Lineage of derived tokens.**, **Client authentication on `/v1/oauth/token`.**, **Token rule properties.** 1 to 6, the `typ` row of the claim table | The playground bearer, its parent link, its depth exemption, its caller refusal, and property 6 removed. | 0196.S3 |
| §12.2 `TokenIssuanceStore` (`parent_jti`) | "and the pasted subject for a playground bearer" removed. | 0196.S3 |
| §25.1 **Playground-allowed scope set.** | Removed. | 0196.S3 |
| §16.7 `token.revoked` | "including the playground bearers minted from it" removed. | 0196.S3 |
| §17.8.2 Capacity Tier Reference | The playground bearer's refresh lead and "the deployment's playground" holders removed. | 0196.S3 |

### Non-specification changes

| Path | Change | Step |
| :-- | :-- | :-- |
| `tests/formal/tokens` | Brought to the rules as built, then the playground removed ("WP-8"). | 0196.S1 |
| `tests/formal/tokenconcurrency` | The playground operation removed and the translation regenerated ("WP-8"). | 0196.S1 |
| `pkg/embedded/localcli/session.go`, `sdks/client/go/lenny/types.go` | `lenny session new --options <json>` and the `RuntimeOptions` field of `CreateSessionRequest` ("WP-1", §27.1's purposes). | 0196.S2 |
| `pkg/gateway/playground` (with `ui/`) | Deleted. | 0196.S3 |
| `pkg/gateway/core/session/sessionserver/playground_caps.go`, `pkg/preflight/playground.go`, `cmd/lenny-gateway/playground_oidc.go`, `cmd/lenny-gateway/playground_seams.go`, `pkg/gateway/platformtools/mcp/playground_redact.go` | Deleted, with their calls in `websocket.go` and `websocket_attach.go`. | 0196.S3 |
| `pkg/auth/authmw/auth.go` | `PlaygroundRevocationChecker` and the `PlaygroundRevocations` option removed. | 0196.S3 |
| `pkg/gateway/api/wsbearer` and its install in `cmd/lenny-gateway/httpsurface.go` | Deleted under O11 (a); kept until 0138.S6, with its statement moved to `GWAPI`, under O11 (b). | 0196.S3 |
| `pkg/gateway/seam/tools_policy.go` (`Caller.Origin`), `pkg/gateway/api/pipeline/callers.go`, `pkg/gateway/core/session/sessionserver/session_response.go` (`origin`), `pkg/session/sessionstore/pgstore/pgstore.go` (`Origin` of the stored envelope), `pkg/gateway/platformtools/mcptools/upload_secrets.go` (the holder's origin) | The origin removed. | 0196.S3 |
| `pkg/gateway/platformtools/mcptools/mcptools_register.go`, `sdks/client/go/lenny/mcp.go` | The `playground_client_closed` reason removed from the cancel tool's description and the SDK comment. | 0196.S3 |
| `pkg/gateway/api/admin/users.go` | The response fields `playgroundSessionsRevoked` and `playgroundRevocationError` removed. | 0196.S3 |
| `cmd/lenny-gateway/testdata/route-table.golden`, `startup-order.golden` | The `/playground` routes and `WithPlaygroundRevocation` removed. | 0196.S3 |
| `.gitleaks.toml` | The allowlist entry for `playground_redact_internal_test.go` removed with the file. | 0196.S3 |
| Comments in `pkg/storage/rediskeys/rediskeys.go`, `pkg/audit/adminaudit`, `pkg/preflight/volume_encryption.go`, `pkg/gateway/replica/gatewaymetrics/gatewaymetrics.go`, `pkg/gateway/platformtools/mcp/mcp.go`, `tests/testinfra/opsprocess/tokens.go`, `tests/registers/gateway-layout.yaml`, and the `Hijack` comments of `pkg/gateway/api/correlation`, `ratelimit`, and `recover` | The playground references removed or reworded. | 0196.S3 |
| `pkg/gateway/platformtools/mcp/websocket.go`, `cmd/lenny-gateway/httpsurface.go` | The playground-origin watcher and its `SetWebSocketAuth` wiring removed; `seam.BearerRevocations` served by an adapter over the gateway's revocation cache. | 0196.S3 |
| `cmd/lenny-ops/revocation.go` | `playgroundRefusal` removed, unless 0195 has removed `lenny-ops`. | 0196.S3 |
| `pkg/gateway/api/admin/users_invalidate.go`, `tenants.go`, `users.go` | `UserPlaygroundRevoker`, `WithPlaygroundRevocation`, and the fan-out removed. | 0196.S3 |
| The session server, `sessionidle`, `sessionage`, `watchdog`, `pkg/session/sessionrow` | The caps, `requirePlaygroundRuntimeVisible`, the replay boundary, the idle override, and `Origin` removed. | 0196.S3 |
| `cmd/lenny-gateway` (`httpsurface.go`, `authposture.go`, `startupgates.go`, `startup_validation.go`, `config_parse.go`, `flags.go`, `adminrouter.go`, `auth_seams.go`, `workers.go`, `wiring_fields.go`, `token_signing.go`, `main.go`, `controlserver.go`, `testdata/flag-surface.golden`) | The playground wiring and flags removed, `--capability-token-ttl-seconds` among them. | 0196.S3 |
| `cmd/lenny-preflight/main.go`, `pkg/preflight/run.go`, `pkg/chart/values/values.go`, `pkg/api/errorclassify/errorclassify.go` | The playground rows, values, and codes removed. | 0196.S3 |
| `charts/lenny/values.yaml`, `values.schema.json`, `templates/gateway-deployment.yaml`, `templates/preflight-job.yaml`, `templates/token-service-deployment.yaml` (comment), and their tests | The `playground:` block and the flags removed; `--token-revocation-timeout-ms` rendered on the gateway unconditionally (TOKX-I23). | 0196.S3 |
| `tests/static/lint/gatewaylayout` (`layout.go`, `confined.go`, `doc.go`, `check_test.go`), `tests/static/lint/gatewaywiring/wiring_test.go` | `PartPlayground` and the `Playground` mark removed. | 0196.S3 |
| `tests/registers/golangci-lint-findings.yaml`, `tests/registers/spec-section-citations.yaml`, `tests/registers/skip-reasons.yaml` | The rows for `pkg/gateway/playground`, `tests/contract/playground`, and `TestPlaygroundRevocation` removed. | 0196.S3 |
| `tests/testinfra/security/zap/lenny-policy.xml`, `tests/testinfra/sessiondriver/sessiondriver.go` | The playground entries removed. The Cookie Slack Detector's exemption, whose reason reads "cookies are scoped to playground only", is judged again, because the shared browser login and the account-link flow set cookies. | 0196.S3 |
| `pkg/gateway/ARCHITECTURE.md`, `.claude/rules/code-best-practices.md` | The playground part and its allowance removed. | 0196.S3 |
| `TESTING.md` | §14.12 Web playground, the `playground` row of the e2e scenario table, the `playground_revocation` load scenario, the `playground/` line of the tree, and the playground in the docs tier's quick-start item removed. | 0196.S3 |
| `pkg/auth/auth.go`, `pkg/auth/jwt/jwt.go`, `pkg/auth/jwt/oidc.go`, `pkg/auth/jwt/capabilityttl.go` | `TokenSessionCapability`, `OriginPlayground`, and the `Origin` claim removed. | 0196.S3 |
| `pkg/tokenexchange/tokenexchange.go` | `TypeSessionCapability`, `OriginPlayground`, `Token.Origin`, and `refusePlaygroundSources` removed. | 0196.S3 |
| `pkg/tokenservice/tokenservice.go` | The caller refusal and the `session_capability` branches of `classifyExchangeType` and `classifyRejectedExchangeType` removed. | 0196.S3 |
| `pkg/common/scopes/scopes.go` | `runtimes`, `pools`, and `Set.Intersect` removed. | 0196.S3 |
| `pkg/storage/issuedtokenstore` | `RecordWithSources` removed, with the playground comments of `exchange_recheck.go` and `recheck.go`. | 0196.S3 |
| `tests/component/tokenproperties` | The playground operation and its properties removed. | 0196.S3 |
| `scripts/refactor/manifest` | No edit: the row that maps `pkg/gateway/mcpfabric/playground` to `pkg/gateway/playground` records a move of 0117.S4. | None |

0196.S3 touches `tests/static/`, `tests/registers/`, and `.gitleaks.toml`, so its branch is reviewed with the `review` skill before it merges, under "Review changes to the merge gate" in `.claude/rules/git-workflow.md`.

## Edits to other changes

`changes/README.md` states that a change does not stage edits. The owner set aside that rule for this change on 2026-12-01: "Do not modify any other changes yet -just stage those edits in the new draft designs." A records step applies the edits below after the owner settles the open decisions of this change, under "Decisions, planned changes, and the specification in step" in `.claude/rules/working-practices.md`; an edit that a declined option makes moot is dropped then. Each entry names the file, the location by heading and quoted text, the current text, the replacement, and the reason.

The search behind this section ran `git grep -i` over every file under `changes/` outside `archive/`, this change, and 0195, for `playground`, `session_capability`, `OriginPlayground`, `origin: "playground"`, `origin=playground`, `playground_allowed_scope`, `pg:revoked`, `pg:sess`, `lenny_playground`, `/v1/playground`, `devTenantId`, `authMode`, `PLAY`, and `BROWSER`, on 2026-12-01.

### 0138 rest-only client API

1. `change.md`, "Scope", the bullet that opens "The session commands of `lenny session`".
   - Current: "The session commands of `lenny session`, the client SDKs, and the web playground speak REST and the event stream ("RO-7")."
   - Replacement: "The session commands of `lenny session` and the client SDKs speak REST and the event stream ("RO-7")."
   - Reason: the playground leaves Lenny in 0196.S3.
2. `change.md`, "Scope", the table row whose second cell begins "The client SDKs' MCP clients".
   - Current: "The client SDKs' MCP clients and the playground's MCP chat stream ("MP-7", "MP-9")."
   - Replacement: "The client SDKs' MCP clients ("MP-7")."
   - Reason: the playground's chat stream leaves with the playground.
3. `change.md`, "High-level design", the sentence that opens "Lenny's own CLI, SDKs, and playground".
   - Current: "Lenny's own CLI, SDKs, and playground use REST and the event stream, so Lenny's own clients exercise the contract that third parties use ("RO-7")."
   - Replacement: "Lenny's own CLI and SDKs use REST and the event stream, so Lenny's own clients exercise the contract that third parties use ("RO-7")."
   - Reason: as item 1. The diagram label "lenny CLI, SDKs, playground" in the same section becomes "lenny CLI, SDKs".
4. `change.md`, "Requirements", row ROR-7.
   - Current: "The `lenny session` commands, the client SDKs, and the web playground use only the client API."
   - Replacement: "The `lenny session` commands and the client SDKs use only the client API."
   - Reason: as item 1.
5. `change.md`, "RO-1 The client contract", **One client API [design].**
   - Current: "the RFC 9728 metadata of R9, the playground's assets and token routes, and nothing else on the client listener."
   - Replacement: "and the RFC 9728 metadata of R9, and nothing else on the client listener."
   - Reason: the assets and the mint leave in 0196.S3.
6. `change.md`, "RO-2 REST additions", the sentence that opens "`lenny session interrupt` calls the route".
   - Current: "`lenny session interrupt` calls the route and, on either code, reports it and names `lenny session suspend`; the playground's Stop button calls the route and falls back to the suspend route on either code ("RO-7")."
   - Replacement: "`lenny session interrupt` calls the route and, on either code, reports it and names `lenny session suspend` ("RO-7")."
   - Reason: as item 1.
7. `change.md`, "RO-4", **Findings behind the rules [source].**
   - Current: "a token for the REST audience, a playground bearer, or another adapter's token."
   - Replacement: "a token for the REST audience or another adapter's token."
   - Reason: no playground bearer exists after 0196.S3.
8. `change.md`, "RO-4", table row `audienceAliases`.
   - Current: "The chart refuses the REST or playground client ID and an alias that another registration lists."
    - Replacement: "The chart refuses the REST client ID as an alias, and an alias that another registration lists. The client API never accepts an alias as a `rest` audience."
    - Reason: the playground's client ID was the REST client ID. Under O9 (a) of 0196, a browser application has its own client ID, listed as an alias, and its tokens must not reach the client API outside its registration.
9. `change.md`, "RO-4", **Eligibility and capability tags [design].**
   - Current: "Token exchange at `/v1/oauth/token`, both playground mints, the impersonation mint, the identity-source routes,"
   - Replacement: "Token exchange at `/v1/oauth/token`, the impersonation mint, the identity-source routes,"
   - Reason: the playground mints leave.
10. `change.md`, "RO-4", **Enforcement [design].**
    - Current: "refusing `/v1/admin/`, `/v1/oauth/`, `/v1/playground/`, and `/playground/`."
    - Replacement: "refusing `/v1/admin/` and `/v1/oauth/`."
    - Reason: the gateway serves neither playground prefix after 0196.S3; a future playground subchart is routed by ingress and never reaches the gateway.
11. `change.md`, "RO-4", **Minting refusals [design].**
    - Current: "So do `POST /v1/playground/token`, the playground's cookie exchange, and the impersonation mint, each with `403 OPERATION_NOT_PERMITTED_FOR_RESOURCE`."
    - Replacement: "So does the impersonation mint, with `403 OPERATION_NOT_PERMITTED_FOR_RESOURCE`."
    - Reason: as item 9.
12. `change.md`, "RO-4", **External origins [design].**
    - Current: "so that the adapter's responses never share an origin with the client API or the playground."
    - Replacement: "so that the adapter's responses never share an origin with the client API."
    - Reason: as item 1.
13. `change.md`, "RO-4", **Same-origin browser rules [design].**
    - Current: "An adapter on the gateway's origin shares that origin with the client API and the playground in a browser."
    - Replacement: "An adapter on the gateway's origin shares that origin with the client API in a browser. A subchart that serves HTML on the gateway's origin meets these rules, except a browser application that the deployer routes there under §15.1 **Browser clients.**, whose route sets the page's security headers."
    - Reason: O10 (a) of 0196 lets a trusted browser application serve HTML on the gateway's origin and keeps this rule for every other subchart.
14. `change.md`, "RO-4", **Adapter obligations [design].**, the last bullet.
    - Current: "In the compose stack it binds loopback, and the development playground's mint is unreachable through it."
    - Replacement: "In the compose stack it binds loopback."
    - Reason: the mint leaves.
15. `change.md`, "RO-4", **Why the MCP rule holds [inference].**
    - Current: "a REST-audience token and a playground bearer lack the effective audience under `audienceRule: resource`,"
    - Replacement: "a REST-audience token lacks the effective audience under `audienceRule: resource`,"
    - Reason: as item 7.
16. `change.md`, "RO-6 Conformance", the authorization bullet.
    - Current: "a token for the REST audience, a playground bearer, and another adapter's token are each refused through the adapter" and "The adapter's token is refused at token exchange, at both playground mints, and at `lenny-ops`."
    - Replacement: "a token for the REST audience and another adapter's token are each refused through the adapter" and "The adapter's token is refused at token exchange and at `lenny-ops`."
    - Reason: as items 7 and 9.
17. `change.md`, "RO-7 Lenny's own clients", **Web playground [design].**
    - Current: the paragraph from "**Web playground [design].** The chat pane sends with" to "as MP-9 already removes them."
    - Replacement: removed, with one sentence in its place: "The web playground leaves Lenny under [0196](../0196-playground-out-of-core/change.md) and becomes a separate repository after v1."
    - Reason: 0196.S3 removes the playground before 0138.S4. The inspector's missing redaction of the event stream, which review 4 found, has no subject afterwards.
18. `change.md`, "RO-11 What leaves Lenny", **Lenny's MCP clients:**
    - Current: "the client SDKs' MCP clients and the CLI's and playground's MCP use."
    - Replacement: "the client SDKs' MCP clients and the CLI's MCP use."
    - Reason: as item 1.
19. `change.md`, "RO-12 What simplifies", **The playground.**
    - Current: "- **The playground.** It drops the WebSocket and the MCP bearer wording and uses the same calls as the SDKs."
    - Replacement: removed.
    - Reason: as item 17.
20. `change.md`, "Specification changes", the §10.2 row.
    - Current: "the minting refusals for token exchange under every grant, both playground mints, and the impersonation mint," and "The boundary row, `session_capability`, the playground paragraph, and **Session ownership.** rules 1, 5, 6, and 7 restated for REST."
    - Replacement: "the minting refusals for token exchange under every grant and the impersonation mint," and "The boundary row and **Session ownership.** rules 1, 5, 6, and 7 restated for REST."
    - Reason: 0196.S3 removes the playground paragraph and `session_capability`.
21. `change.md`, "Specification changes", the §27 row.
    - Current: "| [§27 Web Playground](../../spec/27_web-playground.md) | REST and SSE; §27.3.1's heading becomes "OIDC cookie-to-bearer exchange" through the anchor-redirect map. |"
    - Replacement: removed.
    - Reason: 0196.S3 replaces §27's body.
22. `change.md`, "Specification changes", the sentence that opens "The placeholder pages already list this change".
    - Current: "for CAPI, CAPIMSG, CAPISES, CAPIEVT, INPUT, AUTHZ, PLAY, COMPAT, CLI, and IFMAP."
    - Replacement: "for CAPI, CAPIMSG, CAPISES, CAPIEVT, INPUT, AUTHZ, COMPAT, CLI, and IFMAP."
    - Reason: 0196.S3 deletes the `PLAY` page.
23. `change.md`, "Documentation", **Clients (operator).**
    - Current: "`docs/operator-guide/web-playground.md` states the REST and SSE chat stream."
    - Replacement: removed.
    - Reason: 0196.S3 removes the page.
24. `change.md`, "Tests", the `e2e_kind` row and the `security` row.
    - Current: "the playground's chat stream over SSE;" in the `e2e_kind` row, and "a REST-audience token, a playground bearer, and another adapter's token are refused through each adapter; an `adapter-only` token and a narrowed request are refused at token exchange under every grant and as `actor_token`, at both playground mints, at the impersonation mint, and at `lenny-ops`;" in the `security` row.
    - Replacement: the first clause removed; the second becomes "a REST-audience token and another adapter's token are refused through each adapter; an `adapter-only` token and a narrowed request are refused at token exchange under every grant and as `actor_token`, at the impersonation mint, and at `lenny-ops`;".
    - Reason: as items 7, 9, and 17.
25. `change.md`, "Instructions for reviewers of other designs".
    - Current: "Replace the playground of MP-9 with "RO-7"." in the 0134 entry; "`session_capability` is described as a client API bearer;" in the 0142 entry; and "the playground caps follow "RO-7"." in the 0144 entry.
    - Replacement: the first becomes "MP-9 leaves Lenny with the playground under [0196](../0196-playground-out-of-core/change.md)."; the second and third clauses are removed.
    - Reason: 0196.S3 removes `session_capability` and the caps.
26. `decisions.md`, "Open decisions", **O15. Which revocations close an open event stream.**
    - Current: "In the tree only playground bearers have a `jti` revocation store (`pkg/auth/authmw/auth.go` checks it for bearers whose origin is the playground)," and the options "(a) The playground revocation store and the Token Service's revocation of the bearers it issues, impersonation bearers included, ..." and "(c) The playground store alone; every other bearer closes at `exp`."
    - Replacement: the first becomes "In the tree the gateway's revocation cache covers the bearers the Token Service records in `issued_tokens`, and a second store covered playground bearers until [0196](../0196-playground-out-of-core/change.md) removed it,"; option (a) becomes "(a) The Token Service's revocation of the bearers it issues, impersonation bearers included, ..."; option (c) is removed, and the recommendation is unchanged.
    - Also: "checked on an open stream at the interval at which the WebSocket checks today (2 seconds)" becomes "checked on an open stream every 2 seconds", because the WebSocket watcher leaves in 0196.S3.
    - Reason: review 4, "Member changes": option (c) has no subject, and (a) reduces to the Token Service's revocation ("WP-3"). 0196.S3 serves `GWSEAM-IsBearerRevoked` from the gateway's revocation cache, which today only the playground's store serves, so the stream proxy's call has a server under (a) whichever of 0138.S1 and 0196.S3 lands first.
27. `decisions.md`, "Open decisions", **O20.**
    - Current: "0138.S6 goes last "so that the MCP surface and the playground never disappear between steps"."
    - Replacement: "0138.S6 goes last "so that the MCP surface never disappears between steps"."
    - Reason: as item 28.
28. `steps.md`, 0138.S4 and 0138.S6.
    - Current: "Lenny's clients on REST: SDKs, CLI, and playground ("RO-7")." in 0138.S4, which has `depends-on: [0138.S1]`; and "This step goes last so that the MCP surface and the playground never disappear between steps, although Lenny has no deployments to protect." in 0138.S6.
    - Replacement: "Lenny's clients on REST: SDKs and CLI ("RO-7"). It lands after 0196.S3, which removes the playground, so it rewrites no playground code.", with `depends-on: [0138.S1, 0196.S3]`; and "This step goes last so that the MCP surface never disappears between steps, although Lenny has no deployments to protect."
    - Reason: O7 (a) of this change.
29. `steps.md`, 0138.S6, the paragraph that opens "Under decision 8 of [0117]".
    - Current: "With the attach stream and `/mcp/v1/ws`, it removes their calls of `GWSEAM-SessionAccessible`, `GWSEAM-RequestCaller`, and `GWSEAM-IsBearerRevoked`, which other callers keep (the stream proxy calls the last two for the stream close of "RO-1" from 0138.S1), and the bearer carrier in `pkg/gateway/api/wsbearer`."
    - Replacement: "With the attach stream and `/mcp/v1/ws`, it removes their calls of `GWSEAM-SessionAccessible` and `GWSEAM-RequestCaller`, which other callers keep (the stream proxy calls `GWSEAM-RequestCaller` and `GWSEAM-IsBearerRevoked` for the stream close of "RO-1" from 0138.S1)."
    - Reason: 0196.S3 removes the WebSocket's call of `GWSEAM-IsBearerRevoked` with the playground watcher and, under O11 (a) of 0196, deletes `pkg/gateway/api/wsbearer`. Under O11 (b) the clause on `wsbearer` stays.
30. `change.md`, "RO-7 Lenny's own clients", the `lenny session` table, the first row.
    - Current: "| `lenny session new --runtime <name> [--attach] [--workspace <dir>] [--file <path>]...` |"
    - Replacement: "| `lenny session new --runtime <name> [--attach] [--workspace <dir>] [--file <path>]... [--options <json>]` |", with the mapping cell adding "and `--options` sent as `runtimeOptions`".
    - Reason: 0196.S2 adds the flag in §24.17.

No edit, with reason: the "Labels from other designs" row for MP-1 to MP-9 glosses 0134 accurately; the inventory rows under "Current state: inventory" ("Specification", "Documentation", "Tree", "Root records and tests") describe the tree before the program and go stale by the rule of "Reading the program"; `evidence/REPORT.md` and `review-history.md` are records of what was found and decided.

### 0149 tenant scoping and identity

1. `change.md`, "Terms from other designs and the platform", row "Lenny-issued token, Lenny key set, and `subject_token`".
   - Current: "through the token exchange at `/v1/oauth/token` ([§13.3](../../spec/13_security-model.md#133-credential-flow)), the playground mint, or the impersonation mint."
   - Replacement: "through the token exchange at `/v1/oauth/token` ([§13.3](../../spec/13_security-model.md#133-credential-flow)) or the impersonation mint."
   - Reason: the playground mint leaves in 0196.S3.
2. `change.md`, same table, row "Playground and its mint modes".
   - Current: the row that opens "| Playground and its mint modes | Lenny's web playground".
   - Replacement: removed.
   - Reason: as item 1.
3. `change.md`, "High-level design", **Login routing (TS-7).**
   - Current: "Per-tenant URLs and metadata documents tell MCP clients and the playground which issuers a tenant accepts."
   - Replacement: "Per-tenant URLs and metadata documents tell MCP clients which issuers a tenant accepts."
   - Reason: as item 1.
4. `change.md`, "TS-3", **Groups on Lenny-issued tokens.**
   - Current: "The playground mint already copies the subject's groups."
   - Replacement: removed.
   - Reason: as item 1.
5. `change.md`, "Client delegation limits (decision 26)", **Which fields the wiring reaches.**
   - Current: "§27.4's playground sets it, and TS-3 refuses and removes nothing there."
   - Replacement: removed.
   - Reason: §27.4 leaves in 0196.S3.
6. `change.md`, "Identity source record (TS-6)".
   - Current: "PKCE with no secret is the default, as `buildPlaygroundOIDC` does today."
   - Replacement: "PKCE with no secret is the default."
   - Reason: `buildPlaygroundOIDC` leaves in 0196.S3.
7. `change.md`, "Identity source record (TS-6)", **Retiring.**
   - Current: "It ends playground records from the source."
   - Replacement: removed.
   - Reason: no playground record exists after 0196.S3.
8. `change.md`, "Verifier registry", the paragraph that lists where the active-source check sits.
   - Current: "in the browser resolver, in `/v1/playground/token` in both playground mint modes, and in the impersonation mint, so it covers Lenny-issued tokens too. `mintOIDC` has no token to read, so it compares the playground record's issue time with `tokens_not_before`. `mintAPIKey` calls the verifier directly and `completeMint` stamps a new `iat` today, so without this check a mint during retirement would produce a token that survives reactivation."
   - Replacement: "in the browser resolver, and in the impersonation mint, so it covers Lenny-issued tokens too."
   - Reason: as item 1.
9. `change.md`, "Verifier registry", the sentences that open "TS-2 closes F-13.3.27".
   - Current: "TS-2 closes F-13.3.27: `/v1/oauth/token` refuses a playground-origin `subject_token`, the token being exchanged, because `mintToken` drops `origin` and `lenny-ops` would otherwise accept the result. It reverses `TestPlaygroundOriginSubjectTokenAccepted_spec_13_3` and the `authenticateCaller` comment that pin today's behaviour."
   - Replacement: removed.
   - Reason: 0164.S1 built the refusal (`refusePlaygroundSources` in `pkg/tokenexchange/tokenexchange.go`; TOKX-I4 closed fixed), the test the text names no longer exists, and 0196.S3 removes the refusal with the claim and closes F-13.3.27 as obsolete.
10. `change.md`, "Issuer pin and proof", **A row with no pin on a listed issuer.**
    - Current: "its SCIM credentials are revoked, and its playground records end."
    - Replacement: "and its SCIM credentials are revoked."
    - Reason: as item 7.
11. `change.md`, "Browser login (TS-6)", the opening paragraph.
    - Current: "The playground, the sign-in proof, and the link start page under [`0151-user-credential-delivery`, "Flow"](../0151-user-credential-delivery/change.md#flow) all use this path,"
    - Replacement: "The sign-in proof and the link start page under [`0151-user-credential-delivery`, "Flow"](../0151-user-credential-delivery/change.md#flow) use this path,"
    - Reason: review 4's keep list; the shared login stays for these two.
12. `change.md`, "Browser login (TS-6)", item 1 **One resolver.**
    - Current: "`extractSubject`'s read of raw claims goes away, so a bare playground login with `tenant_id: acme` on a broker token gets `TENANT_ISSUER_MISMATCH`."
    - Replacement: "A login at the deployment source whose broker token carries `tenant_id: acme` for a pinned tenant gets `TENANT_ISSUER_MISMATCH`."
    - Reason: `extractSubject` leaves in 0196.S3; the property stays for the shared login.
13. `change.md`, "Browser login (TS-6)", item 5 **Exchange, then resolve.**
    - Current: "The ID token and nonce then go through the resolver."
    - Replacement: "The token request follows no redirect. The ID token and nonce then go through the resolver."
    - Reason: F-27.3.17 records that the playground's token request follows redirects; it closes as obsolete in 0196.S3, and the shared login keeps the rule.
14. `change.md`, "Browser login (TS-6)", item 6 **Cookies.**
    - Current: "The playground session cookie is scoped per tenant in TS-7, by path under `/t/{tenantId}/playground/`, with the mint moved under that prefix, because a browser does not send a cookie scoped to `/playground/` to `/v1/playground/token`. A silent login at a hostile source, one the IdP completes with no user interaction because the browser already has a session there, then cannot replace a session on another tenant."
    - Replacement: removed.
    - Reason: the playground session cookie and mint leave; F-27.3.18 closes as obsolete in 0196.S3.
15. `change.md`, "Login routing (TS-7)", table row "Playground".
    - Current: "| Playground | `/t/{tenantId}/playground`, or an email domain typed on the shared page when the source has verified domains | Login follows "Browser login". A tenant with several sources gets a chooser. |"
    - Replacement: removed.
    - Reason: as item 1.
16. `change.md`, "Findings carried from the remediation plan", **0149.S6, F-27.3.16.**
    - Current: "**0149.S6, F-27.3.16.** The playground's OIDC state cookie is signed with a key random per gateway process, so a callback that another replica serves fails. The step's rewrite of the browser login keeps the flow state in a single-use server-side record that any replica reads, keyed by the state value, rather than in a per-process key, and the key that 0124 removes is not used **[design]**."
    - Replacement: "**0149.S6, the login state record.** The shared browser login keeps its flow state in a single-use server-side record that any replica reads, keyed by the state value, and the key that 0124 removes is not used **[design]**. F-27.3.16, the playground's state cookie signed with a key random per gateway process, closes as obsolete in [0196.S3](../0196-playground-out-of-core/steps.md#steps)."
    - Reason: the defect's code leaves; the design that answered it stays.
17. `change.md`, same section, **0149.S6, the playground rows of F-12.4.40.**
    - Current: "The §12.4 **Failure behavior per use case:** table gains rows for the playground's revocation markers and its login state;"
    - Replacement: label "**0149.S6, the login state row of F-12.4.40.**", text "The §12.4 **Failure behavior per use case:** table gains a row for the browser login's state record;"
    - Reason: the revocation markers leave ("WP-3").
18. `change.md`, same section, **0149.S7, F-27.3.12, F-27.3.13, and F-10.2.28.**
    - Current: the bullet.
    - Replacement: removed.
    - Reason: F-27.3.12, F-27.3.13, and F-10.2.28 close as obsolete in 0196.S3.
19. `change.md`, "Scenarios", **A compromised source is retired.**
    - Current: "the attacker asserts `tenant-admin`, mints a SCIM credential, and opens a playground session." and "the credential and the playground record are revoked,"
    - Replacement: "the attacker asserts `tenant-admin` and mints a SCIM credential." and "the credential is revoked,"
    - Reason: as item 7.
20. `change.md`, "Defects found while verifying".
    - Current: the closer "TS-6" of the F-27.3.17 row, "- F-27.3.18 (High, TS-7):", and "- F-13.3.27 (Medium, TS-2):".
    - Replacement: "0196.S3 (obsolete)" for F-27.3.17, F-27.3.18, and F-13.3.27.
    - Reason: the defects close with the code they describe.
21. `change.md`, "Specification sections affected".
    - Current: "§12.4 **Failure behavior per use case:** (the playground rows), §12.8 (the playground session store in the scope table), and §27.3 (the server-side login state and the mint under `/t/{tenantId}`)." and the bullet "- §13.3: refusal of a playground-origin `subject_token`."
    - Replacement: "§12.4 **Failure behavior per use case:** (the browser login's state row) and the `BROWSER` page (the server-side login state)." and the bullet removed.
    - Reason: the playground's store and mint leave; the login state moves to `BROWSER` ("WP-2").
22. `change.md`, "Documentation".
    - Current: the row "| `operator-guide/web-playground.md` | Per-source login, and a correction to its statement that exchanging a playground bearer succeeds, since TS-2 refuses it. |" and, in the `client-guide/authentication.md` row, "and states the per-tenant MCP and playground URLs."
    - Replacement: the row removed, and "and states the per-tenant MCP URLs."
    - Reason: 0196.S3 removes the page.
23. `change.md`, "Tests".
    - Current: in `component`, "its IdP tokens, Lenny-issued tokens, SCIM credentials, and playground records stop"; in `integration`, "and §27.4's playground payload still creates a session.", "A playground-origin `subject_token` is refused.", "A bare playground login and the link start page go through the resolver", "revokes SCIM credentials and playground records", and "a playground login whose callback another replica serves completes (F-27.3.16)"; in `security`, "- A broker token cannot reach a pinned tenant through the bare playground login.", "Both playground mint modes and the impersonation mint refuse a subject of a retired or suspended source, a playground record older than `tokens_not_before` mints nothing, and one with no directory row under `require_directory_row`.", "on the playground and the link start page.", and "the playground mint refuses a tenant the registry refuses, a revocation in single-tenant mode is found at use, and a rejected mint whose audit row cannot be written answers `500` (F-27.3.12, F-27.3.13, F-10.2.28)".
    - Replacement: "its IdP tokens, Lenny-issued tokens, and SCIM credentials stop"; the second and third sentences removed; "The link start page goes through the resolver"; "revokes SCIM credentials"; "a browser login whose callback another replica serves completes"; "- A broker token cannot reach a pinned tenant through the bare login of the link start page."; "The impersonation mint refuses a subject of a retired or suspended source, and one with no directory row under `require_directory_row`."; "on the link start page."; and the last clause removed with its finding identifiers.
    - Reason: the playground's tests leave with it; the shared login keeps its tests.
24. `decisions.md`, "Open decisions", **Decision 40, whether 0149.S6 splits.**
    - Current: "It spans `pkg/auth/jwt`, `pkg/gateway/playground`, `pkg/tokenservice`, both binaries, and the chart,"
    - Replacement: "It spans `pkg/auth/jwt`, `pkg/tokenservice`, both binaries, and the chart,"
    - Reason: the package leaves before 0149.S6 (review 4, "Member changes").
25. `steps.md`, 0149.S2.
    - Current: "the playground-origin `subject_token` refusal," in the description, and `F-13.3.27` in `closes`.
    - Replacement: both removed.
    - Reason: as item 9.
26. `steps.md`, 0149.S6.
    - Current: `closes: [F-13.2.25 (part), F-13.2.30, F-27.3.17, F-27.3.16, F-10.2.27, F-12.4.40 (part), PLAY-I7]`; "It closes the Token Service's issuer egress part of F-13.2.25, F-13.2.30 through `lenny.kmsEgressRule`, and F-27.3.17 with the per-source callbacks."; "the step also closes F-27.3.16, the playground state signed with a key per process, F-10.2.27, the audience check, and the playground part of F-12.4.40,"; and "The step also closes [PLAY-I7](../../issues/PLAY/PLAY-I7-login-state-record-has-no-bound-on-anonymous-writes.md): the server-side login state record that closes F-27.3.16 is written by unauthenticated requests, so the step states and tests a bound on those writes."
    - Replacement: `closes: [F-13.2.25 (part), F-13.2.30, F-10.2.27, F-12.4.40 (part), <PLAY-I7 under its new identifier>]`; "It closes the Token Service's issuer egress part of F-13.2.25 and F-13.2.30 through `lenny.kmsEgressRule`."; "the step also closes F-10.2.27, the audience check, and the login state part of F-12.4.40. F-27.3.16 and F-27.3.17 close as obsolete in 0196.S3, and the server-side state record and the token request that follows no redirect keep what they asked for."; and "The step also closes [<PLAY-I7 under its new identifier>](<its path>): the server-side login state record of the shared browser login is written by unauthenticated requests, so the step states and tests a bound on those writes." The `depends-on` field is unchanged.
    - Reason: the playground's login code, which F-27.3.16 and F-27.3.17 describe, leaves in 0196.S3; PLAY-I7 moves to the page that owns the shared login (O8). Under O7 as revision 2 states it, 0149.S6 takes no edge on 0196.S3.
27. `steps.md`, 0149.S7.
    - Current: `depends-on: [0149.S2, 0149.S6]`; `closes: [F-27.3.12, F-27.3.13, F-10.2.28, F-27.3.18]`; "The `/t/{tenantId}` prefix, per-tenant metadata and challenges, the playground's per-tenant pages, chooser, cookie scope, and mint under the prefix, and email domain routing."; the paragraph that opens "It needs 0149.S2 for the deployment route" from "It also closes the playground cookie-path finding" to "names the cookie-path finding alone."; and the paragraph that opens "Under the carry-over of the remediation plan".
    - Replacement: `depends-on` unchanged; no `closes` field; "The `/t/{tenantId}` prefix, per-tenant metadata and challenges, and email domain routing."; the paragraph keeps "It needs 0149.S2 for the deployment route and 0149.S6 for the sources it names." alone; and the last paragraph removed.
    - Reason: the findings it listed close as obsolete in 0196.S3, and the playground pages are not built.

28. `steps.md`, "Validation owed", a new last item.
   - Current: none.
   - Replacement: "- **The token model before the rules this change edits (review 1 Q8).** [0196.S1](../0196-playground-out-of-core/steps.md#steps) rebuilds `tests/formal/tokens` to the token rules as built (0196 O13); a step of this change that edits a rule the model describes starts from that model, under \"Formal models first\" in `.claude/rules/working-practices.md`."
   - Reason: O13 of 0196 records the model rebuild in one place, which review 1 Q8 (a) also asks for before 0142 and 0149.

No edit, with reason: "Current state" row "The playground login uses the verifier chain" describes the tree before the program; "Terms" row on PKCE, nonce, and `state` defines terms the shared login uses; "Residual risks" **Unproven.** and "Security properties" name the browser login path, which stays; `review-history.md` records past revisions.

### 0141 runtime routing

1. `change.md`, "Before the chain".
   - Current: "`createAdmissionGates` also judges the requested name with the playground's `playground.allowedRuntimes` boundary (`requirePlaygroundRuntimeVisible`), and the create path validates the §14 envelope and applies the §27.6 playground caps against the requested runtime (F-4.8.26). Open decision D19 in `decisions.md` asks which runtime those checks judge once a route or an interceptor moves the session."
   - Replacement: "The create path validates the §14 envelope against the requested runtime (F-4.8.26). D19 in `decisions.md` judges it on the final runtime."
   - Reason: the boundary and the caps leave in 0196.S3.
2. `decisions.md`, row D19.
   - Current: the row as settled on 2026-11-20.
   - Replacement: the row unchanged, with one sentence added at its end: "The playground boundary and the §27.6 caps leave Lenny under [0196](../0196-playground-out-of-core/change.md); the part of this answer that judges the §14 envelope on the final runtime stands."
   - Reason: review 4, "Member changes": the owner's answer is moot in part, and a decision record is amended by a line that links to the change that owns the new behavior ("Maintenance" in `.claude/rules/working-practices.md`).
3. `steps.md`, 0141.S1.
   - Current: "Open decision D19 decides whether it also moves the playground boundary, the §27.6 caps, and the §14 envelope; if it does, this step closes F-4.8.26 in part,"
   - Replacement: "Under D19 it also judges the §14 envelope on the final runtime and closes F-4.8.26 in part,"
   - Reason: D19 is settled, and its playground part is moot.

### 0144 session derive

1. `change.md`, "Terms from other designs and the platform", row "Playground caps".
   - Current: the row that opens "| Playground caps | The limits [§27.6]".
   - Replacement: removed.
   - Reason: the caps leave in 0196.S3.
2. `change.md`, "Labels from other designs", row RO-7.
   - Current: "Lenny's own clients on REST: the client SDKs, `lenny session`, and the web playground, whose bearer is a client API bearer."
   - Replacement: "Lenny's own clients on REST: the client SDKs and `lenny session`."
   - Reason: as item 1.
3. `change.md`, "Checks", **Row build.**
   - Current: "`validateRequestEnvelope`, `applyPlaygroundCaps`, `requirePoolNotDraining`," and "and a playground caller's derive meets §27.6's caps, which `applyPlaygroundCaps` reads from the caller's principal."
   - Replacement: "`validateRequestEnvelope`, `requirePoolNotDraining`," and the second clause removed, the sentence ending "also rejects a `runtimeRef` naming it."
   - Reason: as item 1.
4. `change.md`, "Tests", `integration`.
   - Current: "a playground caller's derive meets its caps,"
   - Replacement: removed.
   - Reason: as item 1.

### 0143 service account credentials

1. `change.md`, "SA-1 Principal-owned credentials", **Audit.**
   - Current: "It also gains `sessionOrigin`, which reads `playground` for a session the playground created and is absent otherwise, so a release to a session minted from a pasted service bearer under the playground's `apiKey` mode is distinguishable from the job's own sessions."
   - Replacement: removed.
   - Reason: no session has a playground origin after 0196.S3.
2. `change.md`, "SA-6 Subject namespaces", **Token issuance.**
   - Current: "the playground mint preserves both under its invariant 5, and an impersonation bearer"
   - Replacement: "and an impersonation bearer"
   - Reason: the mint leaves.
3. `change.md`, "Specification changes", the §27.3 row, and "Non-specification changes", the `pkg/gateway/playground` row.
   - Current: the two rows.
   - Replacement: removed.
   - Reason: as items 1 and 2.
4. `change.md`, "Tests".
   - Current: "`sessionOrigin` set for a playground session and absent otherwise."
   - Replacement: removed.
   - Reason: as item 1.

No edit, with reason: the `oauth2Link` rows name "a person's browser consent", which is unrelated; `evidence/security-review.md` and `review-history.md` are records.

### 0140 runtime revisions

1. `change.md`, "Terms from other designs and the platform", row "Discovery".
   - Current: "which list the runtimes a caller may use with their published fields, and the web playground's form, which [§27.4](../../spec/27_web-playground.md#274-ui-surface) generates from a runtime's `runtimeOptionsSchema`."
   - Replacement: "which list the runtimes a caller may use with their published fields."
   - Reason: §27.4 leaves in 0196.S3.
2. `change.md`, "Field classes", row `runtimeOptionsSchema`.
   - Current: "The gateway: options validation, discovery, and the playground."
   - Replacement: "The gateway: options validation and discovery."
   - Reason: as item 1.
3. `change.md`, "Discovery".
   - Current: "of [R8](../0138-rest-only-client-api/change.md#ro-2-rest-additions), and the playground." and "so its options pass the schema the playground rendered."
   - Replacement: "of [R8](../0138-rest-only-client-api/change.md#ro-2-rest-additions)." and "so its options pass the schema a client rendered from discovery."
   - Reason: as item 1; the rule binds every client that renders a form, the playground repository among them ("WP-5").
4. `change.md`, "Specification changes", the §27.4 row, and "Non-specification changes", the row naming `pkg/gateway/playground`.
   - Current: "| [§27.4 UI surface](../../spec/27_web-playground.md#274-ui-surface) | State that the session configuration form uses the schema of the revision discovery reports for the caller. |" and "`pkg/gateway/core/session/sessionserver` discovery and `pkg/gateway/playground`".
   - Replacement: the first row removed; the second reads "`pkg/gateway/core/session/sessionserver` discovery".
   - Reason: as item 1.

### 0146 session lifecycle

1. `change.md`, "Specification changes", the §27.6 row.
   - Current: "| [§27.6 Session lifecycle and cleanup](../../spec/27_web-playground.md#276-session-lifecycle-and-cleanup) | The playground's idle override bounds the idle clock in `running` and `idle`. |"
   - Replacement: removed.
   - Reason: the override leaves with §6.2 **Origin-scoped override** in 0196.S3.

### 0187 tenant deletion completeness

1. `change.md`, "Problem", **F-12.8.44 (medium).**, and "TD-2", **Token issuance.**
   - Current: "The `POST /v1/oauth/token` handler mints tokens, including the playground mint, without reading the tenant's `TenantState`." and "and refuses any grant, the playground mint included, when `AcceptsNewWork` is false,"
   - Replacement: "The `POST /v1/oauth/token` handler mints tokens without reading the tenant's `TenantState`." and "and refuses any grant when `AcceptsNewWork` is false,"
   - Reason: the mint leaves. The playground cases of `tests/integration/tenant_deletion_phase4_test.go` and `tests/security/tenant_deletion_isolation_test.go` leave with it in 0196.S3.

### 0135 message delivery

1. `change.md`, "MD-7 REST", **Clients [design].**
   - Current: "The Go client SDK, the `lenny session send` command, and the web playground read output from the event stream."
   - Replacement: "The Go client SDK and the `lenny session send` command read output from the event stream."
   - Reason: the playground leaves.
2. `change.md`, "MD-19 Harness approvals", **Who answers (B7, B15).**
   - Current: "never holds a client bearer or a `session_capability` token ([§10.2](../../spec/10_gateway-internals.md#102-authentication)) **[source]**."
   - Replacement: "never holds a client bearer ([§10.2](../../spec/10_gateway-internals.md#102-authentication)) **[source]**."
   - Reason: 0196.S3 removes `session_capability` and keeps the §10.2 statement that a pod holds no client bearer.

### 0127 egress and git

1. `change.md`, "`security` tier", **Cause assertion type.**
   - Current: "including a playground bearer, an impersonation bearer, and a token from `/v1/oauth/token`,"
   - Replacement: "including an impersonation bearer and a token from `/v1/oauth/token`,"
   - Reason: no playground bearer exists after 0196.S3.

No edit, with reason: the PAC row, the TS-6 label, and the network descriptor name a browser in another sense.

### 0142 security oversight

1. `change.md`, "Terms from other designs and the platform", the `typ` sentence; "Data model"; "`security`", **Token type and age.**
   - Current: "`session_capability` for a client API bearer," and "A `session_capability`, `a2a_delegation`, or `service_token` bearer of the same subject gains no security role." and "A `session_capability`, `a2a_delegation`, or `service_token` of a principal's subject,"
   - Replacement: the first clause removed; "An `a2a_delegation` or `service_token` bearer of the same subject gains no security role."; and "An `a2a_delegation` or `service_token` of a principal's subject,".
   - Reason: 0196.S3 removes the type.
2. `steps.md`, a new section "Validation owed" before "Steps", holding the item that 0149 item 28 states.
   - Current: none; the file has no "Validation owed" section.
   - Replacement: the section with that one item.
   - Reason: as item 28 of 0149.

### 0166 delegation primitives

1. `change.md`, "Problem" and "Current state", **A child-token exchange exists [source].**
   - Current: "and §10.2 states that "a pod never holds" a `session_capability` token **[source]**." and "§10.2 states that session creation mints no `session_capability` token and that a pod never holds one."
   - Replacement: "and §10.2 states that a pod holds no client bearer **[source]**." and "§10.2 states that session creation mints no token and that a pod holds no client bearer."
   - Reason: as for 0135 item 2.

### 0123 connector authorization and external memory

1. `decisions.md`, "Open decisions", **O1.**
   - Current: "The tree's only browser OIDC login is the playground's (`pkg/gateway/playground/oidc.go`), which reads the tenant from a raw claim that 0149 removes."
   - Replacement: "The tree holds no browser OIDC login once [0196.S3](../0196-playground-out-of-core/steps.md#steps) removes the playground's, so the start page's login is the shared login that 0149.S6 builds."
   - Reason: review 4, "Member changes". Option (b), "build the start page on today's deployment OIDC login", has no login to build on after 0196.S3.
2. `decisions.md`, "Open decisions", **O2.**
   - Current: "`playground.authMode` takes `oidc`, `apiKey`, or `dev` (§27.3), and neither 0123, 0149, nor 0151 states what the start page does under `apiKey` or under `global.devMode=true`."; option "(b) the start page accepts a pasted bearer in `apiKey` mode and compares its subject with the flow's;"; and "Recommendation: (a) for `apiKey` mode, and (c) for dev mode only,"
   - Replacement: "A deployment may have no identity source with a browser login, and a development deployment runs with `global.devMode=true`; neither 0123, 0149, nor 0151 states what the start page does in either case."; "(b) the start page accepts a pasted bearer when no browser login exists and compares its subject with the flow's;"; and "Recommendation: (a) for a deployment with no browser login, and (c) for dev mode only,"
   - Reason: `playground.authMode` leaves; the question keeps its options (review 4).
3. `steps.md`, 0123.S1.
   - Current: "The playground rows of F-12.4.40 go to [0149.S6](../0149-tenant-scoping-identity/steps.md#steps), which closes the rest of the finding."
   - Replacement: "The login state row of F-12.4.40 goes to [0149.S6](../0149-tenant-scoping-identity/steps.md#steps), which closes the rest of the finding."
   - Reason: the revocation markers' row has no subject ("WP-3").

### 0151 user credential delivery

Review 4 does not list this change; the search found it.

1. `change.md`, "Flow".
   - Current: "She can also call `POST /v1/user-links` with `{"provider": "salesforce-acme"}` from the playground or `lenny-ctl`."
   - Replacement: "She can also call `POST /v1/user-links` with `{"provider": "salesforce-acme"}` from any client or `lenny-ctl`."
   - Reason: the playground leaves Lenny.
2. `change.md`, "Lifetime", **`inputPolicy: decline`.**
   - Current: "the user relinks through `POST /v1/user-links`, the playground, or `lenny-ctl`."
   - Replacement: "the user relinks through `POST /v1/user-links` or `lenny-ctl`."
   - Reason: as item 1.
3. `change.md`, "A lapsed link".
   - Current: "Erin runs two sessions that name the `salesforce` binding, one from the playground and one from a client created with `inputPolicy: decline`." and "The playground shows it, and Erin opens the link, logs in, and confirms."
   - Replacement: "Erin runs two sessions that name the `salesforce` binding, one from a client that shows link prompts and one from a client created with `inputPolicy: decline`." and "The first client shows it, and Erin opens the link, logs in, and confirms."
   - Reason: as item 1.

No edit, with reason: the other hits name the user's browser and the browser login of TS-6, which stay.

### 0117 gateway package layout

1. `decisions.md`, "Decisions", decision 22 **The web playground's token packages.**
   - Current: the decision as settled, ending "Settled on option (a), the recommendation the branch built."
   - Replacement: one sentence added: "Moot once [0196.S3](../0196-playground-out-of-core/steps.md#steps) removes the playground: GW-R2, `confined.go`, and `pkg/gateway/ARCHITECTURE.md` drop its allowance."
   - Reason: review 4, "Member changes".
2. `decisions.md`, "Decisions", decision 24 **Route registration for the parts of 0117.S4.**
   - Current: the decision as settled.
   - Replacement: one sentence added: "The playground's part of it is moot once 0196.S3 removes the playground."
   - Reason: as item 1.
3. `change.md`, "SP-1 The package tree", the row for `pkg/gateway/playground`.
   - Current: "| `pkg/gateway/playground` | `components/web-playground.md` (PLAY) | `mcpfabric/playground`, the move 0138 also names. |"
   - Replacement: the row kept, with "Removed by 0196.S3." appended to its last cell.
   - Reason: the package and the `PLAY` page leave; the row records a move that landed.

No edit, with reason: "Current state" rows, the landed steps 0117.S4 and 0117.S8, the "SP-5 Order" sentence, decisions 23, 51, and 59 that name the playground as one of several parts, the digests, `evidence/`, and `review-history.md` record what was measured or built. `PartPlayground` is a part in `tests/static/lint/gatewaylayout/layout.go` rather than a row of the removal register, so 0117.S13 needs no edit.

### 0119 agent runtimes only

1. `change.md`, "Documentation" and "What the documentation states", **Other pages that name the removed modes.**
   - Current: "and `web-playground.md`;" and "`docs/operator-guide/web-playground.md`,"
   - Replacement: both removed.
   - Reason: 0196.S3 removes the page. If 0119's documentation step lands first, it edits the page, and 0196.S3 removes it later.

### 0120 Anthropic Messages API

1. `change.md`, "Lenny", **Authentication [source].**
   - Current: "§10.2 states that no dedicated API-key primitive exists in v1 and that a pasted "API key" in the playground is a Lenny bearer."
   - Replacement: "§10.2 states that no dedicated API-key primitive exists in v1."
   - Reason: the second statement leaves §10.2 in 0196.S3. Review 4 does not list this change; the search found it.

### 0134 MCP protocol upgrade

1. `change.md`, the adapter project banner under the title.
   - Current: "Lenny's own playground and client SDKs speak REST under "RO-7" of that design, so the playground transport of "MP-9" and the client SDK bullet of "MP-7" govern neither."
   - Replacement: "Lenny's client SDKs speak REST under "RO-7" of that design, and the web playground leaves Lenny under [0196](../0196-playground-out-of-core/change.md), so the playground transport of "MP-9" and the client SDK bullet of "MP-7" govern neither."
   - Reason: the banner is Lenny's text; review 4 states that MP-9 and 0134.S2 move to the adapter project already.

No edit, with reason: MP-9, its specification, documentation, and test rows, decision 27's row, and 0134.S2 are sections that move to the MCP adapter project, which the owner's answer to 0138 O8 keeps unchanged ("Don't delete anything").

### 0195 retire lenny-ops

0195 is a draft beside this change. This entry records the disagreement of O14 under "Members that disagree" in "Reading the program" of `changes/programs/v1.md`.

1. `change.md`, the paragraph that opens "Two items of review 3's list need no new issue."
   - Current: "is AUTHZ-I1, which records exactly that disagreement; AZ-3 and change 0196 own it."
   - Replacement: "is AUTHZ-I1, which records exactly that disagreement. Change 0196 removes the domains `runtimes` and `pools`, and AZ-3 owns the disagreement between §25.1 and §15.1 (0196 O14)."
   - Reason: O14 of 0196.

### The v1 program record

1. `changes/programs/v1.md`, front matter `members`.
   - Current: "members: [0113, 0114, 0115, 0116, 0117, 0118-0153, 0154, 0155, 0156, 0157, 0158, 0166, 0170, 0184, 0185, 0186, 0187, 0188, 0189, 0190, 0191, 0192, 0193, 0194]"
   - Replacement: the list with `0196` added after `0194`, beside whatever 0195 adds.
   - Reason: O7 (a): a new change of the v1 program.
2. `changes/programs/v1.md`, "Decisions", decision 2 **The playground mint's empty scope.**
   - Current: "The program owes nothing further for this question."
   - Replacement: "The program owes nothing further for this question, and the mint leaves under [0196](../0196-playground-out-of-core/change.md)."
   - Reason: the settled answer has no subject after 0196.S3.

### Implemented changes 0178 and 0182

Not edited, because a finished record keeps the words it was written with ("A finished record is not edited" in `.claude/rules/spec-driven-development.md`). 0196.S3 edits the text they landed: §11.5 **Replay admission.** and its credential list, `GWSEAM-AdmitRouteReplay`, and `spec/catalogs/api-operations.md` (0178), and the playground's `crypto.subtle` upload path, which leaves with `pkg/gateway/playground/ui/app.js` (0182).

### Changes with hits that need no edit

- `changes/BOARD.md`: generated from the steps; it changes when the steps above change.
- Archived changes, including 0162 to 0169: finished records.

### Issues and gap-record findings

| Record | Effect | Step |
| :-- | :-- | :-- |
| PLAY-I1, PLAY-I2, PLAY-I3, PLAY-I4, PLAY-I6 | Closed as obsolete. PLAY-I2 is answered by "WP-3". | 0196.S3 |
| PLAY-I7 | Moved to the page that owns the shared browser login (`BROWSER` under O8 (a), `AUTHN` under O8 (b)) with that code's next number, and stays planned in 0149.S6. The records step writes the closed record under `issues/closed/PLAY/` with `closed: duplicate`. | Records step |
| TOKX-I21 | Closed as obsolete: no playground bearer exists. | 0196.S3 |
| TOKX-I23 | Fixed: the flag renders on the gateway outside any condition. | 0196.S3 |
| AUTHZ-I1 | Narrowed: the `runtimes` and `pools` domains and the ceiling leave; the disagreement between §25.1 and §15.1 remains. The step edits the issue's evidence. | 0196.S3 |
| REDIS-I2 | Narrowed: the playground revocation markers leave the list of Redis-only state. | 0196.S3 |
| REDIS-I3, APICONV-I29, TOKX-I15 | Their playground evidence leaves; each keeps its other evidence. | 0196.S3 |
| GATE-I1 | The `pkg/gateway/playground` row of its table and of `tests/registers/golangci-lint-findings.yaml` leave. | 0196.S3 |
| F-27.3.12, F-27.3.13, F-27.3.16, F-27.3.17, F-27.3.18 (the cookie-path finding), F-10.2.28 | Closed as obsolete. They move from the `closes` of 0149.S6 and 0149.S7. | 0196.S3 |
| F-13.3.27 | Closed as fixed: 0164.S1 built the refusal (`refusePlaygroundSources`; TOKX-I4 closed fixed by 0164.S1). It moves from the `closes` of 0149.S2. | 0196.S3 |
| T-10.2.5, T-10.2.6, T-10.2.10, T-DOC-GS.6 | Obsolete: they ask for tests of the playground mint's invariants and failure modes, the playground's entries in the retired spec map, and the playground's browser journey. The triage of v1 decision 14 files them in `issues/closed/` with `closed-by: 0196`. | Triage |
| T-27 findings in `TEST-GAPS.md` (45 open) | Obsolete. The triage of v1 decision 14 files each in `issues/closed/` with `closed-by: 0196`, as "Migration from the gap records" in `issues/README.md` states. | Triage |
| PLAY-I5, APICONV-I3, TOKX-I4 | Closed already; no edit. | None |

### Issues to file

The records step files these; this draft creates no issue file.

- **AUTHN, medium: "Development mode admits a request that carries no credential, so a page on another site can create a session with a cross-site `POST`".** `applyAuthPostureOptions` in `cmd/lenny-gateway/authposture.go` sets `AllowDevHeaders` and clears `RequireAuth` in development mode, so `pkg/auth/authmw/auth.go` admits a request with no bearer and takes its identity from the development headers or the built-in user. A form `POST` with a simple content type from any web page the developer opens reaches `POST /v1/sessions` on `https://localhost:8443` without a CORS preflight. Development mode runs on the developer's own machine (`EMBEDDED_MODE_LOCAL_ONLY`, §17.4), so the issue is filed medium. The removal of the playground neither causes nor fixes it.
- **AUTHN, medium: "A §11.4 hard disable or full revoke does not stop an identity provider's token on routes that read no user row".** `requireActiveUser` (`pkg/gateway/core/session/sessionserver/user_gate.go`) runs on create, create-and-start, derive, and replay alone, and `pkg/auth/authmw` reads no user row, so after a full revoke an ID token the provider still honours reads and sends to existing sessions until it expires. The Token Service reads the invalidation level for its own mints (FM-16 of change 0168). O15 (a) of this change states it as a limit; option (b) would add the check here.

- **TOKX, spec-defect, low: "`token.exchanged` reports `lease_issue` only for a token type the playground alone mints".** `classifyExchangeType` and `classifyRejectedExchangeType` in `pkg/tokenservice/tokenservice.go` return `lease_issue` when the issued or requested `typ` is `session_capability`. `tokenexchange.Validate` copies `typ` from the subject and refuses a mutation (`typ_mutation`), and the Token Service refuses a playground bearer as subject (`refusePlaygroundSources`), so no accepted exchange is classified `lease_issue`, while §16.7 lists the value and §13.3 **Lineage of derived tokens.** and §16.7 describe credential-lease issuance as an exchange. The issue asks which exchange `lease_issue` names; 0196.S3 removes the branches keyed on the removed type and leaves the value to the issue's answer.
- **AUTHZ, doc-gap, low: "A client guide example uses a scope domain that only the playground ceiling adds".** `docs/client-guide/authentication.md` shows `"scope": "tools:diagnostics:read tools:pools:read"`; `pools` parses only because `scopes.Domains` adds it for the ceiling, and §15.1 names the domain `pool`. 0196.S3 corrects the example when it removes the domain, so the records step files it as planned in 0196.S3.

## Documentation

| Page | Reader | Change | Step |
| :-- | :-- | :-- | :-- |
| `docs/getting-started/quickstart.md` | Client, runtime author | The `playground available` line leaves the illustrative output of `lenny up`; "Step 5: Open the web playground" becomes a step that continues the session from the CLI (`lenny session send`, `lenny session attach`) and sets a runtime's options with `--options`; the cluster sentence on `playground.enabled` leaves. | 0196.S2 |
| `docs/getting-started/index.md` | Client | The quickstart row drops "and open the web playground". | 0196.S2 |
| `docs/tutorials/first-session.md` | Client | "Path B: the web playground" leaves; "the CLI and the web playground already know how to talk to it" names the CLI. | 0196.S2 |
| `docs/tutorials/lenny-up-walkthrough.md` | Client, runtime author | The playground URL, step 5, the §27 reference, and the tour link leave; the description drops "and explore the web playground". | 0196.S2 |
| `docs/tutorials/index.md` | Everyone | The walkthrough's description drops the playground in 0196.S2; the tour's rows leave with the tour in 0196.S3. | 0196.S2, 0196.S3 |
| `docs/runtime-author-guide/local-development.md` | Runtime author | The demo bullet names `lenny session` in place of the playground URL. | 0196.S2 |
| `docs/operator-guide/lenny-ctl.md` | Operator, runtime author | The `lenny session new` row gains `--options <json>`. | 0196.S2 |
| `docs/client-guide/index.md` | Client | "The web playground" section and the "Prefer clicking?" step leave. | 0196.S2 |
| `docs/about/status.md` | Everyone | The "Browser playground (`/playground`)" row leaves the feature table, and "Planned after v1" lists the playground as a separate first-party repository. Both edits sit outside the generated markers. | 0196.S3 |
| `docs/operator-guide/web-playground.md` | Operator | Removed. | 0196.S3 |
| `docs/tutorials/playground-tour.md` | Everyone | Removed. | 0196.S3 |
| `docs/reference/configuration.md` | Operator | "Web Playground configuration" leaves; `auth.capabilityTokenTtlSeconds` moves to the authentication settings and names the Token Service alone; the link in the rotation paragraph is repointed. | 0196.S3 |
| `docs/reference/error-catalog.md` | Client, operator | `LENNY_PLAYGROUND_WRONG_AUTH_MATERIAL` and `LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED` leave; `SCOPE_FORBIDDEN` drops its playground sentence. | 0196.S3 |
| `docs/reference/metrics.md` | Operator | `lenny_playground_dev_tenant_not_seeded_total` leaves. | 0196.S3 |
| `docs/operator-guide/ingress-and-tls.md` | Operator | The front matter's description drops the web playground; "3. Playground Ingress (optional)" and the browser row of the external TLS table leave; the trust rule of O10 is named for a deployer that routes a browser application on the gateway's host. | 0196.S3 |
| `docs/operator-guide/installation.md` | Operator | The "Playground apiKey mode warning" preflight row leaves. | 0196.S3 |
| `docs/operator-guide/index.md` | Operator | The bullet on deciding what to do with the playground leaves. | 0196.S3 |
| `docs/operator-guide/agent-operability.md` | Operator | The playground clause of the `lenny-ops` degraded-mode rows leaves, unless 0195 has removed the page's `lenny-ops` content. | 0196.S3 |
| `docs/api/rest.md`, `docs/operator-guide/security.md` | Client, operator | The idempotency credential lists drop the playground credential, and the replay checks drop the runtime list. | 0196.S3 |
| `docs/api/admin.md` | Client, operator | The impersonation bearer's "cannot obtain a playground token" and the caller refusal of a playground bearer leave. | 0196.S3 |
| `docs/client-guide/authentication.md` | Client | A section "Browser clients" states the sign-in as a public client with PKCE, the server-side cap of O9, that `/v1/oauth/token` does not narrow an identity provider's token, the revocation of the held token at logout through the recursive-revocation request, the absence of CORS, and the trust rule of O10 ("WP-3", "WP-4", "WP-6"); **Playground tokens.** leaves, and the scope example uses `tools:pool:read`. | 0196.S3 |
| `docs/getting-started/architecture.md` | Everyone | The signing paragraph drops playground bearers. | 0196.S3 |
| `docs/operator-guide/security.md` | Operator | The signing, exchange, and lineage paragraphs drop the playground bearer and its depth exemption. | 0196.S3 |
| `docs/runbooks/jwt-key-rotation.md` | Operator | The lifetime cap, outage, rate, and quota paragraphs drop playground bearers; `auth.capabilityTokenTtlSeconds` names `POST /v1/oauth/token` tokens alone. | 0196.S3 |
| `docs/testing/domain-suites.md`, `docs/testing/index.md`, `TESTING.md` | Contributor | The web playground suite leaves. | 0196.S3 |

No reader-facing behavior changes: BROWSER, AUTHN, GW, GWSEAM. The `BROWSER` page's summary changes while it stays a placeholder, and the shared login it will own is documented by 0149. GW-R2 and the edited `GWSEAM` operations are internal to the gateway and have no reader outside contributors.

## Tests

| Tier | Test | Requirement or statement | Step |
| :-- | :-- | :-- | :-- |
| `unit` | `values.schema.json` refuses a values file that sets `playground.enabled`, and the gateway template renders no `--playground-*` flag and no `--capability-token-ttl-seconds`, under every values file of `charts/lenny/tests`. | §17.6, "WP-1" | 0196.S3 |
| `unit` | The gateway template renders `--token-revocation-timeout-ms` from `auth.tokenRevocationTimeoutMs` with default values (TOKX-I23); the Token Service template renders `--capability-token-ttl-seconds`. | §11.4 step 5, §17.8 | 0196.S3 |
| `unit` | `cmd/lenny-gateway` flag surface golden file without the playground flags; the auth middleware reads no Redis key for a bearer, whatever its claims. | §10.2, "WP-3" | 0196.S3 |
| `unit` | The adapter that serves `GWSEAM-IsBearerRevoked` reports a `jti` revoked once the revocation cache holds it, for a tenant's bearer of any type, reports it live otherwise, and returns an error while `RevocationFreshness` reports the cache stale; the caller closes its connection on that error. | `GWSEAM-IsBearerRevoked`, "WP-3" | 0196.S3 |
| `contract` | The client listener answers `404` on `/playground`, `/playground/auth/login`, and `POST /v1/playground/token`, and the OpenAPI document lists no `/v1/playground/` path. | §15.1, "WP-1" | 0196.S3 |
| `integration` | A full revoke of a user reports no playground count, and a user's bearer issued by `/v1/oauth/token` and revoked through the Token Service is refused on a second gateway replica after the `token.revoked` event and after the periodic re-read, with the event bus stopped. | §11.4, §13.3, "WP-3" | 0196.S3 |
| `security` | A Lenny token that the test's signer writes with an `origin: "playground"` claim is revoked through its `issued_tokens` row like any other: every gateway replica refuses it after the Token Service revokes it, and the auth middleware reads no Redis key for it. | §10.2, §13.3, "WP-3" | 0196.S3 |
| `unit` | `scopes.Parse` refuses `tools:runtimes:read` and `tools:pools:read` with the domain error. | §25.1 **Scope value syntax.** | 0196.S3 |
| `component` | `tests/component/tokenproperties` without the playground operation; every remaining property holds. | §13.3 **Token rule properties.** | 0196.S3 |
| `docs` | The documentation tier's general gates, link resolution among them, pass with the removed pages. | `.claude/rules/doc-content.md` | 0196.S2, 0196.S3 |
| `contract` | The client API answers a CORS preflight `OPTIONS` and a request carrying an `Origin` of another host with no `Access-Control-Allow-*` header, and `/v1/oauth/token` refuses a mint whose `subject_token` is an identity provider's ID token. | §15.1 **Browser clients.** | 0196.S3 |
| `integration` | An identity provider's ID token presented as the `subject_token` of a recursive-revocation request is recorded revoked, and a second gateway replica refuses it after the `token.revoked` event. | §15.1 **Browser clients.**, §13.3 **Recursive-revocation request authorization.** | 0196.S3 |
| `security` | Under O9 (a): a token whose `aud` is a registration's audience alias is refused on a request that names no adapter resource and is never accepted as a `rest` audience; on a request narrowed to that registration it reaches only the registration's `operations`, and `platform-admin` is not honoured. 0138 "RO-6" and its `security` row already test the narrowing; this row adds the alias of a browser application. | §15.1 **Browser clients.**, 0138 "RO-4" | 0196.S3 |
| `unit` | `lenny session new --options` sends the JSON object as `runtimeOptions`, refuses a value that is not a JSON object before any request, and the Go client SDK sends `RuntimeOptions` when it is set and omits it otherwise. | §24.17, §14 | 0196.S2 |
| `integration` | A session created with `lenny session new --options` against a runtime whose `runtimeOptionsSchema` refuses the value answers the validation error of §14, and one whose schema admits it carries the options to the runtime. | §24.17, §14 | 0196.S2 |

Formal model runs are in `steps.md` "Validation owed" and 0196.S1. O10 (a)'s route headers are a statement on a deployer's route and the post-v1 subchart; v1 ships no such route, so the change that takes up the backlog item tests them.

**Tests rewritten (0196.S3).** These tests use `session_capability` as an ordinary token type and are rewritten to use another type, rather than deleted: `tests/contract/oauth_token/oauth_token_test.go`, `oauth_token_act_test.go`, `oauth_token_identity_test.go`, and `oauth_token_source_revoked_test.go`; `tests/security/token_source_revoked_refusal_test.go`; `pkg/tokenexchange/act_test.go`, `authorized_tools_test.go`, `identity_rules_test.go`, and `tokenexchange_test.go`; `pkg/tokenservice/act_claim_test.go`, `delegation_lineage_test.go`, `exchange_type_test.go`, and `identity_rules_test.go`; and `pkg/auth/jwt/oidc_test.go`. `pkg/ctlcli/values_test.go` and `pkg/chart/values/schema_test.go` take a new fixture in place of the playground block. In `tests/e2e_kind/auth_modes_test.go` and `tests/e2e_kind/prompt_journey_auth_modes_test.go` only the comments that name the playground change.

**Tests deleted with the code (0196.S3).** The unit tests of `pkg/gateway/playground` (4,232 lines) and of the dedicated files elsewhere; `tests/contract/playground/` (5 files); `tests/integration/playground_oidc_login_test.go` and `tests/integration/playground_apikey_idp_test.go`; `tests/security/token_service_playground_caller_test.go`; `tests/docs/playground_delegation_scope_test.go`; `TestPlaygroundRevocation` in `tests/load_kind/scaffolds_test.go`; `TestPlaygroundKeysOwningSectionResolves_0032` in `tests/docs/redis_key_prefix_registry_test.go`; `TestRefusedPlaygroundMintAfterPhase4AuditsOnPlatformChain_spec_12_8` in `tests/security/tenant_deletion_isolation_test.go`; `TestAPlaygroundBearerCannotBeExchanged` in `tests/security/token_exchange_identity_rules_test.go`; `TestPlaygroundBearerRefusedOnOpsAndAsCaller_spec_25_4` in `tests/security/ops_revocation_enforcement_test.go`, unless 0195 has removed the file; `TestOAuthTokenRefusesPlaygroundOriginCaller_spec_13_3` and `TestOAuthTokenRefusesPlaygroundOriginSourceTokens` in `tests/contract/oauth_token/oauth_token_caller_origin_test.go`; `TestPlaygroundBearerRowFollowsItsSubject` in `tests/component/issuedtokencascade/model_fixes_test.go`; and the playground cases of `tests/integration/tenant_deletion_phase4_test.go`, `tests/integration/holder_forward_routes_test.go`, `tests/integration/jwt_keyset_cross_process_test.go`, `tests/integration/ops_mcp_scope_live_bearer_test.go`, `tests/contract/admin_user_invalidate/full_revoke_response_test.go`, `tests/contract/rest_sessions/openapi_document_test.go`, `tests/security/idempotency_stored_credentials_test.go`, `tests/load_local/token_rule_fixes_race_test.go`, `tests/docs/shared_jwt_signing_docs_test.go`, `tests/docs/delegation_mints_no_token_docs_test.go`, `tests/docs/session_suspension_reader_doc_reconciliation_test.go`, `tests/docs/build_gaps_data_lifecycle_records_currency_test.go`, `tests/testinfra/opsprocess/tokens_test.go`, `tests/static/lint/gatewaylayout/check_test.go`, and `tests/static/lint/gatewaywiring/wiring_test.go`.

**Test findings that become obsolete.** T-10.2.5, T-10.2.6, T-10.2.10, T-DOC-GS.6, and the 45 open T-27 findings of `TEST-GAPS.md`, among them the 13 High ones: T-27.2.1, T-27.2.2, T-27.2.3, T-27.3.1, T-27.3.2, T-27.3.3, T-27.3.4, T-27.5.1, T-27.6.1, T-27.6.2, T-27.8.1, T-27.8.2, and T-27.9.1. The repository may adopt any of them as its own test plan ("WP-5").
