---
id: AUDIT-I22
status: closed
kind: spec-defect
severity: medium
requirements: []
change: 0180.S3
closed: fixed
closed-by: 0180.S3
---

# A row whose created_at lies in the future holds every later row from the retention sweep

## Specification

§16.4 (Logging), **Audit retention deletes a prefix of the chain**: the GC deletes a row older than the cutoff only below the first row that is not `gdpr.*` and that it keeps. Decision 8 of change 0180.

## Evidence

- The `DELETE` of `PruneRetention` in `pkg/audit/auditstore/auditstore.go` bounds the deleted rows by the smallest sequence number among the non-`gdpr.*` rows it keeps, which includes every row whose `created_at` is at or after the cutoff.
- `sealAndInsert` stores the caller's `at` as `created_at`, and `lenny_app` holds `INSERT` on every column (migration 0002); no trigger bounds `created_at`.
- A row with `created_at` far in the future is never older than the cutoff, so it is the bound of every sweep until that time passes, and the rows after it are never deleted. No metric or alert reports a sweep held this way.
- The model of change 0180 covers a `created_at` behind the clock (`TsJitter`), not one ahead of it.
- Found by the security review of step 0180.S2 on 2026-11-29.

## Gap

A compromised application role, or a gateway replica whose clock runs far ahead, can stop the retention of a tenant's audit rows, so they outlive `audit.retentionDays` unnoticed.

## Suggested resolution

Change 0180, decision 12, which step 0180.S3 builds.
