# Audit chain model

`AuditChain.tla` is a TLA+ model of the per-tenant audit hash chain of §11.7, the in-place dead-letter redaction of §12.8 step 14 with its signed `RedactionReceipt`, the rotation of the receipt signing key, the chain verifiers, and the periodic receipt scan, checked against an adversary that holds each database role the specification names. Change 0180 (`changes/0180-audit-chain-model/`) builds it, and its `change.md` records the results and the open decisions the counterexamples raised. The model also holds the restore of change 0195, option (c) of its open decision O25: a rewind of the database to a restore point, the catch-up that writes `platform.rewind_detected` with a new restore epoch, and the erasure replay with the phase 3 suppression of §12.8 **Post-restore reconciler** ("The restore of change 0195" below).

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. A change that edits a rule the model describes updates the model and reruns it.

## Revisions read

The model was read against two commits:

| Branch | Commit | What it holds |
| :-- | :-- | :-- |
| `main` | `256e036b7` | §11.7, §12.8 step 14, steps 0177.S1 and 0177.S2, and the code of the `Main` variant. |
| `change/0177.S3-S4-audit-tail-and-key-incidents` | `c1859701c` | Step 0177.S3: the append path links a row written after a redacted newest row to that row's receipt `original_hash`, a redaction-marked row without a receipt reads `broken` anywhere, and the window check of `pkg/audit/integrity/continuity.go` applies receipts. The `S3` variant, which every configuration but `redaction_main` uses. |
| `main` | `cf1008199` | Step 0177.S3 merged. Step 0180.S2 read the verifiers, the retention sweep, and the audit query at this commit, and added the constants `ChainStart`, `SweepPrefix`, `TsJitter`, `VerifierLag`, and `QuerySnapshot` for decisions 3 and 4 and open decision O8. |
| `main` | `31b9f8bf8` | Step 0180.S3 read the append path, the verifiers, the retention sweep, and the trigger at this commit and added the constants `StoredHash`, `TriggerTsCheck`, `Skew`, `AdvAhead`, and `WriterAhead` for decisions 7 and 12, before it built them. |
| `main` | `dc15a37f1` | The restore of change 0195, option (c): "LR-6 proposed revision (O25 (c)): catch-up at startup" in its `change.md` (the journal, the startup and running checks, and catch-up steps 1, 5, and 6), §12.8 **Post-restore reconciler**, **Receipt survivability**, and the `RedactionReceipt` schema, and §11.7 item 3. No code builds the design yet. The constants `MaxRewinds`, `MaxBackups`, `Stopped`, `Detect`, `EpochFrom`, `SuppressFrom`, `HoldSet`, and `MaxHeartbeats`. |

## Language

The model is plain TLA+ rather than PlusCal. Each action is one SQL statement or one commit of the code, and the adversary's actions are nondeterministic choices over rows, hashes, and keys, which PlusCal's process structure expresses less directly. The module needs no translation step, so the runner has none to check.

## What the model covers

One tenant's chain is modelled. A row holds the hashed columns of §11.7 item 3 that differ between rows: `prev_hash`, the payload with or without the redaction marker, the event type (a `gdpr.*` row or another row), and `created_at`. The sequence number is the row's key, as the primary key `(tenant_id, sequence_number)` makes it. `ocsf_translation_state = 'dead_lettered'` is a flag on the row and is not hashed.

### Abstractions

- **Hashes.** A row's hash is the tuple of its sequence number and hashed columns, so two rows hash alike only when every hashed column is equal. The hash is collision-free, and any party that knows a row computes its hash.
- **Signatures.** A receipt carries the key identifier it names and a flag that is true only when the holder of that key signed exactly the receipt's fields. A role without the KMS `Sign` grant produces a receipt with a valid signature only under a key of its own (`Kadv`), or a receipt that names a platform key without a valid signature.
- **Row identity.** The row `id` is folded into the content: a row written again with other content hashes differently.
- **Payload columns.** `payload` and `payload_canonical_json` are one column. The code hashes `payload` and reads `payload_canonical_json` nowhere; AUDIT-I15 records the difference.
- **Stored hash.** With `StoredHash`, a row carries `sh`, the `row_hash` column of decision 7: its hash as the INSERT wrote it. A payload rewrite and a redaction leave it unchanged, no role but a superuser changes it, and a row the adversary inserts carries either its own hash or another value. Each row links through its predecessor's `sh`, the append path reads the tail's `sh` and no receipt, and the verifiers compare each row's hash with its `sh`: a difference, or the redaction marker, needs the marker and a receipt whose `original_hash` is `sh` and whose `new_hash` is the row's hash. The receipt scan also requires `original_hash` to equal `sh`. Without `StoredHash`, `sh` is a constant and the verifiers behave as before step 0180.S3.
- **Time.** `created_at` is a small clock that only the retention configurations advance. An appended row takes the clock's value, or, with `TsJitter`, the value one step behind it, which stands for the non-monotonic `created_at` §11.7 **Authoritative total order** allows and for the deferred writes of §11.7 item 6, which keep their original timestamps. An adversary that inserts a row chooses any `created_at` up to `AdvAhead` steps ahead of the clock, and with `WriterAhead` a replica's `created_at` may run that many steps ahead of it, standing for a replica clock ahead of the database's. With `TriggerTsCheck`, the trigger refuses a `created_at` more than `Skew` steps ahead of the clock at the INSERT (decision 12). Each row also records `it`, the clock at its INSERT, which the hold property reads. The verifiers' retention cutoff is the clock, or the clock lagging by `VerifierLag` steps, which stands for a verifier whose `audit.retentionDays` was raised or whose clock is behind the sweep's. The SIEM delivery guard of the retention sweep, which keeps rows the forwarder has not acknowledged, is left out; it only keeps more rows.
- **Transactions.** A statement sees the rows committed before it and its own transaction's rows (`READ COMMITTED`). `nextval` is not rolled back, so a failed transaction leaves a sequence gap. An `INSERT` fails on a committed row at the same key.

### Actions and code

| Action | Code |
| :-- | :-- |
| `WLock` | `acquireAuditLock` / `AcquireLockInTx`: `pg_advisory_xact_lock(hashtext('audit:' \|\| tenant_id))`. The writer of `BypassWriter` skips it, standing for an application path that does not take the lock. |
| `WReadTail` | `scanTail`, the `SELECT ... ORDER BY sequence_number DESC LIMIT 1`, which sees the transaction's own earlier rows in `AppendBatch`. |
| `WReadTailReceipt` | `scanTail` under S3: `tailReceiptHash` for a redaction-marked tail, then `markRedacted` and `audit.LinkHash`. Under `Main`, `LinkHash` of the tail's recomputed hash. With `StoredHash`, the code since step 0180.S3: `scanTail` reads the tail's `row_hash` with the tail and reads no receipt. |
| `WNextVal` | `SELECT nextval(audit_seq_...)` in `sealAndInsert`. |
| `WInsert` | The `INSERT INTO audit_log` of `sealAndInsert`, with the `lenny_audit_immutability` trigger. `TriggerMode = "none"` is the trigger before step 0180.S3 (AUDIT-I8); `"naive"` compares `prev_hash` with the tail's recomputed hash; `"receiptAware"` compares it with the link the append path computes, which with `StoredHash` is the tail's `row_hash`, the check migration 0211 builds. `TriggerSeqCheck` and `TriggerTsCheck` add the sequence check and the bound on `created_at` of the same migration, and `TriggerSeqUpper` the bound of decision 18, a sequence number at most the last value `nseq - 1` the tenant's sequence has handed out. |
| `WCommit`, `WAbort` | `COMMIT` and `ROLLBACK` of `pgtenant.InTx` in `Append`, `AppendInTx`, and `AppendBatch` (`BatchSize = 2`). |
| `JSelect` | `DeadLetteredForUser`: a dead-lettered row without the marker, its hash taken as `original_hash`. |
| `JSign` | `redactRow` and `signReceipt` in `pkg/storage/deadletterredaction`: `new_hash` over the redacted tuple, signed inside the KMS under the key `platform:audit-signing` names on the job's replica. |
| `JRedact` | `RedactDeadLettered`: the payload `UPDATE` and the receipt `INSERT` in one transaction under `lenny.erasure_mode`, failing on a missing row (`ErrNotFound`) or on `audit_redaction_receipts_position_unique`. The job then appends `gdpr.erasure_deadletter_redacted` through the append actions. |
| `Tick`, `Sweep` | `PruneRetention`: one `DELETE` of the rows that are not `gdpr.*` and are older than the cutoff. With `SweepPrefix`, the `DELETE` leaves every row after the first row that is not `gdpr.*` and that it keeps, the candidate of open decision O8 (c). |
| `QReadRows`, `QReadRcptA`, `QReadRcptB` | `handleListAuditEvents`: `Store.Rows` (the rows, then `Receipts` for `applyReceipts`), then `auditReceipts`, then `Chain.VerifyRows`. `Store.Verify` reads in the same order and reports the same rows `broken`. With `QuerySnapshot` (decision 4), `QReadRows` reads the rows and the receipts in one snapshot and the later steps use that read. With `StoredHash`, each row's `Hash` is its stored `row_hash`, `markRedactedRows` flags the marked rows, and `contentCheck` compares the recomputed hash with `row_hash`. |
| `WvReadRows`, `WvReadRcpt` | `CheckChainContinuityRecent` from `PeriodicCheck.CheckOnce`: `loadRecentChainRows`, with the start of the link checks read in the same statement, then `applyChainReceipts`, then `verifyChainWindow`. With `StoredHash`, `windowReceipts` reads the receipts when a row of the window is marked or differs from its `row_hash`, and `rowContentBroken` checks each row against its `row_hash`. |
| `Missing` (a state function) | `CheckRedactionReceipts`, one statement, from `PeriodicCheck.CheckOnce`. With `StoredHash`, `receiptVerifies` also requires the receipt's `original_hash` to equal the row's `row_hash`. |
| `OperatorStep`, `Restart` | The operator's change of `kms.aliases` and `audit.retiredReceiptKeyIds`, and a gateway restart, which loads them in `buildReceiptSigning` and holds them for the life of the process. |
| `AInsert`, `AUpdate`, `ARelink`, `ASetHash`, `ADelete`, `AInsertRcpt`, `ADeleteRcpt`, `AMarkDL` | The adversary's statements, below. |

The verifiers are also state functions of the committed tables: `QBroken` is `Chain.VerifyRows` and `Chain.Verify`, `WBroken` is `verifyChainWindow` over the newest `WindowN` rows, and `Missing` is the receipt scan. `Detected(T)` holds when any of them reports a break under the trusted key set `T`. The window check checks links only; the query verifier also checks each row's content against its receipt.

`ChainStart` sets the row the query verifier and the window check start their link checks from (decision 3 and open decision O8). A row before the start is checked alone, its content and its receipt, and the start row carries the genesis sentinel only when it is sequence number 1:

| `ChainStart` | Start | Code |
| :-- | :-- | :-- |
| `first` | The first row read. The query verifier asserts the sentinel on it whatever its sequence number; the window check asserts it at sequence number 1 and checks links from the first row of its window. | As built before step 0180.S2. |
| `cutoff` | The oldest row whose `created_at` is at or after the verifiers' retention cutoff, now less `audit.retentionDays`. | Decision 3 read with a clock (option (a) of O8, not chosen). |
| `ordinary` | The first row that is not a `gdpr.*` row. | Decision 8, with `SweepPrefix` (option (c) of O8, chosen); without it, option (b). |

### The adversary's capabilities per role

| Role | Statements | Source |
| :-- | :-- | :-- |
| `app` (`lenny_app`) | `INSERT` of any `audit_log` row at any free sequence number with any `prev_hash` the trigger admits, with `TriggerSeqUpper` after drawing `nextval` itself if it wants (it holds `USAGE` on the sequence), `UPDATE` of `ocsf_translation_state`, and `SELECT` on the receipts. No `UPDATE` of the payload or `DELETE`, and no receipt `INSERT`. | Migrations 0002, 0041, and 0160; §11.7 item 1. |
| `erasure` (`lenny_erasure`) | `UPDATE (payload, payload_canonical_json)` of any row, `DELETE` of any row, `INSERT` of `gdpr.*` rows (`lenny_erasure_insert_guard`), and `INSERT` of receipts, each under `SET LOCAL lenny.erasure_mode = 'true'`, which the role sets itself. No `UPDATE` of `prev_hash`, the identity columns, or receipts, and no KMS grant. | Migrations 0002, 0160, and 0165; §11.7 item 7; §12.8 step 14. |
| `signer` | The erasure grants and the KMS `Sign` grant on the key `platform:audit-signing` names: the erasure job's own authority. | §12.8 **`RedactionReceipt` schema.** |
| `dba` | Any statement on any column of either table, `row_hash` included (`ASetHash`), with the triggers disabled. No KMS grant. | §11.7 **Superuser bypass mitigation.** |

Each adversary action counts against `MaxTamper`, and the ghost tables `gLog` and `gRcpt` record what the legitimate processes alone wrote.

## Properties

| Property | Invariant | What it states |
| :-- | :-- | :-- |
| P1 | `LinearChain`, `NoFork` | Concurrent appends keep one linear chain: each row's `prev_hash` is the link of the row before it in sequence order (the receipt's `original_hash` for a redacted row), and no two rows carry the same `prev_hash`. |
| P2 | `TamperDetected`, `PlainRewriteDetected` | While the tables differ from the ghost tables by an effect the configuration does not list in `Accepted`, the chain verifier, the window check, or the receipt scan reports a break. The effects are classified by what the verifiers can see of them; the module lists the classes. |
| P2 for `dba` | `AnchoredByReceipt` | A row at or after the start of the link checks and at or before a redacted row whose legitimate receipt is still in place cannot be changed, added, or removed, other than from the head of the checked rows, without detection. Under `ChainStart = "first"` the start is the first row. The redacted row is one a legitimate process wrote, and its receipt binds the stored hash that process wrote: a row the superuser inserted, or whose payload and `row_hash` it rewrote, before an erasure job redacted it pins nothing (limit L5), and a row the adversary appended linked to the tail, which later legitimate rows build on, is not among the rows an anchor pins (limit L1; "Restore counterexamples"). |
| P3 | `RedactionBoundToNewHash` | A row whose receipt's `new_hash` differs from the row's content hash reads `broken` in the chain verifier and counts in the receipt scan. |
| P4 | `ForgedReceiptRefused` | A receipt that does not verify under a trusted key, whether unsigned or signed by a key outside the trusted set, reads `broken` and counts in the receipt scan. |
| P5 | `ReceiptKeysTrusted` | Every receipt verifies under the trusted keys of every replica, across rotations. |
| P6 | `NoFalseAlarm` | Without an adversary, no verifier run reports a break, and on every replica the chain verifier, the window check, and the receipt scan accept the committed tables. |
| | `NoRefusedAppend` | No append by a writer that holds the advisory lock is refused by the trigger. |
| | `NoJobFailsOnRedactedRow` | No erasure job fails because another job redacted its row first (AUDIT-I7). |
| | `RedactedOnlyTranslatorDeadLetters` | Every legitimate redaction rewrote a row the translator dead-lettered. |
| | `NoRowAheadOfSequence` | No row carries a sequence number the tenant's sequence has not handed out, so a later `nextval` is above every row and no append is refused for a row inserted ahead (decision 18). |
| | `SweepHeldWithinSkew` | The retention sweep is held no longer than the skew (decision 12): a row older than a cutoff that the sweep keeps, other than the newest row it keeps, has a holder, a younger row before it that is not `gdpr.*`, that was inserted no earlier than the cutoff less `Skew`, so the hold ends at most `Skew` after it would end were every `created_at` the clock at its INSERT. |

## Stated limits

These are tamperings a role can do without any verifier reporting a break, and which the specification accepts. The configurations list them in `Accepted`.

- **L1. A linked append (`insertLinked`).** A role that may `INSERT` appends a row that links to the newest row. The ghost variable `advTail` keeps such a row in this class after a sweep removes the rows around it or a payload rewrite changes it, because the role could have appended that content. `lenny_app` is the writer of every event, so a compromised application role writes false events; `lenny_erasure` writes false `gdpr.*` events. The chain records what was written, not whether it is true.
- **L2. Removal of the newest rows (`deleteTail`, `deleteLinkedOver`).** A role with `DELETE` removes the newest rows. No verifier reports it, and once a later row is appended the removed rows read as a sequence gap whose `prev_hash` link is intact, which §11.7 **Authoritative total order** classifies as the benign `gap_suspected`.
- **L3. Removal of the oldest rows (`deleteHead`).** A role with `DELETE` removes the oldest rows, which the verifiers cannot tell from the retention sweep. Under `ChainStart = "first"` the query verifier reports the new first row `broken`, as it does after a legitimate sweep (AUDIT-I11). Under decision 3 the removal covers every row before the start of the link checks, including a `gdpr.*` row the sweep kept, as decision 3 states ("A deletion of rows older than the cutoff then reads as the sweep"). Without the trigger's sequence check of step 0180.S3 (decision 9), an insertion before the start of the link checks (`insertBeforeStart`) reads the same way; with it, only a superuser inserts there.
- **L4. A rewrite the receipt key authorizes (`rewriteReceipted`).** The holder of the erasure grants and the KMS `Sign` grant rewrites any row's payload and signs a matching receipt. The verifiers check that a receipt is signed by a trusted key and matches the row, not that the row was dead-lettered or that the payload is the redaction form beyond its marker.
- **L5. A superuser rebuild.** A database superuser rewrites and relinks rows after the newest redacted row whose receipt is in place, or removes that row and rebuilds the rest. §11.7 **Superuser bypass mitigation** states that such a change is detectable only against the SIEM copy, which the model leaves out. The model shows the part the receipts protect: `AnchoredByReceipt` holds, with the stored hash too. A superuser also disables the trigger, so it inserts before the start of the link checks and writes a `created_at` ahead of the skew, which holds the retention sweep for longer (`retention_future` with `Adversary = "dba"` violates `SweepHeldWithinSkew`).
- **L7. The application role decides the dead-letter state (`RedactedOnlyTranslatorDeadLetters`, `app`).** `lenny_app` marks an ordinary row `dead_lettered`, and an erasure job then redacts it with a valid receipt. §11.7 and §12.8 state it as decision 6 settles, and the SIEM copy keeps the original.
- **L6. The operator keeps each retired receipt key listed.** A receipt signed by a key that neither alias names and `audit.retiredReceiptKeyIds` does not list reads `broken` on a replica (`rotation_unlisted`). §12.8 and `docs/operator-guide/security.md` state the operator's obligation.
- **L8. The skew covers the replica clocks.** The trigger's bound on `created_at` refuses an append from a replica whose clock runs further ahead of the database's than `audit.maxCreatedAtSkewSeconds`; `retention_trigger` with `WriterAhead` above `Skew` violates `NoRefusedAppend`. The operator keeps the replicas' clocks within the bound of the database's.

## Configurations

Each configuration sets every constant of the module; its first line states the scenario.

| Configuration | Scenario |
| :-- | :-- |
| `appends` | Two replicas append concurrently, each a batch of two rows, with one failed transaction. |
| `bypass` | A writer that skips the advisory lock appends beside one that takes it, with the trigger as built (no `prev_hash` check). |
| `bypass_trigger` | As `bypass`, with the `prev_hash` check of §11.7 taken under the lock and comparing with the receipt-aware link. |
| `redaction` | Two erasure jobs redact the dead-lettered newest row while a replica appends and the query and window verifiers run. |
| `redaction_main` | As `redaction`, under `Main`. |
| `redaction_naive_trigger` | One erasure job and one append, with a `prev_hash` check against the tail's recomputed hash. |
| `redaction_trigger` | As `redaction_naive_trigger`, with the receipt-aware check. |
| `retention` | A retention sweep over a chain whose second row is a `gdpr.*` row, while a replica appends and the verifiers run. |
| `retention_nogdpr` | As `retention`, with no `gdpr.*` row. |
| `retention_lag` | As `retention`, with the verifiers' retention cutoff one step behind the sweep's. |
| `retention_jitter` | A retention sweep over a chain whose `created_at` lags the clock by one step on some appended rows. |
| `retention_erasure` | The erasure role, two tamper actions, over a chain whose second row is a `gdpr.*` row, while a retention sweep runs and a replica appends. |
| `retention_trigger` | As `retention_jitter`, with the `INSERT` check of step 0180.S3 (decisions 7 and 9) and the sweep that keeps the newest row (decision 10). |
| `retention_erasure_trigger` | As `retention_erasure`, with the same check and sweep. |
| `erasure_stored` | As `erasure`, with the stored hash, the `INSERT` checks of step 0180.S3, and the sweep that keeps the newest row. |
| `retention_future` | The application role, one tamper action, inserts a row whose `created_at` runs up to three steps ahead of the clock, while a replica appends and a retention sweep runs, with the design of step 0180.S3 and a skew of one step. |

Every configuration but `redaction_main` sets the design that decisions 3 and 8 settle: `ChainStart = "ordinary"` and `SweepPrefix = TRUE`. The configurations that model step 0180.S3 (`bypass_trigger`, `redaction_trigger`, `retention_trigger`, `retention_erasure_trigger`, `erasure_stored`, and `retention_future`) also set `TriggerSeqCheck = TRUE`, `SweepGuard = "keepTail"`, `StoredHash = TRUE`, `TriggerTsCheck = TRUE`, and `Skew = 1`, and `retention_trigger` sets `WriterAhead = 1`, and all of them set `TriggerSeqUpper = TRUE`.

`TriggerSeqCheck` makes the trigger of `TriggerMode` also refuse an `INSERT` whose sequence number is not above every row the table holds (decision 9), and `SweepGuard` makes the sweep take the advisory lock (`"lock"`, the option not chosen) or keep the newest row (`"keepTail"`, decision 10).
| `app` | The application role, two tamper actions, an append, and an erasure job. |
| `erasure` | The erasure role, two tamper actions, over a chain holding a receipted redaction, and an append. |
| `erasure_three` | As `erasure`, with three tamper actions, checking `TamperDetectedExceptPlainRewrite`. |
| `erasure_guard` | As `erasure`, with a trigger that admits an erasure-mode `UPDATE` only to the redaction form of a dead-lettered row. |
| `signer` | The erasure grants and the receipt signing key, two tamper actions, with the guard of `erasure_guard`. |
| `dba` | A superuser without a KMS grant, three tamper actions, over a chain holding a receipted redaction. |
| `rotation_onerollout` | Two receipt key rotations in one rollout each across two replicas, while two erasure jobs run on either replica. |
| `rotation_verifyfirst` | As `rotation_onerollout`, with each rotation in two rollouts, verify alias first. |
| `rotation_unlisted` | As `rotation_verifyfirst`, with an operator who does not list retired keys. |

## Results

Step 0180.S1 ran every configuration on 2026-11-27 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) and 2 workers per run. Every run finished. Each run that found a violation was repeated with the invariants it had not violated; the distinct states are those of the run that explored the whole state space. `change.md` of change 0180, "Model results", gives each counterexample, and its `decisions.md` the open decisions they raised.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `appends` | 4,038 | 3 s | None |
| `bypass` | (stops at 67) | 3 s | `LinearChain`, `NoFork`: the fork the trigger of §11.7 would refuse (AUDIT-I8) |
| `bypass_trigger` | 53 | 3 s | None |
| `redaction` | 136,472 | 6 s | `NoQueryFalseAlarm` (AUDIT-I12), `NoJobFailsOnRedactedRow` (AUDIT-I7) |
| `redaction_main` | 135,226 | 5 s | `LinearChain` (AUDIT-I6), `NoWindowFalseAlarm` (fixed by 0177.S3), `NoQueryFalseAlarm`, `NoJobFailsOnRedactedRow` |
| `redaction_naive_trigger` | 81 | 1 s | `NoRefusedAppend` (AUDIT-I8) |
| `redaction_trigger` | 90 | 1 s | None |
| `retention` | 961 | 1 s | `NoWindowFalseAlarm` (AUDIT-I10), `NoQueryFalseAlarm` (AUDIT-I11) |
| `retention_nogdpr` | 961 | 1 s | `NoQueryFalseAlarm` (AUDIT-I11) |
| `app` | 82,812 | 5 s | `RedactedOnlyTranslatorDeadLetters` (AUDIT-I14) |
| `erasure` | 11,632 | 2 s | `TamperDetected`, `PlainRewriteDetected` (AUDIT-I9) |
| `erasure_three` | 246,715 | 7 s | None |
| `erasure_guard` | 7,194 | 2 s | None |
| `signer` | 7,194 | 1 s | None |
| `dba` | 41,878 | 2 s | None |
| `rotation_onerollout` | 20,705 | 2 s | `ReceiptKeysTrusted`, `NoScanFalseAlarm`, `NoQueryFalseAlarm` (AUDIT-I13) |
| `rotation_verifyfirst` | 33,881 | 3 s | None |
| `rotation_unlisted` | 33,881 | 2 s | `ReceiptKeysTrusted`, `NoScanFalseAlarm`, `NoQueryFalseAlarm` (limit L6) |

| Property | Result |
| :-- | :-- |
| P1 | Holds for every append path that takes the lock. Violated by a writer that skips it while the trigger checks no `prev_hash` (AUDIT-I8), and under `Main` after a redacted newest row (AUDIT-I6). |
| P2 | Holds for `app` (L1), `signer` (L4), and `dba` (`AnchoredByReceipt`). Violated for `erasure` by a rewrite of the newest row (AUDIT-I9), and holds under the trigger guard of `erasure_guard`. |
| P3, P4 | Hold. |
| P5 | Holds with two rollouts per rotation. Violated during a one-rollout rotation (AUDIT-I13) and without the retired list (L6). |
| P6 | The receipt scan holds without rotation; the window check fails after a sweep that keeps a `gdpr.*` row (AUDIT-I10); the query verifier fails during a redaction (AUDIT-I12) and after any sweep (AUDIT-I11). |

### Step 0180.S2

Step 0180.S2 ran the model on 2026-11-28 with TLC `v1.7.4` on the host's Java 21, 8 workers and a 12 GB heap. `change.md` of change 0180, "Model results", lists every run with the constants it replaced. In summary:

- Decision 4 holds: `redaction` with `QuerySnapshot = TRUE` reports no false alarm (61,187 distinct states).
- Decision 5 holds: `rotation_verifyfirst` keeps every receipt trusted (33,881 distinct states).
- Decision 3 located by `created_at` (`ChainStart = "cutoff"`) holds for `retention` and `retention_nogdpr` (1,303 each), and fails when the verifiers' cutoff lags the sweep's (`retention_lag`, R12) and when `created_at` runs out of order (`retention_jitter`, R13), both AUDIT-I17. Starting at the first row that is not `gdpr.*` with a sweep that deletes only a prefix holds for both (687 and 105,787).
- Every start decision 3 allows lets a role that may `INSERT` add a row before it undetected (`retention_erasure`, R14; `erasure` and `retention_erasure` with `ordinary`, R15; AUDIT-I18). A trigger that also refuses a sequence number not above the tail's closes it for every adversary configuration but `dba`, which bypasses triggers.
- That trigger refuses an append that races a sweep deleting the tail (`retention` with the trigger, R16, AUDIT-I19), unless the sweep takes the advisory lock or keeps the newest row.

After decisions 8 to 10, every configuration but `redaction_main` sets the decided design, and the sweep removes from the ghost tables the rows it deletes from the table. The rerun of 2026-11-29 holds in every configuration, with the invariants that R4 (until the stored hash of step 0180.S3) and R15 (until its sequence check) break left out or accepted; `change.md`, "The decided design (decisions 8 to 10)", lists each run.

### Step 0180.S3

Step 0180.S3 added the stored hash (decision 7) and the trigger's bound on `created_at` with the hold property (decision 12), and ran the model on 2026-11-29 with TLC `v1.7.4` on the host's Java 21, 8 workers and a 12 GB heap per run, one run at a time under the workstation lock, before it wrote the code. `change.md` of change 0180, "Step 0180.S3", lists every run. In summary:

- With the new constants at their defaults, every configuration that step 0180.S2 ran reaches the same number of distinct states and holds, so the edit leaves the earlier design unchanged.
- The configurations of the design step 0180.S3 builds hold: `bypass_trigger`, `redaction_trigger`, `retention_trigger` (433,233 distinct states, with `NoRefusedAppend` and `SweepHeldWithinSkew`), `retention_erasure_trigger` with `TamperDetected` and `PlainRewriteDetected` (47,482) and with the application role (25,710), `erasure_stored` (5,558), and `retention_future` (158,524), and so do `erasure_three`, `erasure_guard`, `signer`, `app`, `dba`, `redaction`, `appends`, `retention`, `retention_lag`, and `rotation_verifyfirst` with that design. R4 holds with the stored hash alone (`erasure` with `StoredHash`, `PlainRewriteDetected`), and R15 holds with the sequence check.
- `retention_future` without the bound on `created_at` violates `SweepHeldWithinSkew`, and so does a superuser, who disables the trigger (limit L5). `retention_trigger` with a replica clock two steps ahead and a skew of one violates `NoRefusedAppend` (limit L8).

## The restore of change 0195

Change 0195 replaces the restore procedure of `lenny-ops` with option (c) of its open decision O25, "LR-6 proposed revision (O25 (c)): catch-up at startup" in `changes/0195-retire-lenny-ops/change.md`, and "Validation owed" in its `steps.md` asks this model for the rewind, `platform.rewind_detected` in every chain with the restore epoch, sequence numbers that continue within an epoch, and the erasure replay with its phase 3 suppression. Before the change the model treated a restore as an action of the `dba` role. The constants `MaxRewinds`, `MaxBackups`, `Stopped`, `Detect`, `EpochFrom`, `SuppressFrom`, `HoldSet`, and `MaxHeartbeats` add the design; every configuration without a rewind sets `MaxRewinds = 0` and keeps its state space, which the rerun under "Restore results" confirms.

### What the restore model covers

- **The database and what lies outside it.** A rewind replaces every database variable by a restore point: the rows, the receipts, the tenant's audit sequence, the restore epoch of `journal_state`, the `decision_outbox` rows with `decision_outbox_seq`, and the user's legal hold with its set time. The journal bucket, the SIEM copy, and the receipt signing key keep their state. `Backup` takes a restore point at any moment outside a catch-up, which stands for point-in-time recovery to that moment; a rewind restores the latest one.
- **Journaled decisions.** An erasure journals its completion in the transaction of its redaction; a legal hold on the user is set once (`HoldSet`), and the erasure job fails while one is active (CMP-049). The leader writes `MaxHeartbeats` heartbeats. Each decision writes its outbox row, with the epoch and the outbox sequence value, and its entry reaches the bucket at once. A ghost position `t` records the real order of the decisions and stands for the time the row was written.
- **Detection.** With `Detect = "always"` each rewind loses the leader's latest heartbeat, so the startup check finds an entry the database lacks. With `"entries"` a rewind is detected only when it lost a decision or a heartbeat, which the configuration bounds.
- **Stopping the writers.** With `Stopped` the deployer stopped every writer, erasure job, and verifier before the restore, and each waits until the catch-up finishes. Without it, the restore keeps the DSN under a running Lenny or step 1 was skipped: every open transaction rolls back, and the writers and an erasure job go on against the restored database until the catch-up starts, which stands for the running check.
- **The catch-up.** `CRecord` is catch-up step 1 with the outbox row of step 2: it records the missing entries, sets `decision_outbox_seq` above theirs, takes the new restore epoch, and appends `platform.rewind_detected` in that epoch through the append path, at the next value of the restored audit sequence. `EpochFrom = "db"` takes the restored epoch plus one, as the design states; `"journal"` takes one above the restored epoch and the epochs of the missing entries. `CReplay` is step 5 with phase 3: it applies the missing entries in the order of their epoch and outbox sequence number. A hold takes its recorded state. An erasure is suppressed, and writes `gdpr.erasure_reconciled_suppressed_by_hold`, when the user holds a hold set after the erasure completed; `SuppressFrom = "ledger"` reads the hold the database holds when the erasure replays, and `"journal"` also reads the missing hold entries. Any other erasure is replayed with the idempotent `DeleteByUser`, which redacts each dead-lettered row of the user that the restored database holds unredacted, under a new receipt signed with the key `platform:audit-signing` names, and writes `gdpr.erasure_reconciled`. `CFinish` is phase 4 and step 8: it writes `gdpr.backup_reconcile_completed` and clears `catchup_in_progress`. Each row the catch-up and the writers append after it carries the new epoch.
- **One chain.** One tenant's chain stands for each tenant's chain and for the platform chain, because each has its own lock and sequence and the catch-up writes the same rows into each.

### Abstractions of the restore

- **Event type and epoch.** A row carries its event type `k` and its restore epoch `ep`, and both are hashed, so a row moved to another epoch breaks the chain. §11.7 item 3 does not yet list the epoch among the hashed columns.
- **Row identity.** With a rewind, an append's payload names its writer and its transaction, and each catch-up row names the rewind, standing for the row's `id` and payload, so a row written after a rewind at a sequence number a lost row held differs from it.
- **The SIEM.** The forwarder delivers each committed row at its commit, as a record of its epoch, sequence number, link, hash, and whether it is a `platform.rewind_detected` row. The delivery high-water mark, retries, and the adversary's rows are left out, and the SIEM properties are checked without an adversary.
- **Left to other models.** The catch-up's fencing, its restart at each step, the publication lag of entries, the skip of an entry the restored database holds a newer decision for, a requested erasure that a rewind interrupts, tokens, Redis, and the artifact store belong to `restorecatchup`, `tokens`, `tokenconcurrency`, and `erasuretombstones`. The model has one user, no hold clear, no retention sweep, and no key rotation beside a rewind.

### The chain verifier at the epoch boundary

The model states the treatment the design leaves open. In the database a rewind leaves one lineage. `platform.rewind_detected` takes the next sequence number after the restored tail and links to the tail's stored hash, so the query verifier, the window check, and the receipt scan check it as any row and see no fork. Each row whose link they check also checks its epoch against its predecessor's (`EpochStepOK`): the epoch never falls, and it rises exactly at a `platform.rewind_detected` row. The rows the rewind removed are visible only in a copy that holds them, the SIEM. There a fork is two records that link to the same row, and it is lawful only when one branch starts with a `platform.rewind_detected` record of a higher epoch than the other branch's first record (`SiemForkAtRewind`), and a consumer that keys records by epoch and sequence number never meets two records under one key (`SiemKeyUnique`).

### Restore properties

| Invariant | What it states |
| :-- | :-- |
| `NoErasedContentReappears` | Once no catch-up is pending, every row an erasure the journal records redacted is redacted, unless the user holds a legal hold and the chain records `gdpr.erasure_reconciled_suppressed_by_hold`. |
| `ReplayHonorsLaterHold` | A replayed erasure is suppressed exactly when the user was given a hold after the erasure completed (phase 3). |
| `ReconcileRecorded` | A finished catch-up wrote `platform.rewind_detected`, `gdpr.backup_reconcile_completed`, and `gdpr.erasure_reconciled` or `gdpr.erasure_reconciled_suppressed_by_hold` for the erasure it handled, in the new epoch. |
| `SiemKeyUnique` | No two SIEM records share an epoch and a sequence number. |
| `SiemForkAtRewind` | Every fork in the SIEM is at a rewind: one branch starts with a `platform.rewind_detected` record of a higher epoch. |
| `WitnessNoReplay`, `WitnessNoSuppression`, `WitnessNoSecondCatchup` | Reachability witnesses, each expected to be violated: a catch-up that replayed an erasure, one that suppressed it, and a second caught-up rewind. |

The earlier properties apply unchanged: `NoFalseAlarm` that the verifiers accept every honest chain after a rewind, `TamperDetected` and `AnchoredByReceipt` that tampering beside a rewind is detected, and `ForgedReceiptRefused`, `RedactionBoundToNewHash`, and `ReceiptKeysTrusted` that the receipts the replay writes and the restored receipts stay consistent.

### Restore configurations

| Configuration | Scenario |
| :-- | :-- |
| `rewind` | Two rewinds of a stopped deployment to restore points while a replica appends, an erasure job redacts the dead-lettered row, and a legal hold is set, with `EpochFrom = "journal"` and `SuppressFrom = "journal"`. |
| `rewind_running` | As `rewind`, with one rewind under a running Lenny. |
| `rewind_undetected` | As `rewind`, with one rewind detected only by the entries it lost and one heartbeat. |
| `rewind_app` | The application role, two tamper actions, beside one rewind. |
| `rewind_erasure` | The erasure role, two tamper actions, beside one rewind. |
| `rewind_dba` | A superuser without a KMS grant, two tamper actions, beside one rewind and an erasure job, with no appending replica, as in `dba`, checking the receipt properties (`AnchoredByReceipt` is left out, D4 below). |

Each sets the decided design of change 0180 (`ChainStart = "ordinary"`, `SweepPrefix`, the trigger's checks, the stored hash, and `TriggerSeqUpper`).

### Restore results

The runs of 2026-12-03 used TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21, 8 workers and a 12 GB heap, one at a time under the workstation lock, with `-deadlock`. "S3 design" replaces `TriggerMode = "receiptAware"`, `TriggerSeqCheck = TRUE`, `SweepGuard = "keepTail"`, `StoredHash = TRUE`, `TriggerTsCheck = TRUE`, `Skew = 1`, and `TriggerSeqUpper = TRUE`.

The configurations of the decided design of change 0180, rerun on the edited model, reach the distinct states of decision 18's runs in its `change.md` and hold:

| Configuration | Replaced | Left out | Distinct states | Time |
| :-- | :-- | :-- | --: | --: |
| `bypass_trigger` | | | 53 | 0 s |
| `redaction_trigger` | | | 90 | 0 s |
| `erasure_stored` | | | 5,033 | 0 s |
| `retention_erasure_trigger` | | | 43,884 | 2 s |
| `retention_erasure_trigger` | `Adversary = "app"` | | 29,590 | 1 s |
| `retention_future` | | | 126,269 | 5 s |
| `retention_trigger` | | | 433,233 | 10 s |
| `rotation_verifyfirst` | `StoredHash = TRUE` | | 33,881 | 2 s |
| `erasure_three` | S3 design | | 79,271 | 4 s |
| `erasure_guard` | S3 design | | 2,655 | 0 s |
| `signer` | S3 design | | 2,655 | 0 s |
| `app` | S3 design | `RedactedOnlyTranslatorDeadLetters` (R9) | 23,448 | 1 s |
| `dba` | | | 42,488 | 0 s |
| `dba` | S3 design | | 308,582 | 3 s |
| `redaction` | S3 design | `NoJobFailsOnRedactedRow` (R10) | 61,187 | 2 s |
| `appends` | S3 design | | 2,959 | 0 s |

The `dba` rows are the runs after the changes to `AnchoredByReceipt` below; the runs before them reached the same distinct states.

The restore configurations:

| Configuration | Replaced | Checked | Distinct states | Time | Violated |
| :-- | :-- | :-- | --: | --: | :-- |
| `rewind` | | all | 7,664,225 | 4 min 15 s | None |
| `rewind` | | `WitnessNoReplay` | (stops at 78,544) | 1 s | The witness, as expected |
| `rewind` | | `WitnessNoSuppression` | (stops at 170,380) | 3 s | The witness, as expected |
| `rewind` | | `WitnessNoSecondCatchup` | (stops at 5,538) | 0 s | The witness, as expected |
| `rewind` | `EpochFrom = "db"` | `SiemKeyUnique`, `SiemForkAtRewind` | (stops at 1,673) | 0 s | `SiemKeyUnique` (RW1) |
| `rewind` | `EpochFrom = "db"` | all but the SIEM properties | 7,664,225 | 4 min 4 s | None |
| `rewind` | `SuppressFrom = "ledger"` | `ReplayHonorsLaterHold` | (stops at 53,183) | 1 s | `ReplayHonorsLaterHold` (RW2) |
| `rewind` | `SuppressFrom = "ledger"` | all but `ReplayHonorsLaterHold` | 7,664,225 | 4 min 15 s | None |
| `rewind_running` | | all | (stops at 2,713) | 0 s | `NoFalseAlarm` (RW3) |
| `rewind_running` | `RunVerifiers = FALSE` | all | (stops at 5,605) | 0 s | `SiemForkAtRewind` (RW4) |
| `rewind_running` | | all but `NoFalseAlarm` and the SIEM properties, with `NoQueryFalseAlarm` and `NoScanFalseAlarm` | 4,609,579 | 2 min 1 s | None |
| `rewind_undetected` | | all | (stops at 45,822) | 1 s | `SiemForkAtRewind` (RW5) |
| `rewind_undetected` | | all but the SIEM properties | 1,193,712 | 28 s | None |
| `rewind_app` | | all | (stops at 5,083,050) | 1 min 12 s | `NoErasedContentReappears` (RW6) |
| `rewind_app` | | all but `NoErasedContentReappears` | 8,028,117 | 2 min 3 s | None |
| `rewind_erasure` | | all | 3,079,161 | 1 min 0 s | None |
| `rewind_dba` | `NWriters = 1` | all, before the changes to `AnchoredByReceipt` | (stops at 61,116,261) | 7 min 11 s | `AnchoredByReceipt` (property definition, D1) |
| `rewind_dba` | `NWriters = 1` | all, after the first change | (stops at 64,107,914) | 7 min 43 s | `AnchoredByReceipt` (property definition, D2) |
| `rewind_dba` | `NWriters = 1` | all, after the second change | (stopped at one hour, 397,687,964) | 60 min | Not finished; none in the part explored |
| `rewind_dba` | | all, after the second change | (stops at 112,521,628) | 15 min 5 s | `AnchoredByReceipt` (property definition, D3) |
| `rewind_dba` | | all, after the third change | (stops at 114,485,504) | 15 min 25 s | `AnchoredByReceipt` (property definition, D4) |
| `rewind_dba` | | all (`TypeOK`, `ForgedReceiptRefused`, `RedactionBoundToNewHash`) | 231,114,327 | 34 min 26 s | None |

With the writers stopped, every honest chain after one or two rewinds passes the query verifier, the window check, and the receipt scan; the receipts the replay writes verify; no erased content reappears; phase 3 suppresses exactly the erasures a later hold covers; and the SIEM sees forks only at a `platform.rewind_detected` record with unique keys. Tampering by the application and erasure roles beside a rewind is detected as without one, and beside a superuser the receipts stay bound to their rows.

### Restore counterexamples

- **RW1. A restored epoch is incremented again (`EpochFrom = "db"`, `SiemKeyUnique`).** A restore point is taken in epoch 0. A rewind to it is caught up into epoch 1, whose `platform.rewind_detected` the SIEM receives as (1, 3). A second rewind to the same restore point restores epoch 0, the catch-up increments it to 1 again, and the SIEM receives another (1, 3) with other content. The epoch lives in `journal_state`, which the rewind restores, so "increments in `journal_state`" repeats any epoch the lost lineage used. Options: (a) take the new epoch as one above the restored epoch and the epochs of the missing entries, which the catch-up's own outbox row carries into the journal (the model's `"journal"`, which holds); (b) a random epoch identifier, as the catch-up generation is, which loses the order the replay and the consumers key on; (c) keep the increment and accept repeated keys. Recommended: (a), with the rule that the outbox row carrying the new epoch reaches the journal before any row of that epoch is exported, which the model does not check because its entries publish at once.
- **RW2. Phase 3 reads the database's hold during an in-order replay (`SuppressFrom = "ledger"`, `ReplayHonorsLaterHold`).** A restore point is taken; the erasure completes (entry t1), a hold on the user is set (t2), and a rewind loses both. The replay applies entries in order of epoch and sequence number, so the erasure replays before the hold, the database holds no hold yet, and the erasure is replayed although the hold was set after it completed. The old reconciler read a live ledger; under (c) the hold is itself among the missing entries. Options: (a) phase 3 also reads the missing hold entries of the subject (the model's `"journal"`, which holds); (b) replay every hold entry before any erasure; (c) replay in order and drop phase 3, which reproduces the pre-rewind state but contradicts §12.8. Recommended: (a).
- **RW3. The window check straddles a rewind under a running Lenny (`rewind_running`, `NoFalseAlarm`).** The erasure job redacts row 2 after the restore point; the window check reads the rows (row 2 redacted), the database is rewound with the DSN kept, and the check then reads the receipts of the restored database, which lack row 2's receipt, so it raises a false alarm. The query verifier reads both in one snapshot and holds. Options: (a) the window check reads its rows and receipts in one snapshot, as decision 4 of change 0180 made the query verifier do; (b) accept an alarm during a rewind under a running Lenny and document it. Recommended: (a).
- **RW4. Writers append to the rewound database before the catch-up (`rewind_running`, `SiemForkAtRewind`).** A replica writes row 3 in epoch 0 after the restore point, and after a rewind that keeps the DSN it appends again in epoch 0, linking to row 2 before the running check stops it. The SIEM holds two epoch-0 records that link to row 2, and no `platform.rewind_detected` marks the fork; with a restored sequence the two records can also share a key. Options: (a) accept and document that rows written between such a rewind and the running check repeat the old epoch, with the fork marked only by the later `platform.rewind_detected`; (b) the audit append compares the tenant's tail with the highest sequence number the replica wrote and refuses an append below it; (c) make step 1 mandatory where the DSN is kept. Recommended: (a) with (b) as a defence.
- **RW5. A rewind that loses no entry is not detected (`rewind_undetected`, `SiemForkAtRewind`).** The restore point is taken after the last heartbeat and decision; a replica commits row 3, the rewind removes it, and the startup check finds no missing entry. The replica then writes row 4 in epoch 0, linked to row 2, and the SIEM sees an unmarked fork. The heartbeat bounds the window to `journal.heartbeatIntervalSeconds`, but audit rows inside it are lost without an epoch change. Options: (a) accept, document the window, and keep the heartbeat interval short; (b) journal the audit tails in the heartbeat and compare them at startup; (c) a heartbeat at every startup and shutdown of the leader. Recommended: (a) with (c), since step 1 stops the leader and a shutdown heartbeat closes the window for a stopped restore.
- **RW6. The replay redacts only the rows dead-lettered in the restored database (`rewind_app`, `NoErasedContentReappears`).** After the restore point the application role marks row 1 dead-lettered (limit L7) and the erasure job redacts it; the rewind restores row 1 undead-lettered, and the replay's `DeleteByUser` selects the dead-lettered rows only, so row 1's content returns. The same holds for a row the translator dead-lettered after the restore point: the restored row is not dead-lettered, the replay skips it, and the translator may dead-letter it again after the replay. Options: (a) the erasure's entry lists the positions it redacted (tenant, epoch, and sequence number, which are identifiers) and the replay redacts those rows whatever their translation state; (b) the translator redacts a row it dead-letters for a subject whose erasure completed; (c) accept. Recommended: (a), with (b) for rows dead-lettered after any erasure, which is a gap without a rewind too.
- **The definition of `AnchoredByReceipt` (`rewind_dba` before the changes).** `rewind_dba` is the first superuser configuration in which an erasure job redacts, so the property met four cases its definition did not foresee; none is a defect of the restore, which takes part only as the appender of the row that becomes the anchor. D1: the superuser inserts a linked row and marks it dead-lettered, and the job redacts it with a valid receipt. D2: the superuser rewrites the newest row's payload and its `row_hash` before the job selects it, and the job's receipt binds the rewritten content. D3: the superuser appends a row linked to the tail (L1), the catch-up's `platform.rewind_detected` links to it, the superuser marks that row dead-lettered, and the job redacts it, so the anchor stands over the superuser's earlier row; an honest append after the linked row does the same. D4: before the restore point the superuser deletes the newest row (L2), the catch-up's `platform.rewind_detected` links over the gap, and the superuser marks that row dead-lettered for the job to redact. D1 and D2 are limit L5, since an honest erasure job signs whatever content the superuser left, which only the SIEM copy exposes, D3 is limit L1, and D4 is limit L2. `Anchors` now requires a row a legitimate process wrote whose receipt binds the `row_hash` that process wrote, and the rows an anchor pins leave out a row the adversary appended linked to the tail. The configurations without a rewind reach the same distinct states with the changed property and hold. D4 remains: the property states tampering after the anchor row was written, and its definition reads only the final tables. A definition that records, for each anchor, the effects present when its row was written would state the intent; until then `rewind_dba` checks the receipt properties only.

### Questions the design leaves open

- Whether the restore epoch is a hashed column of §11.7 item 3; the model hashes it, so a row moved to another epoch breaks the chain.
- The `RedactionReceipt` schema carries no epoch, and verifiers locate a receipt by (`tenant_id`, `sequence_number`), which a lost lineage and the new one share. An external verifier holding a receipt of the lost lineage binds it to the new row at that position, where it does not verify. The receipt, or the key verifiers locate it by, needs the epoch.
- Which database holds `audit_log` and the receipts when `postgres.billingAuditDSN` names a second database, whose startup check considers heartbeats only, and whether the catch-up writes `platform.rewind_detected` when only that database is rewound.
- The payload of `gdpr.backup_reconcile_completed` names `restore_id`, `backup_id`, and `backupTakenAt`, which option (c) no longer has.

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4`, from `https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar`, and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs. It runs TLC on the host's Java: `TLC_JAVA` names the `java` binary, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`. `TLC_DOCKER=1` runs TLC in an `eclipse-temurin:21-jdk` container with no network instead, with the model directory and the jar mounted read-only and the output directory writable.

```sh
tests/formal/auditchain/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> [Constant=value ...] [invariant ...]
tests/formal/auditchain/run.sh <path-to-tla2tools.jar> <output-dir> all
```

An argument of the form `Constant=value` replaces that constant's value in the configuration, such as `ChainStart='"ordinary"'` or `VerifierLag=1`, and the runner stops when the configuration sets no such constant. With no invariant named, TLC checks every invariant the configuration lists; with invariants named, it checks only those. TLC stops at the first violation, so a run that finds one is repeated with the other invariants named. `all` runs every configuration in turn. TLC runs with `-deadlock`, because a finished behavior has no successor and the model states no liveness property. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the heap (default 12g), and with `TLC_DOCKER=1`, `TLC_DETACH=1` starts the container detached. The model belongs to no gate and is run ad hoc; on the owner's workstation a run takes the shared lock and stops at one hour, as `.claude/rules/working-practices.md` states. On the host, the runner removes its work directory and the TLC state in it when the run ends, including a run stopped by INT or TERM, and it refuses to start when the volume holding the directory that `mktemp -d` makes has less than `TLC_MIN_FREE_GB` GiB free (default 100). The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, and the checks.

A new scenario is a new `.cfg` file that sets every constant of the module; the existing files show the defaults.
