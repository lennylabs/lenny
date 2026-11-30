# A formal model of the audit chain and redaction receipts

Status: `In progress`, revision 9, 2026-11-29.

## Problem

The audit log is a hash chain per tenant (§11.7): each row records the hash of the row before it, and a chain verifier and a periodic scan check the links. A GDPR erasure (§12.8 step 14) rewrites the payload of the rows that name the erased subject and writes a redaction receipt that records the row's hash before (`original_hash`) and after (`new_hash`), signed inside the KMS under `platform:audit-signing` (change [0177](../0177-shared-upload-token-keys/change.md), decision 5). The verifiers accept a redacted row whose receipt verifies against a trusted key (0177 decision 9) and whose content matches the signed `new_hash` (0177 decision 8). The guarantees depend on who can write which rows and columns, on concurrent appends and redactions, and on key rotations across a retention period of years. The review of 0177.S1 found a gap by reasoning ([AUDIT-I5](../../issues/closed/AUDIT/AUDIT-I5-receipt-check-ignores-the-signed-new-hash.md)). The owner asked on 2026-11-26 that the audit mechanisms be verified formally before the implementation of M3 starts, "to make sure there are no gaps".

## Scope

The change builds a formal model of the audit chain of a tenant, appends from several replicas, redactions with their receipts, rotations of the receipt signing key and the trusted key set, the chain verifier, and the periodic scan, against an adversary with each of the database roles the specification names: the application role, the role holding the `lenny_erasure` grant, and a database administrator. It checks these properties: concurrent appends keep one linear chain; a rewrite, deletion, insertion, or reordering of a row is detected unless it is a redaction with a valid receipt; a redacted row whose content differs from its receipt's `new_hash` is detected; a receipt signed by a key outside the trusted set is refused; every receipt signed by a trusted key verifies across rotations for the retention period; and the model states which tampering each role can do undetected, such as deleting the newest rows of a chain.

It leaves out:

- The cryptography. A hash is modelled as collision-free and a signature as unforgeable.
- The content of the audit events and the OCSF mapping, which the model treats as opaque payloads.

## Ordering

The change starts after step 0177.S2 lands, so the model reads the design with decisions 7, 8, and 9 of change 0177 built. The owner directed on 2026-11-26 that 0177.S2 be built first. Step 0180.S1 started on 2026-11-27, after 0177.S2 landed, and reads step 0177.S3 from its unmerged branch ("Current state").

## Terms

| Term | Meaning |
| :-- | :-- |
| Receipt | The record of a redaction that §12.8 step 14 defines, with `original_hash`, `new_hash`, the signing key, and the signature. |
| Model | The TLA+ specification this change adds under `tests/formal/auditchain/`. |
| Counterexample | A trace of the model that breaks one of the properties. |
| Ghost tables | The audit rows and receipts as the legitimate processes alone left them. The model compares the tables with them to tell what the adversary changed. |
| Stated limit | A tampering a role can do without any verifier reporting it, which the specification accepts. |

## High-level design

The model describes one tenant's audit chain as a table of rows keyed by sequence number and a table of receipts, and the processes that act on them: replicas that append under the per-tenant advisory lock, erasure jobs that redact a dead-lettered row and sign its receipt, the retention sweep, the operator who rotates the receipt signing key, and the verifiers. Each action is one SQL statement or one commit, so the model explores every order in which the statements of concurrent processes interleave. A hash is the tuple of its inputs, so it is collision-free, and a signature is a flag that only the holder of the signing key sets.

An adversary holds one database role at a time: the application role, the erasure role, the erasure role together with the receipt signing key, or a superuser. Its statements are bounded in number, and the ghost tables record what the legitimate processes alone wrote. A property states that while the tables differ from the ghost tables in a way the configuration does not list as a stated limit, one of the verifiers reports a break. TLC checks each property over every reachable state of each configuration, and each counterexample was checked against the specification and the code before it was recorded as a defect.

`tests/formal/auditchain/README.md` maps each action to the code, states each property and each role's capabilities, lists the configurations, and says how to rerun them.

## Requirements

None. The change adds a model and tests of the specification and changes no requirement.

## Current state

The model reads two commits. `main` at `256e036b7` holds §11.7, §12.8 step 14, and steps 0177.S1 and 0177.S2: receipts signed inside the KMS under `platform:audit-signing`, the trusted key set of the two aliases and `audit.retiredReceiptKeyIds`, and the check of a redacted row against its receipt's `new_hash`. Branch `change/0177.S3-S4-audit-tail-and-key-incidents` at `c1859701c` holds step 0177.S3, which is built and not merged: the append path links a row written after a redacted newest row to that row's receipt `original_hash`, a redaction-marked row without a receipt reads `broken` anywhere, and the window check of the periodic and startup checks applies receipts. The model's `S3` variant is the second commit and its `Main` variant the first; every configuration but `redaction_main` uses `S3`.

The code the model describes:

- The append path: `Append`, `AppendInTx`, `AppendBatch`, `sealAndInsert`, and `scanTail` in `pkg/audit/auditstore`, under the advisory lock of `acquireAuditLock`.
- The redaction: `RedactForUser` and `redactRow` in `pkg/storage/deadletterredaction`, and `DeadLetteredForUser`, `RedactDeadLettered`, `Receipts`, and `applyReceipts` in `pkg/audit/auditstore/redaction.go`.
- The verifiers: `Chain.Verify` and `Chain.VerifyRows` in `pkg/audit/chain.go`, which `Store.Verify` and the audit query API run over every row; `verifyChainWindow` in `pkg/audit/integrity/continuity.go`, which the startup and periodic checks run over the newest `audit.startupChainCheckEntries` rows; and `CheckRedactionReceipts` in `pkg/audit/integrity/redaction.go`, the periodic receipt scan.
- The keys: `ReceiptKeySet` in `pkg/audit/receipt.go` and `buildReceiptSigning` in `cmd/lenny-gateway/receipt_signing.go`, which loads the trusted keys at start.
- The roles: the grants of migrations 0002, 0041, 0160, and 0165, and the `lenny_audit_immutability` and `lenny_erasure_insert_guard` triggers.
- The retention sweep: `PruneRetention` in `pkg/audit/auditstore/auditstore.go`.

Open issues the model touches: AUDIT-I6 (fixed by 0177.S3), AUDIT-I7, and AUDIT-I8 (on the 0177.S3 branch). SESS-I1, about the chart value `gateway.maxCreatedStateTimeoutSeconds`, concerns the upload-token lifetime and is outside the audit chain.

## Detailed design

### Rows, hashes, and transactions

A row holds the hashed columns of §11.7 item 3 that differ between rows: `prev_hash`, the payload with or without the redaction marker, the event type (a `gdpr.*` row or another row), and `created_at`. The dead-letter state is a flag that is not hashed. A statement reads the committed rows and its own transaction's rows; `nextval` is not rolled back; an `INSERT` fails on a committed row at the same key. The model treats `payload` and `payload_canonical_json` as one column (AUDIT-I15) and treats the genesis link as a constant (AUDIT-I16).

### Processes

- **Appends.** Lock, the tail read of `scanTail`, the receipt read of `scanTail` under `S3`, `nextval`, the `INSERT` with the trigger the configuration names, and the commit; a batch of two rows repeats the tail read inside one transaction. A failure rolls the transaction back.
- **Erasure jobs.** Select a dead-lettered row without the marker, sign `original_hash` and `new_hash` under the job's replica's signing key, commit the payload rewrite and the receipt together, then append the `gdpr.*` event through the append path.
- **Retention.** A clock and one sweep that deletes rows that are not `gdpr.*` and are older than a cutoff.
- **Key rotation.** An operator who changes the alias map and the retired list once every replica runs the previous one, and replicas that restart one at a time, in one rollout (the security guide) or in two (§10.2).
- **Verifiers.** The query verifier reads the rows, the receipts, and the receipts again; the window check reads the newest rows, then the receipts; the receipt scan is one statement. Each is also a function of the committed tables, which the properties evaluate in every state.
- **Adversary.** The statements each role's grants allow, bounded by `MaxTamper`; `README.md` lists them.

### Properties

| Property | Statement |
| :-- | :-- |
| P1 | Concurrent appends keep one linear chain (`LinearChain`, `NoFork`). |
| P2 | A rewrite, deletion, insertion, or reordering of a row is detected unless it is a redaction with a valid receipt or a stated limit (`TamperDetected`, `PlainRewriteDetected`, `TamperDetectedExceptPlainRewrite`); for a superuser, a row at or before a redacted row whose receipt is in place cannot be changed without detection (`AnchoredByReceipt`). |
| P3 | A redacted row whose content differs from its receipt's `new_hash` is detected (`RedactionBoundToNewHash`). |
| P4 | A receipt signed by a key outside the trusted set, or not signed, is refused (`ForgedReceiptRefused`). |
| P5 | Every receipt verifies on every replica across rotations (`ReceiptKeysTrusted`). |
| P6 | Without an adversary no verifier reports a break (`NoWindowFalseAlarm`, `NoScanFalseAlarm`, `NoQueryFalseAlarm`). |
| | No append that holds the lock is refused (`NoRefusedAppend`); no erasure job fails on a row another job redacted (`NoJobFailsOnRedactedRow`); every legitimate redaction rewrote a row the translator dead-lettered (`RedactedOnlyTranslatorDeadLetters`). |

### Stated limits

`README.md`, "Stated limits", states each in full.

- **L1.** A role that may `INSERT` appends a row that links to the newest row: the application role any event, the erasure role a `gdpr.*` event.
- **L2.** A role with `DELETE` removes the newest rows; after the next append they read as the benign `gap_suspected` that §11.7 **Authoritative total order** defines.
- **L3.** A role with `DELETE` removes the oldest rows, which the window check cannot tell from the retention sweep.
- **L4.** The holder of the erasure grants and the receipt signing key rewrites a row and signs a matching receipt; the receipt key is the authority §12.8 names.
- **L5.** A superuser rebuilds the chain after the newest redacted row whose receipt is in place; §11.7 **Superuser bypass mitigation** leaves its detection to the SIEM copy. The receipts pin every row before them (`AnchoredByReceipt` holds).
- **L6.** The operator keeps each retired receipt key in `audit.retiredReceiptKeyIds` for `audit.gdprRetentionDays`, as §12.8 states; a key left out makes its receipts read `broken` (`rotation_unlisted`).
- **L7.** The application role decides which rows are dead-lettered, so it can expose an ordinary row to the redaction (R9); §11.7 and §12.8 state it, as decision 6 settles, and the SIEM copy keeps the original.

### Step 0180.S3: the trigger's checks, the newest row, and the held sweep

Step 0180.S3 builds decisions 7, 9, 10, 12, and 13 together.

- **The trigger's `INSERT` checks (decisions 7, 9, and 12).** The `lenny_audit_immutability` trigger refuses an `INSERT` whose `prev_hash` differs from the tail's stored hash, whose `sequence_number` is not above every row the tenant holds, or whose `created_at` is more than the stated skew ahead of the database's `now()`. The skew is a documented setting, proposed as `audit.maxCreatedAtSkewSeconds`, default `300`, which covers the clock difference between a gateway replica and the database; deferred writes and buffered writes carry a `created_at` in the past and are not affected. No role the trigger guards can change the value it reads: the step's design settles how the value reaches the trigger, for example a settings row that only the migration role writes, as decision 7 left the filling of the stored hash to the step. A refused `INSERT` fails the append as an audit write failure, as a refused `prev_hash` does.
- **The newest row (decision 10).** The retention sweep and the forced drop never delete a tenant's newest row.
- **The held-rows gauge and its alert (decision 12).** After each sweep of a tenant, the sweep sets a gauge, proposed as `lenny_audit_retention_held_rows` with a `tenant_id` label, to the number of the tenant's rows that are not `gdpr.*`, are older than the cutoff, and remain, other than the tenant's newest row, which decision 10 keeps: rows the prefix rule holds after a younger row, rows held by a `created_at` within the skew, and rows the SIEM delivery guard holds. A tenant that has never held a row creates no series, and a tenant whose count returns to zero is set to zero once, as `lenny_audit_partition_drop_blocked` does. An alert, proposed as `AuditRetentionHeld` (warning), fires when the gauge stays above zero for longer than a threshold, proposed as the setting `audit.retentionHeldAlertAfter`, default `24h`; a hold by the SIEM delivery guard also fires `AuditPartitionDropBlocked`, which names its cause, and the runbook of the new alert tells the two apart. Leaving the newest row out keeps a tenant with no new event from firing the alert.
- **The gaps decision 13 leaves to this step.** The stored hash checks the content of a `gdpr.*` row before the start of the link checks (AUDIT-I9, AUDIT-I23), and the sequence check refuses an insertion before the start (AUDIT-I18, AUDIT-I23).

The names and defaults marked "proposed" are the records step's proposal; the build step confirms or changes them and lists its choice among the defaults of its digest.
- **Rows written before migration 0211, and the upgrade across it (decision 14).** Migration 0211 adds `row_hash` `NOT NULL` and refuses an `audit_log` that holds rows. The §10.5 rule that a column a migration adds is nullable or has a default exempts `audit_log.row_hash` of 0211 alone, in `TestPhase1ColumnsAreNullableOrDefaulted_spec_10_5_415` and `scripts/lint-migrations.sh`, and the upgrade across 0211 stops every gateway replica of the previous release. The down migration is one way once any row exists. A shared `lenny-e2e` Kind database that holds audit rows stops `tests/testinfra/kind/install.sh` at 0211 until it is reset; on 2026-11-29 the cluster had no Postgres, so the next install creates an empty database.
- **The threshold of `AuditRetentionHeld` (decision 17).** The rule fires after `for: 24h`; `monitoring.alertOverrides.AuditRetentionHeld.for` changes it, and no gateway setting is added.
- **No row ahead of the tenant's sequence (decision 18).** The trigger also refuses a `sequence_number` above the last value of the tenant's `audit_seq_` sequence, read with `pg_sequence_last_value` on the name `lenny_audit_sequence_name` derives as §10.2 does, and refuses when the sequence is missing or has handed out no value. Migration 0211 gives `lenny_erasure` `USAGE` on the sequences `lenny_ddl` creates and on the audit sequences that exist, so the erasure role's `gdpr.*` INSERT passes the read. The model gains `TriggerSeqUpper` and `NoRowAheadOfSequence`.
- **The margin of the held-rows gauge (decision 19).** `lenny_audit_retention_held_rows` counts only rows older than the cutoff by more than `audit.maxCreatedAtSkewSeconds`, read from the database, plus the store's advisory lock acquire budget (`LockConfig.AcquireBudget`, 20,168 ms under `DefaultLockConfig`).
- **The range of the skew (decision 15).** `audit.maxCreatedAtSkewSeconds` lies between 1 and 86,400 seconds; `lenny-migrate`, the chart's render, and the `CHECK` constraint `audit_integrity_settings_skew_range` refuse any other value.

### Step 0180.S4: the stored hash on the wire

Step 0180.S4 builds decision 16: `unmapped.lenny_chain.row_hash` in the OCSF wire format, carried by every path that builds an OCSF record from an audit row, and the raw-canonical output's `hash` field stated as the stored `row_hash`. Until it lands, the documentation scopes the external check against `row_hash` to a verifier that reads `audit_log`.

## Specification and non-specification changes

Step 0180.S1 changed no specification. The model and its runner are non-specification files under `tests/formal/auditchain/`. A confirmed counterexample becomes an open decision of this change and an issue under `issues/AUDIT/`. The fixes that decisions 3 to 10 settle land in steps 0180.S2 and 0180.S3, which edit these statements:

| Section | Statement | Decision | Step |
| :-- | :-- | :-- | :-- |
| §11.7 item 3, **Authoritative total order** | The verifiers check links from the first row that is not `gdpr.*`; a `gdpr.*` row before it is checked alone; the start carries the genesis sentinel only at the first sequence value. The sentence "A post-sweep non-1 genesis that links to the genesis sentinel is likewise not a break" stays true and is subsumed. | 3, 8 | S2 |
| §11.7, `chainIntegrity` enumeration | A verifier reads a tenant's rows and receipts in one snapshot. | 4 | S2 (built) |
| §11.7, **Dead-letter handling** (`ocsf_translation_state`) | The application role decides the dead-letter state; the SIEM copy keeps the original of a forwarded row. | 6, open O11 | S2 (built) |
| §12.3, **Startup chain-continuity check** | The window check starts its link checks at the first row that is not `gdpr.*` when its window reaches it, reading that row's sequence number in the statement that reads the window. | 3, 8 | S2 |
| §12.8 step 14 and **`RedactionReceipt` schema** | The verifier reads rows and receipts in one snapshot; the rotation in two rollouts; the application role's control of the dead-letter state. | 4, 5, 6 | S2 (built) |
| §16.4, **Audit retention deletes a prefix of the chain** (new) | The sweep, and the force-drop path, delete a row older than the cutoff only below the first row that is not `gdpr.*` and that they keep; a future-dated or SIEM-held row holds the rows after it. | 8 | S2 |
| §16.4, **Audit retention deletes a prefix of the chain** | The sweep never deletes a tenant's newest row. The sentence "A row whose `created_at` lies in the future holds every row after it until that time passes" changes to a row within the stated skew; the sweep publishes the held-rows gauge. | 10, 12 | S3 |
| §11.7 item 3, **Concurrency control for `prev_hash`** | The trigger refuses an `INSERT` whose `prev_hash` differs from the tail's stored hash, one whose `sequence_number` is not above every row the tenant holds, and one whose `created_at` is more than the stated skew ahead of `now()`. | 7, 9, 12 | S3 |
| §11.7 item 3, **Authoritative total order** | "`created_at` ... may be non-monotonic under NTP correction or database clock jumps" gains the bound the trigger sets ahead of `now()`. | 12 | S3 |
| §16.1, the audit metrics | The held-rows gauge. | 12 | S3 |
| §16.5, the alerting rules | The held-rows alert, its threshold, and its relation to `AuditPartitionDropBlocked`. | 12 | S3 |
| §12.8, **GDPR erasure receipt retention** | `gdpr.*` rows after a held row stay past `audit.gdprRetentionDays`, bounded by the skew for a future `created_at`. | 12 | S3 |
| §11.7 item 3 and §12.8 | The stored hash of each row, the verifiers' comparison with it, and the external verification. | 7 | S3 |
| §11.7 item 3, **Concurrency control for `prev_hash`** | The trigger refuses a `sequence_number` above the last value of the tenant's sequence, and an INSERT whose sequence is missing or unused. | 18 | S3 |
| §16.4, **Rows the audit GC holds**; §16.1; §16.5 | The gauge's margin; `AuditRetentionHeld`'s duration changed through the chart's per-rule override. | 17, 19 | S3 |
| §10.5, **Nullable columns during coexistence** | `audit_log.row_hash` of migration 0211 is exempt, and the upgrade across 0211 stops every replica of the previous release. | 14 | S3 |
| §11.7 item 3, **Concurrency control for `prev_hash`** and **Stored row hash** | Migration 0211 refuses an `audit_log` that holds rows; the skew lies between 1 and 86,400 seconds. | 14, 15 | S3 |
| §11.7, the OCSF wire format table and **Hash chain preservation across OCSF translation**; §25.9, the raw-canonical output | `unmapped.lenny_chain.row_hash`, and the raw-canonical `hash` field as the stored `row_hash`. | 16 | S4 |

## Documentation

The `formal/` entry of `tests/README.md` names the new model, and `tests/formal/auditchain/README.md` describes it.

Step 0180.S2 edits:

- `docs/operator-guide/security.md`, "Redaction Receipt Signing Key": the rotation in two rollouts (decision 5), the key set an external verifier reads between them, and the application role's control of the dead-letter state (decision 6).
- `docs/runbooks/audit-redaction-receipt-missing.md`: the alert during a rotation in one rollout.
- `docs/operator-guide/audit-ocsf.md`: the one-snapshot read of decision 4, which an external verifier that reads the tables itself follows, and where a verifier starts its link checks after a sweep (decisions 3 and 8), which an external verifier follows too.
- `docs/reference/configuration.md`, `audit.retentionPreset` and `audit.retentionDays`: the sweep deletes a prefix, and a future-dated or SIEM-held row holds the rows after it (decision 8).
- `docs/operator-guide/lenny-ctl.md` and `docs/operator-guide/troubleshooting.md`, where they describe the forced partition drop: it keeps a row past its retention after a younger row (decision 8).
- `docs/runbooks/audit-chain-gap.md`: a row after a sweep reads as the start of the checked chain rather than as a break.

Step 0180.S3 edits:

- `docs/operator-guide/security.md` and the external verification procedure in `docs/operator-guide/audit-ocsf.md`: the stored hash and the trigger's checks, the bound on `created_at` among them (decisions 7, 9, and 12).
- `docs/reference/configuration.md`: the skew setting and the alert threshold, with their defaults, and the `audit.retentionPreset` entry, for the newest row the sweep keeps and the bound on a future `created_at` (decisions 10 and 12).
- `docs/reference/metrics.md` and `docs/alerting/rules.yaml`: the held-rows gauge and its alert (decision 12).
- A runbook for the held-rows alert under `docs/runbooks/`, which tells a hold by the prefix rule, a future `created_at`, and the SIEM delivery guard apart, and `docs/operator-guide/troubleshooting.md` and `docs/operator-guide/lenny-ctl.md` where they describe the forced drop (decisions 10 and 12).
- `docs/runbooks/audit-chain-gap.md`: an `INSERT` refused by the trigger (decisions 7, 9, and 12).
- The configuration reference and the runbook of `AuditRetentionHeld`: `monitoring.alertOverrides.AuditRetentionHeld.for` (decision 17) and the gauge's margin, which a larger skew widens (decision 19); the security guide and `docs/runbooks/audit-chain-gap.md`: the sequence upper bound and its refusals (decision 18).
- `docs/operator-guide/upgrades.md`: the stop-the-world upgrade across migration 0211 and its one-way rollback (decision 14); `tests/testinfra/README.md`, "Shared Kind cluster database": `kind/install.sh` stops at 0211 on a database holding audit rows (decision 14); the range of `audit.maxCreatedAtSkewSeconds` in the configuration reference and the security guide (decision 15).

Step 0180.S4 edits `docs/operator-guide/audit-ocsf.md`, the external verification procedure, and the wire-format description, which read `row_hash` from the OCSF stream and the raw-canonical output (decision 16).

The generated catalogues `spec/catalogs/metrics.md`, `alerts.md`, and `settings.md` stay empty until the audit pages move to definition blocks; the gauge, the alert, and the settings are stated in §16.1, §16.5, and the configuration reference until then.

## Tests

The model's checks are the design tests, and their results are recorded in this file per configuration, as 0169 records its results. Step 0180.S2 adds unit and component tests of the start of the link checks after a sweep (a kept `gdpr.*` row leaves the window check and the query verifier passing; the oldest remaining row reads intact; a row before the start is checked alone), of the sweep that deletes a prefix (a row older than the cutoff after a younger kept row stays; a sweep over `created_at` out of order leaves no hole after the first kept row), and of the one-snapshot read (a redaction committed during the read reads whole). Step 0180.S3 adds the tests its entry in `steps.md` lists: among them, for decision 12, an `INSERT` beyond the skew is refused and one within it is not (component, against the trigger), the gauge counts the rows past the cutoff the sweep keeps and creates no series for a tenant that never held one (unit and component), and the alert rule fires on a gauge above zero past its threshold (unit, the rules package; docs tier, its runbook). The model gains the checks its entry lists. For decision 14, `TestTheRowHashExemptionCoversOneColumnOfOneMigration` pins that the exemption covers one column of one migration, and `TestTheRowHashMigrationAddsTheStoredHashAndTheInsertChecks` the migration and its rollback; for decision 15, unit tests of `lenny-migrate` and `SetAuditMaxCreatedAtSkew`, a chart test, and the component test of the trigger's bound check 1, 86,400, and 86,401. For decision 18, component tests refuse a row at one above the sequence's last value and at the largest bigint, admit one at exactly the last value after an extra `nextval` with the next append still admitted, refuse a missing and an unused sequence, compare `lenny_audit_sequence_name` with `seqname.AuditSequenceName` for an ordinary tenant and the platform tenant, and draw and insert as `lenny_erasure`; for decision 19, a unit test of `AcquireBudget` and a component test at the margin's boundary. Step 0180.S4 adds unit and contract tests that an OCSF record carries the row's `row_hash` on every path, and a test of the raw-canonical `hash` field (decision 16).

## Model results

Step 0180.S1 ran every configuration of `tests/formal/auditchain/` on 2026-11-27 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`), 2 workers per run, in the `eclipse-temurin:21-jdk` container the runner starts, with `-deadlock`. Every run finished. TLC stops at the first violation, so each run that found one was repeated with the invariants it had not violated, and the violated invariants were run alone to obtain each counterexample. The distinct states are those of the run that explored the whole state space; a run that stops at a violation explores part of it.

### Bounds

At most 5 sequence numbers and 3 initial rows; 2 appending replicas with batches of 2 rows (`appends`), otherwise 1; 2 erasure jobs; 1 failed transaction (`appends`); 1 retention sweep over a clock of 2 values; 2 tamper actions per behavior, 3 in `erasure_three` and `dba`; 2 replicas and 2 rotations (4 operator steps in two rollouts each) in the rotation configurations; the window check reads every row.

### Runs

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `appends` | 4,038 | 3 s | None |
| `bypass` | (stops at 67) | 3 s | `LinearChain`, `NoFork` (R1) |
| `bypass_trigger` | 53 | 3 s | None |
| `redaction` | 136,472 | 6 s | `NoQueryFalseAlarm` (R5), `NoJobFailsOnRedactedRow` (R10) |
| `redaction_main` | 135,226 | 5 s | `LinearChain` (R2), `NoWindowFalseAlarm` (R3), `NoQueryFalseAlarm` (R5), `NoJobFailsOnRedactedRow` (R10) |
| `redaction_naive_trigger` | 81 | 1 s | `NoRefusedAppend` (R11) |
| `redaction_trigger` | 90 | 1 s | None |
| `retention` | 961 | 1 s | `NoWindowFalseAlarm` (R7), `NoQueryFalseAlarm` (R8) |
| `retention_nogdpr` | 961 | 1 s | `NoQueryFalseAlarm` (R8) |
| `app` | 82,812 | 5 s | `RedactedOnlyTranslatorDeadLetters` (R9) |
| `erasure` | 11,632 | 2 s | `TamperDetected`, `PlainRewriteDetected` (R4) |
| `erasure_three` | 246,715 | 7 s | None |
| `erasure_guard` | 7,194 | 2 s | None |
| `signer` | 7,194 | 1 s | None |
| `dba` | 41,878 | 2 s | None |
| `rotation_onerollout` | 20,705 | 2 s | `ReceiptKeysTrusted`, `NoScanFalseAlarm`, `NoQueryFalseAlarm` (R6) |
| `rotation_verifyfirst` | 33,881 | 3 s | None |
| `rotation_unlisted` | 33,881 | 2 s | `ReceiptKeysTrusted`, `NoScanFalseAlarm`, `NoQueryFalseAlarm` (L6) |

### Results by property

| Property | Result |
| :-- | :-- |
| P1 Linear chain | Holds for every append path that takes the advisory lock (`appends`, `redaction`). A writer that skips the lock forks the chain while the trigger checks no `prev_hash` (R1); with the check §11.7 states, taken under the lock and comparing with the receipt-aware link, it holds (`bypass_trigger`). Under `Main` an append after a redacted newest row breaks the link (R2). |
| P2 Tampering detected | Holds for the application role except a linked append (L1, `app`), for the superuser as `AnchoredByReceipt` (`dba`), and for the signer except receipted rewrites (L4, `signer`, under the guard of O3). Violated for the erasure role by a rewrite of the newest row (R4); with that rewrite also accepted it holds with two and three tamper actions (`erasure`, `erasure_three`), and under the trigger guard of O3 (a) it holds (`erasure_guard`). |
| P3 Bound to `new_hash` | Holds in every adversary configuration. |
| P4 Untrusted key refused | Holds in every adversary configuration. |
| P5 Receipts verify across rotations | Holds with the two-rollout order of §10.2 (`rotation_verifyfirst`). Violated during a one-rollout rotation (R6) and when the operator does not list a retired key (L6). |
| P6 No false alarm | The receipt scan holds without rotation. The window check holds under `S3` without retention; it fails under `Main` at a redacted row (R3) and after a sweep that keeps a `gdpr.*` row (R7). The query verifier fails when a redaction overlaps a query (R5) and after any sweep (R8). |

### Counterexamples

Each was checked against the specification and the code before it was recorded. Two violations of the first runs were modelling errors and were fixed in the model: a row deleted and replaced at the same sequence number by a linked `gdpr.*` insert was classified as a rewrite rather than as limits L2 and L1, and a valid receipt the signer wrote for a row it inserted was classified as an unrelated receipt change rather than as limit L4.

- **R1. A writer that skips the lock forks the chain (P1, AUDIT-I8, `bypass`).** The writer that takes the lock reads row 1 as the tail and holds its row 2 uncommitted; the writer without the lock reads row 1 as well; both commit, and rows 2 and 3 carry the same `prev_hash`. The verifiers report the fork, but the trigger that §11.7 says refuses it does not exist. AUDIT-I8 is filed on the unmerged branch of 0177.S3, so this record carries the trace rather than the issue file. `redaction_naive_trigger` shows the resolution AUDIT-I8 names: a check against the tail's recomputed hash refuses a legitimate append (R11), and the receipt-aware check does not (`redaction_trigger`).
- **R2. An append after a redacted newest row does not link (P1, AUDIT-I6, `redaction_main`).** Under `Main`, an erasure job redacts row 2, the newest row, and a replica's append links row 3 to row 2's post-redaction hash. Step 0177.S3 fixes it; the `S3` variant holds. AUDIT-I6 gains the trace.
- **R3. The window check without receipts (P6, `redaction_main`).** Under `Main`, `verifyChainWindow` does not apply receipts, so the row after a redacted row reads broken in every periodic check. The review of 0177.S3 found it, and commit `64d3b6dfc` on that branch fixes it; the `S3` variant holds.
- **R4. The erasure role rewrites the newest row (P2, AUDIT-I9, `erasure`).** From rows 1 to 3 with row 2 redacted, the role rewrites row 3's payload to other content without the marker. No successor pins row 3's earlier hash, the receipt scan reads only marked or receipted rows, and the next append links to the rewritten row. Open decision O3.
- **R5. A redaction during an audit query (P6, AUDIT-I12, `redaction`).** The query reads the rows, an erasure job commits its redaction of row 2, and the query reads the receipts: row 2 is read without the marker and has a receipt, which reads `broken`. Open decision O5.
- **R6. A one-rollout receipt key rotation (P5, AUDIT-I13, `rotation_onerollout`).** Replica 2 restarts on `platform:audit-signing` = K2, an erasure job on replica 2 signs under K2, and replica 1, still trusting K1 only, counts the row in its receipt scan. Open decision O6.
- **R7. Retained `gdpr.*` rows after a sweep (P6, AUDIT-I10, `retention`).** Rows 1 and 3 are ordinary, row 2 is a `gdpr.*` row, and a replica appends row 4; the sweep deletes rows 1 and 3. Row 4 links to the deleted row 3, so the window check reports the chain broken, which fires `AuditChainGap` and, under `audit.hardFailOnDrift`, shuts the gateway down. Open decision O4.
- **R8. The first row after a sweep (P6, AUDIT-I11, `retention`, `retention_nogdpr`).** The sweep deletes rows 1 to 3 and keeps row 4; the query verifier requires row 4 to carry the genesis sentinel and reports it `broken`. Open decision O4.
- **R9. The application role marks a row dead-lettered (AUDIT-I14, `app`).** The role sets row 1, which the translator did not dead-letter, to `dead_lettered`, and an erasure job redacts it with a valid receipt. Open decision O7.
- **R10. Two erasures of one row (AUDIT-I7, `redaction`).** Both jobs select row 2; the first commits; the second fails on the receipt uniqueness. The chain stays intact. AUDIT-I7 gains the trace.
- **R11. A trigger that compares with the recomputed tail hash (AUDIT-I8, `redaction_naive_trigger`).** A replica reads row 2 as the tail under the lock; an erasure job, which takes no advisory lock, redacts row 2; the replica's `INSERT` carries row 2's pre-redaction hash, which the check against the recomputed hash refuses. This is the trap AUDIT-I8's evidence names; the resolution it suggests, the receipt-aware link, holds.

### Found by reading

Two defects found while mapping the model to the code are outside what the model checks, and are filed: AUDIT-I15 (the verifiers hash `payload`, and `payload_canonical_json`, which §11.7 names as the hash input, is read nowhere) and AUDIT-I16 (the first row links to a fixed all-zero sentinel rather than to the per-tenant genesis hash of §11.7).

### Step 0180.S2

Step 0180.S2 updated the model to decisions 3 and 4 and to the trigger of decision 7 on 2026-11-28, and ran it with TLC `v1.7.4` on the host's Java 21, 8 workers and a 12 GB heap per run, under the workstation lock, with `-deadlock`. The model gained these constants, which every configuration sets: `ChainStart` (where the verifiers start their link checks: `first`, as built; `cutoff`, the oldest row whose `created_at` the retention window holds; `ordinary`, the first row that is not `gdpr.*`), `SweepPrefix` (the sweep deletes only below the first ordinary row it keeps), `TsJitter` (an appended row's `created_at` may lag the clock by one step), `VerifierLag` (the verifiers' cutoff lags the clock), `QuerySnapshot` (decision 4), `TriggerSeqCheck` (the trigger also refuses a sequence number not above the tail's), and `SweepGuard` (the sweep takes the advisory lock, or keeps the newest row). An adversary that inserts a row now chooses its `created_at`; the window check reads the start in the statement that reads its rows; a row before the start is checked alone; `AnchoredByReceipt` reads the rows from the start; and a row the adversary appended linked to the tail stays limit L1 after a sweep isolates it. The step added the configurations `retention_lag`, `retention_jitter`, and `retention_erasure`, and `run.sh` takes `Constant=value` arguments that replace a constant of a configuration. The existing configurations set `ChainStart = "cutoff"` and `QuerySnapshot = TRUE`, except `redaction_main`, which keeps the code before step 0177.S3.

Every run finished in under 5 seconds. Each row names the configuration, the constants the run replaced, the invariants it left out because a known counterexample breaks them, the distinct states, and the verdict; a run that stops at a violation explores part of the state space.

| Configuration | Replaced | Left out | Distinct states | Violated |
| :-- | :-- | :-- | --: | :-- |
| `appends` | | | 2,959 | None |
| `bypass_trigger` | | | 53 | None |
| `redaction_trigger` | | | 90 | None |
| `redaction_naive_trigger` | | `NoRefusedAppend` (R11) | 81 | None |
| `redaction` | | `NoJobFailsOnRedactedRow` (R10) | 61,187 | None (decision 4: R5 holds) |
| `retention` | | | 1,303 | None |
| `retention_nogdpr` | | | 1,303 | None |
| `retention_lag` | | | (stops at 357) | `NoWindowFalseAlarm` (R12) |
| `retention_jitter` | | | (stops at 53,449) | `NoWindowFalseAlarm` (R13) |
| `retention_erasure` | | | (stops at 92) | `TamperDetected` (R14) |
| `retention_erasure` | `insertBeforeStart` accepted | `TamperDetected`, `PlainRewriteDetected` | 102,895 | None |
| `retention_erasure` | `Adversary = "app"` | | (stops at 152) | `TamperDetected` (R14) |
| `app` | | `RedactedOnlyTranslatorDeadLetters` (R9) | 92,768 | None |
| `erasure` | | `TamperDetected`, `PlainRewriteDetected` (R4) | 12,122 | None |
| `erasure_three` | | | 267,251 | None |
| `erasure_guard` | | | 7,654 | None |
| `signer` | | | 7,654 | None |
| `dba` | | | 42,488 | None |
| `rotation_verifyfirst` | | | 33,881 | None (decision 5) |
| `retention_lag` | `ordinary` | | 687 | None |
| `retention_jitter` | `ordinary` | | (stops at 38,507) | `NoWindowFalseAlarm` (R13) |
| `erasure` | `ordinary` | as `erasure` | (stops at 4,046) | `TamperDetectedExceptPlainRewrite` (R15) |
| `dba` | `ordinary` | | 42,488 | None |
| `retention` | `ordinary`, prefix | | 943 | None |
| `retention_nogdpr` | `ordinary`, prefix | | 943 | None |
| `retention_lag` | `ordinary`, prefix | | 687 | None |
| `retention_jitter` | `ordinary`, prefix | | 105,787 | None |
| `retention_erasure` | `ordinary`, prefix | as `erasure` | (stops at 268) | `TamperDetectedExceptPlainRewrite` (R15) |
| `redaction` | `ordinary`, prefix | as `redaction` | 61,187 | None |
| `dba` | `ordinary`, prefix | | 42,488 | None |
| `erasure` | `ordinary`, prefix | as `erasure` | (stops at 4,382) | `TamperDetectedExceptPlainRewrite` (R15) |
| `retention_erasure` | `ordinary`, prefix, trigger | as `erasure` | 28,444 | None |
| `retention_erasure` | `Adversary = "app"`, `ordinary`, prefix, trigger | | 11,256 | None |
| `erasure` | `ordinary`, prefix, trigger | as `erasure` | 3,853 | None |
| `erasure_three` | `ordinary`, prefix, trigger | | 49,789 | None |
| `erasure_guard` | `ordinary`, prefix, trigger | | 1,804 | None |
| `signer` | `ordinary`, prefix, trigger | | 1,804 | None |
| `app` | `ordinary`, prefix, trigger | as `app` | 9,377 | None |
| `retention` | `ordinary`, prefix, trigger | | (stops at 419) | `NoRefusedAppend` (R16) |
| `retention_jitter` | `ordinary`, prefix, trigger | | (stops at 595) | `NoRefusedAppend` (R16) |
| `retention` | `ordinary`, prefix, trigger, sweep lock | | 677 | None |
| `retention_jitter` | `ordinary`, prefix, trigger, sweep lock | | 76,510 | None |
| `retention` | `ordinary`, prefix, trigger, newest row kept | | 775 | None |
| `retention_jitter` | `ordinary`, prefix, trigger, newest row kept | | 69,122 | None |
| `retention_erasure` | `ordinary`, prefix, trigger, newest row kept | as `erasure` | 24,175 | None |
| `redaction` | `ordinary`, prefix, trigger | as `redaction` | 61,187 | None |
| `appends` | trigger | | 2,959 | None |
| `bypass_trigger` | `TriggerSeqCheck` | | 53 | None |
| `redaction_trigger` | `TriggerSeqCheck` | | 90 | None |
| `retention_erasure` | trigger | as `erasure` | 28,444 | None |

"Prefix" is `SweepPrefix = TRUE`; "trigger" is `TriggerMode = "receiptAware"` with `TriggerSeqCheck = TRUE`; "sweep lock" and "newest row kept" are `SweepGuard = "lock"` and `"keepTail"`. A run of `retention` or `retention_jitter` with the trigger checks `NoRefusedAppend` beside the configuration's invariants. The retention configurations check `NoWindowFalseAlarm`, `NoScanFalseAlarm`, and `NoQueryFalseAlarm`; the adversary configurations check `TamperDetectedExceptPlainRewrite` or `TamperDetected`, `ForgedReceiptRefused`, `RedactionBoundToNewHash`, and, for `dba`, `AnchoredByReceipt`.

Decisions 4 and 5 hold: the audit query that reads rows and receipts in one snapshot reports no false alarm during a redaction, and the rotation in two rollouts keeps every receipt trusted. Decision 3 read with a clock (`cutoff`) holds for `retention` and `retention_nogdpr` and fails R12 and R13, and every start decision 3 allows fails R14 or R15. Open decisions O8, O9, and O10 in `decisions.md` take them to the owner.

- **R12. The verifiers' cutoff behind the sweep's (P6, AUDIT-I17, `retention_lag`).** A replica's append of row 4 commits after the sweep deleted rows 1 and 3, and the window check, whose cutoff lags the sweep's, reads the kept `gdpr.*` row 2 as the start and row 4, which links to the deleted row 3, as broken.
- **R13. A `created_at` out of order (P6, AUDIT-I17, `retention_jitter`).** Row 2 carries `created_at` 1 and row 3 carries 0; the sweep at cutoff 1 deletes rows 1 and 3, and row 4, which links to row 3, reads broken, with no `gdpr.*` row in the chain.
- **R14. An insertion on a chain older than the cutoff (P2, AUDIT-I18, `retention_erasure`).** Every row is older than the cutoff, so none is in the window; the erasure role appends a `gdpr.*` row with an old `created_at` and the genesis `prev_hash`, which is checked alone. The application role does the same with an ordinary row.
- **R15. An insertion before the first ordinary row (P2, AUDIT-I18, `erasure` and `retention_erasure` with `ordinary`).** The erasure role deletes row 1 and inserts a `gdpr.*` row at sequence number 1, or, after a sweep, inserts one at a sequence number the sweep freed; the start is the first ordinary row, so the inserted row is checked alone.
- **R16. A sweep during an append with the trigger's check (AUDIT-I19, `retention` with the trigger).** A replica reads row 3 as the tail under the lock, the sweep deletes rows 1 and 3, and the trigger compares the `INSERT`'s `prev_hash` with row 2 and refuses the append.

#### The decided design (decisions 8 to 10)

After the owner settled O8 to O10 on 2026-11-28, every configuration but `redaction_main` was set to `ChainStart = "ordinary"` and `SweepPrefix = TRUE`, and the configurations that model step 0180.S3 (`bypass_trigger`, `redaction_trigger`, and the new `retention_trigger` and `retention_erasure_trigger`) to `TriggerSeqCheck = TRUE` and `SweepGuard = "keepTail"`. The sweep now removes from the ghost tables the rows it deletes from the table, because every such row is older than the cutoff and keeps the event type and `created_at` a legitimate process wrote; the first run of `retention_erasure_trigger` with the application role reported, as a deletion, row 3 that the ghost's own sweep kept as its newest row after the adversary's linked append became the table's newest row. The step reran these configurations on 2026-11-29 with TLC `v1.7.4`, 8 workers and a 12 GB heap, one at a time under the workstation lock, each under 5 seconds; every run below holds. The runs that leave out an invariant leave out one a known counterexample breaks until step 0180.S3: `TamperDetected` and `PlainRewriteDetected` (R4, the stored hash of decision 7) and the insertion before the start (R15, the sequence check of decision 9), which the runs marked "`insertBeforeStart` accepted" accept as the limit the sequence check closes.

| Configuration | Replaced | Left out | Distinct states |
| :-- | :-- | :-- | --: |
| `appends` | | | 2,959 |
| `bypass_trigger` | | | 53 |
| `redaction` | | `NoJobFailsOnRedactedRow` (R10) | 61,187 |
| `redaction_naive_trigger` | | `NoRefusedAppend` (R11) | 81 |
| `redaction_trigger` | | | 90 |
| `retention` | | | 943 |
| `retention_nogdpr` | | | 943 |
| `retention_lag` | | | 687 |
| `retention_jitter` | | | 105,787 |
| `retention_trigger` | | | 69,122 |
| `retention_erasure` | | `TamperDetected`, `PlainRewriteDetected`, `TamperDetectedExceptPlainRewrite` | 105,420 |
| `retention_erasure` | `insertBeforeStart` accepted | `TamperDetected`, `PlainRewriteDetected` | 105,420 |
| `retention_erasure_trigger` | | `TamperDetected`, `PlainRewriteDetected` | 24,493 |
| `retention_erasure_trigger` | `Adversary = "app"` | | 6,308 |
| `app` | | `RedactedOnlyTranslatorDeadLetters` (R9) | 92,768 |
| `erasure` | | `TamperDetected`, `PlainRewriteDetected`, `TamperDetectedExceptPlainRewrite` | 12,122 |
| `erasure` | `insertBeforeStart` accepted | `TamperDetected`, `PlainRewriteDetected` | 12,122 |
| `erasure_three` | `insertBeforeStart` accepted | | 267,251 |
| `erasure_guard` | `insertBeforeStart` accepted | `TamperDetected`, `PlainRewriteDetected` | 7,654 |
| `signer` | `insertBeforeStart` accepted | `TamperDetected`, `PlainRewriteDetected` | 7,654 |
| `dba` | | | 42,488 |
| `rotation_verifyfirst` | | | 33,881 |
| `erasure` | trigger, newest row kept | `TamperDetected`, `PlainRewriteDetected` | 3,853 |
| `erasure_three` | trigger, newest row kept | | 49,789 |
| `erasure_guard` | trigger, newest row kept | | 1,804 |
| `signer` | trigger, newest row kept | | 1,804 |
| `app` | trigger, newest row kept | `RedactedOnlyTranslatorDeadLetters` (R9) | 9,377 |

"Trigger" is `TriggerMode = "receiptAware"` with `TriggerSeqCheck = TRUE`; "newest row kept" is `SweepGuard = "keepTail"`. The rows of `retention_erasure` and `retention_erasure_trigger` are the reruns after the ghost change; the other configurations have no adversary and a sweep together, so the change does not touch them.

### Step 0180.S3

Step 0180.S3 extended the model on 2026-11-29, before it wrote the code, with the stored hash of decision 7 and the bound on `created_at` of decision 12 (a). The model gained these constants, which every configuration sets: `StoredHash` (each row carries the `row_hash` its INSERT wrote, which a payload rewrite leaves unchanged; rows link through it, the append path reads no receipt, the query verifier, the window check, and the receipt scan compare each row's hash with it, and a superuser rewrites it with `ASetHash`), `TriggerTsCheck` and `Skew` (the trigger refuses a `created_at` more than `Skew` clock steps ahead of the clock at the INSERT), `AdvAhead` (an adversary's INSERT may set `created_at` that far ahead), and `WriterAhead` (a replica's clock, and its `created_at`, may run that far ahead of the database's). Each row records the clock at its INSERT, which the new property `SweepHeldWithinSkew` reads: a row older than a cutoff that the sweep keeps, other than the newest row, has a holder inserted no earlier than the cutoff less the skew. The window check of the model compares only a row whose content differs from its `row_hash`, or that carries the marker, with a receipt, as the code does; a receipt of an unmarked row whose content matches is the receipt scan's check. The configurations of step 0180.S3 (`bypass_trigger`, `redaction_trigger`, `retention_trigger`, and `retention_erasure_trigger`) set `StoredHash`, `TriggerTsCheck`, and `Skew = 1`, `retention_trigger` also `WriterAhead = 1` and `SweepHeldWithinSkew`, and the step added `erasure_stored` and `retention_future`. Every other configuration sets the new constants to their defaults (`FALSE` and 0).

The runs used TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21, 8 workers and a 12 GB heap per run, one at a time under the workstation lock, with `-deadlock`; each finished in under 10 seconds. "S3 design" replaces `TriggerMode = "receiptAware"`, `TriggerSeqCheck = TRUE`, `SweepGuard = "keepTail"`, `StoredHash = TRUE`, `TriggerTsCheck = TRUE`, and `Skew = 1`.

| Configuration | Replaced | Left out | Distinct states | Violated |
| :-- | :-- | :-- | --: | :-- |
| `appends` | | | 2,959 | None |
| `redaction` | | `NoJobFailsOnRedactedRow` (R10) | 61,187 | None |
| `redaction_naive_trigger` | | `NoRefusedAppend` (R11) | 81 | None |
| `retention` | | | 943 | None |
| `retention_nogdpr` | | | 943 | None |
| `retention_lag` | | | 687 | None |
| `retention_jitter` | | | 105,787 | None |
| `retention_erasure` | | `TamperDetected`, `PlainRewriteDetected`, `TamperDetectedExceptPlainRewrite` | 105,420 | None |
| `app` | | `RedactedOnlyTranslatorDeadLetters` (R9) | 92,768 | None |
| `erasure` | | `TamperDetected`, `PlainRewriteDetected`, `TamperDetectedExceptPlainRewrite` | 12,122 | None |
| `dba` | | | 42,488 | None |
| `rotation_verifyfirst` | | | 33,881 | None |
| `bypass_trigger` | | | 53 | None |
| `redaction_trigger` | | | 90 | None |
| `retention_trigger` | | | 433,233 | None |
| `retention_erasure_trigger` | | | 47,482 | None (R4, R15) |
| `retention_erasure_trigger` | `Adversary = "app"` | | 25,710 | None |
| `erasure_stored` | | | 5,558 | None (R4) |
| `retention_future` | | | 158,524 | None |
| `retention_future` | `TriggerTsCheck = FALSE` | only `SweepHeldWithinSkew` | (stops at 237,289) | `SweepHeldWithinSkew` (R17) |
| `retention_future` | `Adversary = "dba"` | only `SweepHeldWithinSkew` | (stops at 573,603) | `SweepHeldWithinSkew` (limit L5) |
| `retention_trigger` | `WriterAhead = 2` | only `NoRefusedAppend` | (stops at 200) | `NoRefusedAppend` (limit L8) |
| `erasure` | `StoredHash = TRUE` | only `PlainRewriteDetected` | 28,668 | None (R4) |
| `erasure_three` | S3 design | | 85,228 | None |
| `erasure_guard` | S3 design | | 2,928 | None |
| `signer` | S3 design | | 2,928 | None |
| `app` | S3 design | `RedactedOnlyTranslatorDeadLetters` (R9) | 21,508 | None |
| `dba` | S3 design | | 169,612 | None |
| `redaction` | S3 design | `NoJobFailsOnRedactedRow` (R10) | 61,187 | None |
| `appends` | S3 design | | 2,959 | None |
| `retention` | S3 design | | 775 | None |
| `retention_lag` | S3 design | | 563 | None |
| `rotation_verifyfirst` | `StoredHash = TRUE` | | 33,881 | None |

The first twelve rows set the new constants to their defaults and reach the distinct states of the runs of step 0180.S2, so the edit leaves the earlier design unchanged. A first run of `retention_future` with two appends and five sequence numbers less (48,172 distinct states) held, and so did its runs without the bound (79,244) and with a superuser (180,299), because the replica's appends ran out before a row followed the held row; the configuration was widened to three appends and five sequence numbers, and the rows above are the runs after the change. No run of the decided design found a counterexample, so the step raised no open decision from the model.

- **R17. A future `created_at` holds the sweep (P6, AUDIT-I22, `retention_future` without the bound).** The application role inserts row 2 at clock 0 with `created_at` 2, a replica appends rows 3 and 4 at clock 1 with `created_at` 1, and at clock 2 a sweep at cutoff 2 keeps row 3 after row 2, which the database admitted two steps earlier, more than the skew of one step. The trigger's bound of decision 12 refuses the INSERT of row 2.
- **L8. The skew covers the replica clocks (`retention_trigger` with `WriterAhead = 2`).** A replica whose clock runs further ahead of the database's than the skew has its append refused. §11.7 states that the skew covers that difference, and the operator keeps the clocks within it.

#### Decision 18: the sequence upper bound

After the owner settled O16 as decision 18 on 2026-11-29, the model gained the constant `TriggerSeqUpper` (the trigger also refuses a sequence number above `nseq - 1`, the last value the tenant's sequence has handed out) and the invariant `NoRowAheadOfSequence`. With `TriggerSeqUpper` the adversary may draw `nextval` in its own statement and insert at the value it drew, because `lenny_app` and `lenny_erasure` hold `USAGE` on the sequence; without it, the adversary's choices are those of the runs above. The configurations of step 0180.S3 set `TriggerSeqUpper = TRUE`, and `retention_erasure_trigger`, `erasure_stored`, and `retention_future` check `NoRowAheadOfSequence`. The runs used TLC `v1.7.4` on the host's Java 21, 8 workers and a 12 GB heap, one at a time under the workstation lock, each under 6 seconds. "S3 design" now also replaces `TriggerSeqUpper = TRUE`.

| Configuration | Replaced | Left out | Distinct states | Violated |
| :-- | :-- | :-- | --: | :-- |
| `erasure` | | `TamperDetected`, `PlainRewriteDetected`, `TamperDetectedExceptPlainRewrite` | 12,122 | None |
| `app` | | `RedactedOnlyTranslatorDeadLetters` (R9) | 92,768 | None |
| `dba` | | | 42,488 | None |
| `bypass_trigger` | | | 53 | None |
| `redaction_trigger` | | | 90 | None |
| `retention_trigger` | | | 433,233 | None |
| `retention_erasure_trigger` | | | 43,884 | None |
| `retention_erasure_trigger` | `Adversary = "app"` | | 29,590 | None |
| `erasure_stored` | | | 5,033 | None |
| `retention_future` | | | 126,269 | None |
| `retention_erasure_trigger` | `Adversary = "app"`, `TriggerSeqUpper = FALSE` | only `NoRowAheadOfSequence` | (stops at 20) | `NoRowAheadOfSequence` (R18) |
| `retention_erasure_trigger` | `Adversary = "dba"` | only `NoRowAheadOfSequence` | (stops at 21) | `NoRowAheadOfSequence` (limit L5) |
| `erasure_three` | S3 design | | 79,271 | None |
| `erasure_guard` | S3 design | | 2,655 | None |
| `signer` | S3 design | | 2,655 | None |
| `app` | S3 design | `RedactedOnlyTranslatorDeadLetters` (R9) | 23,448 | None |
| `dba` | S3 design | | 308,582 | None |
| `redaction` | S3 design | `NoJobFailsOnRedactedRow` (R10) | 61,187 | None |
| `appends` | S3 design | | 2,959 | None |
| `retention` | S3 design | | 775 | None |
| `retention_lag` | S3 design | | 563 | None |

The first three rows leave `TriggerSeqUpper` off and reach the distinct states of the earlier runs. No run of the decided design found a counterexample.

- **R18. A row ahead of the sequence (AUDIT-I22's companion, the step's security review F2 (a), `retention_erasure_trigger` with the application role and without the bound).** The application role inserts a row linked to the tail at a sequence number the sequence has not handed out; every later `nextval` lies below it, and the trigger's check of decision 9 refuses every later append. The bound of decision 18 refuses the insertion.

