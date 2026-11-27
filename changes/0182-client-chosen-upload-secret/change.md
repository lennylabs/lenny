# Client-chosen upload secret

Status: `Draft`, revision 1, 2026-11-27.

## Problem

The responses of `POST /v1/sessions`, `POST /v1/environments/{name}/sessions`, `POST /v1/sessions/{id}/derive`, and `POST /v1/sessions/{id}/replay` carry the [§7.1](../../spec/07_session-lifecycle.md#71-normal-flow) `uploadToken`, the credential that authorizes uploads and `FinalizeWorkspace` before the session starts. Three changes are stacked on that one value:

- Change [0173](../archive/2026-11-25-0173-idempotency-stored-credentials/change.md) stores a create response with a redaction reference in the token's place and rebuilds the token on an idempotent replay, which needs a deterministic token (0173 decision 2, IK-1 (a)).
- Change [0177](../0177-shared-upload-token-keys/change.md) shares the HMAC key ring through `platform_signing_keys` so that the rebuild and the verification work on any replica, with rotation, a publish lead, a stale bound, a forced rotation route, and its audit event.
- Change [0178](../0178-idempotency-keys-by-principal/change.md) decides which credential may trigger the rebuild (decision 8, the rotation chain).

Since 0177 decision 11, the session row records the token's SHA-256 digest and the verifier refuses a token whose digest differs. The HMAC no longer authenticates the token: it remains so that a replay can rebuild it, it is the only check of the token's expiry, and it stands behind the missing-row path of the verifier ([UPLOAD-I12](../../issues/UPLOAD/UPLOAD-I12-verifier-admits-a-token-when-the-session-row-is-missing.md)). The ring has open defects of its own ([UPLOAD-I3](../../issues/UPLOAD/UPLOAD-I3-upload-token-overlap-window-has-no-setting.md), [UPLOAD-I5](../../issues/UPLOAD/UPLOAD-I5-one-bad-signing-key-row-stops-every-replica.md), [UPLOAD-I13](../../issues/UPLOAD/UPLOAD-I13-a-first-key-written-after-every-row-is-deleted-skips-the-publish-lead.md), [UPLOAD-I14](../../issues/UPLOAD/UPLOAD-I14-replica-whose-key-reload-fails-refuses-valid-tokens.md), [UPLOAD-I16](../../issues/UPLOAD/UPLOAD-I16-a-planted-far-future-forced-row-refuses-every-forced-rotation.md), and [UPLOAD-I17](../../issues/UPLOAD/UPLOAD-I17-a-key-committed-on-an-ambiguous-commit-goes-unaudited.md)), and a replica whose ring is stale answers session creation with `503` (0177 decision 4).

When the client generates the upload secret and sends only its digest, no response carries a credential, a lost-response retry still works because the client holds the secret, and the idempotency record scope of 0178 needs no identity finer than the subject. The finalize audit row and the `422 IDEMPOTENCY_KEY_REUSED` details also stop carrying material derived from the secret ([UPLOAD-I19](../../issues/UPLOAD/UPLOAD-I19-the-finalize-audit-row-carries-the-upload-token-digest.md)).

The owner chose design C of the design memo of 2026-11-27 in chat on 2026-11-27 and asked for the redesign with every fix its two adversarial reviews found. This change is part D-3 of that design; change 0178 revision 11 carries parts D-1 and D-2. Open decision O1 confirms the choice against the other options, and open decisions O2 to O4 ask the owner to withdraw or narrow the earlier answers it reverses.

## Scope

The change covers:

- The field `uploadTokenDigest` on the routes and the tool that open an upload phase, its validation, its refusal everywhere else, and the refusal of a digest already in use.
- The removal of `uploadToken` from every response.
- The verifier of the upload secret on upload and finalize: the digest compare, the expiry from the row, the consumed mark, and the missing row.
- Every client that reads `uploadToken` today: the client SDKs, the CLI, the playground, `pkg/embedded/localcli`, the MCP client tools until change 0138 removes them, the test fixtures, the OpenAPI document, and the documentation.
- The retirement of 0173's redaction and restore, and of the upload-token half of 0177: the key ring, its table, its rotation, its settings, its admin route, its `lenny-ops` tool, its audit event, its runbook, and its formal model (open decision O4).
- §11.5 **Stored credentials.**, which reduces to the rule that a response carrying a credential is not stored.

It leaves out:

- The redaction-receipt half of 0177, which signs in the KMS and does not use the ring (0177 decision 5).
- `sessions.upload_token_consumed_at` and the consumed mark of 0177 decision 3, which stay.
- The idempotency record scope and replay admission, which change 0178 carries.
- Delegated children and children a pod creates, which have no upload phase and no mint site of an upload token today; change 0166 adds none.
- The `lenny-ops` idempotency records ([APICONV-I16](../../issues/APICONV/APICONV-I16-ops-idempotency-replays-the-impersonation-bearer-by-subject.md)).

## Terms

| Term | Meaning |
| :-- | :-- |
| Upload secret | A string the client generates for one session, 43 to 128 characters from the base64url alphabet (`A`–`Z`, `a`–`z`, `0`–`9`, `-`, and `_`), which a client produces by encoding at least 32 random bytes. It takes the place of the §7.1 `uploadToken` and travels in the existing `X-Lenny-Upload-Token` header. |
| Upload digest | The lowercase hexadecimal SHA-256 of the upload secret's ASCII bytes, 64 characters. The client sends it as `uploadTokenDigest`, and the session row stores it in the existing column `sessions.upload_token_digest`. |
| Upload phase | The interval in which a session in `created` accepts uploads and `FinalizeWorkspace`, from creation until finalize or `maxCreatedStateTimeoutSeconds` (default 300 s). |
| Key ring | The upload-token signing keys of 0177 in `platform_signing_keys`, loaded, refreshed, rotated, and swept by `pkg/signingkeys` for the `upload-token` purpose. |
| Restore | 0173's replacement of the token by a redaction reference in a stored response, and its rebuild under the original key on replay (`pkg/uploadtoken/redact.go`). |
| Design A, A2, V1, C, and D | The options of open decision O1, from the design memo and the design-cost review of 2026-11-27. |

## High-level design

A client that creates a session generates a random upload secret, keeps it, and sends the secret's SHA-256 digest in the create request. The gateway stores the digest on the session row, as it stores the digest of the token it mints today, and returns no token. To upload files or finalize the workspace, the client presents the secret in the `X-Lenny-Upload-Token` header. The gateway hashes it, compares the result with the row in constant time, checks the expiry the row records, and refuses a secret the first finalize consumed.

Because the response carries no credential, an idempotent replay returns it as stored, and the gateway needs no deterministic token, no shared signing key, and no rotation. The key ring of 0177, its table, its route, its tool, its audit event, its runbook, and its settings are removed, and so is 0173's restore. A client that restarts between the create and its retry persists the secret with the idempotency key and the body, or derives the secret from a seed it persists.

## Requirements

None by identifier. §7.1 is content of the placeholder pages SESS and UPLOAD, and §11.5 is content of the placeholder page APICONV.

## Current state

On `main` at `1ce7a1941`:

- Mint sites: `pkg/gateway/core/session/sessionserver/create.go` (create and environment create), `derive.go`, `replay.go` (`POST /v1/sessions/{id}/replay`, which is not an idempotent path), and `create_and_start.go`, which mints a token already marked consumed (0177 decision 11, UPLOAD-I8).
- The MCP client tools: `lenny/create_session` returns `uploadToken` (`pkg/gateway/platformtools/mcptools/mcptools_register.go`), the upload tool takes it (`client_tools.go`), and the generated schemas carry the header parameter (`mcpschemagen.go`, `generated_schemas.go`).
- The verifier: `verifyUploadTokenValue` (`pkg/gateway/core/session/sessionserver/upload_seam.go`) admits every token when no verifier is wired, runs the HMAC verify, admits the token when the row is missing (UPLOAD-I12), compares the digest in constant time, and refuses a consumed token. It never reads `upload_token_expiry`; the HMAC token carries the expiry. `UPLOAD_TOKEN_MISMATCH` (`403`) answers a token whose embedded session id differs (`pkg/gateway/uploadhandler/upload.go`, `pkg/api/errorclassify/errorclassify.go`).
- Exposure of the digest: the finalize handler writes the row's digest into the `session.workspace_finalized` audit detail (`finalize_handler.go`), and the `422 IDEMPOTENCY_KEY_REUSED` details carry `storedHash`, the hash of the stored request body (`pkg/idempotency/idempotencymw/idempotency.go`).
- The key ring: `pkg/signingkeys` is imported only by `pkg/uploadtoken` (`shared.go`, `uploadtoken.go`), `pkg/gateway/api/admin/upload_token_keys.go` (with the rotator held in `tenants.go`), and the gateway wiring (`cmd/lenny-gateway/token_signing.go`, `flags.go`, `wiring_fields.go`, `workers.go`). `PurposeUploadToken` is its only purpose. Migrations 0205 (`platform_signing_keys`, and `sessions.upload_token_consumed_at`) and 0207 (`platform_signing_keys.forced`) hold its state. The chart's `kms.aliases` comment names `platform:upload-token-signing` (`charts/lenny/values.yaml`). The gateway flags are `--signing-key-refresh-interval`, `--signing-key-publish-lead`, and `--upload-token-key-rotation-interval`. The admin route is `POST /v1/admin/upload-token-keys/rotate`, the `lenny-ops` tool `admin.rotate_upload_token_keys` (`pkg/ops/mcp/generated_tools.go`) proxies it, the audit event is `platform.upload_token_key_rotated`, and the runbook is `docs/runbooks/upload-token-key-rotation.md`. `pkg/api/openapi/openapi.json` carries the route and the `uploadToken` fields.
- The restore: `pkg/uploadtoken/redact.go` and the credential path of `pkg/idempotency/idempotencymw/gate.go`.
- The formal model of FV-2: `tests/formal/uploadtokens/`, built by step 0179.S1 of change [0179](../0179-upload-token-model/change.md).
- Clients: `sdks/client/go/lenny` (`client.go`, `types.go`, `upload.go`) and `sdks/client/go/test-helper`; `sdks/client/python/lenny` (`client.py`, `types.py`) with its tests and test helper; `sdks/client/typescript/src` (`client.ts`, `types.ts`, `test-helper.ts`) with its tests; `pkg/embedded/localcli/session.go`; `pkg/gateway/playground/ui/app.js`; and `pkg/ctlcli/install_smoke.go`, which creates a session with no upload.
- Tests that read the token: `tests/security`, `tests/integration`, `tests/contract/rest_mcp_consistency`, `tests/contract/sdks`, `tests/contract/rest_idempotency`, `tests/contract/rest_sessions`, `tests/component/stores`, `tests/component/migrations`, `tests/e2e_kind`, `tests/load_local`, `tests/load_kind/scenarios/checkpoint_duration`, `tests/testinfra/sessiondriver`, `tests/testinfra/mcpcreate`, and `tests/docs`.
- On the unmerged branch `change/0177.S5-forced-key-horizon`, step 0177.S5 builds 0177 decision 14 (a horizon on the forced-rotation refusal, which settles 0177's O11) and files UPLOAD-I18.

## Detailed design

### US-1 The digest on the routes that open an upload phase

These routes and the tool take `uploadTokenDigest`, a required string, and write it to `sessions.upload_token_digest` with `upload_token_expiry` set to the creation time plus `maxCreatedStateTimeoutSeconds`:

| Route or tool | Rule |
| :-- | :-- |
| `POST /v1/sessions` | Required. |
| `POST /v1/environments/{name}/sessions` | Required. |
| `POST /v1/sessions/{id}/derive` | Open decision O6: no digest under its recommendation, with finalize authorized by ownership. |
| `POST /v1/sessions/{id}/replay` | Open decision O6: required under its recommendation, until change 0144 removes the route; the source session's digest is never copied. |
| `lenny/create_session` (MCP client tool) | Required argument, until change 0138 removes the tool. |
| `POST /v1/sessions/start` (create-and-start) | Refused. The session has no upload phase; its row records no digest and the consumed mark, so every secret is refused. |

Every other route and tool refuses a request that carries `uploadTokenDigest` with `400 VALIDATION_ERROR` naming the field in `details.fields[].field`, the format the v1 program's decision 8 fixes. That includes the arguments of `lenny/delegate_task` and the platform tools a pod calls, so a parent runtime cannot set a child's digest.

### US-2 Validation of the digest

The gateway refuses a digest that is not 64 lowercase hexadecimal characters with `400 VALIDATION_ERROR`. It refuses a digest that the row of another session of the same tenant records while that session is in `created` or `finalizing` with `400 VALIDATION_ERROR`, `details.fields[].field` `uploadTokenDigest` and `details.reason` `digest_in_use`, so a client that reuses one secret, or sends a constant, cannot make it valid on several pre-start sessions. A partial unique index on `sessions (tenant_id, upload_token_digest)` for those states enforces the refusal under concurrent creates. An idempotent retry of the same create replays the stored response before the handler runs and is not refused.

### US-3 Responses

No response carries `uploadToken`, and no response echoes `uploadTokenDigest`. The `422 IDEMPOTENCY_KEY_REUSED` details drop `storedHash`, because the stored request body contains the digest. The `session.workspace_finalized` audit event drops the digest from its detail (UPLOAD-I19).

### US-4 The verifier

Upload and `FinalizeWorkspace` read the secret from `X-Lenny-Upload-Token`. The verifier, for every wiring including the minimal gateway and tests:

1. Refuses a header that is absent, shorter than 43 or longer than 128 characters, or outside the base64url alphabet, with `401 UPLOAD_TOKEN_INVALID`.
2. Reads the session row, and refuses with `401 UPLOAD_TOKEN_INVALID` when the row is missing (UPLOAD-I12) or records no digest.
3. Compares the SHA-256 of the header with the recorded digest in constant time, always, and refuses a mismatch with `401 UPLOAD_TOKEN_INVALID`.
4. Refuses with `401 UPLOAD_TOKEN_EXPIRED` when the current time is after `upload_token_expiry`.
5. Refuses with `410 UPLOAD_TOKEN_CONSUMED` when `upload_token_consumed_at` is set.

A secret presented for another session fails step 3, so `UPLOAD_TOKEN_MISMATCH` has no case left: it leaves the §15.1 error catalog, `pkg/api/errorclassify`, and the error classifiers of the client SDKs. The consumed mark of 0177 decision 3 stays, set in the `finalizing` → `ready` write.

### US-5 Clients

- The Go, Python, and TypeScript client SDKs generate the secret with the platform's cryptographic random source, send the digest, keep the secret on the session handle, and present it on upload and finalize. A create with an idempotency key derives the secret from a seed the caller can persist, so a restarted client retries with the same body.
- The CLI and `pkg/embedded/localcli` do the same.
- The playground's `app.js` generates the secret with `crypto.getRandomValues` and hashes it with `crypto.subtle.digest`, which a secure context provides: HTTPS in production, where the playground's cookies are `Secure`, and `localhost` in development.
- `pkg/ctlcli/install_smoke.go` sends a digest of a secret it discards, because it uploads nothing.
- The MCP client tool `lenny/create_session` takes the digest as an argument, and the upload tool takes the secret, until change 0138 removes them; an MCP client host generates the secret.
- The contract, `e2e_kind`, `load_local`, `load_kind`, security, and integration fixtures, and the test helpers under `tests/testinfra`, generate a secret per session.

### US-6 Retirement of the restore and the key ring

Removed, under open decisions O2 and O3:

- 0173's restore: `pkg/uploadtoken/redact.go`, the redaction path of `pkg/idempotency/idempotencymw/gate.go`, and §11.5 **Stored credentials.**'s redaction text, which becomes: a response that carries a credential is not stored, and the handler calls `idempotencymw.DoNotStoreCredential`.
- The key ring: `pkg/signingkeys`, the HMAC `Issuer`, `Verifier`, `KeyRing`, and `Rotator` of `pkg/uploadtoken` with `shared.go`, the wiring in `cmd/lenny-gateway`, the `503` on a stale ring, and the flags `--signing-key-refresh-interval`, `--signing-key-publish-lead`, and `--upload-token-key-rotation-interval`.
- The schema: a forward migration, numbered when the step is built (0209 at the time of writing), drops `platform_signing_keys` with the `forced` column of 0207, and keeps `sessions.upload_token_consumed_at`. Its down migration recreates the table empty. Migrations 0205 and 0207 are not edited.
- The chart: the `platform:upload-token-signing` alias in the `kms.aliases` comment and its IAM grant.
- The admin surface: `POST /v1/admin/upload-token-keys/rotate`, `pkg/gateway/api/admin/upload_token_keys.go` and the rotator in `tenants.go`, the `lenny-ops` tool `admin.rotate_upload_token_keys`, the audit event `platform.upload_token_key_rotated`, the OpenAPI entries, and `docs/runbooks/upload-token-key-rotation.md`.
- The specification: §7.1 **Cryptographic protection:**, **Shared signing keys:**, **Rotation with a publish lead:**, **Forced rotation:**, and **Key refresh failure:**; the §12.3 **Platform signing keys.** table; the §12.9 row for `platform_signing_keys`; the §15 admin route and its §15.1 row; and the audit event.
- The formal model and change 0179, as open decision O4 settles.

### US-7 The specification

- §7.1, step 8 of the normal flow and **`uploadToken` format and security properties**: the client-chosen secret, its format, its digest, the routes of US-1, the verifier of US-4, and the client's duty to persist the secret with the idempotency key; the bullets of US-6 removed. **Session scope binding:** states that the row binds the secret to its session, and **Issued-token binding:** becomes the digest compare.
- §7.4 **Upload authorization:** names the secret.
- §11.5 **Stored credentials.** as US-6 states, and the `422` details without `storedHash`.
- §15 and §15.1: the request schemas of US-1, the responses without `uploadToken`, the `400` refusals of US-1 and US-2, and `UPLOAD_TOKEN_MISMATCH` removed.
- §16.7, or the event catalog that owns `session.workspace_finalized`: the detail without the digest.
- §12.3 and §12.9 as US-6 states, and the partial unique index of US-2.

## Ordering

- Step 0182.S1 lands before or with step 0178.S3, which merges only with or after it (0178 "Ordering").
- Step 0182.S1 rewrites the verifier that step 0177.S4 built, and depends on it.
- Step 0182.S2 follows 0182.S1, because the ring stays in use until no route mints an HMAC token. Until 0182.S2 lands, the ring stays and UPLOAD-I14 stays open.
- Under open decision O5, the adapters of change 0138 generate the secret, so 0182.S1 lands before 0138's adapters ship; 0138's records state that once the owner answers.

## Worked example

`alice`'s SDK creates a session with `Idempotency-Key: k1`. It draws 32 random bytes, encodes them as the secret `s-a`, and sends `uploadTokenDigest` `d-a = sha256(s-a)`. The gateway writes `d-a` to the row of `sess_1` with an expiry 300 seconds ahead and answers with the session id and no token. The response is lost. The SDK retries with `k1` and the same body, and the gateway replays the stored response. The SDK uploads two files with `X-Lenny-Upload-Token: s-a`; each request reaches a different replica, which reads the row and compares `sha256(s-a)` with `d-a`. Finalize sets `upload_token_consumed_at`, and a later upload with `s-a` answers `410 UPLOAD_TOKEN_CONSUMED`. A playground bearer of `alice` that sends `k1` with a body that carries its own digest `d-p` receives `422 IDEMPOTENCY_KEY_REUSED`, and its details hold no hash. `alice`'s second create sends `d-a` again by mistake while `sess_1` is still in `created`, and is refused with `400 VALIDATION_ERROR`, reason `digest_in_use`.

## Limits, and alternatives rejected

- The gateway cannot check a secret's entropy from its digest. A weak or reused secret exposes that client's own pre-start window to holders of the same user's credentials, which is the exposure of any credential of the user after start (§10.2 rule 5). US-2 refuses a digest in use, and the documentation states the generation rule.
- A client that restarts between the create and its retry and has not persisted the secret retries with a new digest, receives `422 IDEMPOTENCY_KEY_REUSED`, and the first session holds a pod until its `created` deadline. The SDKs derive the secret from a persisted seed, and the client guide states the duty.
- An MCP client driven by a model cannot compute a SHA-256; its host generates the secret until change 0138 removes the client MCP tools, and 0138's adapters generate it under open decision O5.
- A `curl` user generates the secret and its digest with standard tools, which the client guide shows.
- Option (b) of 0173's IK-1, re-minting a random token on replay and writing its digest to the row, also retires the ring and the restore without a client change, but it keeps a credential in the replayed response and so needs the chain scope of 0178 decision 8 (design V1 of O1).
- Removing the upload token and authorizing pre-start uploads by the bearer and ownership (design D of O1) removes the most code and asks nothing of clients, and it drops creator-only pre-start uploads.

## Specification and non-specification changes

- `spec/07_session-lifecycle.md`: §7.1 step 8 and **`uploadToken` format and security properties**; §7.4 **Upload authorization:**.
- `spec/11_policy-and-controls.md`: §11.5 **Stored credentials.** and the `422` details.
- `spec/12_storage-architecture.md`: §12.3 **Platform signing keys.** removed, the `sessions` index of US-2; §12.9 the `platform_signing_keys` row removed.
- `spec/15_external-api-surface.md`: the create, environment create, derive, and replay request and response schemas; the admin route removed; §15.1 the refusals and `UPLOAD_TOKEN_MISMATCH` removed.
- `spec/16_observability.md` or the events catalog: `session.workspace_finalized` and `platform.upload_token_key_rotated`.
- `spec/catalogs/`: the regenerated error, event, setting, and operation catalogs.
- `migrations/`: the forward drop migration and the partial unique index.
- `pkg/gateway/core/session/sessionserver`: the intake, the refusal, the verifier, and the audit detail.
- `pkg/gateway/uploadhandler`: the header check and the error codes.
- `pkg/idempotency/idempotencymw`: the restore path and `storedHash` removed.
- `pkg/uploadtoken` and `pkg/signingkeys`: removed except what the verifier keeps.
- `pkg/gateway/api/admin`, `pkg/ops/mcp`, `pkg/api/openapi`, and `pkg/api/errorclassify`.
- `pkg/gateway/platformtools/mcptools`: the MCP client tools' argument and schemas.
- `cmd/lenny-gateway`: the wiring and the flags.
- `charts/lenny`: the alias comment and the IAM grant.
- `sdks/client/go`, `sdks/client/python`, `sdks/client/typescript`, `pkg/embedded/localcli`, `pkg/gateway/playground/ui`, and `pkg/ctlcli`.
- `tests/`: the fixtures and helpers of US-5, and `tests/formal/uploadtokens/` under open decision O4.

## Documentation

- `docs/api/rest.md` (client developer): `uploadTokenDigest` on each route of US-1, its format, the `400` refusals, the absence of `uploadToken` in responses, the header on upload and finalize, the error codes of US-4, and `UPLOAD_TOKEN_MISMATCH` removed.
- `docs/api/mcp.md` (client developer): the `lenny/create_session` argument and the upload tool's header, until 0138 removes them.
- `docs/api/admin.md` (operator): the rotate route removed.
- `docs/client-guide/session-lifecycle.md`, `docs/client-guide/wire-format.md`, and `docs/client-guide/authentication.md` (client developer): how to generate the secret (at least 32 random bytes, base64url-encoded, 43 to 128 characters), compute the digest, keep the secret secret, persist it with an idempotency key and the body for a retry after a restart, and never reuse it.
- `docs/client-guide/sdk-examples/curl.md`, `go.md`, `python.md`, `typescript.md`, and `mcp-sdk.md` (client developer): the examples generate the secret; the `curl` example uses `openssl rand` and `sha256sum`.
- `docs/client-guide/webhooks.md` (client developer): the create example.
- `docs/tutorials/first-session.md`, `session-derive-replay.md`, `multi-tenant-setup.md`, `using-connectors.md`, and `agent-memory.md` (client developer): the create and upload steps.
- `docs/operator-guide/security.md` (operator): the upload secret and what the gateway stores, the removal of the shared upload-token keys, the incident procedure, and the flags; what a weak secret exposes; and the receipt-key text, which stays.
- `docs/operator-guide/configuration.md` and `docs/reference/configuration.md` (operator): the three flags and the `platform:upload-token-signing` alias removed.
- `docs/runbooks/upload-token-key-rotation.md` (operator): removed, with its links.
- `docs/reference/metrics.md` and the audit reference (operator): `platform.upload_token_key_rotated` removed, and the `session.workspace_finalized` detail.
- Upgrade: the forward migration drops the key table; tokens minted before the upgrade stop working, and a session in `created` at the upgrade is recreated, which the operator guide states for the release.

## Tests

- Unit, `pkg/gateway/core/session/sessionserver`: each route of US-1 stores the digest and returns no token; create-and-start and every other route refuse the field, including `lenny/delegate_task`; a malformed digest and a digest in use are refused; the verifier refuses a missing header, a malformed header, a missing row, an empty digest, a mismatch, an expired row, and a consumed row, with the codes of US-4, and admits the right secret on a row written by another replica. Cites §7.1 (Normal Flow) and §7.4 (Upload Safety).
- Unit, `pkg/idempotency/idempotencymw`: the `422` details hold no `storedHash`; a replay of a create returns the stored response byte for byte. Cites §11.5 (Idempotency).
- Unit, the client SDKs and `pkg/embedded/localcli`: the secret has the length and alphabet of the Terms, the digest is its SHA-256, and a keyed create derives the same secret from the same seed. Cites §7.1.
- Component, `tests/component/migrations` and `tests/component/stores`: the drop migration removes `platform_signing_keys`, keeps `upload_token_consumed_at`, and rolls back; the partial unique index refuses a second live session with one digest under concurrent creates. Cites §7.1 and §12.3.
- Contract, `tests/contract/rest_sessions`, `tests/contract/rest_idempotency`, and `tests/contract/sdks`: the request and response schemas, the refusals, the error codes, and a replay that holds no credential. Cites §7.1 and §15.1.
- Integration: upload on one replica and finalize on another with no shared key. Cites §7.1.
- Security, `tests/security`: a secret of one session is refused on another; a forged header is refused; the finalize audit detail and the `422` details hold no digest; a parent runtime cannot set a child's digest; a replayed create carries no credential. Cites §7.1 and §11.5.
- Static: no stored response type carries `uploadToken` (the test of 0178 IP-8). Cites §11.5.
- The model under `tests/formal/uploadtokens/`, as open decision O4 settles.
