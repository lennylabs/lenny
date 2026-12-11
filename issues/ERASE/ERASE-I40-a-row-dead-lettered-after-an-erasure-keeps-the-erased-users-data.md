---
id: ERASE-I40
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0195.S8
---

# A row dead-lettered after an erasure keeps the erased user's personal data

## Specification

[§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) (Compliance Interfaces), step 14 of the **`DeleteByUser` dependency-ordered deletion sequence**, **OCSF dead-letter PII redaction.**: "For every `audit_log` row whose `ocsf_translation_state = 'dead_lettered'` and whose `payload` names the target user in any actor or subject position ... the erasure job redacts the PII-bearing payload fields in place". [§11.7](../../spec/11_policy-and-controls.md#117-audit-logging) states that a row moves from `pending` to `retry_pending` and is retried every `audit.ocsf.retryInterval` (default 30s) up to `audit.ocsf.maxAttempts` (default 10) with exponential backoff before it becomes `dead_lettered`.

## Evidence

- `Store.DeadLetteredForUser` in `pkg/audit/auditstore/redaction.go` selects only rows with `ocsf_translation_state = 'dead_lettered'` when the erasure job runs.
- `pkg/audit/ocsf/translator.go` marks a row `dead_lettered` after its last attempt and writes the class 2004 translation-failure receipt with the raw canonical payload, with no check of whether a user the payload names has been erased.
- The `auditchain` model's restore configuration `rewind_app` found the same gap through a rewind (counterexample RW6, sub-choice B29 of change 0195 O25, raised on 2026-12-03); its README states that the gap exists without a rewind too.

## Gap

A row that names the user and is `pending` or `retry_pending` when the erasure job runs is not selected. When it is dead-lettered later, its payload keeps the erased user's personal data in `audit_log`, and the translation-failure receipt forwards it to every OCSF sink with no `gdpr.erasure_deadletter_downstream_notified` event.

## Suggested resolution

State in §12.8 and §11.7 that the translator redacts a row it dead-letters when a user the row names has a completed erasure, with a receipt as step 14 writes one, and emits the downstream notification; or that the erasure job also selects the rows still in `pending` or `retry_pending` and redacts them when they are dead-lettered. Sub-choice B29 (ii) of change 0195 O25 proposed the first, and the owner chose it on 2026-12-06; 0195.S8 builds it.
