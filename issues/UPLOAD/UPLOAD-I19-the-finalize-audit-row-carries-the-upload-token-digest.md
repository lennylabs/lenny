---
id: UPLOAD-I19
status: planned
change: 0182.S1
kind: build-gap
severity: low
requirements: []
---

# The finalize audit event and the idempotency 422 details carry material derived from the upload credential

## Specification

§7.1 **`uploadToken` format and security properties.**: clients treat the token as a secret credential that is not logged. Under change 0182 the client chooses the secret and the gateway stores its SHA-256 digest.

## Evidence

- `pkg/gateway/core/session/sessionserver/finalize_handler.go` writes the session row's `UploadTokenDigest` as the detail of the `session.workspace_finalized` audit event.
- The `422 IDEMPOTENCY_KEY_REUSED` details carry `storedHash`, the hash of the stored request body (`pkg/idempotency/idempotencymw/idempotency.go`); under change 0182 that body contains the upload digest.
- Found by the security review of design C of change 0178 on 2026-11-27 (L3).

## Gap

While the gateway mints the token, the digest of a 256-bit HMAC value gives an audit reader nothing to guess. Once the client chooses the secret, the gateway cannot check its entropy, and the digest in the audit log and in the `422` details is offline guessing material against a weak or reused secret.

## Suggested resolution

Drop the digest from the `session.workspace_finalized` detail and `storedHash` from the `422` details, in step 0182.S1.
