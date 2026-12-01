# Erasure tombstone model

`ErasureTombstones.tla` is a TLA+ model of candidate B of the proposal "Erasure of quota and budget data: tombstones and one cleanup pass", which answers EW-20 (`issues/ERASE/ERASE-I27-writers-recreate-session-budget-after-erasure-step-16.md`) and EW-23 (`issues/ERASE/ERASE-I23-restore-row-lock-released-with-the-postgres-session.md`). The owner asked for the model before deciding the design. The model checks the guarantee that the proposal states under "Guarantee and bound" for user erasure, and the same mechanism for budget deletion and tenant deletion. Its constants select revision 2, 3, or 4 of the proposal, and the variants that the review of revision 2 and the section "For the model" of revision 3 ask about.

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. A change that adopts the design, or edits a rule the model describes, updates the model and reruns it, as "Formal models first" in `.claude/rules/working-practices.md` states.

## Sources the model was read against

| Source | Revision |
| :-- | :-- |
| The proposal "Erasure of quota and budget data: tombstones and one cleanup pass": "Terms", "Candidate B" (items 1 to 9, "Guarantee and bound", "Leftovers that can still exist"), "Candidate D", and "Open decisions" (ER-1 to ER-8) | Revision 2, 2026-11-30 |
| The review of revision 2, "Part 1", findings H1 to H3 | 2026-11-30 |
| The same proposal: "Terms", "Candidate B" (items 1 to 10, "Guarantee and bound", "Assumptions"), "Open decisions" (BE-5, BE-7, BE-8, and BE-10), and "For the model" | Revision 3, 2026-11-30 |
| The same proposal: items 2 to 4 and 9 of "Candidate B", "Guarantee and bound", "Leftovers that can still exist", "Open decisions" (BE-7, BE-10, BE-13, and BE-14), and "Model coverage" | Revision 4, 2026-11-30 |

The proposal is not in the repository. Nothing in `spec/` describes candidate B, and no code implements it.

## Plain TLA+

The module is plain TLA+ rather than PlusCal, as the upload-token and session lifecycle models are. Each action is one guarded step of a writer, a store, the job, or the cleanup pass, so there are no intermediate labels for PlusCal to describe, and `run.sh` has no translator step.

## What the model covers

### Subject and records

One subject is deleted in each behavior: an erased user, a deleted budget, or a deleted tenant (constant `Kind`). Every record in the model names that subject, and every datum a writer holds was read or produced from the subject's data from before the deletion. Records are a set of Redis keys on the primary (`rp`) and on the replica (`rr`), and a boolean for the committed Postgres rows (`pg`). The subject's Redis data is at most two keys (constant `Keys`): `"k"`, which the cleanup pass computes from the tombstone and the rows it reads, and `"o"`, an orphan that only the orphan scan finds. For user erasure `"o"` is a partition naming the user in a budget deleted earlier, whose rows are gone (H2). For a budget or tenant deletion `"o"` is a partition opened since its last checkpoint, which exists only in Redis. Each behavior starts with every key and a row present. Records that name nothing deleted are left out, because the filter and the pass leave them alone. With `Fresh`, the returning user writes after the receipt; those writes are tracked only to check that the filter never drops one.

### Time and clocks

`now` is the true time, a discrete clock that `Tick` advances by one instant up to `MaxTime`. Several steps can run at one instant, in any order. Every host reads the time with a fixed offset: `gOff[r]` for gateway replica `r`, `rOff` for Redis, `lOff` for the gateway leader that runs the pass, and `pgOff` for the current Postgres primary, which is 0 until a Postgres failover makes the standby's offset `sbOff` the primary's. The initial state chooses every offset in `-Skew..Skew`, with every host also within `Skew` of the standby, so every clock stays within `Skew` of whichever host is the primary.

The proposal's assumption is that every clock differs from the primary's by less than m. In discrete time the model states it as an offset of at most `M` ticks, and the horizon as `t0 + HorizonTicks` with `HorizonTicks = D + 2M`; a run qualifies when its start is later than the horizon. That is the exact discrete form of the proposal's bound: a write that passes its deadline check executes at most `D + 2M` after `t0` on the primary's clock. A configuration with `Skew = M` meets the assumption and one with `Skew = M + 1` breaks it. The offsets are fixed per behavior: a write's safety depends only on the writer's offset when it stamps its list and the store's offset when it executes the write, and the initial state enumerates every combination, so a clock that drifts or steps within the bound adds no case.

### Revisions and variants

The constants select revision 2, 3, or 4 of the proposal and the variants that the reviews and revision 3's "For the model" asked about. Revision 4 is revision 3 with `Inputs = "snapcharges"` (F5), `RetireNeedsRun = TRUE` (F6), and, on a Redis backend without `WAIT` (BE-10), `RedisWait = "none"` with `Backing = "rows"`.

| Constant | Revision 2 | Revision 3 | Other values |
| :-- | :-- | :-- | :-- |
| `Inputs` | `"design"`: the deadline is the earlier of the list's time and the oldest in-memory charge's settle time, plus D; a read from a store sets no time, and a writer may refresh its list between its read and its write (item 4) | `"snapshot"`: a unit of work takes its snapshot, then reads its inputs, then writes; a new snapshot discards what the unit read; an in-memory charge carries its settle time (item 4) | `"snapcharges"` (revision 4): as `"snapshot"`, and a charge is filtered when it is accumulated and carries the earlier of its settle time and the time of the snapshot current then (the fix for F5 under "Results"); `"reads"` and `"filtered"`: earlier candidate rules that no configuration uses |
| `TombTime` | `"created"`: the horizon counts from `created_at`, the start of the tombstone's transaction | `"effective"`: a statement after the commit sets `effective_at` from the primary's clock | |
| `PgStatement` | `"atomic"`: the deadline check, the row write, and the transaction ID are one step; the run records the transactions that hold an ID at its start and waits for them | `"xidfirst"`: the helper calls `pg_current_xact_id()` first, then the write statement takes its lock, checks, and writes; the run records X and waits until no writer older than X holds a lock (M1) | `"split"`: the check, then the row write that assigns the ID; `"xidcheck"`: the ID first, then a check without a lock, then the locking write |
| `RedisWait` | `"wait"` | `"wait"` on the run's connection | `"none"`: a backend without `WAIT`, as revision 4 settles BE-10; `"regrace"`: revision 3's BE-10 (a), a second deletion after a grace |
| `Order` | `"rev2"`: the receipt, the completion, and the tombstone's retirement in one step | `"rev3"`: verify, delete the tombstone, wait the stale-list age plus m, then the receipt and the completion (L7) | `"nowait"`: the receipt right after the deletion |
| `StaleMode` | `FALSE` | `TRUE`: a replica whose list is older than `StaleAge` makes no write and holds what it has (BE-7 (a)) | |
| `Orphans` | `"none"` | `"run"`: the orphan scan runs at its interval and in every qualifying run (BE-5 (a)) | `"interval"`: only at its interval (BE-5 (c)) |
| `RetireNeedsRun` | `FALSE` | `TRUE` in the configurations: a budget or tenant tombstone retires only after a qualifying run. Revision 3 makes the retention longer than the horizon plus S plus the scan interval, which makes such a run likely without requiring it (F6); revision 4 requires the run | |
| `Backing` | `"none"` | `"none"` | `"rows"` (revision 4): a retired budget or tenant tombstone stays in the replicas' list, so the filter keeps dropping writes to the deleted budget or tenant. It changes nothing for a user tombstone, which the job deletes, because a user's ID can return |

`ChargesUntil` states until when a source can accumulate an in-memory charge naming the subject: `"tombstone"`, until the tombstone commits, which the drain and the pipeline wait give user erasure; `"list"`, until the accumulating replica's list names the subject, as a replica keeps charging a deleted budget or tenant until its next refresh; and `"gone"`, until the subject is gone. `Fresh` adds the returning user's writes, which revision 2's configurations leave out. `Filter` and `Deadline` turn the write filter and the deadline off for the sensitivity checks, and both off is candidate D. `ListStamp` (`"send"` or `"recv"`) and `RunClock` (`"primary"` or `"leader"`) select which clock reading stamps the list and the run's start.

### Actions and the proposal

| Action | Actor | Proposal |
| :-- | :-- | :-- |
| `Gen(r)` | writer on replica `r` | An in-memory charge naming the subject: a charge in flight, a late flush's sums, an accrual, an ingested charge, or a charge against a deleted budget, while `ChargesUntil` allows it. A new charge replaces the one the writer held, which stands for a flush of the older one. |
| `Read(r)` | writer | A read of a record naming the subject from the Redis primary or from Postgres: a checkpoint, a rebuild or restore after a Redis loss, a void, a recovery, a period close, or the leave finisher. |
| `Refresh(r)` | replica | The replica reads the live tombstones from the primary, stamped on its clock before the query is sent (`"send"`) or when the response arrives (`"recv"`). Under `"snapshot"` this starts a new unit of work. A replica may refresh at any instant or never. |
| `SendRedis(r)`, `Deliver` | writer, Redis | The filter drops the write when the list names the subject. The script carries the deadline and runs in Redis at any later instant, also after the client's timeout; it compares the deadline with `TIME` and writes only when it has not passed, and Redis replicates its effect. |
| `PgXid(r)`, `PgCheck(r)`, `PgWrite(r)`, `PgCommit(r)`, `PgAbort(r)` | writer, Postgres | A Postgres write as `PgStatement` describes it. The transaction commits or aborts at any later instant, and the commit checks nothing. |
| `WriteFresh(r)` | returning user | A write of the returning user after the receipt. A replica in the stale-list mode holds it. |
| `Replicate` | Redis | The replica applies the next operation of the replication stream. |
| `RedisLoss`, `RedisFailover` | fault | Every Redis copy is lost; or the replica is promoted with the operations it has applied and the rest are lost. Either fails a run waiting in `WAIT`. A rebuild is a writer that reads Postgres and writes Redis. A failover opens the window that S6 allows until the next orphan scan. |
| `PgFailover` | fault | The synchronous standby is promoted: committed rows and the tombstone survive, open transactions abort, the primary's clock becomes the standby's, a run that has not deleted fails, and an open tombstone transaction aborts. |
| `BeginTombstone`, `CommitTombstone`, `SetEffective` | job | The transaction that writes the tombstone starts (`created_at`) and commits, and revision 3 then sets `effective_at`. A budget deletion (decision 94) and Phase 4 of tenant deletion delete the subject's rows and its computed key with the commit. |
| `StartRun`, `RunWaited`, `RunDelete`, `RunRedelete`, `RunDone` | cleanup pass | A run records its start time and the writers it waits for, waits, deletes the rows and the keys it can compute (and the orphan under `Orphans = "run"`), and waits for `WAIT` or deletes again after the grace. A run qualifies when it started after the horizon. |
| `OrphanScan` | cleanup pass | The orphan scan at its interval, at any instant. It deletes a hash whose partition a live user or tenant tombstone names or whose budget has no row: the orphan key of an erased user, and every key of a deleted budget or tenant. For an erased user it deletes the computed key `"k"` only while the user tombstone is live: afterwards `"k"` names a budget that still exists and a user ID that can return, and no row tells it from the returning user's partition. A scan in a qualifying run (`RunDelete` under `Orphans = "run"`) or at its interval ends a failover's window for S6. |
| `RetireUser`, `Complete` | job | User erasure's end in the order `Order` selects; tenant deletion's Phase 5 after a qualifying run. No step verifies, so the properties are checked without relying on the verification. |
| `RetireKept` | pass | A budget or tenant tombstone retires once the primary's clock reaches `t0 + Retention`, and, with `RetireNeedsRun`, after a qualifying run. |

### Abstraction choices

- **R, S, and the scan interval.** A replica may refresh its list at any instant or never, the pass may start a run whenever it is idle, and the orphan scan may run at any instant. This covers every value of R, S, and `budgets.orphanScanSeconds`, and a Postgres outage of any length, because an outage only stops refreshes. The proposal's bound contains none of them.
- **The job's own deletions.** The deletions of user erasure's steps 6, 16, and 18 are left out, and the qualifying run alone deletes, which keeps leftovers longer.
- **What a tombstone names.** The model assumes that the filter and the pass both recognize every record that names the subject, except for the orphan key `"o"`, which only the orphan scan finds. Whether the enumeration at step 6 and the filter's match are complete is a question about the data model, which the model does not check.
- **Attribution through the session row** (item 6), the per-counter recovery of sums older than D (item 5), and the erasure value are left out. A write whose attribution reads the session row on the primary in its own statement reads nothing stale.
- **Writes are idempotent sets.** A write sets one of the subject's keys or its row; increments and the rest of a multi-part write are left out, because only the presence of a record matters to the properties.
- **One Redis primary and replica**, with one clock offset. Redis Cluster's shards are independent copies of this pair. A Redis restart from an RDB snapshot taken before the run, and `WAITAOF`, are left out; the proposal states the first as an assumption.
- **The returning user's data** is tracked only for S5. A record in the model is always past data, so S2 forbids every record after the receipt.
- **Bounds.** Each configuration bounds the replicas, the instants (`MaxTime`), the instant at which the tombstone's transaction starts (`T0Max`) and the instants until its commit and `effective_at` (`MaxTombGap`), the Redis commands in flight (`MaxNet`), the faults, and the replication stream (`MaxLog`, the state constraint `LogBound`, which drops behaviors whose stream holds more operations). A writer does not send a Redis script whose deadline Redis has already passed, which Redis would refuse; this only shrinks the state space.

## Properties

| Property | Formula | What it states |
| :-- | :-- | :-- |
| S1 | `ReceiptClean` | When user erasure writes its receipt, or tenant deletion enters Phase 5, no Redis key on the primary or the replica and no committed Postgres row names the subject. |
| S2 | `NoRecordAfterReceipt` | After the receipt, no record names the subject: no write recreates one from data read or produced before the deletion, also after the user tombstone is deleted. |
| S3 | `CleanAfterQualifyingRun` | Once a qualifying run has completed, no record names the subject, then and in every later state. For a budget tombstone, which has no wait, this is the guarantee of the budget deletion. |
| S4 | `CleanAfterRetire` | Once the tombstone retires, no record names the subject. |
| S5 | `FreshNeverFiltered` | The filter never drops a write of the returning user (L7). |
| S6 | `CleanAfterFailoverScan` | S3 on a backend without `WAIT`: once a qualifying run has completed, no key on the Redis primary and no committed Postgres row names the subject, except between a Redis failover and the next orphan scan. The Redis replica is left out, because without `WAIT` it holds a deleted key until it applies the deletion; a failover that promotes it opens the window. This is the bound that revision 4 states for a backend without `WAIT` (BE-10). S2, S3, and S4 fail there by design. |
| L1 | `JobCompletes` | Under fairness, user erasure writes its receipt, tenant deletion reaches Phase 5, and a budget tombstone gets a qualifying run. |

The clock is bounded, so L1 cannot require more than that the job waits for nothing but the clock: `JobCompletes` holds when the job completes, or when the behavior reaches `MaxTime` while no run can still start after the horizon or revision 3's wait for the replicas' lists has not passed (`WaitsOnClock`). The fairness of L1 (`LiveSpec`): time advances to `MaxTime`; the tombstone's transaction starts and commits and `effective_at` is set; the pass starts, waits, deletes, and finishes runs; replication applies the stream; every Postgres transaction that has written ends; and the job ends once it may. Writers, deliveries, the orphan scan, and faults have no fairness, and the faults are bounded.

## Configurations

Every configuration fixes D = 1, M = 1, `HorizonTicks` = 3, `StaleAge` = 1, `MaxTombGap` = 1, and the tombstone's transaction starting at instant 0 (`T0Max` = 0). Every configuration before revision 4 sets `Backing = "none"`. Each configuration file starts with a comment that states its purpose.

| Configuration | Revision | Kind | Replicas | Last instant | Differs from its revision by | Expected |
| :-- | :-- | :-- | --: | --: | :-- | :-- |
| `r2_user` | 2 | user | 1 | 7 | Nothing | Fails |
| `r2_h1` | 2 | user | 1 | 7 | `TombTime = "effective"`, so that only H1 remains | Fails S2 |
| `r2_h3` | 2 | user | 1 | 7 | `Inputs = "snapshot"`, so that only H3 remains | Fails |
| `r2_h2` | 2 | budget | 1 | 7 | `Inputs = "snapshot"` and `TombTime = "effective"`, so that only H2 remains | Fails S3 |
| `r3_user_small` | 3 | user | 1 | 8 | Nothing: one Redis loss, the computed key, and the returning user | Holds |
| `r3_wait_failover` | 3 | user | 1 | 8 | One Redis failover in place of the loss | Holds |
| `r3f_charges_gone` | 3 | user | 1 | 8 | `ChargesUntil = "gone"` with the fix of F5 (`Inputs = "snapcharges"`) | Holds |
| `r3f_budget_small` | 3 | budget | 1 | 7 | The fix of F5; a replica charges the deleted budget until its list names it; an orphan partition; no Redis loss | Holds |
| `r3_tenant_small` | 3 | tenant | 1 | 7 | An orphan partition; Phase 2 drained the tenant's sessions; no Redis loss | Holds |
| `r3_live_user_small` | 3 | user | 1 | 7 | L1, no Redis loss | Holds |
| `r3_live_budget` | 3 | budget | 1 | 6 | L1, the computed key only | Holds |
| `r3_live_tenant` | 3 | tenant | 1 | 6 | L1, the computed key only | Holds |
| `r3_user_large` | 3 | user | 1 | 9 | An orphan, two scripts in flight, a Redis loss, a Redis failover, and a Postgres failover; the fix of F5 | Holds |
| `r3_user_two` | 3 | user | 2 | 7 | Two replicas, no fault | Holds |
| `r3_tenant_large`, `r3_budget_large` | 3 | tenant, budget | 1 | 9 | Two scripts in flight, a Redis loss, a Redis failover, and a Postgres failover; the fix of F5 | Holds |
| `r3_live_user_large` | 3 | user | 1 | 7 | L1 with a Redis failover and a Postgres failover; the fix of F5 | Holds |
| `r3_budget_small` | 3 | budget | 1 | 7 | A replica charges the deleted budget until its list names it; an orphan partition; no Redis loss | Fails (F5) |
| `r3_charges_gone` | 3 | user | 1 | 8 | `ChargesUntil = "gone"` | Fails (F5) |
| `r3_created` | 3 | user | 1 | 8 | `TombTime = "created"` (H3) | Fails |
| `r3_skew_over` | 3 | user | 1 | 8 | `Skew = 2`, one tick more than m | Fails |
| `r3_horizon_short` | 3 | user | 1 | 8 | `HorizonTicks = 2`, one tick less than D + 2m | Fails |
| `r3_list_recv` | 3 | user | 1 | 8 | The list stamped when the response arrives | Fails |
| `r3_leader_clock` | 3 | user | 1 | 8 | The run's start read on the leader's clock | Fails |
| `r3_xidcheck` | 3 | user | 1 | 8 | The ID first, then the check without a lock, then the locking write (M1) | Fails |
| `r3_split` | 3 | user | 1 | 8 | The check before the ID, with revision 2's capture (M1) | Fails |
| `r3_no_xmin` | 3 | user | 1 | 8 | No wait for older writers | Fails |
| `r3_no_wait` | 3 | user | 1 | 8 | No `WAIT`, one Redis failover (BE-10) | Fails |
| `r3_regrace` | 3 | user | 1 | 8 | BE-10 (a): a second deletion after a grace, one Redis failover | Fails |
| `r3_order_nowait` | 3 | user | 1 | 8 | The receipt right after the tombstone's deletion (L7) | Fails S5 |
| `r3_order_rev2` | 3 | user | 1 | 8 | Revision 2's order (L7) | Fails S5 |
| `r3_stale_off` | 3 | user | 1 | 8 | BE-7 (c): no stale-list mode | Fails S5 |
| `r3_orphan_interval` | 3 | user | 1 | 8 | BE-5 (c): the orphan scan only at its interval, with an orphan | Fails S1 |
| `r3_cand_d`, `r3_no_deadline`, `r3_no_filter` | 3 | user | 1 | 8 | Candidate D; the filter alone; the deadline alone | Fail |
| `r3_budget_retire_early` | 3 | budget | 1 | 7 | Retirement after the retention without a qualifying run | Fails S4 |
| `r4_budget_retire` | 4 | budget | 1 | 7 | `r3_budget_retire_early` with retirement after a qualifying run (F6), the fix of F5, and a retention of 0 | Holds |
| `r4_budget_nowait` | 4 | budget | 1 | 7 | No `WAIT`, one Redis failover, the orphan scan in each qualifying run and at its interval, and the retired tombstone in the list (BE-10) | Holds S6 |
| `r4_budget_nowait_norows` | 4 | budget | 1 | 7 | As `r4_budget_nowait`, without the retired tombstone in the list | Fails S6 |
| `r4_tenant_nowait` | 4 | tenant | 1 | 7 | As `r4_budget_nowait`, for tenant deletion | Holds S6 |
| `r4_user_nowait` | 4 | user | 1 | 8 | No `WAIT`, one Redis failover, and the orphan scan in each qualifying run and at its interval, with the returning user | Fails S6 (F7) |

Every safety configuration checks `TypeOK` and S1 to S5 and uses `SYMMETRY Symmetry`, except the configurations of a backend without `WAIT` (`r4_*_nowait*`), which check `TypeOK`, S5, and S6; every liveness configuration checks L1 without symmetry. Every configuration applies the state constraint `LogBound`.

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4`, from `https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar`, and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs. It runs TLC on the host's Java: `TLC_JAVA` names the `java` binary, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`. `TLC_DOCKER=1` runs TLC in an `eclipse-temurin:21-jdk` container with no network instead, with the model directory and the jar mounted read-only.

```sh
tests/formal/erasuretombstones/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> [property ...]
tests/formal/erasuretombstones/run.sh <path-to-tla2tools.jar> <output-dir> all
```

With no property named, TLC checks every invariant and property the configuration lists; with properties named, it checks only those. `all` runs every configuration in turn. TLC stops at the first violation, so a run that finds one is repeated with the other checks named. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the JVM heap (default 12g), `TLC_LNCHECK=final` checks the temporal properties once at the end of the run, `TLC_NODEADLOCK=1` turns off TLC's deadlock check, and with `TLC_DOCKER=1`, `TLC_DETACH=1` starts each container detached. The time is bounded and `Refresh` is always enabled, so a deadlock cannot occur and the runs below pass `TLC_NODEADLOCK=1`. The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, the checks, and the start and finish times.

The model belongs to no gate and is run ad hoc. On the owner's workstation, take the shared lock before a run and stop any run at one hour, as `.claude/rules/working-practices.md` states.

## Results

The runs of 2026-11-30 used TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21 (Temurin 21.0.13.1), 8 workers, a 12 GB heap, and `TLC_LNCHECK=final`, one configuration at a time under the workstation lock, each stopped at one hour. The time is the wall time of the run, the JVM's start included. A run that found a violation stopped there, and its state count is the count at that point.

The runs under "Revision 2", "Revision 3", and "Liveness" used the module of revision 3 (commit `1193e6de1`). The runs under "Revision 4" used the module and configurations committed with this README; `r4_budget_nowait_norows`, `r4_budget_nowait`, and the first runs of `r4_user_nowait` started before the change to the scan of an erased user, which does not apply to a budget, and the final run of `r4_user_nowait` used the committed module. "Changes to the module in revision 4" states what changed and why the earlier verdicts stand.

### Revision 2

| Configuration | Distinct states | Time | Verdict |
| :-- | --: | --: | :-- |
| `r2_user` | 688,157 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r2_h1` | 1,457,523 | 5 s | `NoRecordAfterReceipt` (S2) |
| `r2_h3` | 1,060,386 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r2_h2` | 673,726 | 5 s | `CleanAfterQualifyingRun` (S3) |

The model confirms the High findings H1, H2, and H3 of the review of revision 2:

- **H1** (`r2_h1`, S2). A writer reads the user's committed row at instant 0. The tombstone commits, the qualifying run deletes, and the job writes its receipt and retires the tombstone. The writer then refreshes its list, which no longer names the user, and its Postgres write passes the filter and the deadline, which the read did not set, and recreates the row after the receipt. Revision 3's unit of work, which reads its inputs after its snapshot and discards them at the next snapshot, removes this behavior: `r3_user_small` holds.
- **H2** (`r2_h2`, S3). A partition of the deleted budget that exists only in Redis survives the deletion and the qualifying run, because the budget tombstone names no partition and no scan runs. Revision 3's orphan scan in every qualifying run (BE-5 (a)) removes it: `r3_tenant_small` and `r3f_budget_small` hold.
- **H3** (`r2_h3`, S3). The tombstone's transaction starts at instant 0 and commits at instant 1. A charge settled at instant 1, before the commit, gets deadline 3, and a script delayed in the network runs at true time 4 on a Redis clock one tick slow, after the run that started at 4, later than `created_at` + 3, has deleted. Revision 3's `effective_at`, read after the commit, removes it: `r3_user_small` holds, and `r3_created`, revision 3 with the horizon from `created_at`, fails.

`r2_user`, revision 2 as written, fails first on H3.

### Revision 3

| Configuration | Distinct states | Time | Verdict |
| :-- | --: | --: | :-- |
| `r3_user_small` | 24,602,184 | 1 min 20 s | None |
| `r3_wait_failover` | 24,602,220 | 1 min 16 s | None |
| `r3f_charges_gone` | 24,352,527 | 1 min 21 s | None |
| `r3f_budget_small` | 164,742,338 | 16 min 18 s | None |
| `r3_tenant_small` | 166,558,378 | 14 min 38 s | None |
| `r3_created` | 1,828,690 | 10 s | `CleanAfterQualifyingRun` (S3) |
| `r3_skew_over` | 4,540,831 | 15 s | `CleanAfterQualifyingRun` (S3) |
| `r3_horizon_short` | 1,144,676 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r3_list_recv` | 5,354,056 | 40 s | `CleanAfterQualifyingRun` (S3) |
| `r3_leader_clock` | 3,725,917 | 15 s | `CleanAfterQualifyingRun` (S3) |
| `r3_xidcheck` | 4,180,514 | 16 s | `CleanAfterQualifyingRun` (S3) |
| `r3_split` | 1,886,914 | 10 s | `CleanAfterQualifyingRun` (S3) |
| `r3_no_xmin` | 1,804,070 | 10 s | `CleanAfterQualifyingRun` (S3) |
| `r3_no_wait` | 362,656 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r3_regrace` | 1,256,575 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r3_order_nowait` | 3,230,142 | 10 s | `FreshNeverFiltered` (S5) |
| `r3_order_rev2` | 1,931,108 | 10 s | `FreshNeverFiltered` (S5) |
| `r3_stale_off` | 6,742,837 | 20 s | `FreshNeverFiltered` (S5) |
| `r3_stale_off`, S1 to S4 only | 26,113,180 | 1 min 25 s | None |
| `r3_orphan_interval` | 1,401,598 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r3_orphan_interval`, S1 only | 16,366,740 | 45 s | `ReceiptClean` (S1) |
| `r3_charges_gone` | 10,531,083 | 30 s | `CleanAfterQualifyingRun` (S3) |
| `r3_cand_d` | 1,584,016 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r3_no_deadline` | 1,513,601 | 5 s | `CleanAfterQualifyingRun` (S3) |
| `r3_no_filter` | 3,577,077 | 10 s | `CleanAfterQualifyingRun` (S3) |
| `r3_budget_retire_early` | 82,935 | 5 s | `CleanAfterRetire` (S4) |

The items of "For the model" in revision 3:

| Item | Configurations | Result |
| :-- | :-- | :-- |
| The tombstone's effective time (H3) | `r3_user_small`, `r3_created` | Holds with `effective_at`; fails with `created_at`. |
| Snapshot first (H1) | `r3_user_small`, `r2_h1` | Holds for reads from a store. In-memory charges accumulated after the tombstone are a gap (F5). |
| Clocks | `r3_user_small`, `r3_skew_over`, `r3_horizon_short`, `r3_list_recv`, `r3_leader_clock` | Holds at a skew of m; fails at m plus one tick, with a horizon one tick short of D + 2m, with the list stamped when the response arrives, and with the run's start read on the leader's clock. The horizon is tight in the model's discrete time. |
| The qualifying run's transaction wait (M1) | `r3_user_small`, `r3_xidcheck`, `r3_split`, `r3_no_xmin` | Holds when the writer takes its ID first and the statement that checks the deadline holds the lock it writes under. Fails when the check runs before the lock (`r3_xidcheck`: the run's poll finds no older lock holder, deletes, and the writer's row then commits), when the ID follows the check, and without the wait. |
| Redis replication | `r3_user_small`, `r3_wait_failover`, `r3_no_wait`, `r3_regrace` | Holds with `WAIT` across a Redis loss and a Redis failover. Fails without `WAIT`. Fails under BE-10 (a): after the second deletion the replica can still hold the key, and a failover then restores it, which is the residual case that BE-10 (a) states. |
| Retirement order (L7) | `r3_user_small`, `r3_order_nowait`, `r3_order_rev2` | Holds with revision 3's order. Without the wait for the replicas' lists, or with revision 2's order, a replica whose list still names the user drops the returning user's write (S5). |
| Stale lists (BE-7) | `r3_user_small`, `r3_stale_off` | Holds with the stale-list mode. Without it (BE-7 (c)), S1 to S4 still hold (`r3_stale_off` with S5 left out) and only S5 fails: the stale-list mode protects the returning user's writes, and the deadline alone keeps the erasure guarantee. |
| Orphans (H2, BE-5) | `r3_tenant_small`, `r3f_budget_small`, `r3_orphan_interval` | With the scan in the qualifying run, `r3_tenant_small` and `r3f_budget_small` hold. Under BE-5 (c), the scan only at its interval, a hash naming the user is present when the receipt is written (`r3_orphan_interval` with S1 alone fails S1). |

### Findings

- **F5. In-memory charges accumulated after the tombstone commits.** Revision 3 bounds a write by the earlier of its snapshot's time and its oldest in-memory charge's settle time. A charge that a replica accumulates after the tombstone commits, under a list read before it, carries a late settle time and is not filtered when it is accumulated. When the replica flushes it after the tombstone retires, with a new snapshot that no longer names the subject, the write passes the filter and the deadline. For a deleted budget (`r3_budget_small`, found by the run that "Not run on this workstation" describes): a replica whose list is stale, as in BE-7's stale-list mode during a Postgres outage, keeps admitting and charging a deleted budget in memory; after the retention it reconnects and flushes, and the budget's hash exists again until the next orphan scan. For user erasure (`r3_charges_gone`), the same behavior follows when any source accumulates a charge naming the user after the tombstone commits; revision 3 relies on the drain and the pipeline wait to exclude it, and the model holds with that assumption (`r3_user_small`). The fix that the model checks (`Inputs = "snapcharges"`): a replica filters each charge with its current snapshot when it accumulates it, and the charge carries the earlier of its settle time and that snapshot's time. `r3f_charges_gone` holds, and `r3f_budget_small` holds. Revision 4 adopts this fix.
- **F6. A budget or tenant tombstone that retires without a qualifying run** (`r3_budget_retire_early`, S4) leaves what landed before the horizon. Revision 3 refuses a retention shorter than the horizon plus S plus the scan interval, which makes a qualifying run likely before the retention ends but does not require one; a run that a long transaction or a failing Redis keeps from completing lets the tombstone retire first. Retiring only after a qualifying run, as `RetireNeedsRun` does, closes it. Revision 4 adopts this rule, and `r4_budget_retire` holds.
- **F7. An erased user's restored partition on a backend without `WAIT`** (`r4_user_nowait`, S6). The qualifying run deletes the user's partition key at instant 4, and without `WAIT` the replica has not applied the deletion. A Redis failover promotes the replica and restores the key while the user tombstone is live. The job deletes the tombstone (the model has no verification step; in the proposal the case needs the failover after the verification). The orphan scan then runs and does not delete the key, because the key names a budget that still exists and a user ID that can return, and no live tombstone names it any more. Nothing in the proposal deletes the key afterwards. Revision 4 states this as BE-14.
- **The stale-list mode (BE-7).** The model finds that BE-7 (c) does not break S1 to S4. It breaks S5, the returning user's writes, because a replica that keeps writing with a list read before the tombstone's deletion drops them. The proposal's text for BE-7 (c), "This breaks B's guarantee", holds for L7 rather than for the erasure guarantee.

### Changes to the module in revision 4

- The constant `Backing` and the field `b` of a replica's list: under `Backing = "rows"`, a retired budget or tenant tombstone stays in the replicas' list, as item 2 of revision 4 states. Every configuration before revision 4 sets `Backing = "none"`, which leaves its behaviors unchanged.
- The ghost variable `foScan` and the property S6. A Redis failover opens a window that the next orphan scan, at its interval or in a run, closes. `foScan` stays `"none"` in a configuration without a Redis failover.
- The orphan scan of an erased user deletes every key of the user while the user tombstone is live, as the proposal's scan does ("a hash whose partition a live user tombstone names"). The revision-3 module's scan deleted only the orphan key `"o"` of a user, which was stricter than the proposal and let the first runs of `r4_user_nowait` report a restored key while the tombstone was still live. The change adds behaviors to every user configuration and removes none, so every counterexample of the revision-3 module remains a behavior of the revision-4 module. The user configurations whose verdict was "None" were rerun: `r3_user_small`, `r3f_charges_gone`, `r3_wait_failover`, `r3_stale_off` with S1 to S4, and `r3_live_user_small`.
- `OrphanScan` is also enabled when it finds nothing while a failover's window is open, so that S6 sees the scan.
- S6 first required the Redis replica to be clean as well. Its first run (`r4_user_nowait`, 243,584 distinct states) failed at once because, without `WAIT`, the replica holds a deleted key until it applies the deletion, which is the condition the property is about rather than a leftover. S6 now reads the Redis primary and Postgres, and a failover that promotes the replica opens its window.

### Revision 4

| Configuration | Distinct states | Time | Verdict |
| :-- | --: | --: | :-- |
| `r3_user_small` | 41,072,340 | 8 min 22 s | None |
| `r3f_charges_gone` | 40,738,722 | 6 min 22 s | None |
| `r3_wait_failover` | 45,773,185 | 3 min 36 s | None |
| `r3_stale_off`, S1 to S4 only | 42,980,582 | 7 min 42 s | None |
| `r3f_budget_small` | 164,742,338 | 13 min 13 s | None |
| `r3_tenant_small` | 166,558,378 | 19 min 40 s | None |
| `r4_budget_retire` | 164,742,338 | 12 min 32 s | None |
| `r4_budget_nowait` | 467,850,577 | 59 min 34 s | None |
| `r4_tenant_nowait` | 470,441,261 | 55 min 27 s | None |
| `r4_budget_nowait_norows` | 53,005,079 | 4 min 6 s | `CleanAfterFailoverScan` (S6) |
| `r4_user_nowait` | 2,425,424 | 20 s | `CleanAfterFailoverScan` (S6) |

A `go test` run of another session ran beside the reruns of the user configurations without taking the lock, so their times are longer than their state counts suggest. `r3f_budget_small`, `r4_budget_retire`, and `r3_tenant_small` have the same state counts as under the revision-3 module, because their kinds are unaffected by the change to the user scan and they have no failover. `r4_budget_retire` has the state count of `r3f_budget_small`, from which it differs only in its retention of 0 ticks: a qualifying run starts after `t0 + 3` and completes at `t0 + 4` or later, so a retention of up to 4 ticks never delays a retirement.

The items of revision 4:

| Item | Configurations | Result |
| :-- | :-- | :-- |
| F5, the charge filter at accumulation | `r3f_budget_small`, `r3f_charges_gone`; `r3_budget_small`, `r3_charges_gone` | Holds with the fix; fails without it (revision 3's runs). |
| F6, retirement after a qualifying run | `r4_budget_retire`; `r3_budget_retire_early` | Holds with retirement after a qualifying run, at a retention of 0; fails without it. |
| M1, the check under the lock | `r3_user_small`; `r3_xidcheck` | Holds with the check in the locking statement; fails with a check before the lock (revision 3's run). |
| BE-7 (c), no stale-list mode | `r3_stale_off` | S1 to S4 hold, and S5 fails (revision 3's run). |
| BE-10, a backend without `WAIT`, for a deleted budget or tenant | `r4_budget_nowait`, `r4_tenant_nowait`, `r4_budget_nowait_norows` | S6 holds: after a failover, no record of the subject exists on the Redis primary or in Postgres once an orphan scan has run. Without the retired tombstone in the replicas' list, S6 fails: the tombstone retires after the qualifying run, the failover restores the deleted keys, a writer whose new snapshot no longer names the budget reads a restored key, the orphan scan deletes the keys, and the writer's script, sent after the scan, writes the key again. |
| BE-10 (a), a second deletion after a grace | `r3_regrace` | Fails S3 (revision 3's run): the replica can still hold the key after the second deletion. |
| BE-14, an erased user on a backend without `WAIT` (F7) | `r4_user_nowait` | S6 fails. |

### Liveness

| Configuration | Distinct states | Time | Verdict |
| :-- | --: | --: | :-- |
| `r3_live_user_small` | 8,283,917 | 8 min 8 s | None |
| `r3_live_budget` | 24,502,471 | 11 min 47 s | None |
| `r3_live_tenant` | 11,862,093 | 8 min 41 s | None |
| `r3_live_user_small`, revision-4 module | 14,358,753 | 9 min 7 s | None |

The first three rows used the revision-3 module. `r3_live_budget` and `r3_live_tenant` were not rerun: the revision-4 module changes the scan of an erased user only, and adds the window of S6 only with a Redis failover, which neither configuration has.

### Not run on this workstation

The following configurations were not run to completion on the owner's workstation, because they need more than the hour that a run there may take. They are listed for a run on another machine.

| Configuration | Reason |
| :-- | :-- |
| `r3_user_large` | One replica with an orphan, two scripts in flight, and every fault, to instant 9: the smaller `r3_user_small` has 41.1 million states under the revision-4 module, and each added fault and instant multiplies them. |
| `r3_tenant_large`, `r3_budget_large` | `r3_tenant_small` and `r3f_budget_small` have about 165 million states each and take about 15 minutes; the large configurations add every fault and two instants. With a Redis failover added, `r4_budget_nowait` and `r4_tenant_nowait` already have about 470 million states. |
| `r3_live_user_large` | The liveness check of `r3_live_user_small` took 8 minutes on 8.3 million states; the faults multiply the graph TLC has to search for cycles. |
| `r3_user_two` | Run under the revision-3 module and stopped at the one-hour cap with no violation found: 535,777,284 distinct states, 158,098,032 on the queue, and depth 21 at the last progress report. The second replica multiplies the state space of `r3_user_small` by more than twenty. It was not rerun under the revision-4 module, whose user scan enlarges the state space further. |
| `r3_budget_small` | Its counterexample, F5, was found on 2026-11-30 by a run of an earlier version of this module whose orphan scan deleted the orphan key alone, on a configuration with a last instant of 9, a Redis loss, and a retention of 5 ticks (171,064,332 distinct states when it stopped at the violation, 16 min 55 s). The final module's scan does not reach the hash that the flush after the retirement writes until its next run, so the counterexample stands, and the run was not repeated (`.claude/rules/working-practices.md`, "The owner's workstation"). |

Before the runs above, a version of the module with a `Drop` action and two replicas in every configuration reached 42,758,943 distinct states with 17,973,088 on the queue in 16 minutes on `r2_h1` without finishing, and a version of `r3_tenant_small` with a last instant of 8 and a Redis loss reached 266,561,944 distinct states in 38 minutes; both were stopped, and the committed configurations are smaller. A first liveness run (`r3_live_user_small`) failed because the clock bound ended the behavior while revision 3's wait for the replicas' lists was still running; `JobCompletes` now names that case, as "Properties" states.
