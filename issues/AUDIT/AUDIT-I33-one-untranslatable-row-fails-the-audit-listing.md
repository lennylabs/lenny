---
id: AUDIT-I33
status: open
kind: build-gap
severity: medium
requirements: []
legacy: F-25.9.20
---

# One audit row the OCSF translator cannot translate makes the whole §25.9 listing return 500, including the `dead_lettered` query that keeps such a row queryable

## Specification

§11.7 Audit Logging, **Wire format — OCSF.**, **OCSF translation failure path.**, and **Dead-letter handling (avoids SIEM head-of-line blocking).** ("The original row remains queryable via `GET /v1/admin/audit-events?ocsf_translation_state=dead_lettered`"); §25.9 Audit Log Query API.

## Evidence

- `auditRowItem` (`pkg/gateway/api/admin/audit_scatter.go`) and `handleGetAuditEvent` (`pkg/gateway/api/admin/audit_query.go`) write `500 INTERNAL_ERROR` and stop the page when `ocsfRecordForRow` returns a translation error, and the `ocsfRecordForRow` comment reserves `DeadLetterReceipt` for the SIEM forwarder, checked on 2026-11-30.
- BUILD-GAPS F-25.9.20 records the defect, found by the tier-9 skip-cause investigation on 2026-10-29.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" makes it a direct fix after 0180.S4 merges rather than part of 0180, whose topic is the chain model.

## Gap

A single untranslatable row denies the whole listing to every caller whose page contains it, and the `dead_lettered` filter returns 500 on the rows it exists to list.

## Suggested resolution

Direct fix after 0180.S4 merges, because §11.7 and §25.9 already require the row to stay queryable: render a row the translator cannot translate as the §11.7 translation-failure receipt through `ocsf.DeadLetterReceipt`, carrying the row's sequence and chain verdict, and continue the page, with a unit test of a page that holds one untranslatable row.
