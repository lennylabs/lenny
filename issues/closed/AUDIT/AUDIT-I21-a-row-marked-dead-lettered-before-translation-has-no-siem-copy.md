---
id: AUDIT-I21
status: closed
kind: question
severity: medium
requirements: []
change: 0180.S2
closed: fixed
closed-by: 0180.S2
---

# A row the application role marks dead_lettered before the translator reads it never reaches the SIEM, so its redaction leaves no copy

## Specification

Decision 6 of change 0180: §11.7 and §12.8 state that the application role decides which rows are dead-lettered, "and that the SIEM copy keeps the original". §11.7 (Audit Logging), **Dead-letter handling**: the translator emits a translation-failure receipt to the SIEM in place of an untranslatable event.

## Evidence

- The translator reads only rows `WHERE a.ocsf_translation_state IN ('pending', 'retry_pending')` (`pendingTranslationOnShard` in `pkg/audit/auditstore/translation.go`), and only the translator forwards a row, or its translation-failure receipt, to the SIEM.
- `migrations/0041_audit_state_machine_columns.up.sql` grants `lenny_app` `UPDATE (ocsf_translation_state, eventbus_publish_state, retry_count)`, and `lenny_audit_immutability()` admits a change from `pending` to `dead_lettered`.
- The `OCSFTranslationBacklog` rule reads `lenny_audit_ocsf_retry_pending_rows` (`pkg/alerting/rules/rules.go`), which the translator sets; no signal reads the `dead_lettered` rows of the table.
- Found by the security review of step 0180.S2 on 2026-11-28. Step 0180.S2 narrowed the text of §11.7, §12.8, and `docs/operator-guide/security.md` to the rows the translator forwarded.

## Gap

A compromised application role can mark a row `dead_lettered` while it is still `pending`, so that the row is never translated, and the next erasure of a user the row names redacts it with a valid receipt. No copy of the row leaves `audit_log`, and no alert fires.

## Suggested resolution

Change 0180, decision 11: the narrowed limit L7 that step 0180.S2 wrote into §11.7, §12.8 step 14, and the security guide.
