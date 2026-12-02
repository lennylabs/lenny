# Review 4: the web playground

Review 4 of "Reviews before sequencing" in `changes/programs/v1.md`. It asks whether the web playground of §27 belongs in Lenny, or whether it can be a separate project that uses Lenny's REST API. The target state read here is the current specification as the member changes modify it ("Reading the program"). Every claim below was checked against the tree on 2026-12-01; specification citations name headings, and code citations name paths.

## Summary and recommendation

The playground is a browser client of the client API. Most of what it brings into Lenny is not the UI. It is a second, browser-specific authentication system inside the gateway: an OIDC login with a server-side session in Redis, a cookie, a token mint (`POST /v1/playground/token`) that issues its own bearer type with its own claim (`origin: "playground"`), its own scope ceiling and intersection rule, its own revocation store with a pub/sub fan-out and a propagation SLO, its own session caps keyed on that claim, and a set of refusals elsewhere in the system (Token Service, token exchange, `lenny-ops`) that exist to contain that bearer. The token type `session_capability` is minted only by the playground.

Under the target state, the playground's chat already uses only the REST routes and the event stream (0138 "RO-7"). The only things it needs from the gateway that other clients do not use are its login, its cookie, and its mint. A browser application can obtain a bearer the gateway already accepts through a standard OIDC authorization-code flow with PKCE against the deployment's identity provider, which is what the playground's own login does today with `auth.oidc.clientId` as a public client (`cmd/lenny-gateway/playground_oidc.go`).

**Recommendation: option (c).** Remove the playground from Lenny and make it a first-party repository: a static single-page application, optionally with a small server for identity providers that refuse browser token requests, shipped as an optional subchart of the umbrella chart that 0138 introduces for the protocol adapters and routed on the gateway's host at `/playground`, as the adapters are. The application calls the REST API and the event stream with a bearer from the deployment's identity provider, a pasted bearer, or the development bearer `lenny up` mints. Lenny keeps no playground-specific code, setting, claim, token type, store, metric, or error code. The one Lenny-side hook worth considering is a CORS allowlist for browser clients served on another origin, which same-origin routing makes unnecessary for the first-party subchart (question P3).

The removal also simplifies the work of review 3: it takes out one in-gateway mint, one token type, one claim, one revocation store, and every rule that exists to contain the playground bearer (see "Interaction with review 3").

## Inventory

### Specification

| Carrier | What it holds for the playground |
| :-- | :-- |
| §27 Web Playground (all of §27.1 to §27.10 and §27.3.1) | 269 lines, about 57 KB: purpose, Helm gating, the `devTenantId` validation layers, three auth modes, the cookie-to-bearer exchange, the Redis session record and revocation keys, the mint and its failure table, the UI, the protocol, the session caps, CSP, metrics, and security notes. |
| §10.2 Authentication | The `session_capability` value of `typ` ("The gateway mints it as the playground bearer"), the playground expiry rule under **JWT claims**, the playground bearer in **Signing topology** and in step 3 of key rotation, **Playground auth paths and `origin: "playground"` JWT claim.**, **Playground mint invariants** 1 to 6 with the rejected-mint audit event and metric, **Playground mint failure modes**, and the `playground.devTenantId` row of the startup-configuration validation table. About 13 KB. |
| §25.1 (Scoped Tokens) | **Playground-allowed scope set.**, the ceiling `{tools:sessions:*, tools:me:read, tools:runtimes:read, tools:pools:read, tools:operations:read, tools:events:read}`. |
| §25.4 The lenny-ops Service | **Revocation set.** rule 7: `lenny-ops` refuses every token carrying `origin: "playground"` because it cannot read the playground revocation key. |
| §13.3 Credential Flow | **Token rule properties.** 1, 2, 4, 5, and 6 name the playground mint; property 6 is "No operation issues a token whose `subject_token`, `actor_token`, or caller token is a playground bearer." |
| §11.4 User Invalidation | The full revoke "revokes the user's playground sessions". |
| §11.5 (idempotency) | A playground bearer is listed among the credentials that share a request's record. |
| §12.4 Redis HA and Failure Modes | Key-table rows for `t:{tenant_id}:pg:sess:*`, `pg:revoked:*`, `pg:revocations`, `pg:user:*`, and the platform-scoped `pg:sess-tenant:*`. |
| §15.1 REST API | **Web playground auth endpoints.** (login, callback, logout, token) and the error codes `LENNY_PLAYGROUND_BEARER_TYPE_REJECTED`, `LENNY_PLAYGROUND_WRONG_AUTH_MATERIAL`, `LENNY_PLAYGROUND_DEV_TENANT_INVALID`, `LENNY_PLAYGROUND_DEV_TENANT_REQUIRED`, and `LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED`. |
| §17.6 Packaging and Installation | The `playground.devTenantId` schema entry, the bootstrap Job ordering paragraph, and the preflight rows `playground.devTenantId format and presence` and `playground.apiKeyMode`. |
| §6.2 Pod State Machine | The idle clock's **Origin-scoped override** for `origin: "playground"`. |
| §16 Observability | `token.revoked` mentions the playground bearers a cascade reaches. |
| Structure pages | `spec/components/web-playground.md` (code `PLAY`), `spec/capabilities/tenancy-and-access/browser-sessions.md` (code `BROWSER`, "the cookie session a browser holds for the web playground and the token mint rules behind it"), rows in `spec/conventions.md`, `spec/registry.json`, `spec/README.md`, and mentions in `spec/interfaces/gateway-seams.md`, `spec/catalogs/api-operations.md` (`GWSEAM-AdmitRouteReplay`), `spec/cross-cutting/security-model.md`, and four index pages. |

In all, 24 files under `spec/` name the playground. The quantities it defines:

- **Settings:** `playground.enabled`, `authMode`, `devTenantId`, `allowedRuntimes`, `maxSessionMinutes`, `maxIdleTimeSeconds`, `oidcSessionTtlSeconds`, `sessionLabels`, `acknowledgeApiKeyMode`, and the chart-only `gatewayHost`. `auth.capabilityTokenTtlSeconds` is shared with `/v1/oauth/token`.
- **Auth modes:** `oidc`, `apiKey`, and `dev`, each with its own admission rule on one endpoint.
- **Endpoints:** `GET /playground/auth/login`, `GET /playground/auth/callback`, `GET /playground/auth/error`, `POST /playground/auth/logout`, `POST /v1/playground/token`, and the asset routes.
- **Cookies:** `lenny_playground_session` and `lenny_playground_oidc_state`, plus a CSRF token in the session record.
- **Token material:** the `session_capability` value of `typ`, the `origin` claim, `playground_allowed_scope` with its intersection rule, and the lineage row of invariant 6.
- **Redis:** five key families, one pub/sub channel, an in-process negative cache, and a 500 ms P99 logout propagation SLO.
- **Audit events:** `playground.bearer_minted`, `playground.bearer_revoked`, and `playground.bearer_mint_rejected`.
- **Metrics:** `lenny_playground_page_views_total`, `_sessions_created_total`, `_ws_connect_total`, `_session_revocations_total`, `_session_revocation_propagation_seconds`, `_dev_tenant_not_seeded_total`, and `_bearer_mint_rejected_total`.
- **Error codes:** the five `LENNY_PLAYGROUND_*` codes and the reasons `bearer_revoked`, `playground_session_expired`, and `subject_scope_invalid`.
- **Startup and install checks:** two fatal startup codes, a per-request Ready-gate, two preflight rows, and a Helm-validate rule.

### Code

| Location | Lines | Content |
| :-- | --: | :-- |
| `pkg/gateway/playground/*.go` (non-test) | 3,859 | Handler, OIDC login, cookie and CSRF, Redis session record and revocation store, mint, audit, metrics, flags, assets. |
| `pkg/gateway/playground/*_test.go` | 4,232 | Unit tests of the package. |
| `pkg/gateway/playground/ui/` | 1,232 | `app.js` (1,080), `app.css`, `index.html`. |
| Dedicated files elsewhere (non-test) | 526 | `pkg/gateway/core/session/sessionserver/playground_caps.go`, `pkg/preflight/playground.go`, `cmd/lenny-gateway/playground_oidc.go`, `cmd/lenny-gateway/playground_seams.go`, `pkg/gateway/platformtools/mcp/playground_redact.go`. |
| Dedicated test files elsewhere | 2,310 | `tests/contract/playground/` (5 files), `tests/integration/playground_oidc_login_test.go`, `tests/integration/playground_apikey_idp_test.go`, `tests/security/token_service_playground_caller_test.go`, `tests/docs/playground_delegation_scope_test.go`, and the playground tests in `sessionserver`, `preflight`, `authmw`, `cmd/lenny-gateway`, and `platformtools/mcp`. |

About 12,100 lines sit in files dedicated to the playground. Beyond them, 153 tracked Go files name it. The shared code it reaches:

- `pkg/auth/authmw/auth.go`: the `PlaygroundRevocations` checker on the auth hot path, keyed on `origin`.
- `pkg/auth/jwt/jwt.go`: `OriginPlayground` and the `Origin` claim.
- `pkg/auth/auth.go`: `TokenSessionCapability`, whose only minter is `pkg/gateway/playground/token.go`.
- `pkg/tokenexchange/tokenexchange.go`: `refusePlaygroundSources`.
- `pkg/tokenservice/tokenservice.go`: the caller-origin refusal ("a playground-origin token is not a caller credential") and the `lease_issue` classification keyed on `TypeSessionCapability`.
- `cmd/lenny-ops/revocation.go`: `playgroundRefusal` (§25.4 rule 7).
- `pkg/common/scopes/scopes.go`: the `runtimes` and `pools` domains, which exist so the playground ceiling parses, and `Intersection`.
- `pkg/gateway/api/admin/users_invalidate.go`: `UserPlaygroundRevoker` in the full revoke.
- `pkg/gateway/core/session/sessionserver` (`create.go`, `create_and_start.go`, `runtimes.go`, `replay_admission.go`), `sessionidle`, `sessionage`, `watchdog`, and `pkg/session/sessionrow`: the caps, the runtime boundary, the origin label, and the idle override.
- `cmd/lenny-gateway/httpsurface.go` (46 mentions), `authposture.go`, `startupgates.go`, and `flags.go`: wiring.
- `tests/static/lint/gatewaylayout/confined.go`: the playground's allowance to import the JWT package, the issued-token store, and the tenant store (0117 decision 22).

### Chart

`charts/lenny/values.yaml` (the `playground:` block), `values.schema.json`, `templates/gateway-deployment.yaml` (the flags block), `templates/preflight-job.yaml`, and their tests. `--token-revocation-timeout-ms` is rendered inside the playground block, which TOKX-I23 records as a defect.

### Formal models

`tests/formal/tokens` models the playground mint as operation `pgMint` with properties `P1_playground_never_unrestricted`, `P3_derived_playground`, and `P6_playground_never_a_source`. `tests/formal/tokenconcurrency` includes the playground mint in `cascade_issuance.cfg` and `fullrevoke.cfg`.

### Documentation

25 pages under `docs/` name it. The dedicated ones are `docs/operator-guide/web-playground.md` and `docs/tutorials/playground-tour.md`. The onboarding pages `docs/getting-started/quickstart.md` (step 5), `docs/tutorials/first-session.md` ("Path B"), `docs/tutorials/lenny-up-walkthrough.md`, and `docs/runtime-author-guide/local-development.md` send the reader to `https://localhost:8443/playground`. `docs/reference/configuration.md` has a "Web Playground configuration" table.

### Records

- **Open issues:** PLAY-I1, PLAY-I2, PLAY-I3, PLAY-I4, and PLAY-I6 (open), and PLAY-I7 (planned in 0149.S6). TOKX-I21, TOKX-I23, and AUTHZ-I1 name the playground directly. REDIS-I2, REDIS-I3, APICONV-I29, and TOKX-I15 name it in their evidence.
- **Closed issues:** PLAY-I5, APICONV-I3, and TOKX-I4.
- **Gap records:** `BUILD-GAPS.md` has 63 F-27 findings, 6 of them open (F-27.3.12, F-27.3.13, F-27.3.16, F-27.3.17, and both findings under F-27.3.18). `TEST-GAPS.md` has 45 open T-27 findings (13 High, 20 Medium, 8 Low, 4 Info), none closed, which the triage of v1 decision 14 has to place.
- **Archived changes:** 0162 (playground mint scope refusal) is wholly about the playground, and the token changes 0163 to 0169 carry its rules into §13.3, §10.2, and the formal models.
- **Proposals:** 0098 and 0114 (superseded) concern the playground.

## Complexity that exists only because of the playground

The following exists for the playground alone. No other client of the target state uses it.

1. **The browser session.** The OIDC login, the callback, the logout, the error page, both cookies, the CSRF token, and the Redis session record with its per-user index and platform-scoped fan-in key. 0149 TS-7 then adds per-tenant playground pages, a chooser, a per-tenant cookie path, and a mint under `/t/{tenantId}` to make it work with customer identity sources.
2. **A gateway-side token issuer.** `POST /v1/playground/token` with three admission modes, the wrong-material refusals, invariants 1 to 6, the lineage row written under the audit advisory lock, its audit events, and its failure table. It is one of three in-gateway mints (with the bootstrap admin credential and impersonation) under **Signing topology**.
3. **A token type and a claim.** `session_capability` is minted only here. The `origin` claim exists only to mark this bearer, and the boundary normalization of §10.2 clears it on IdP tokens for that reason.
4. **A scope ceiling.** `playground_allowed_scope`, the intersection rule, the refusals `subject_scope_invalid` and `scope_intersection_empty` (archived change 0162), and two scope domains (`runtimes`, `pools`) that the taxonomy does not list (AUTHZ-I1).
5. **A second revocation system.** The `pg:revoked` markers, the pub/sub channel, the negative cache, the fail-closed Redis read on the auth hot path, the propagation SLO and its histogram, the cross-replica test, and PLAY-I2, where this store and the authoritative `issued_tokens` disagree.
6. **Containment rules elsewhere.** The Token Service's caller-origin refusal, the exchange's `refusePlaygroundSources`, §13.3 property 6, `lenny-ops` rule 7, the full-revoke fan-out, TOKX-I21, and 0138 RO-4's refusal of "both playground mints" and its coarse prefix gate on `/v1/playground/` and `/playground/`.
7. **Server-enforced session policy keyed on the claim.** `allowedRuntimes` as an authorization boundary (F-27.4.1), `maxSessionMinutes`, the idle override in §6.2, the origin label, their replay admission in 0178, their post-chain judgement in 0141 D19, and their application to derive in 0144. These caps bind a bearer whose holder can reach the same REST routes with the IdP token the playground login started from (§10.2 accepts an IdP token normalized to `user_bearer` on the client API), so they act as defaults for the UI rather than as a boundary on the user. The create envelope already lets any client set `timeouts.maxSessionAgeSeconds`, `timeouts.maxIdleSeconds`, and `labels` (§14).
8. **Development-mode and install machinery.** `devTenantId` with its four validation layers, the Ready-gate and `LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED`, the `apiKey` acknowledgement and preflight row, and the server-sourced banners.
9. **UI-only gateway behavior.** Embedded assets, cache headers, the CSP of §27.7, and the frame redaction of `pkg/gateway/platformtools/mcp/playground_redact.go`, which leaves with the WebSocket under 0138. 0138 RO-7 says the inspector "shows SSE frames" and states no redaction for them, which is a gap in 0138 under option (a) or (b).

The following is shared with other clients and stays under every option:

- The identity registry, verifiers, and audience check of 0149 (TS-1 to TS-5).
- The browser login of 0149 TS-6. The sign-in proof of an identity source and the link start page of 0151 UC-2 and 0123 CA-0 use it, so a server-side login state record in Redis, its per-source callbacks, and the bound PLAY-I7 asks for remain in Lenny without the playground.
- Token exchange at `/v1/oauth/token`, its scope narrowing and `expires_in`, and its revocation.
- `auth.capabilityTokenTtlSeconds`.
- The event stream read with `fetch` (0138 RO-1 and RO-7), the client-chosen upload secret (0182), and runtime discovery with `runtimeOptionsSchema` (0140).

## Options

### (a) Keep it in Lenny as specified

- **Removes:** nothing.
- **Keeps:** everything in the inventory.
- **Cost:** 0149.S6 and S7 build the per-tenant playground login, cookie, chooser, and mint, and close F-27.3.12, F-27.3.13, F-27.3.16, F-27.3.17, F-27.3.18, and F-10.2.28. 0138.S4 rewrites the UI for REST. 0140, 0141, 0143, 0144, 0146, and 0187 each carry a playground edit. The PLAY issues and the 45 open T-27 test gaps (13 High) need placing, the PLAY and BROWSER pages need writing, and the formal models keep `pgMint`. The `lenny up` default that the quickstart advertises is not built: `pkg/embedded` and `cmd/lenny` set no playground value, and T-27.2.3 records it. 0138 also owes the inspector's redaction on the event stream.

### (b) Keep it in the gateway, simplified

The SPA stays embedded in the gateway at `/playground`, and the gateway serves only assets.

- **How:** the browser runs the OIDC authorization-code flow with PKCE itself, as a public client with `auth.oidc.clientId`, and keeps the token in memory. It calls the REST routes on the same origin with that token, or with a pasted bearer in place of `apiKey` mode, or with the `lenny up` development bearer in place of `dev` mode. Optionally it narrows the token at `/v1/oauth/token` with `scope` and `expires_in`. Session defaults go in the create envelope. Logout clears memory and, for a narrowed token, revokes it at the Token Service.
- **Removes:** everything under items 1 to 8 above: the cookie session, the mint, `session_capability`, `origin`, the ceiling, the revocation store, the containment rules, the caps, the dev-tenant machinery, and their settings, metrics, codes, and audit events.
- **Keeps:** `embed.FS` assets, `playground.enabled`, the CSP and headers of §27.7, a component page, the UI code in Lenny's repository, its documentation, and its e2e tests. A per-tenant login with customer identity sources still needs the client ID of each source exposed to the browser.
- **Cost:** most of the removal of (c). The UI stays in Lenny's change scope, so every change that touches the client API keeps editing `app.js` and the UI tests, as 0138, 0140, and 0182 do today.

### (c) A separate first-party repository (recommended)

The playground becomes a repository of its own, such as `lennylabs/playground`: a static SPA, optionally with a small server, released on its own version and shipped as an optional subchart of the umbrella chart.

**What the external application needs from Lenny, and whether the target state has it:**

| Need | Target state | Gap |
| :-- | :-- | :-- |
| A bearer the client API accepts, obtained in a browser | §10.2 accepts an IdP ID token as `user_bearer`. 0149's audience check requires `auth.oidc.clientId` in `aud` for a deployment-source token. The playground today logs in with that client ID as a public PKCE client. | None for the deployment source. The IdP must register the application's redirect URI on that client and allow a browser token request (CORS on its token endpoint). For an IdP that refuses it, the application's optional server performs the code exchange. |
| Per-tenant login with customer identity sources (0149) | Per-tenant RFC 9728 documents name each tenant's issuers (TS-7). A source's `client_id` is "the login client" and its callback is Lenny's `/auth/callback/{source_id}`. | The issuer is discoverable and the client ID is not. A customer would register the application's redirect URI at its IdP. Question P4. |
| Shorter-lived or narrowed tokens | `/v1/oauth/token` narrows `scope` and sets `expires_in`, and its tokens are revocable through the Token Service and recorded in `issued_tokens`. | Needs CORS on `/v1/oauth/token` if the application is served from another origin. |
| Calling the REST API and the event stream from a browser | 0138 RO-7 already reads the stream with `fetch` and the `Authorization` header. | Same-origin routing needs nothing. Another origin needs a CORS allowlist on the client API; the gateway serves no CORS headers today (no `Access-Control-Allow-*` in `pkg/` or `cmd/`). Question P3. |
| Session defaults | The create envelope's `timeouts` and `labels` (§14). Runtime visibility per group of users through environments (§10.6). | None. `allowedRuntimes` becomes a UI filter, and a deployment that needs a boundary uses an environment. |
| Upload of a workspace | The client-chosen upload secret of 0182, which `app.js` already generates with `crypto.getRandomValues`. | None. |
| Development mode | `lenny up` mints a development bearer with `aud: dev.local`, and the embedded gateway refuses every other token (§17.4 **Production warning banner.**). | `lenny up` has to hand that bearer to the browser, for example by printing a URL whose fragment carries it, or by passing it to the subchart in the development profile. Neither exists, and the current `dev` mode is not wired into `lenny up` either (T-27.2.3). |
| Logout | Token Service revocation for a narrowed token; the IdP session for the rest. | None in Lenny. |

**What Lenny removes:** every item in "Complexity that exists only because of the playground". In detail:

- The spec text: §27, the playground parts of §10.2, §25.1, §25.4, §13.3, §11.4, §11.5, §12.4, §15.1, §17.6, §6.2, and §16, and the PLAY and BROWSER pages.
- The code: `pkg/gateway/playground`, the dedicated files elsewhere, and the playground branches in `authmw`, `jwt`, `auth`, `tokenexchange`, `tokenservice`, `lenny-ops`, `scopes`, the admin invalidation, the session server, `sessionrow`, and the gateway wiring.
- The rest: the chart block, the preflight rows, the formal-model operation and properties, the two dedicated documentation pages, and the PLAY issue area.
- §15 states one browser-relevant hook in place of §27: a section on browser clients that names the login flow, the audience rule, and the CORS rule if the owner adds one.

**What remains in Lenny:** the browser login of 0149 TS-6 for the sign-in proof and the link start page. Under (c), 0149 and its documentation describe it as an identity-source and account-link mechanism rather than as the playground's login.

**Risks and gaps:**

- **Onboarding.** The quickstart and three tutorials lose a step until the repository ships. The CLI (`lenny session`) covers the smoke test of a runtime, which is the runtime-author purpose of §27.1. The zero-install path the quickstart advertises does not work today (T-27.2.3), so the removal loses less than the documentation suggests.
- **Same-origin trust.** On the gateway's origin, the application shares the origin with the client API, as 0138 already states for adapters (**Same-origin browser rules**). An XSS defect in the application exposes the bearer in memory. Today `oidc` mode exposes a narrowed 15-minute bearer and keeps the IdP token server-side. Under (c), the application holds the IdP token unless it exchanges it, so the application's repository should narrow at `/v1/oauth/token` and keep the IdP token in memory only. The current `apiKey` mode already puts a full bearer in `sessionStorage`.
- **IdP compatibility.** Browser token requests require CORS at the IdP's token endpoint. Most hosted IdPs allow it for public SPA clients; the optional server covers the others.
- **Release coupling.** The adapters' pattern applies: the application names the oldest Lenny release it supports and checks `info.version` (0138 "Versions"). Lenny's release can run its smoke suite as it runs the adapter conformance kit, or not (question P5).
- **Documentation.** Lenny's documentation keeps one page that names the repository, how to enable the subchart, and the IdP client registration. The tour moves to the repository.

### (d) Drop it

- **Removes:** the same as (c), and no repository is created.
- **Keeps:** nothing. Onboarding runs through the CLI and the SDKs.
- **Cost:** least work. Lenny loses the "zero-install" exploration and the demo surface. A later project can still build (c) on the same REST API, because (c) needs nothing from Lenny that (d) removes.

### Comparison

| | (a) Keep | (b) Simplify | (c) Separate repository | (d) Drop |
| :-- | :-- | :-- | :-- | :-- |
| Playground-only token, claim, mint, revocation store in Lenny | Yes | No | No | No |
| UI code and its tests in Lenny | Yes | Yes | No | No |
| Lenny-side hook | All of §27 | Assets and CSP | CORS allowlist, only if served off-origin | None |
| Planned v1 work removed | None | Most playground steps; the UI rewrite of 0138.S4 stays | All playground steps | All playground steps |
| Onboarding UI | Yes | Yes | Yes, when the repository ships | No |

## Effect on member changes, decisions, and issues

The effects below apply under (b), (c), or (d) unless a row says otherwise. Under (a) nothing changes.

### Member changes

| Change | Effect |
| :-- | :-- |
| 0138 rest-only client API | RO-7 and ROR-7 drop the playground (under (b), RO-7 keeps the UI's REST calls and drops the mint). **One client API** drops "the playground's assets and token routes". RO-4 drops the refusals at "both playground mints" and `/v1/playground/` and `/playground/` from the coarse prefix gate. `audienceAliases` refuses "the REST client ID" alone. The security and e2e test rows lose their playground cases. 0138.S4 loses its playground part. The §27 and §10.2 rows of "Specification sections affected" become removals. The SSE redaction gap of the inspector is moot. |
| 0138 open decision O15 | Option (c), "the playground store alone", has no subject, and option (a) reduces to the Token Service's revocation of the bearers it issues. |
| 0149 tenant scoping and identity | TS-2 drops the refusal of a playground-origin `subject_token` (0149.S2). TS-6 keeps the browser login for the sign-in proof and the link start page and drops "the playground" from its users. TS-7 drops the playground row, the per-tenant pages, the chooser, the cookie scope, and the mint under the prefix (0149.S7). Retirement and the scenarios drop "playground records". The §12.4 and §12.8 rows for the playground stores leave. The documentation rows for `operator-guide/web-playground.md` and the playground URLs leave. Decision 40 (whether 0149.S6 splits) loses `pkg/gateway/playground` from its span. |
| 0149.S6 `closes` | F-27.3.16 and F-27.3.17 describe the playground's login code, which leaves. The server-side state record and the per-source callbacks still land for the proof and the link start page, so the step keeps them as its own design and closes the two findings as obsolete. The playground part of F-12.4.40 is moot. PLAY-I7 stays in 0149.S6, re-filed under the page that owns the shared login (AUTHN or BROWSER's successor). |
| 0149.S7 `closes` | F-27.3.12, F-27.3.13, F-27.3.18 (cookie path), and F-10.2.28 close by removal. |
| 0141 runtime routing, decision D19 | Settled as option (b) on 2026-11-20. The playground visibility check and the §27.6 caps leave the post-chain table, and the §14 envelope row stays. The owner's answer needs a record that it is moot in part. |
| 0144 session derive | "Playground caps" and `applyPlaygroundCaps` in the row build leave. |
| 0143 service account credentials | `sessionOrigin` on `credential.mint` and the playground row under invariant 5 leave. |
| 0146 session lifecycle | The §27.6 idle-override row leaves. |
| 0140 runtime revisions | The §27.4 form row and the `pkg/gateway/playground` discovery row leave Lenny and become requirements on the external application under (c). |
| 0187 tenant deletion completeness | "the playground mint included" leaves the token-issuance refusal. |
| 0135 message delivery | "the web playground reads output from the event stream" leaves **Clients**. |
| 0127 egress and git | The cause-assertion rule drops "a playground bearer" from the token types it lists. |
| 0123 connector authorization, open decisions O1 and O2 | O1's statement that "the tree's only browser OIDC login is the playground's" stops holding once 0149.S6 builds the shared login. O2 is framed on `playground.authMode`; it becomes "a deployment whose identity source supports no browser login, and development mode", with the same options. |
| 0134 MCP protocol upgrade | MP-9 and 0134.S2 already move to the MCP adapter project. Nothing further. |
| 0117 gateway package layout | Decision 22 (the playground's token packages) and decision 24 (its route registration) are moot. The confined allowance for the playground and its layout rows leave. The PLAY page row leaves the package map. The removal register gains `pkg/gateway/playground`. |
| 0119 agent runtimes only | Its list of documentation pages drops `operator-guide/web-playground.md`. |
| 0178 and 0182 (implemented, outside `members`) | Not edited, because finished records stay as written. The removal step edits the text they landed: the playground boundary in §11.5 replay admission and `GWSEAM-AdmitRouteReplay`, and the playground in the §11.5 credential list. |

### Formal models

Under the formal-models rule in `.claude/rules/working-practices.md`, the change that removes the playground updates `tests/formal/tokens` (removing `pgMint`, `P1_playground_never_unrestricted`, `P3_derived_playground`, and `P6_playground_never_a_source`) and `tests/formal/tokenconcurrency` (the playground branches of `cascade_issuance.cfg` and `fullrevoke.cfg`), and reruns the configurations that check the remaining token rules before the design is recorded as decided.

### Issues and gap records

| Record | Under (b), (c), or (d) |
| :-- | :-- |
| PLAY-I1, PLAY-I2, PLAY-I3, PLAY-I4, PLAY-I6 | Closed as obsolete by the removal step. |
| PLAY-I7 | Kept and moved to the shared browser login's page code; still planned in 0149.S6. |
| TOKX-I21 | Closed as obsolete: no playground bearer exists. |
| TOKX-I23 | Fixed by the removal step, which deletes the playground block and must keep `--token-revocation-timeout-ms` on the gateway. |
| AUTHZ-I1 | Narrowed: the `runtimes` and `pools` domains leave with the ceiling, and the disagreement between §25.1 and §15.1 remains. |
| REDIS-I2 | Narrowed: the playground revocation markers leave the list of Redis-only state. |
| REDIS-I3, APICONV-I29, TOKX-I15 | Their playground evidence leaves; each keeps its other evidence. |
| `BUILD-GAPS.md` F-27 (6 open) | Close by removal, through the 0149 steps above or the removal step. |
| `TEST-GAPS.md` T-27 (45 open) | Close as obsolete in the triage of decision 14. Under (c), the external repository inherits any it wants as its own test plan. |

### Where the removal lands

The removal is one topic, so it fits a new change of the v1 program rather than an existing one, under the rule on the topic of a change ("Decisions, planned changes, and the specification in step"). It edits `spec/` first, then deletes the code, the chart block, the preflight rows, and the documentation pages, updates the formal models, and closes the issues above. It removes paths that 0138.S4, 0149.S2, 0149.S6, and 0149.S7 would otherwise build, so it lands before them or those steps drop their playground parts in the same records merge. Landing it early avoids building per-tenant playground login code that is then deleted. Review 5 (specification structure) removes the PLAY and BROWSER pages from its layout, or keeps BROWSER for the shared browser login of TS-6.

## Interaction with review 3

Review 3 asks whether authentication and authorization can be simpler across the system. The mechanisms each option removes:

| Mechanism | (a) | (b) | (c) or (d) |
| :-- | :-- | :-- | :-- |
| The playground mint, one of the three in-gateway mints under **Signing topology** (with the bootstrap admin credential and impersonation) | Stays | Leaves | Leaves |
| `typ: session_capability` (only the playground mints it; the Token Service still classifies an exchange whose issued `typ` is `session_capability` as `lease_issue` in `classifyExchangeType`, which review 3 should check) | Stays | Leaves | Leaves |
| The `origin` claim, its clearing in the boundary normalization, and every check on it (`authmw` revocation check, `refusePlaygroundSources`, the Token Service caller refusal, `lenny-ops` rule 7, §13.3 property 6) | Stays | Leaves | Leaves |
| The playground revocation store, its pub/sub channel, its negative cache, its SLO, and its fail-closed read on the auth hot path | Stays | Leaves | Leaves |
| `playground_allowed_scope`, its intersection, and the two extra scope domains | Stays | Leaves | Leaves |
| The full revoke's playground fan-out (§11.4) and `UserPlaygroundRevoker` | Stays | Leaves | Leaves |
| Cookies and CSRF in the gateway | Stay | Leave | Leave |
| The browser login of 0149 TS-6 and its Redis state record | Stays | Stays | Stays (proof and link start page) |
| Token exchange, its narrowing, and its revocation | Stays | Stays | Stays, and becomes the only way to narrow a browser's token |

Revocation becomes single-path under (b), (c), and (d): a token Lenny issues is revoked through the Token Service and `issued_tokens`, which is what PLAY-I2 asks for, and the gateway's per-request checks reduce to that store. If review 3 proposes that the gateway mint no tokens at all, the playground mint is one of the three it would have to remove or move. If review 3 changes which IdP tokens the client API accepts, for example access tokens with a resource audience in place of ID tokens, the external application follows the client API's rule like any other client.

## Questions for the owner

**P1. Where does the playground live?**
- (c) A first-party repository, shipped as an optional subchart of the umbrella chart on the gateway's host. **Recommended**, because it removes the playground's authentication system from Lenny under "Keep the core small" and the precedent of the adapters, and keeps a browser UI for the users who want one.
- (d) Drop it. Lenny loses the browser UI, and a later project can add it without Lenny changes.
- (b) Keep it embedded in the gateway with a browser-side login and no mint. It removes most of the token machinery and keeps the UI in Lenny's change scope.
- (a) Keep it as specified.

**P2. When does the external playground ship, under (c)?**
- (a) Lenny removes the playground in v1, and the repository is built after v1, outside the program. The quickstart uses the CLI until then. **Recommended**, because it keeps v1's scope to Lenny and the removal does not wait on new work.
- (b) The repository joins the v1 program and ships with v1.

**P3. Does the gateway serve CORS for browser clients on other origins?**
- (a) No. The first-party playground is routed on the gateway's host, and a third-party browser application uses its own server or the same routing. **Recommended** for v1, because it adds no setting.
- (b) Add `auth.cors.allowedOrigins`, an operator list of origins, with no credentialed responses, the `Authorization`, `Content-Type`, `Idempotency-Key`, and `X-Lenny-Upload-Token` request headers, and exposed `WWW-Authenticate` and `Retry-After`, on the client API and `/v1/oauth/token`.

**P4. How does a browser application log in at a tenant on a customer identity source (0149)?**
- (a) The application supports the deployment source and a pasted bearer. A customer that wants the playground registers the application's redirect URI at its IdP and configures the client ID in the application. **Recommended**, because it adds nothing to Lenny.
- (b) Lenny publishes a public per-tenant login descriptor beside the RFC 9728 document, naming each active source's issuer and `client_id`, which any browser or CLI client reads.

**P5. Does Lenny's release run the playground's suite, under (c)?**
- (a) No. The playground pins the oldest Lenny release it supports, as an adapter does, and runs its own suite. **Recommended**, because the playground is a client and not a protocol contract.
- (b) Yes, as the adapter conformance kit runs before the umbrella chart pins a version (0138 ROR-8).

**P6. How does `lenny up` give the browser a token?**
- (a) `lenny up` prints a playground URL whose fragment carries the development bearer, and the subchart is enabled in the development profile. **Recommended**, because the bearer already exists and the fragment is not sent to the server.
- (b) The user pastes the bearer that `lenny up` prints.
- (c) Decided when the repository is built, under P2 (a).

**P7. Where does the removal land?**
- (a) A new change of the v1 program that removes the playground, placed before 0138.S4, 0149.S2, 0149.S6, and 0149.S7, with the records step writing its effect into each change in the table above. **Recommended**, because a change covers one topic and the 0149 steps would otherwise build code the removal deletes.
- (b) Fold the removal into 0138.S4, which already rewrites the playground's client.
