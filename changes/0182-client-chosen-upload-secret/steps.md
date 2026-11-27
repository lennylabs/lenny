# Steps: 0182 Client-chosen upload secret

## Validation owed

The formal verification FV-2 under "Formal verifications owed before M3" in [the v1 program](../programs/v1.md), in the form open decision O4 settles. Under O4 (a), the reduced model runs against the design of steps 0182.S1 and 0182.S2 before M3 starts, and no step waits on it.

## Steps

### 0182.S1 The client-chosen upload secret
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0177.S4]
- closes: [UPLOAD-I12, UPLOAD-I19]

Open decisions O1, O2, O5, and O6 touch the step; it starts after the owner answers them. US-1 to US-5 and US-7 in `change.md`. First the specification: §7.1 step 8 and **`uploadToken` format and security properties** state the client-chosen secret, its format and digest, the routes that take the digest and the rule for create-and-start and every other route, and the verifier; §7.4 **Upload authorization:** names the secret; §11.5 **Stored credentials.** states that a response carrying a credential is not stored, and the `422` details lose `storedHash`; §15 and §15.1 state the request and response schemas, the `400` refusals, and the removal of `UPLOAD_TOKEN_MISMATCH`; the `session.workspace_finalized` detail loses the digest; §12.3 gains the partial unique index. Then the intake on create, environment create, the replay route, and the MCP client tool `lenny/create_session`, and derive as O6 settles; the refusal of the field on every other route and tool, `lenny/delegate_task` included; the format check and the refusal of a digest in use with its index; the responses without `uploadToken`; the verifier of US-4 in `upload_seam.go` and `pkg/gateway/uploadhandler`, unconditional, failing closed on a missing row (UPLOAD-I12), and reading the expiry from the row; the audit detail (UPLOAD-I19) and the `422` details; `pkg/api/errorclassify` and the SDK classifiers; the clients of US-5 (the three SDKs and their test helpers, the CLI, `pkg/embedded/localcli`, the playground with `crypto.subtle`, `pkg/ctlcli/install_smoke.go`, and the MCP client tools); `pkg/api/openapi/openapi.json`; and the test fixtures and helpers that read the token. The tests of "Tests" in `change.md` at the unit, component, contract, integration, and security tiers. Then the documentation pages of "Documentation" that describe the client contract. The HMAC ring keeps running until 0182.S2 and no longer signs anything a client sees. The step lands before or with step 0178.S3, and, under O5 (a), before the adapters of change 0138 ship.

### 0182.S2 Retirement of the restore and the upload-token key ring
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0182.S1]
- closes: [UPLOAD-I3, UPLOAD-I5, UPLOAD-I13, UPLOAD-I14, UPLOAD-I17]

Open decisions O2, O3, and O4 touch the step. US-6 in `change.md`. First the specification: the §7.1 bullets of the key ring, the §12.3 **Platform signing keys.** table and the §12.9 row, the §15 admin route and its §15.1 row, and the audit event `platform.upload_token_key_rotated` are removed, and §11.5 **Stored credentials.** loses the redaction text. Then the code: 0173's restore (`pkg/uploadtoken/redact.go` and the redaction path of `pkg/idempotency/idempotencymw/gate.go`); `pkg/signingkeys` and the HMAC parts of `pkg/uploadtoken`; the wiring, the flags `--signing-key-refresh-interval`, `--signing-key-publish-lead`, and `--upload-token-key-rotation-interval`, and the `503` on a stale ring in `cmd/lenny-gateway`; the admin route and its rotator; the `lenny-ops` tool `admin.rotate_upload_token_keys`; the OpenAPI entries; the alias `platform:upload-token-signing` and its IAM grant in the chart; and a forward migration that drops `platform_signing_keys` and keeps `sessions.upload_token_consumed_at`, with its component test. The model under `tests/formal/uploadtokens/` changes as O4 settles. Then `docs/runbooks/upload-token-key-rotation.md` is removed with its links, and the operator pages of "Documentation" lose the keys, the flags, and the alias. The issues close as obsolete; UPLOAD-I16 and UPLOAD-I18 close with them once the records of step 0177.S5's branch reach `main`, as O3 states.
