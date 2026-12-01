---
id: CAPISES-I5
status: open
kind: test-gap
severity: low
requirements: []
---

# The eager-claim end-to-end tests send the retired `userId` field on session creation, and the branch that removed it was never merged

## Specification

§10.2 Authentication, **Session ownership.**: the session owner is the authenticated principal, and the create request has no `userId` field. §15.1 `POST /v1/sessions`.

## Evidence

- `tests/e2e_kind/eager_claim_e2e_test.go` builds create bodies with `"userId":%q` in `createdSessionWithToken` and `TestEagerClaimPoolExhaustionAtCreate`, checked on 2026-11-30. The create decoder does not refuse unknown fields, so the gateway ignores the value and the tests pass.
- Commit `81af4b818` on the unmerged branch `origin/fix/kind-verify-3cb3523` (2026-10-31) removed the field from both bodies in the file's earlier location, `tests/tier5_e2e_kind/eager_claim_e2e_test.go`. The file has since moved, and both bodies have gained `uploadTokenDigest`, so the commit does not apply as it stands.
- Recorded on 2026-11-30 by the retirement of `gateway-runtime-comms-remediation.md` (decision document "Retiring the gateway-runtime remediation plan", "Record corrections").

## Gap

The tests send a field the API does not define, so they would break when the decoder refuses unknown fields, and they misstate how the owner is set.

## Suggested resolution

Re-apply the edit by hand in the next step that touches `tests/e2e_kind/eager_claim_e2e_test.go`: drop `"userId":%q` and its argument from both create bodies. Then delete the branch `fix/kind-verify-3cb3523` locally and on the remote.
