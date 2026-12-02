## 5. Authentication and authorization

### Inventory

The inventory covers the target state: the specification as the member changes amend it. Sections cited are those that define each item.

| Credential or principal | Issuer | Verifier | Defined in |
|:--|:--|:--|:--|
| Upstream IdP token | Deployment issuer, or a tenant's customer source (0149 TS-6) | Gateway, Token Service, lenny-ops, through the verifier registry keyed by `iss` (0149) | §10.2 "Authentication"; 0149 |
| Lenny `user_bearer` | Token Service at `/v1/oauth/token` (RFC 8693) | Every Lenny verifier, on the `platform:jwt-signing` key set; revocation through `issued_tokens`, the per-replica cache, and `token.revoked` | §10.2 "Verifier key set and rotation"; §13.3 "Credential Flow" |
| `a2a_delegation` child token | Token Service | As above | §13.3; retired by 0166 DP-1 (session grants), still named by 0138 RO-4 |
| `service_token` and the `llm-proxy` audience | Token Service | As above | §10.2; its use goes with 0133 LU-4, and the §13.3 audience row is not edited |
| `adapter-only` and narrowed requests | IdP with RFC 8707 `resource` | Gateway, by audience and registration | 0138 RO-4 |
| Roles | User rows, operator tenant rows, custom roles, environment roles, security principals | Gateway middleware and per-route checks; lenny-ops `PlatformRoles` | §10.2 "Authorization and RBAC"; §10.6; 0142 SO-1; 0149 |
| `scope` claim `tools:<domain>:<action>` | IdP or Token Service narrowing | Admin middleware, `/mcp/management`, `/me/authorized-tools` | §25.1 "Scoped Tokens"; §15.1 "Scope taxonomy" |
| `authorized_tools`, `allowed_operations` | Token Service | Gateway | §13.3; §10.2 "JWT claims" |
| Service accounts (`~svc~`, `~agt~`), `caller_type` | Lenny service-account credentials: registered, client credentials, issuer exchange | Gateway, Token Service, lenny-ops | 0143 SA-1 to SA-6 |
| Kubernetes service-account principal at the admin API | Cluster issuer (projected token) | Gateway TokenReview, roles from `--platform-admin-service-accounts` | `pkg/gateway/api/serviceidentity`; 0149 "Service identity"; 0143 O8 |
| Impersonation bearer | Gateway, for a `platform-admin` | Lenny verifiers; refused as a subject at every mint | §13.3 "Platform-admin impersonation"; 0142 SO-4 |
| Playground session capability | Gateway playground mint (`oidc`, `apiKey`, `dev`) | Gateway, with a separate Redis revocation key and channel; refused by lenny-ops and the Token Service | §27.3; §10.2 "Playground mint invariants" |
| Playground cookies | Gateway | Gateway | §27.3.1; 0149 TS-6 and TS-7 |
| lenny-ops caller path | As user bearers | lenny-ops, on the §10.2 key set, with its own revocation set (accepts tokens after its first read while Postgres is down; refuses every playground token) | §25.4 "Authentication" rules 1 to 7 |
| Agent pod certificate (SPIFFE) and projected SA token | Controller; cluster issuer | Gateway agent verifiers, TokenReview bound to the assigned session | §10.3; 0189 TI-1 to TI-4 |
| Other mTLS identities | `lenny-mtls-ca`; the egress CA; per-pod `netagent` CA | Token Service, gateway, interceptors, adapter listener | §10.3; 0127 "The egress PKI."; 0138 |
| Upload secret | Client chooses; the row stores its digest | Gateway, after bearer and ownership checks | §7.1; 0182 |
| Download URL token | Gateway, key derived from the download key | Gateway | 0138 R13 |
| Credential bindings, identity and attribution assertions, federation and exchange JWTs | Token Service | `netagent`, `lenny-egress-authz`, external hosts | 0127; 0124 CR-2; 0143; 0151 |
| SCIM bearer | Platform admin, tenant admin, or security admin | SCIM middleware alone | 0149 TS-8 |
| Webhook secrets | Subscriber | Receiver, through three signature formats | §14; §25.5; §11.2.1 |
| Idempotency scope | Per request | Gateway (`pkg/idempotency`, 0178) and lenny-ops (`pkg/ops/opsidem`, 0183) | §11.5; §25.4 "Idempotency" |
| Bootstrap `lenny-admin` token; dev identity headers; embedded-mode key file | Chart; dev mode | Gateway | §17.6; `pkg/auth/authmw`; `pkg/auth/jwt/keyfile.go` |
| Kubernetes RBAC per component | Chart | API server | §25.4; §10.3 "Admission-time RBAC enforcement" |

Counts in the target state: about 22 credential types, about 8 fixed JWT audiences besides the per-source and per-host ones, about 10 signing key families, and three or four CA families.

### Duplications and inconsistencies

1. **Revocation.** `issued_tokens` with the gateway cache and the event bus (§13.3); the playground's Redis key and channel (§27.3.1); lenny-ops's own set, which accepts Lenny tokens after its first read while Postgres is down where a gateway replica refuses to validate (§25.4 rule 5); the certificate deny list (`pkg/mtls/denylist`); and the LLM credential deny list, which 0133 removes. User invalidation (§11.4) and per-source `tokens_not_before` (0149) apply beside them.
2. **Narrowing.** `scope`, `authorized_tools`, `allowed_operations`, 0138's registration operations, capabilities, and role ceiling, and 0166's session-grant caveats. The `tools:` prefix of the scope values comes from the MCP tool inventory.
3. **Where a check is made.** Admin routes declare `x-lenny-required-role` and `x-lenny-scope` in OpenAPI, and the code also checks roles in `pkg/gateway/api/pipeline/access.go`, `admin/tenants.go`, `admin/tenant_access.go`, `pkg/ops/opsserver/auth.go`, and about 45 direct `HasRole` calls. Scope gates live in three places (`pkg/gateway/api/admin/scope_enforce.go`, `pkg/ops/opsserver/scope_enforce.go`, `pkg/ops/mcp/registry.go`).
4. **Automation principals.** External agents are IdP accounts with `platform-admin` (§25.1), Lenny service accounts (0143), or the Kubernetes service account of lenny-ops (code). 0149 forbids the first.
5. **Idempotency.** Two implementations with different scopes.
6. **Webhooks.** Two delivery engines (lenny-ops `pkg/webhookdelivery` and the gateway's 0138 R6) and three signature formats.
7. **Stale token types.** `a2a_delegation` (retired by 0166, still named by 0138), `service_token` and `llm-proxy` (purpose removed by 0133, records not edited).

### Simplification proposals

| # | Proposal | What it removes | Risk | Changes touched |
|:--|:--|:--|:--|:--|
| AZ-1 | Retire lenny-ops (option C). | The lenny-ops verifier path and revocation set (§25.4 rules 1 to 7), the `lenny-ops` audience and its TTL cap, the Kubernetes service-account principal at the admin API and 0143 O8, the lenny-ops scope gate and MCP scope bridge, `pkg/ops/opsidem` and 0183, the lenny-ops webhook format, the lenny-ops refusal rules of 0138 and 0142. | Section 2. | 0183, 0184, 0189 TI-5, 0143, 0149, 0138, 0142 |
| AZ-2 | One revocation mechanism for Lenny-issued bearers: `issued_tokens`, the replica cache, and `token.revoked`, with the playground's bearers recorded there like every other mint. | The playground's Redis revocation key and channel and its per-request check. | The playground's per-request check has no staleness window; the cache has the event latency and the 30-second rehydrate. Review 4 decides the playground, so the answer can wait for it. | §27.3.1; review 4 |
| AZ-3 | One narrowing model: the `scope` claim. `authorized_tools` and `allowed_operations` become scope values or go; 0138's registration lists its operations as a scope set with a role ceiling; the values drop the `tools:` prefix once the MCP server leaves the core, and take one spelling per domain. | Two claims, their checks, and one of the two taxonomies. | Churn in 0138 RO-4 and 0166 while both are unbuilt, which is the cheapest time. | §25.1, §15.1, §13.3, 0138, 0166 |
| AZ-4 | One enforcement point: each route declares its permission and scope at registration, which 0117's route registration interface carries, and one middleware enforces them; built-in roles become named permission sets as custom roles already are. | About 45 direct `HasRole` calls and four helper gates. | A wide refactor of handlers; it fits the package moves of 0117, which touch the same files. | 0117, 0142, 0149 |
| AZ-5 | One automation principal: external DevOps agents are Lenny service accounts of 0143 using client credentials, held in the operator tenant when they need `platform-admin`; in-cluster components use projected tokens checked by TokenReview. §25.1 "Authentication for Agent Callers" is rewritten to say so. | The IdP-account model of §25.1 and its conflict with 0149 TP5 (P12). | None beyond the edit; 0143 and 0149 already build both halves. | §25.1, 0143, 0149 |
| AZ-6 | One webhook engine and one signature scheme: §14's `t=<unix>,v1=<hex>` for session callbacks, subscriptions, operational events, and the billing sink. | `pkg/webhookdelivery` and the `sha256=` format. | The billing sink chose `sha256=` to match "the de-facto" receivers (`pkg/billing/billingsink`); the owner decides whether that matters. | 0138 R6, 0170, §11.2.1, §25.5 |
| AZ-7 | Retire stale token types in the records: `a2a_delegation` from 0138's text, `service_token` and the `llm-proxy` audience from §10.2 and §13.3 under 0133. | Three dead entries. | None. | 0133, 0138, 0166 |
| AZ-8 | Review the assertion key families (identity, attribution, cause, federation, exchange, download) in the deep-dive review of 0127 and 0124, asking which can share the platform key set with distinct `typ` and `aud`. | Possibly several key families and their rotation rules. | External verifiers may need tenant-separated issuers; the analysis belongs to those changes. | 0124, 0127, 0143 |

