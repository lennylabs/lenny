---
id: ERASE-I38
status: open
kind: build-gap
severity: medium
requirements: []
legacy: F-12.8.45
---

# The erasure hold block omits the hold fields that §12.8 and §16.7 name

This issue holds the field half of F-12.8.45. The ledger-type half, the preflight's skip of the `audit_range` and `workspace_snapshot` holds, waits on open decision O4 of 0128.

## Specification

- [§16.7](../../spec/16_observability.md#167-section-25-audit-events) (Section 25 Audit Events): "`gdpr.erasure_blocked_by_hold` payload fields: `user_id`, `tenant_id`, `job_id` (present only when the blocked request is a retry), `hold_count`, `holds` (array of `{resourceType, resourceId, holdSetAt, holdSetBy, note}`)".
- [§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) (Compliance Interfaces): the preflight pins the `{resourceType, resourceId, holdSetAt, holdSetBy, note}` tuples.

## Evidence

- `pkg/gateway/api/admin/erasure.go`: `summarizeHolds` builds each tuple with `resourceType` and `resourceId` alone, and `writeHoldBlocked` answers `409 ERASURE_BLOCKED_BY_LEGAL_HOLD` with `holds` and `heldSessions` in its details and no `userId` or `holdCount`, checked on 2026-11-30.
- `BUILD-GAPS.md` F-12.8.45, filed by proposal 0094 on 2026-10-21. Option (a) of 0128's O4 closes only the ledger-type half, and option (b) leaves both halves open. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice C, finding D4).

## Gap

An operator who reads the blocked event or the `409` cannot see when, by whom, or why each hold was set.

## Suggested resolution

Carry `holdSetAt`, `holdSetBy`, and `note` in each tuple of the event and of the `409` details, and `userId` and `holdCount` in the `409` details, with a unit case per field. Awaits the ERASE area's M3 triage under v1 decision 9, unless the answer to 0128's O4 places it in 0128.S4.
