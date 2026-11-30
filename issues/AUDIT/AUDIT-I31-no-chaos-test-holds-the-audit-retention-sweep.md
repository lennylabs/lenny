---
id: AUDIT-I31
status: open
kind: test-gap
severity: low
requirements: []
---

# No chaos test holds the audit retention sweep

## Specification

§16.4 (Logging), **Rows the audit GC holds**, and §16.5 (Alerting Rules and SLOs), `AuditRetentionHeld`, as step 0180.S3 of change 0180 writes them.

## Evidence

- `tests/chaos/runbook-map.yaml` maps every alert-driven runbook to a chaos test. The runbook `docs/runbooks/audit-retention-held.md`, added by step 0180.S3 on 2026-11-29, is mapped to `TestAuditChainGapDetection`, which deletes an audit row and checks the chain-gap alert; no chaos test holds the retention sweep with a SIEM forwarder that stops acknowledging, a future `created_at`, or an out-of-order `created_at`, and checks that the gauge and the alert fire and clear.

## Gap

The runbook's diagnosis and remediation are not exercised end to end.

## Suggested resolution

Add a chaos test that stalls the SIEM forwarder past the retention cutoff on Kind, checks `lenny_audit_retention_held_rows` and `AuditRetentionHeld` together with `AuditPartitionDropBlocked`, and checks that both clear once the forwarder catches up, and map the runbook to it.
