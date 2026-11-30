---
id: AUDIT-I18
status: closed
kind: spec-defect
severity: medium
requirements: []
change: 0180.S3
closed: fixed
closed-by: 0180.S3
---

# A row inserted before the row the verifiers start their link checks from is checked alone, so its insertion is not detected

## Specification

Decision 3 of change 0180: "A `gdpr.*` row older than the cutoff that the sweep keeps is checked alone, its content and its receipt", and the first row checked "carries the sentinel only when it is the first value of the tenant's sequence". §11.7 (Audit Logging), item 3: the `lenny_audit_immutability` trigger "rejects any INSERT whose `prev_hash` does not match the current tail's hash". Change 0180 scope: "a rewrite, deletion, insertion, or reordering of a row is detected unless it is a redaction with a valid receipt".

## Evidence

- `lenny_app` holds `INSERT` on every `audit_log` row, and `lenny_erasure` holds `INSERT` on `gdpr.*` rows (`lenny_erasure_insert_guard`), with any `sequence_number`, `prev_hash`, and `created_at` the row carries. No trigger checks the `prev_hash` or the `sequence_number` of an `INSERT` (AUDIT-I8).
- The model of change 0180 (`tests/formal/auditchain/`, step 0180.S2), with the verifiers starting their link checks as decision 3 states:
  - `retention_erasure` with the start located by `created_at`: on a chain whose rows are all older than the cutoff, the erasure role appends a `gdpr.*` row with an old `created_at` and the genesis `prev_hash`; every row is checked alone, and `TamperDetected` fails.
  - The same configuration with the application role: it appends an ordinary row the same way, undetected.
  - `erasure` with the start at the first row that is not `gdpr.*`: on a chain no sweep has touched, the erasure role deletes row 1 and inserts a `gdpr.*` row at sequence number 1 that links to the genesis sentinel; row 2's link is no longer checked, and `TamperDetectedExceptPlainRewrite` fails.
  - `retention_erasure` with that start: after a sweep, the erasure role inserts a `gdpr.*` row at a sequence number the sweep freed, undetected.
- With a trigger that refuses an `INSERT` whose `prev_hash` differs from the tail's link or whose `sequence_number` is not above every row the table holds, each of these configurations holds.
- Found while building step 0180.S2 on 2026-11-28.

## Gap

Under decision 3, a role that may `INSERT` can add a row, with any content, before the start of the verifiers' link checks, and no verifier reports it. Before decision 3 such a row broke the link of the row after it.

## Suggested resolution

Change 0180, decision 9, which step 0180.S3 builds.
