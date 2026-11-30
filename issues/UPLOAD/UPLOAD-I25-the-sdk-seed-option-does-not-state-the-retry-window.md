---
id: UPLOAD-I25
status: open
kind: doc-gap
severity: low
requirements: []
---

# The SDK seed option does not state that a retry after the idempotency window reuses the upload token

## Specification

§7.1 **`uploadToken` format and security properties**, the paragraph after the property list, as step 0182.S2 of change 0182 states it: "After the 24-hour window of the idempotency record (§11.5), a retry with the same body creates another session that records the same digest, and so reuses the upload token for another session; a client does not retry a session creation with the same upload token after that window."

§7.1 **Single-use invalidation:** holds per session (decision 4 of change 0179), so a reused token is accepted on the later session once the earlier session has left `created` and `finalizing`.

## Evidence

- `sdks/client/go/lenny/uploadsecret.go` (`DeriveUploadSecret`), the Python and TypeScript SDKs, and the shared fixture `sdks/client/testdata/upload-secret-v1.json` derive the token from the seed and the idempotency key alone, so a create with the same seed and key after the 24-hour window sends the digest of a token an earlier session consumed.
- `docs/client-guide/sdk-examples/go.md`, `python.md`, and `typescript.md` describe the seed option for a retry after a restart and do not state the 24-hour limit. The doc comments of `WithUploadSecretSeed`, `upload_secret_seed`, and `uploadSecretSeed` do not state it either.
- `docs/client-guide/session-lifecycle.md` ("Persist it for retries") states the limit since step 0182.S2.
- Raised by the security review of step 0182.S2 on 2026-11-29 (finding 1).

## Gap

A client that follows the SDK pages and retries a keyed create with a persisted seed after more than 24 hours reuses the upload token for another session, which §7.1 tells clients not to do, and the SDK pages do not warn it.

## Suggested resolution

State the 24-hour limit in the three SDK example pages and in the doc comments of the seed option of each SDK. A refusal in the SDK is not possible without a record of when the key was first used, which the SDK does not keep.
