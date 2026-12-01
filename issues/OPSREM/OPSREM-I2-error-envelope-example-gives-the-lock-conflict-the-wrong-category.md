---
id: OPSREM-I2
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-25.2.17
---

# The §25.2 error envelope example gives `REMEDIATION_LOCK_CONFLICT` the category `TRANSIENT`, while the §25.4 catalog and the code give `POLICY`

## Specification

§25.2 Architecture Overview, **Error Response Envelope** (the example `"category": "TRANSIENT"`); §25.4 **Error Codes** (`REMEDIATION_LOCK_CONFLICT` | `POLICY` | 409).

## Evidence

- `spec/25_agent-operability.md` still shows `"category": "TRANSIENT"` in the envelope example, checked on 2026-11-30.
- `pkg/ops/opsserver/locks.go` maps the conflict to `conventions.CategoryPolicy`.
- BUILD-GAPS F-25.2.17 records the defect, filed from proposal 0099 on 2026-10-25.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The example contradicts the catalog row and the response a client receives.

## Suggested resolution

Awaits the OPSREM area's M3 triage under v1 decision 9. The fix changes the example's category to `POLICY`, or uses a code whose category is `TRANSIENT`.
