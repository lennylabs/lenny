---
id: AUDIT-I19
status: closed
kind: spec-defect
severity: medium
requirements: []
change: 0180.S3
closed: fixed
closed-by: 0180.S3
---

# A retention sweep that deletes the tail during an append makes the trigger's INSERT check refuse the append

## Specification

§11.7 (Audit Logging), item 3, **Concurrency control for `prev_hash`**: "The `lenny_audit_immutability` trigger additionally rejects any INSERT whose `prev_hash` does not match the current tail's hash (under the same transaction-scoped lock)". Decision 7 of change 0180: the trigger "refuses an `INSERT` whose `prev_hash` differs from the tail's stored hash", built by step 0180.S3. §16.4 (Logging): the retention sweep.

## Evidence

- `PruneRetention` in `pkg/audit/auditstore/auditstore.go` runs its `DELETE` without `pg_advisory_xact_lock`, and it deletes the newest row of a tenant when that row is older than the cutoff and not `gdpr.*`.
- `sealAndInsert` reads the tail with `scanTail` under the advisory lock and inserts later in the same transaction.
- The model of change 0180 (`tests/formal/auditchain/`, configurations `retention` and `retention_jitter` with `TriggerMode = "receiptAware"`, step 0180.S2): a replica reads row 3 as the tail under the lock, the sweep deletes rows 1 and 3, and the trigger compares the `INSERT`'s `prev_hash`, row 3's hash, with row 2, now the tail, and refuses the append (`NoRefusedAppend` fails). With the sweep taking the advisory lock, or keeping the newest row, the configurations hold.
- The trigger checks no `prev_hash` today (AUDIT-I8), so the race refuses nothing as built; it appears once step 0180.S3 adds the check.
- Found while building step 0180.S2 on 2026-11-28.

## Gap

With the `INSERT` check of decision 7, an append that races a sweep on a tenant whose rows are all older than the cutoff fails, and the caller sees an audit write failure.

## Suggested resolution

Change 0180, decision 10, which step 0180.S3 builds.
