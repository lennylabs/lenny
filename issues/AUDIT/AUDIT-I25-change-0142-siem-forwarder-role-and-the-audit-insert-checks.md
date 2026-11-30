---
id: AUDIT-I25
status: open
kind: spec-defect
severity: low
requirements: []
---

# Change 0142's SIEM forwarder role does not state the stored hash and the trigger's INSERT checks

## Specification

§11.7 (Audit Logging), item 3, **Concurrency control for `prev_hash`** and **Stored row hash**, as step 0180.S3 of change 0180 writes them.

## Evidence

- `changes/0142-security-oversight/` (Draft) plans a `lenny_siem_forwarder` role that holds `INSERT` on `audit_log` for `siem.%` rows.
- Since step 0180.S3, every `audit_log` INSERT must carry a `row_hash` and a `prev_hash` equal to the tail's `row_hash`, under the tenant's advisory lock, at a sequence number above the tail's, with a bounded `created_at`, and the startup integrity checks list the roles and grants on `audit_log`.
- Change 0142 states none of this for the new role. Found by the security review of step 0180.S3 on 2026-11-29.
- Change 0142's "Retention hold" lets a tenant destination hold rows for up to `audit.siem.tenantMaxHoldDays` (default 7). Since step 0180.S3, each such hold counts in `lenny_audit_retention_held_rows` and raises `AuditRetentionHeld` after 24 hours; change 0142 does not state how its hold relates to that alert (general review of step 0180.S3, finding F6).

## Gap

A role built as change 0142 describes would have its inserts refused, or would need a grant the integrity checks do not expect.

## Suggested resolution

Change 0142 writes its forwarder's rows through the audit append path (the advisory lock, the tail's `row_hash`, and `nextval`), states the role's grants in §11.7 item 7 and in `VerifyGrants`, and inherits the open decision O16 of change 0180 on the sequence check.
