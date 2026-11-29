# Steps: 0180 A formal model of the audit chain and redaction receipts

## Validation owed

None beyond the model's own checks.

## Steps

### 0180.S1 Model of the audit chain and redaction receipts
- status: Landed
- lanes: [non-specification]
- depends-on: [0177.S2]
- closes: []

Reviews §11.7, §12.8 step 14, and the verifiers as built through 0177.S2, writes the properties and the adversary's roles, builds the model under `tests/formal/`, runs it, and records the results and each confirmed counterexample as an open decision of this change. It starts after step 0177.S2 lands ("Ordering" in `change.md`).

### 0180.S2 The verifiers after a retention sweep and a redaction, and the receipt key rotation
- status: Building
- ruled-ready: 2026-11-27, the owner settled open decisions O4 to O7 as decisions 3 to 6, and on 2026-11-28 O8 as decision 8; open decision O11 (AUDIT-I21) concerns the wording of decision 6 and does not change the step's code
- lanes: [specification, code, documentation]
- depends-on: [0180.S1]
- closes: [AUDIT-I10, AUDIT-I11, AUDIT-I12, AUDIT-I13, AUDIT-I14, AUDIT-I17]

§11.7, §12.8, and §16.4 state where the verifiers start after a retention sweep, the first row that is not `gdpr.*`, how a kept `gdpr.*` row before it is checked (decisions 3 and 8), and the sweep that deletes only below the first such row it keeps (decision 8), the two rollouts of a receipt key rotation (decision 5), and the application role's control of the dead-letter state (decision 6). Then the window check and the query verifier start their link checks at the first row that is not `gdpr.*`, which the window check reads in the statement that reads its rows, and assert the sentinel only at the first sequence value (decisions 3 and 8), `PruneRetention` and the force-drop path delete only below the first row that is not `gdpr.*` and that they keep (decision 8), and `Store.Rows`, `Store.Verify`, and `auditReceipts` read rows and receipts in one snapshot (decision 4), with unit and component tests: a sweep that keeps `gdpr.*` rows leaves the window check passing and the oldest remaining row reading intact, a sweep over rows whose `created_at` runs out of order leaves no hole after the first row it keeps, and a redaction committed between the reads of an audit query no longer reads as broken. Then the security guide's rotation procedure. The model under `tests/formal/auditchain/` is rerun with the configurations that check the fixes.

The model run of this step on 2026-11-28 raised open decisions O8 (AUDIT-I17), O9 (AUDIT-I18), and O10 (AUDIT-I19), which the owner settled the same day as decisions 8, 9, and 10. Decision 8 is built here; decisions 9 and 10 are built by step 0180.S3.

### 0180.S3 A stored hash of each audit row
- status: Planned
- ruled-ready: 2026-11-28, the owner settled open decision O3 as decision 7, and O9 and O10 as decisions 9 and 10; on 2026-11-29, O12 and O13 as decisions 12 and 13
- lanes: [specification, code, documentation]
- depends-on: [0180.S2]
- closes: [AUDIT-I8, AUDIT-I9, AUDIT-I18, AUDIT-I19, AUDIT-I22, AUDIT-I23]

Decisions 7, 9, 10, 12, and 13. §11.7 and §12.8 state the stored hash, the verifiers' comparison, the receipt's `original_hash` as a cross-check of it, the append path's link to it, and the trigger's `INSERT` check, which refuses a `prev_hash` other than the tail's stored hash and a `sequence_number` not above every row the tenant holds (decision 9), and a `created_at` more than the stated skew ahead of `now()` (decision 12); §16.4 states that the retention sweep never deletes a tenant's newest row (decision 10) and publishes the gauge of the rows past the cutoff it keeps (decision 12), §16.1 and §16.5 catalogue the gauge and its alert, and the configuration reference the two settings (decision 12). Then the migration adding the column outside every `UPDATE` grant, the append path that writes it and links to it, the trigger's `INSERT` check with the sequence check and the bound on `created_at`, the sweep that keeps the newest row and sets the held-rows gauge, the alert rule, and the window check, the query verifier, and the receipt scan comparing against it, with unit and component tests: an unmarked rewrite of the newest row by the erasure role reads as broken, a redaction with a verifying receipt reads intact, an `INSERT` whose `prev_hash` differs from the tail's stored hash is refused, an `INSERT` at a sequence number below the tail is refused, an append that races a sweep of a tenant whose rows are all older than the cutoff is not refused, an `INSERT` whose `created_at` is beyond the skew is refused and one within it is not, the gauge counts the rows past the cutoff the sweep keeps and a tenant that never held a row has no series, the alert fires on a gauge that stays above zero past its threshold, and a kept `gdpr.*` row isolated by a retention sweep reads broken after a rewrite. Then the security guide, the external verification procedure, the configuration reference, the metrics reference, and the alert's runbook. The model gains a configuration with the stored hash and is rerun with the trigger's sequence check and the sweep that keeps the newest row (`TriggerSeqCheck`, `SweepGuard = "keepTail"`), and gains an adversary that writes a `created_at` ahead of the clock, the trigger's bound on it, and a property that the sweep is held no longer than the skew (decision 12).
