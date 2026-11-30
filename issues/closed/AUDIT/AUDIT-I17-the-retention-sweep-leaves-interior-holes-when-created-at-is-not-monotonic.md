---
id: AUDIT-I17
status: closed
kind: spec-defect
severity: high
requirements: []
change: 0180.S2
closed: fixed
closed-by: 0180.S2
---

# The retention sweep deletes by created_at, which is not monotonic in the sequence, so it can delete a row between two rows it keeps

## Specification

§11.7 (Audit Logging), item 3, **Authoritative total order**: "`created_at` is recorded for human-readable diagnostics and for SIEM time-range queries, but may be non-monotonic under NTP correction or database clock jumps." §11.7 item 6: the reconciliation of deferred writes "inserts the deferred events into `audit_log` with their **original timestamps**". §16.4 (Logging): the retention sweep deletes the rows older than `audit.retentionDays`. Decision 3 of change 0180: "The verifiers check links only from the oldest row the general retention window still holds."

## Evidence

- `PruneRetention` in `pkg/audit/auditstore/auditstore.go` deletes every row that is not `gdpr.*` and whose `created_at` is older than the cutoff, wherever it sits in the sequence.
- `sealAndInsert` in the same file stores the caller's `at` as `created_at`. `AppendBatch` passes each buffered item's `At`, and a caller that captures the time before it waits for the advisory lock writes a `created_at` older than the row before it.
- The model of change 0180 (`tests/formal/auditchain/`, configuration `retention_jitter`, step 0180.S2): row 2 carries `created_at` 1, row 3 carries 0, and the sweep at cutoff 1 deletes rows 1 and 3 and keeps row 2. Row 4 links to the deleted row 3, so the window check reports the chain broken (`NoWindowFalseAlarm` fails) with no `gdpr.*` row in the chain, under every start the verifiers could take except one that follows a sweep deleting only a prefix (`ChainStart = "ordinary"`, `SweepPrefix = TRUE`, which holds).
- Configuration `retention_lag`: with the verifiers' cutoff one step behind the sweep's, as after a rise of `audit.retentionDays` or on a replica whose clock lags, a kept `gdpr.*` row reads as the start and the row after the hole reads broken under a start located by `created_at`.
- Found while building step 0180.S2 on 2026-11-28.

## Gap

A sweep can leave a hole after the oldest row it keeps on any tenant, and a verifier that locates the start of its link checks by `created_at` reads the row after the hole broken, fires `AuditChainGap`, and under `audit.hardFailOnDrift` shuts the gateway down. A rise of `audit.retentionDays` puts the rows the earlier sweeps removed back inside the verifiers' window until they age past it.

## Suggested resolution

Change 0180, decision 8, which step 0180.S2 builds.
