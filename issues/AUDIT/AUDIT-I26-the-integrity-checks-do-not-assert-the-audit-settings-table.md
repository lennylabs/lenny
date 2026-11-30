---
id: AUDIT-I26
status: open
kind: build-gap
severity: low
requirements: []
---

# The startup and periodic integrity checks do not assert the privileges or the value of audit_integrity_settings

## Specification

§11.7 (Audit Logging), item 3, **Concurrency control for `prev_hash`**: only the migration role holds a privilege on `audit_integrity_settings`, and the trigger reads the bound on `created_at` from it.

## Evidence

- `VerifyAuditInsertChecks` in `pkg/audit/integrity/integrity.go`, added by step 0180.S3, checks that the trigger fires on INSERT, keeps its INSERT clauses, and puts `pg_temp` last in its `search_path`. It reads neither the grants on `audit_integrity_settings`, nor the `SECURITY DEFINER` flag and `search_path` of `lenny_audit_max_created_at_skew_seconds()`, nor the stored value.
- A grant of `UPDATE` on the table to `lenny_app` by a superuser, or a replaced settings function, would let the application role raise the bound, and no check reports it. Found by the security review of step 0180.S3 on 2026-11-29 (finding F4).

## Gap

A weakening of the bound's storage passes every startup and periodic check.

## Suggested resolution

Extend `VerifyAuditInsertChecks` to require that no role but the owner holds a privilege on `audit_integrity_settings`, that `lenny_audit_max_created_at_skew_seconds()` is `SECURITY DEFINER` with `pg_temp` last, and that the stored value lies in the range open decision O17 of change 0180 settles.
