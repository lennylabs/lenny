# Restore catch-up model

`RestoreCatchup.tla` is a TLA+ model of the catch-up that option (c) of O25 in change 0195 (`changes/0195-retire-lenny-ops/`) runs after a rewind of Postgres. It follows "LR-6 proposed revision (O25 (c)): catch-up at startup" in `change.md`, which names this model in its "Formal models" paragraph, and the answers to sub-choices B1 to B17 of O25 in `decisions.md`. "Validation owed" in `steps.md` lists its runs among those owed before O25 is recorded as decided.

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. A change that edits a rule the model describes updates the model and reruns it, as "Formal models first" in `.claude/rules/working-practices.md` states.

## Sources the model was read against

| Source | Revision |
| :-- | :-- |
| `change.md` of change 0195, "LR-6 proposed revision (O25 (c)): catch-up at startup": "The journal", "The startup check", "The running check", "Who waits", and "Catch-up" with "Fencing" and steps 1 to 8 | Revision 9, `main` at `dc15a37f1` |
| `decisions.md` of change 0195, O25 and its sub-choices B1 to B17 | `main` at `dc15a37f1` |

## Plain TLA+

The module is plain TLA+, as `lockrecovery` is. Each action is one atomic step: a Postgres transaction, a write to the journal bucket, a write outside Postgres (a credential mint or a patch of the `lenny-admin-token` Secret), or an environment event. A catch-up transaction checks the fencing generation and writes in the same step, which is what `SELECT ... FOR UPDATE` on the `journal_state` row gives every transaction of the catch-up.

## What the model covers

### State

| Variable | Design element |
| :-- | :-- |
| `db.rows` | `decision_outbox`: identifier, sequence number, subject, value, restore epoch, `published_at`, and the flags `replayed` and `skipped`. Each row also carries the ghost commit time `t` and the time written `wt` (`clock_timestamp()` at insert). |
| `db.val` | The effect of the decisions on each subject, such as a legal hold set or cleared. One kind family. |
| `db.seq` | `decision_outbox_seq`, restored with the database. |
| `db.revoked` | The revocation of a bootstrap credential, stored in Postgres. |
| `db.js` | `journal_state`: `catchup_in_progress`, `catchup_generation`, `catchup_owner`, the missing entries, R, the restore epoch, the finished steps, the recorded bootstrap credential, and `tokens_not_before`. |
| `journal` | The journal bucket: one entry per row, named by the row's identifier, written create-only. |
| `lease` | The replica the `lenny-gateway-leader` Lease names. |
| `rp[r]` | A replica's process: ready or starting, its catch-up step and generation, the rows its publisher holds, and what its running check remembers (H and the identifiers since the last check). |
| `creds`, `secret`, `secretVer` | Bootstrap admin credentials minted, the credential the `lenny-admin-token` Secret holds, and the Secret's `resourceVersion`. |

### Actions

| Action | Design text |
| :-- | :-- |
| `Backup`, `Rewind` | The deployer's backup and the restore, a restore that keeps the DSN, or a failover that lost committed transactions. The rewind replaces the database the replicas reach with the backup, sequence included, and fails the transactions open on the old one. One backup and one rewind per behavior. |
| `Takeover(r)` | The Lease passes to `r`, through an expiry while the holder pauses or a holder that stopped. The old holder is not told; it keeps acting until a transaction of its own fails the generation check. |
| `Kill(r)` | A kill or crash of a process that runs the catch-up, between any two of its steps; Kubernetes restarts it into the startup check. A replica that stops while it publishes is the same as one whose publish never happens, which the leader's retry covers. |
| `Decide(r, s, v)` | A route on a ready replica commits a journaled decision and its outbox row in one transaction ("Outbox"). With `NextvalEarly`, `DecideBegin` inserts the row, taking the sequence number and the time written, before `DecideCommit` commits. |
| `Publish(r, x)` | The committing replica writes the entry after the commit and sets `published_at` ("Publishing"). It publishes from the row it holds in memory, in any process state. |
| `LeaderRetry(r)` | The leader writes the entry of a row that stays unpublished. The loop is a leader sweep, so it runs only while its replica is ready ("Who waits"). |
| `RunningCheck(r)` | "The running check": a set flag makes every replica but the owner exit; a fall of H or a missing identifier sets the flag with no list and exits. |
| `StartupCheck(r)` | "The startup check", steps 1 and 3: it fails while the flag is set; it lists the journal and compares identifiers with the outbox, sets `published_at` for listed rows, and reports ready when no entry is missing. |
| `Own(r)` | "Fencing": the Lease holder writes a new generation and itself as owner. A leader that takes over resumes the same catch-up. |
| `S1` | Step 1: the missing entries, R, the sequence above them, and the epoch. |
| `S2a` to `S2f` | Step 2: `tokens_not_before`; the revocation of the credential an earlier attempt recorded; the mint; the record in `journal_state`; the Secret patch; the step's completion. |
| `S5` | Step 5: one transaction per missing entry in the order of restore epoch and sequence number, inserting the entry's row with `replayed` or `skipped` and its effect. |
| `S8` | Step 8: clear the flag and report ready. |

### Abstractions

- **Steps 3, 4, 6, and 7.** Ending sessions, the Redis key families, the erasure replay, and the sweep are fenced transactions or repeatable effects keyed by the entry's identifier, and touch no state of the model. Their fencing is the fencing of the other steps.
- **Keys and salts of step 5.** The replay of a rotated issuer key or erasure salt (generate, record, then install) is left out. The fix `boot` applies the same order to the bootstrap credential.
- **Time.** The ghost clock `now` orders commits, writes, and token `iat`. A credential is valid when its `iat` is after `tokens_not_before` and it is not revoked; the clock-skew allowance and the wait of step 2 are the tick between the two. Intervals (`journal.runningCheckSeconds`, `journal.publishRetrySeconds`, Lease durations) are nondeterminism: any process may be delayed by any amount.
- **One database.** The rewind is in place: every replica reaches the rewound database, which covers a restore that keeps the DSN, a failover, and a restore under a running Lenny. Old pods on the old database after a skipped step 1 (B13 (iii), documentation only) are outside the model.
- **The journal.** Date folders, the floor, `foreign_cluster`, `installation`, heartbeats, and the reconciliation are left out. Listing returns every entry.
- **Readiness.** A replica serves, that is, commits a decision, only while ready. The catch-up's owner is unready from `Own` until step 8.

### Readings

Where the design is silent, the model takes these readings, listed again under "Design gaps".

- A replica whose startup check finds a missing entry while no catch-up runs sets `catchup_in_progress`, as the running check does, so that the leader runs the catch-up.
- A catch-up transaction that fails the generation check ends the catch-up on that replica, and its process restarts.
- The skip rule of step 5 counts only rows that the restored database wrote, and not rows the replay inserted.
- The running check sets the flag and leaves a list of missing entries already recorded in place.
- Step 1 reads R when it runs, as the startup check reads it, before it sets `published_at` of the listed rows, and records R with the missing entries.
- A decision transaction does not read `catchup_in_progress`; a replica stops serving at its next running check.
- A replay transaction of step 5 is atomic with respect to a decision on the same subject, which holds when the replay locks the subject's row before its skip check.

## Fixes

`Fixes` names the remedies of the counterexamples; each is off under the variant `Design`.

| Fix | Rule |
| :-- | :-- |
| `skip` | Step 5 skips an entry when the database holds a row for the same subject, other than a skipped one, whose time written is later than the entry's. |
| `boot` | Step 2 generates the credential's identifier, revokes the recorded one, and records the new one in one fenced transaction before it mints, and patches the Secret with a `resourceVersion` precondition read in that transaction; a failed patch returns to that transaction. |
| `late` | Step 8 waits until every other replica's process has exited since step 1 or has not served since, and its own publisher has written its entries; it then lists the journal again and replays any entry without a row before it clears the flag. |
| `serve` | A decision transaction reads `catchup_in_progress` and rolls back when it is set. |
| `hid` | The running check also remembers the identifiers of the published rows at H and finds a rewind when one of them is absent. |

The variant `Fixed` turns every fix on.

## Properties

| Property | Invariant or formula | What it states |
| :-- | :-- | :-- |
| No entry applied twice | `AppliedOnce` | The database holds at most one row per identifier, so each entry's effect ran once in the database's lineage. |
| No entry skipped | `NoEntrySkipped` | No catch-up finishes while the journal holds an entry that the database holds no row for. |
| No entry stays unapplied | `EntriesEventuallyApplied` | Under weak fairness of every process step, the database eventually holds a row for every entry in the journal, and keeps doing so. |
| No replayed entry overrides a newer decision | `NoNewerOverridden` | When a catch-up finishes, each subject holds its latest surviving decision: the latest committed decision whose entry is in the journal or whose row the database wrote. A decision lost by the rewind before its entry was written is lost with its data. |
| No component serves during a catch-up | `NoServeWhileFlag` | No decision commits while `catchup_in_progress` is set. |
| A stale owner's write never commits | `StaleWriteNeverCommits` | Every catch-up transaction checks its generation, so a stale owner commits nothing to Postgres by construction. Once the catch-up has finished, no credential a stale owner minted is valid and the Secret was last patched by a current owner. |
| One bootstrap credential | `OneBootValid` | Once the catch-up has finished, exactly one bootstrap credential is valid, and the Secret holds it. |
| Create-only | `NoMismatch` | No create-only write meets a different object. |
| The catch-up finishes | `CatchupFinishes` | Under weak fairness of every process step, a set flag is eventually cleared. |

## Configurations

| Configuration | Scenario | Bounds |
| :-- | :-- | :-- |
| `takeover.cfg` | Two replicas; the Lease passes twice while an owner pauses, so a stale owner resumes beside the new one. | 1 subject, 2 decisions before the rewind, 2 takeovers, no kill |
| `kill.cfg` | A process running the catch-up killed at any step, twice, with one takeover. | 1 subject, 2 decisions before the rewind, 2 kills, 1 takeover |
| `publish.cfg` | Replicas commit and publish on two subjects before, across, and during the catch-up. | 2 subjects, 2 decisions before the rewind and 1 after, no takeover, no kill |
| `runcheck.cfg` | The running check fires during the catch-up on a replica that serves until it runs; checks `NoServeWhileFlag` too. | 1 subject, 2 decisions before the rewind and 1 after, 1 takeover, no kill |
| `nextval.cfg` | A decision inserts its outbox row before it commits, so two decisions on one subject commit out of sequence order. | 1 subject, 2 decisions before the rewind, no takeover, no kill |

Every configuration has two replicas, one backup, and one rewind. `PreDecisions` bounds the decisions before the rewind and `PostDecisions` the further decisions after it, and `MaxGens` bounds the catch-up generations. To keep the state space small, a takeover happens only while a catch-up is pending or running, a kill hits only a process that is running a catch-up, and the leader's publish retry takes only a row that no live publisher holds. The configurations list the invariants; the liveness properties are named on the command line, because TLC checks them more slowly.

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4` and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs, and runs TLC on the host's Java: `TLC_JAVA` names the `java` binary, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`. `TLC_DOCKER=1` runs TLC in an `eclipse-temurin:21-jdk` container with no network instead.

```sh
tests/formal/restorecatchup/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> <variant> [property ...]
```

The variant is `Design`, `Fixed`, or fix names joined by `+`. With no property named, TLC checks every invariant and property the configuration lists; with properties named, it checks only those. TLC stops at the first violation, so a run that finds one is repeated without the violated property or with the fix. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the JVM heap (default 12g), `TLC_MAX_SECONDS` the wall time after which the runner stops TLC (default 3600), and `TLC_NODEADLOCK=1` turns off TLC's deadlock check. The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, the fixes, the checks, and whether the run finished. On the owner's workstation a run takes the shared lock, as `.claude/rules/working-practices.md` states.

## Results

The runs of 2026-12-03 used TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21, 8 workers, a 12 GB heap, and `TLC_NODEADLOCK=1`, because a behavior that has used its bounds ends in a state with no successor. Every run finished. A run that finds a violation stops there, so its distinct states are those explored up to the violation.

### Design

| Configuration | Checks | Distinct states | Time | Verdict |
| :-- | :-- | --: | --: | :-- |
| `takeover` | every invariant | 165,919 | 1 s | `NoEntrySkipped` violated (D1) |
| `kill` | every invariant | 208,153 | 1 s | `NoEntrySkipped` violated (D1) |
| `publish` | every invariant | 1,710,464 | 7 s | `NoEntrySkipped` violated (D1) |
| `runcheck` | every invariant | 620 | 0 s | `NoServeWhileFlag` violated (D4) |
| `nextval` | every invariant | 75,999 | 0 s | `NoEntrySkipped` violated (D1) |
| `takeover` | `StaleWriteNeverCommits` | 419,960 | 1 s | violated (D3) |
| `takeover` | `OneBootValid` | 424,365 | 1 s | violated (D3) |
| `kill` | `OneBootValid` | 564,234 | 2 s | violated (D3) |
| `takeover`, `publish`, `runcheck`, `nextval` | `NoNewerOverridden` and the others but D1's | 75,860 to 1,780,436 | 0 to 7 s | `NoNewerOverridden` violated through D1 |
| `takeover` | `CatchupFinishes` | 2,307,009 | 3 min 7 s | Holds |
| `takeover` | `EntriesEventuallyApplied` | 155,249 | 3 s | Violated (D5) |

### One fix removed at a time

Each run turns on every fix but one, which shows that the fix is needed.

| Configuration | Fix left out | Distinct states | Time | Verdict |
| :-- | :-- | --: | --: | :-- |
| `takeover` | `skip` | 160,464 | 1 s | `NoNewerOverridden` violated (D2, reissued number) |
| `publish` | `skip` | 1,218,991 | 5 s | `NoNewerOverridden` violated (D2, unpublished row) |
| `runcheck` | `skip` | 677,548 | 2 s | `NoNewerOverridden` violated (D2) |
| `kill` | `skip` | 249,729 | 1 s | `NoNewerOverridden` violated (D2) |
| `takeover` | `boot` | 367,374 | 1 s | `OneBootValid` violated (D3) |
| `kill` | `boot` | 525,880 | 2 s | `OneBootValid` violated (D3) |
| `takeover` | `late` | 98,878 | 0 s | `NoEntrySkipped` violated (D1) |
| `runcheck` | `serve` | 460 | 0 s | `NoServeWhileFlag` violated (D4) |
| `takeover` | `hid` | 64,744 | 3 s | `EntriesEventuallyApplied` violated (D5) |

### Fixed

| Configuration | Checks | Distinct states | Time | Verdict |
| :-- | :-- | --: | --: | :-- |
| `takeover` | every invariant | 1,649,117 | 6 s | Holds |
| `kill` | every invariant | 6,911,427 | 22 s | Holds |
| `publish` | every invariant | 1,521,845 | 7 s | Holds |
| `runcheck` | every invariant | 3,056,403 | 11 s | Holds |
| `takeover` | `CatchupFinishes`, `EntriesEventuallyApplied` | 1,649,117 | 2 min 33 s | Holds |
| `kill` | `CatchupFinishes`, `EntriesEventuallyApplied` | 6,911,427 | 10 min 18 s | Holds |
| `publish` | `CatchupFinishes`, `EntriesEventuallyApplied` | 1,521,845 | 2 min 10 s | Holds |
| `runcheck` | `CatchupFinishes`, `EntriesEventuallyApplied` | 3,056,403 | 4 min 29 s | Holds |
| `nextval` | every invariant | 74,380 | 0 s | `NoNewerOverridden` violated (D6) |

`AppliedOnce` and `NoMismatch` hold in every run.

### Counterexamples

- **D1. An entry published after step 1 is not replayed.** Two decisions commit after the backup and wait to be published. The rewind loses their rows. One replica's running check finds its row missing, sets the flag, and exits; the leader runs the catch-up, and step 1 lists a journal that holds neither entry. The other replica, still ready because its running check has not run, then writes its entry. Step 8 clears the flag with that entry unapplied, and the replicas serve without the decision until a later check sets the flag again, which costs a second withdrawal of every token. "Publishing" lets any replica write an entry after its commit, and nothing stops a replica that has not yet run its running check. The fix `late` makes step 8 wait until every process that was running at step 1 has exited or has not served since, then lists the journal again.
- **D2. The skip rule of step 5 drops a newer decision.** Two forms. (a) A decision commits before the backup and is not yet published, and a later decision on the same subject commits and is published after the backup. The restored database holds the first row unpublished, so R is below it, and step 5 skips the later entry because the database holds a row for the subject with a sequence number above R's. (b) A decision on the restored database, committed before the running check fires, takes a sequence number the rewind lost and is published, so step 1 reads it as R; the lost entry with the same number is not below a row "above R's" and is replayed over the newer decision. A row with a sequence number above R's is not always newer than a missing entry. The fix `skip` compares the time written; it depends on clock agreement between the primaries, within the skew the startup check's listing already allows.
- **D3. A second valid bootstrap credential.** The owner mints a credential and pauses past the Lease's expiry, or is killed, before it records the identifier in `journal_state`. The new owner finds no recorded credential, revokes nothing, and mints another; both are valid. A stale owner that resumes after the new owner finished also mints a valid credential and patches the Secret, which no generation check covers, because the mint and the patch are outside Postgres. The fix `boot` records a generated identifier in the fenced transaction before the mint, so a later attempt revokes it, as step 5 already does for keys, and patches the Secret with a `resourceVersion` precondition.
- **D4. A replica serves while the flag is set.** One replica's running check sets the flag; the other commits a decision before its own running check runs, up to `journal.runningCheckSeconds` later. The fix `serve` makes the decision transaction read the flag.
- **D5. A rewind that the running check never finds.** A replica's check reads H at a published row; the rewind loses that row; a decision on the restored database takes the same sequence number and is published before the next check, which then reads the same H and finds every identifier it remembers. The journal holds an entry that the database lacks, and no component finds it until a process starts. Postgres logs a sequence 32 values ahead, which makes a reissued number after crash recovery less likely, but a restore from a logical dump sets the sequence exactly. The fix `hid` adds the identifiers of the rows at H to what the check remembers.
- **D6. Decisions that commit out of sequence order.** When a decision inserts its outbox row before it takes the lock on the subject's row, two decisions on one subject commit in the opposite order to their sequence numbers and times written, and step 5's order and both skip rules restore the wrong one. The design needs the outbox insert to follow the lock on the rows the decision changes, which the model assumes in the other configurations.

### Design gaps

- The design does not say who starts the catch-up when a startup check that is not the leader's finds a missing entry while the leader serves; the model's reading has that check set the flag.
- Step 5 does not say which R it compares with (the startup check's, or one recorded by step 1) or whether rows the replay inserted count; the model records R at step 1 and counts only rows the restored database wrote.
- "Who waits" does not say whether the leader's publish retry waits; the model makes it wait.
- The design does not say what a replica does after a catch-up transaction fails the generation check.
- The design does not say whether a replay transaction locks the subject's row before its skip check; without that, a decision on the subject that commits between the check and the write is overridden.
- "Fencing" says a stale owner writes nothing, which holds for Postgres; the mint, the Secret patch, and the journal writes of a catch-up are outside it (D3).
