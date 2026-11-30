---
layout: default
title: "audit-chain-gap"
parent: "Runbooks"
triggers:
  - alert: AuditChainGap
    severity: warning
components:
  - platform
  - audit
symptoms:
  - "an audit hash chain reports a missing sequence number or a hash mismatch, breaking §11.7 chain integrity"
  - "GET /v1/admin/audit-events returns a chainIntegrityReport with broken or gap_suspected rows"
  - "an audit write fails with a database error that begins lenny_audit_immutability: INSERT rejected;"
tags:
  - audit
  - compliance
  - security
related:
  - audit-pipeline-degraded
  - audit-redaction-receipt-missing
---

# audit-chain-gap

An audit hash chain has a missing sequence number or a hash mismatch, breaking §11.7 chain integrity. The per-tenant audit chain is the platform's tamper-evidence mechanism: each row's hash includes the prior row's hash and the authoritative `sequence_number`, so any retroactive modification, deletion, or reinsertion breaks the chain for every subsequent row. A `chainIntegrity = broken` finding is one of the two critical-severity audit conditions on the platform. This runbook distinguishes a genuine break from the three authorized discontinuities (`rechained_post_outage`, `gap_suspected`, `redacted_gdpr`) and recovers each case.

## Trigger

The `AuditChainGap` alert fires when the §16.5 condition documented in the alert rule holds for its `for:` window. The condition tracks `lenny_audit_chain_verification_broken_total` (a broken segment surfaced by a verification query) and the periodic background chain sampler. See [Metrics Reference §Alert rules](../reference/metrics.html#alert-rules) for the exact PromQL.

## Diagnosis

The chain verifier reports per-row state via the `chainIntegrity` field with the §11.7 enumeration: `verified`, `broken`, `unchecked`, `rechained_post_outage`, `gap_suspected`, and `redacted_gdpr`. Resolve which verdict is present before remediating, because only `broken` and unreceipted `redacted_gdpr` are genuine tamper signals. Identify the affected tenant and the row range from the firing alert's labels and the gateway logs for the same window.

### Step 1 — Query the audit trail and read the chain-integrity verdict

The paginated response carries a `chainIntegrityReport` envelope tallying the per-row verdicts, so a single query classifies the discontinuity.

<!-- access: api method=GET path=/v1/admin/audit-events -->
```
GET /v1/admin/audit-events?tenantId=<tenant>&from=<rfc3339>&to=<rfc3339>&limit=500
```

Read the `chainIntegrityReport.summary` counts and the per-row `chainIntegrity` values to determine the verdict:

- **`rechained_post_outage`** — the range was rewritten by the §25.9 reconciliation pass after a Postgres outage. This is an expected, authorized discontinuity. Confirm an outage covered the range by cross-referencing `ops_postgres_outage_log`.
- **`gap_suspected`** — a `sequence_number` gap was detected. This is an advisory, non-alarming signal with two benign sources, distinguished by the `ops_postgres_outage_log` window and the `prev_hash` linkage across the gap. The first source is a period during which Postgres was unavailable: the gap bounds match an `ops_postgres_outage_log` window, and the deferred events are reconciled and re-stamped `rechained_post_outage`. The second source is a benign `nextval` rollback: an audit-write transaction consumed a per-tenant sequence value and then rolled back without committing a row while Postgres was available, which leaves no `ops_postgres_outage_log` window and an intact `prev_hash` chain across the gap. The audit query API reports the rollback case with `reason: "nextval_rollback"` rather than an outage window. It requires no reconciliation and no operator action, and it is never re-stamped `rechained_post_outage`. Only a gap accompanied by a non-linking `prev_hash` is tampering; treat that as `broken`.
- **`redacted_gdpr`** — a row was rewritten in place by the §12.8 `DeleteByUser` PII redaction step under GDPR Article 17. This is authorized only when the corresponding signed `RedactionReceipt` is present and its signature verifies; the verifier raises `broken` otherwise.
- **`broken`** — a mismatch not attributable to a known outage or a receipted redaction. Treat this as a potential tamper event and escalate.

Each `audit_log` row stores its own hash in the `row_hash` column, which no database role can change, and every verifier compares the hash it recomputes from a row's columns with that row's `row_hash`. A rewrite of a row's payload without a matching redaction receipt therefore reads `broken` at the rewritten row itself, wherever it sits in the chain, including the tenant's newest row and a `gdpr.*` row kept before the start of the link checks. The `broken` row is the rewritten row, rather than the row after it.

The verifiers check links from the tenant's first row that is not a `gdpr.*` row. A retention sweep deletes only rows before that row, so the first row after the rows the sweep removed, and a `gdpr.*` row it kept among them, read as `verified`. A removal of rows before that row, by the sweep or by a database role that holds `DELETE`, is not detectable in the chain; compare with the SIEM copy when one is configured.

### Step 2 — Confirm the outage boundary for a gap or rechain verdict

<!-- access: api method=GET path=/v1/admin/audit-events/summary -->
```
GET /v1/admin/audit-events/summary?tenantId=<tenant>&from=<rfc3339>&to=<rfc3339>
```

The summary groups counts by chain verdict so the operator can confirm the suspected range aligns with an `ops_postgres_outage_log` window. A gap whose bounds match an outage boundary is the expected `lenny-ops` deferred-write case rather than tampering.

### Step 3 — Recompute the chain independently for a broken verdict

For a `broken` verdict, recompute the chain against the canonical Postgres tuple. The raw-canonical endpoint returns the exact field set Postgres hashed over, so an auditor can recompute `SHA-256(prev_hash || canonical_tuple)` without trusting the OCSF rendering. The endpoint requires the `audit:raw-canonical:read` scope.

<!-- access: api method=GET path=/v1/admin/audit-events/{seq} -->
```
GET /v1/admin/audit-events/<sequence_number>?format=raw-canonical
```

Compare the recomputed hash against the row's stored `row_hash` and against the stored `prev_hash` of the next row. A recomputed hash that differs from the row's own `row_hash` places the change in that row. If the platform has an external SIEM configured (`audit.siem.endpoint`), compare the Postgres rows against the independent SIEM copy: a database superuser can alter Postgres but cannot alter the SIEM stream, so a divergence localizes the tampered rows.

### Step 4 — Read a refused audit INSERT

The `lenny_audit_immutability` trigger checks every INSERT into `audit_log` under the tenant's audit advisory lock, for every database role and also in erasure mode. A refused INSERT writes nothing: its transaction rolls back and the audit write fails with a database error whose message begins `lenny_audit_immutability: INSERT rejected;` and names the check that refused it. The gateway's own appends hold the lock across the tail read and the INSERT, so in normal operation the trigger refuses none of them, and a refusal points to a writer that bypassed the lock, to a defect, or to a clock or configuration problem. Search the gateway logs and the Postgres server log for the message. The message texts below are illustrative; the check each one names is the stable part.

| Message names | Meaning | What to check |
|:--|:--|:--|
| `prev_hash does not link to the row_hash of tail row N` | The new row's `prev_hash` is not the `row_hash` of the tenant's tail row `N`. The trigger refused a fork of the chain. | Find the writer: a client that connects to the database outside the gateway, or a gateway defect that read the tail without the lock. Treat a writer outside the gateway as a potential tamper attempt. |
| `prev_hash of the first row is not the genesis sentinel` | The tenant holds no row, and the new row's `prev_hash` is not the genesis sentinel. | The same as the row above. |
| `sequence_number N is not above tail row M` | The new row would sit at or before the tenant's tail row `M`. The trigger refused a row written anywhere but after the tail, such as a reinsertion at an earlier position. | Find the writer, as above. |
| `created_at ... is more than S seconds ahead of the database clock` | The new row's `created_at` is more than `audit.maxCreatedAtSkewSeconds` (default 300) seconds ahead of the database clock at the INSERT. | Compare the clocks of the writing gateway replica and the database, and correct the one that is wrong; the [gateway-clock-drift](gateway-clock-drift.md) runbook covers the gateway side. The setting covers the expected clock difference; raising it lengthens how long a row with a future `created_at` can hold the retention sweep. |
| `sequence_number N is above the last value M of the tenant's audit sequence` | The new row's sequence number lies ahead of the tenant's audit sequence, which would leave every later append of the tenant refused. | Find the writer, as above; a writer that inserts rows without drawing `nextval` on the tenant's sequence is outside the gateway. |
| `the audit sequence of tenant T does not exist` or `has handed out no value` | The tenant's audit sequence, which tenant creation provisions, is missing, or no append has drawn from it. | Check that tenant creation provisioned the sequence; the gateway's own appends draw `nextval` before the INSERT. |
| `the transaction is not READ COMMITTED` | The writer inserted in a `REPEATABLE READ` or `SERIALIZABLE` transaction, whose snapshot could hide rows committed while it waited for the lock. The gateway writes audit rows only in `READ COMMITTED` transactions. | Find the writer, as above. |
| `created_at ... is not finite` | The new row's `created_at` is `infinity` or `-infinity`. | Find the writer, as above. |
| `audit_integrity_settings holds no max_created_at_skew_seconds` | The settings row the trigger reads the bound from is missing, so the trigger refuses every audit INSERT. | Run the `lenny-migrate` Job again with `helm upgrade`; `lenny-migrate up` writes the row from `audit.maxCreatedAtSkewSeconds`, and only the migration role holds a privilege on that table. |

A database superuser can disable or replace the trigger. The gateway's startup check and the periodic integrity check report an audit trigger that is disabled, no longer fires on INSERT, has lost its INSERT checks, or no longer puts `pg_temp` last in its `search_path`.

## Remediation

The remediation depends on the verdict identified in diagnosis.

1. **`rechained_post_outage`.** No action is required. The reconciliation pass reinserted the deferred `lenny-ops` events with their original timestamps and recomputed the chain for the affected range; the verdict records that the segment was legitimately rewritten. Confirm `audit_log_deferred_writes` has no stale, unreconciled rows for the range. See the audit-pipeline-degraded runbook if reconciliation has not completed.

2. **`gap_suspected` matching an outage boundary.** Allow the §25.9 reconciliation pass to complete; it inserts the buffered events and re-stamps the range as `rechained_post_outage`. The reconciliation is idempotent and tolerates partial completion, so a re-run is safe. If `audit_log_deferred_writes` holds rows that have not been reconciled, escalate to audit-pipeline-degraded and do not delete deferred rows manually.

3. **`gap_suspected` with no outage window (benign `nextval` rollback).** No action is required. A gap that no `ops_postgres_outage_log` window covers and whose `prev_hash` chain links across it is a benign `nextval` rollback: a transaction consumed a per-tenant sequence value and rolled back without committing a row, leaving an interior gap that every committed row still links across by `prev_hash`. The audit query API reports it with `reason: "nextval_rollback"`. Do not run the reconciliation pass and do not escalate. This case has no deferred rows to reconcile, so it is never re-stamped `rechained_post_outage`. It is distinct from an outage gap, which carries an `ops_postgres_outage_log` window and deferred events awaiting reconciliation.

4. **`redacted_gdpr`.** Verify the signed `RedactionReceipt` covering the discontinuity. When the receipt is present and its signature verifies, the discontinuity is authorized and no action is required. When the receipt is absent or its signature fails, treat the row as `broken` and escalate; a missing receipt for a redacted row is the audit-redaction-receipt-missing condition.

5. **`broken` (genuine tamper signal).** Do not attempt to rewrite the chain. Preserve the current state for forensic review, capture the divergence between Postgres and the SIEM copy, and escalate immediately. Chain repair on a confirmed tamper event is a compliance action that requires the on-call security engineer and the data-protection owner. An operator must not re-seal a broken chain, because re-sealing destroys the tamper evidence.

## Verification

- A re-query of `GET /v1/admin/audit-events` for the affected range returns a `chainIntegrityReport` with no `broken` rows.
- An outage-induced `gap_suspected` range reports `rechained_post_outage` after reconciliation completes.
- A benign `nextval` rollback gap remains `gap_suspected` with `reason: "nextval_rollback"`, no `ops_postgres_outage_log` window, and an intact `prev_hash` chain across the gap. It is not re-stamped `rechained_post_outage` and requires no further action.
- `lenny_audit_chain_verification_broken_total` stops advancing.
- The affected component's health-API row reports `healthy` again.

## Escalation

Page the on-call security engineer and the data-protection owner immediately for any `broken` verdict or any `redacted_gdpr` row whose `RedactionReceipt` is absent or fails signature verification. For an outage-attributable `gap_suspected` or `rechained_post_outage` verdict that does not clear after the reconciliation pass completes, escalate to the on-call platform engineer via the audit-pipeline-degraded path.
