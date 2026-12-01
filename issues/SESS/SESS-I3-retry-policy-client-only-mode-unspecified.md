---
id: SESS-I3
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-7.3.31
---

# `retryPolicy.mode: client_only` is served but unspecified

## Specification

§7.3 Retry and Resume defines `retryPolicy` and its fields. No section defines a `mode` field or a `client_only` value.

## Evidence

- `RetryModeClientOnly` in `pkg/api/v1/session/retry_policy.go` disables automatic retry, and the OpenAPI `retryPolicy.mode` enum publishes `auto_then_client` and `client_only`.
- BUILD-GAPS F-7.3.31 records the defect, filed by proposal 0091 on 2026-10-07. Change 0190 leaves it out of its scope (0190 "Scope").
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The public API accepts a retry mode whose behavior the specification does not state, so a client cannot rely on it and a reviewer cannot verify it.

## Suggested resolution

Awaits the SESS area's M3 triage under v1 decision 9. The fix specifies `retryPolicy.mode` and both values in §7.3, or removes the field from the API and the code.
