---
id: AUDIT-I27
status: open
kind: build-gap
severity: low
requirements: []
---

# The audit retention gauges keep the last value a former leader set

## Specification

§16.4 (Logging): the GC sets `lenny_audit_partition_drop_blocked` and, since step 0180.S3, `lenny_audit_retention_held_rows`, and the alerts `AuditPartitionDropBlocked` and `AuditRetentionHeld` read them (§16.5).

## Evidence

- The retention sweep runs only on the replica that holds the leader lease (`cmd/lenny-gateway/leader_sweeps.go`), and the `auditretention.Pruner` sets both gauges in its own process.
- A replica that loses the lease keeps exporting the last values it set, and no code clears them, so the alerts keep firing on that replica's series after the new leader's sweep cleared the hold. Found by the general review of step 0180.S3 on 2026-11-29 (finding F3); the defect predates the step for `lenny_audit_partition_drop_blocked`.

## Gap

An alert that aggregates the series of every replica can fire on a stale value for as long as the former leader runs.

## Suggested resolution

Clear both gauges when the replica loses the lease, or have the alert rules read only the leader's series.
