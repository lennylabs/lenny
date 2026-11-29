---
id: AUDIT-I20
status: open
kind: build-gap
severity: medium
requirements: []
---

# The cross-tenant audit query verifies each chain without the redaction receipts, so a lawful redaction reads broken there

## Specification

§11.7 (Audit Logging): `redacted_gdpr` is a valid discontinuity "only when the corresponding receipt is present, signature-verified under a trusted receipt key, and bound to the row's current content through its `new_hash`", and `broken` is a "mismatch detected and not attributable to a known outage or receipted redaction". §25.9 (Audit Log Query API): a platform-admin query that names no `tenantId` reads every tenant's chain.

## Evidence

- `crossTenantIntegrities` in `pkg/gateway/api/admin/audit_scatter.go` runs `audit.ChainFromRows(group[0].TenantID, group, nil).VerifyRows()` for each tenant: no receipts and no receipt verifier.
- `ScatterRows` in `pkg/audit/auditstore/scatter.go` scans the rows with `scanRowWithTenant` and applies no receipt, so a redacted row keeps its recomputed hash, and its successor, whose `prev_hash` is the pre-redaction hash, does not link.
- The tenant-scoped list and single-event reads apply the receipts, from one snapshot after step 0180.S2 (decision 4 of change 0180).
- Found while building step 0180.S2 on 2026-11-28.

## Gap

A platform-admin audit query across tenants reports the row after each lawful redaction, or the redacted row, `broken`, counts it in `chainIntegrityReport`, and can emit the broken-chain signal, while the same tenant's own query reports `redacted_gdpr`.

## Suggested resolution

Read each tenant's receipts with its rows in the scatter, in one snapshot per shard as decision 4 of change 0180 reads one tenant, and verify each group with the receipts and the router's receipt verifier.
