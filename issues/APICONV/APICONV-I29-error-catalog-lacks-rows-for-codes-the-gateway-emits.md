---
id: APICONV-I29
status: open
kind: spec-defect
severity: low
requirements: []
legacy: [F-15.1.56, F-15.1.58, F-15.1.73, F-5.2.63]
---

# The §15.1 error catalog has no row for several codes the gateway emits, so the classifier treats them as transient

## Specification

§15.1 REST API, **Error code catalog:**, and §15.2.1 (every error carries a catalog category and retryability). §13.3 Credential Flow, **Token rotation and revocation — no grace period.** ("receives `401 token_revoked`") and **Authoritative durability for revocation.** ("returns `503 token_validation_unavailable`"). §27.3.1 names `503 REDIS_UNAVAILABLE`. §5.2 **Client error on exhaustion:** puts the slot failure reason in `error.category`, "`error.retryable: false` ..., and `error.sessionId`".

## Evidence

- `pkg/auth/authmw/auth.go` writes `401 TOKEN_REVOKED` for a revoked `jti`, `503 token_validation_unavailable` when the revocation read fails, `TOKEN_EXPIRED` for an expired bearer, `TOKEN_INVALID` for a failed verification, and `503 REDIS_UNAVAILABLE`; `pkg/gateway/playground/auth.go` and `token.go` also write `REDIS_UNAVAILABLE`. §13.3 spells the revoked code `token_revoked`.
- `pkg/gateway/core/session/sessionserver/podclaimerror.go` writes `422 SLOT_FAILED` with the reason, `retryable`, and `sessionId` under `error.details`, while §5.2 puts the reason in `error.category`, which §15.1 reserves for the §16.3 categories.
- None of `TOKEN_REVOKED`, `token_validation_unavailable`, `TOKEN_EXPIRED`, `TOKEN_INVALID`, `REDIS_UNAVAILABLE`, or `SLOT_FAILED` has a row in the §15.1 catalog (`spec/15_external-api-surface.md`) or an entry in `pkg/api/errorclassify/errorclassify.go`, checked on 2026-11-30.
- BUILD-GAPS F-15.1.56, F-15.1.58, F-15.1.73, and F-5.2.63 record the codes. APICONV-I11 records the classifier's retryable default for any code missing from its table. Change 0190 leaves the `SLOT_FAILED` row to this group (0190 "Scope").
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

Clients have no catalog category or retry guidance for these codes, the classifier's fallback labels each one transient and retryable, §13.3 spells one of them differently from the code, and §5.2 places the slot failure reason in a field the envelope reserves for the category.

## Suggested resolution

Awaits the APICONV area's M3 triage under v1 decision 9. The fix adds a §15.1 catalog row for each code with its category, status, and retryability, reconciles the §13.3 spelling with the code, restates the §5.2 envelope with the reason under `error.details` as the code writes it, and adds the `errorclassify` entries and the documentation error-catalog entries. It can land with the fix of APICONV-I11.
