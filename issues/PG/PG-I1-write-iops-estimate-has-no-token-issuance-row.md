---
id: PG-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-12.3.26
---

# The §12.3 write-IOPS estimate has no row for token issuance into `issued_tokens`

## Specification

§12.3 Postgres HA Requirements, **Write IOPS estimation:** (the per-tier table of session state updates, quota checkpoint flushes, billing event inserts, and audit log inserts).

## Evidence

- Every Token Service exchange writes an `issued_tokens` row and a `token.exchanged` audit row in one transaction (`issuedtokenstore.Store.RecordWithAudit`), and the table lists neither.
- BUILD-GAPS F-12.3.26 records the defect, filed from proposal 0097 on 2026-10-25. Change 0192 leaves it to this area (0192 "Scope").
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

Operators who size the Postgres primary from the table omit the token-issuance write rate.

## Suggested resolution

Awaits the PG area's M3 triage under v1 decision 9. The fix adds a token-issuance row (inserts and rotation revocations per tier) to the §12.3 table and its total.
