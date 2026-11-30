---
id: AUDIT-I30
status: open
kind: spec-defect
severity: low
requirements: []
---

# Change 0128 copies a held audit segment without its stored row hash

## Specification

§11.7 (Audit Logging), item 3, **Stored row hash**, as step 0180.S3 of change 0180 writes it: a row's content is checked against its `row_hash`, and the newest row of a segment has no successor that pins it.

## Evidence

- `changes/0128-forensics-evidence-preservation/change.md` copies an audit segment "as canonical tuples with `prev_hash`", without `row_hash`, so the last row of a held segment has no content check. Found by the general review of step 0180.S3 on 2026-11-29 (finding F16).

## Gap

An evidence copy made as change 0128 describes cannot show that its last row is unaltered.

## Suggested resolution

Change 0128 adds `row_hash` to the tuples a held segment carries.
