# Erasure tombstone model

`ErasureTombstones.tla` is a TLA+ model of candidate B of the proposal "Erasure of quota and budget data: tombstones and one cleanup pass", which answers EW-20 (`issues/ERASE/ERASE-I27-writers-recreate-session-budget-after-erasure-step-16.md`) and EW-23 (`issues/ERASE/ERASE-I23-restore-row-lock-released-with-the-postgres-session.md`). The owner asked for the model before deciding the design. The model checks the guarantee that the proposal states under "Guarantee and bound" for user erasure, and the same mechanism for budget deletion and tenant deletion. Its constants select revision 2, 3, 4, or 4.1 of the proposal, and the variants that the review of revision 2, the section "For the model" of revision 3, and the review of revision 4 ask about.

`ErasureCatchup.tla`, in the same directory, models the budget data of an erased user across the restore catch-up of change 0195, option (c) of O25, against change 0170 as written, which holds no Redis tombstone. "Restore catch-up (`ErasureCatchup.tla`)" at the end of this README states why it is a separate module, and its configurations are the files named `cu_*.cfg`.

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. A change that adopts the design, or edits a rule the model describes, updates the model and reruns it, as "Formal models first" in `.claude/rules/working-practices.md` states.

## Sources the model was read against

| Source | Revision |
| :-- | :-- |
| The proposal "Erasure of quota and budget data: tombstones and one cleanup pass": "Terms", "Candidate B" (items 1 to 9, "Guarantee and bound", "Leftovers that can still exist"), "Candidate D", and "Open decisions" (ER-1 to ER-8) | Revision 2, 2026-11-30 |
| The review of revision 2, "Part 1", findings H1 to H3 | 2026-11-30 |
| The same proposal: "Terms", "Candidate B" (items 1 to 10, "Guarantee and bound", "Assumptions"), "Open decisions" (BE-5, BE-7, BE-8, and BE-10), and "For the model" | Revision 3, 2026-11-30 |
| The same proposal: items 2 to 4 and 9 of "Candidate B", "Guarantee and bound", "Leftovers that can still exist", "Open decisions" (BE-7, BE-10, BE-13, and BE-14), and "Model coverage" | Revision 4, 2026-11-30 |
| The review of revision 4, findings T1 to T13 | 2026-11-30 |
| The same proposal: item 2 of "Candidate B", the receipt, "Open decisions" (BE-14 with option (d), and BE-15), and "Model coverage" | Revision 4.1, 2026-12-01 |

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

The constants select revision 2, 3, 4, or 4.1 of the proposal and the variants that the reviews and revision 3's "For the model" asked about. Revision 4 is revision 3 with `Inputs = "snapcharges"` (F5), `RetireNeedsRun = TRUE` (F6), and, on a Redis backend without `WAIT` (BE-10), `RedisWait = "none"` with `Backing = "rows"`. Revision 4.1 adds the options that the owner is asked about: BE-14 (d) (`CreatedAt`) and BE-15 (b) (`Expire`, with `AssumedLag` and `LagBound`).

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
| `Expire` | `FALSE` | `FALSE` | `TRUE` (revision 4.1, BE-15 (b)): under `Backing = "rows"`, a retired tombstone's identifier leaves the replicas' list (the tombstone becomes `"expired"`) when an orphan scan finds no key of the subject at least `Max(AssumedLag, HorizonTicks)` after the latest deletion of one (`ExpireScan`) |
| `AssumedLag` | 1, unused | 1, unused | The replication lag that the expiry rule of `Expire` assumes, in ticks |
| `LagBound` | `0` | `0` | `0`: the replica applies the stream at any later instant or never. `n >= 1`: the replica applies each operation within `n` ticks of its append, which `Tick` enforces; it states BE-15 (b)'s assumption when it equals `AssumedLag`, and breaks it when it is `0` |
| `ReceiptWait` | 2 | 2 (`StaleAge + M`) | 3 (revision 4.1, `StaleAge + 2M`): the wait from the user tombstone's deletion to the receipt, on the primary's clock, which covers a Postgres failover whose new primary's clock is ahead of the old one's (F8) |
| `CreatedAt` | `"off"` | `"off"` | Revision 4.1, BE-14 (d): `"qualified"`, each key and row carries a `createdAt`, the qualifying run's start is recorded as the cutoff when the run qualifies, and a reader, a Postgres statement, and the orphan scan treat an erased user's key or row whose `createdAt` precedes the cutoff minus `M` as a leftover; `"completed"`, the same with the cutoff visible only once the job has completed |

`ChargesUntil` states until when a source can accumulate an in-memory charge naming the subject: `"tombstone"`, until the tombstone commits, which the drain and the pipeline wait give user erasure; `"list"`, until the accumulating replica's list names the subject, as a replica keeps charging a deleted budget or tenant until its next refresh; and `"gone"`, until the subject is gone. `Fresh` adds the returning user's writes, which revision 2's configurations leave out. `Filter` and `Deadline` turn the write filter and the deadline off for the sensitivity checks, and both off is candidate D. `ListStamp` (`"send"` or `"recv"`) and `RunClock` (`"primary"` or `"leader"`) select which clock reading stamps the list and the run's start.

### Actions and the proposal

| Action | Actor | Proposal |
| :-- | :-- | :-- |
| `Gen(r)` | writer on replica `r` | An in-memory charge naming the subject: a charge in flight, a late flush's sums, an accrual, an ingested charge, or a charge against a deleted budget, while `ChargesUntil` allows it. A new charge replaces the one the writer held, which stands for a flush of the older one. |
| `Read(r)` | writer | A read of a record naming the subject from the Redis primary or from Postgres: a checkpoint, a rebuild or restore after a Redis loss, a void, a recovery, a period close, or the leave finisher. Under `CreatedAt # "off"` the writer picks the key or the row it reads, carries the earliest `createdAt` it read (`wc`), treats an erased user's leftover as absent, and reads nothing more once its Postgres statement has passed its check. |
| `Refresh(r)` | replica | The replica reads the live tombstones from the primary, stamped on its clock before the query is sent (`"send"`) or when the response arrives (`"recv"`). Under `"snapshot"` this starts a new unit of work. A replica may refresh at any instant or never. |
| `SendRedis(r)`, `Deliver` | writer, Redis | The filter drops the write when the list names the subject. The script carries the deadline and runs in Redis at any later instant, also after the client's timeout; it compares the deadline with `TIME` and writes only when it has not passed, and Redis replicates its effect. A script that creates a key sets its `createdAt` to the earlier of the value it carries and `TIME` (`HSETNX`); a key that exists keeps its own. |
| `PgXid(r)`, `PgCheck(r)`, `PgWrite(r)`, `PgCommit(r)`, `PgAbort(r)` | writer, Postgres | A Postgres write as `PgStatement` describes it. The transaction commits or aborts at any later instant, and the commit checks nothing. Under `CreatedAt # "off"`, the statement that checks the deadline also refuses a row whose carried `createdAt` precedes the cutoff, and the committed row carries that `createdAt`. |
| `WriteFresh(r)` | returning user | A write of the returning user after the receipt. A replica in the stale-list mode holds it. The write lands in the user's partition key `"k"`: when a key restored from the past holds it, the write adds to that key (`freshMixed`); otherwise it creates the partition, whose `createdAt` must not count as a leftover under `CreatedAt # "off"` (S5). The returning user's keys are not otherwise tracked. |
| `Replicate` | Redis | The replica applies the next operation of the replication stream. |
| `RedisLoss`, `RedisFailover` | fault | Every Redis copy is lost; or the replica is promoted with the operations it has applied and the rest are lost. Either fails a run waiting in `WAIT`. A rebuild is a writer that reads Postgres and writes Redis. A failover opens the window that S6 allows until the next orphan scan. |
| `PgFailover` | fault | The synchronous standby is promoted: committed rows and the tombstone survive, open transactions abort, the primary's clock becomes the standby's, a run that has not deleted fails, and an open tombstone transaction aborts. |
| `BeginTombstone`, `CommitTombstone`, `SetEffective` | job | The transaction that writes the tombstone starts (`created_at`) and commits, and revision 3 then sets `effective_at`. A budget deletion (decision 94) and Phase 4 of tenant deletion delete the subject's rows and its computed key with the commit. |
| `StartRun`, `RunWaited`, `RunDelete`, `RunRedelete`, `RunDone` | cleanup pass | A run records its start time and the writers it waits for, waits, deletes the rows and the keys it can compute (and the orphan under `Orphans = "run"`), and waits for `WAIT` or deletes again after the grace. A run qualifies when it started after the horizon, and under `CreatedAt # "off"` the job records the run's start as the cutoff (`cut`). |
| `OrphanScan` | cleanup pass | The orphan scan at its interval, at any instant. It deletes a hash whose partition a live user or tenant tombstone names or whose budget has no row: the orphan key of an erased user, and every key of a deleted budget or tenant. For an erased user it deletes the computed key `"k"` only while the user tombstone is live: afterwards `"k"` names a budget that still exists and a user ID that can return, and no row tells it from the returning user's partition, unless `CreatedAt # "off"` marks it as a leftover. A scan in a qualifying run (`RunDelete` under `Orphans = "run"`) or at its interval ends a failover's window for S6. |
| `RetireUser`, `Complete` | job | User erasure's end in the order `Order` selects; tenant deletion's Phase 5 after a qualifying run. No step verifies, so the properties are checked without relying on the verification. |
| `RetireKept` | pass | A budget or tenant tombstone retires once the primary's clock reaches `t0 + Retention`, and, with `RetireNeedsRun`, after a qualifying run. |
| `ExpireScan` | cleanup pass | Under `Expire` (BE-15 (b)): an orphan scan that finds no key of the deleted budget or tenant on the Redis primary, at least `Max(AssumedLag, HorizonTicks)` after the latest deletion of one (`lastDel`), expires the retired tombstone, whose identifier then leaves the replicas' lists at their next refresh. |
| `Tick` | time | Advances the true time by one instant. Under `LagBound >= 1` it waits until the replica has applied every operation of the stream that is `LagBound` ticks old. |

### Abstraction choices

- **R, S, and the scan interval.** A replica may refresh its list at any instant or never, the pass may start a run whenever it is idle, and the orphan scan may run at any instant. This covers every value of R, S, and `budgets.orphanScanSeconds`, and a Postgres outage of any length, because an outage only stops refreshes. The proposal's bound contains none of them.
- **The job's own deletions.** The deletions of user erasure's steps 6, 16, and 18 are left out, and the qualifying run alone deletes, which keeps leftovers longer.
- **What a tombstone names.** The model assumes that the filter and the pass both recognize every record that names the subject, except for the orphan key `"o"`, which only the orphan scan finds. Whether the enumeration at step 6 and the filter's match are complete is a question about the data model, which the model does not check.
- **Attribution through the session row** (item 6), the per-counter recovery of sums older than D (item 5), and the erasure value are left out. A write whose attribution reads the session row on the primary in its own statement reads nothing stale.
- **Writes are idempotent sets.** A write sets one of the subject's keys or its row; increments and the rest of a multi-part write are left out, because only the presence of a record matters to the properties.
- **One Redis primary and replica**, with one clock offset. Redis Cluster's shards are independent copies of this pair. A Redis restart from an RDB snapshot taken before the run, and `WAITAOF`, are left out; the proposal states the first as an assumption.
- **The returning user's data** is tracked only for S5 and `FreshNotMixed`. A record in the model is always past data, so S2 forbids every record after the receipt. A returning user's partition is not a key of the model: a failover that restores a past key beside it, or loses it, is left out.
- **`createdAt`** (revision 4.1). Each key on the Redis primary and on the replica, each operation of the replication stream, and the Postgres row carry a `createdAt` on the clock of the store that set it; a key that existed before the behavior carries one earlier than every instant. The value is kept only for present keys. Under `CreatedAt = "off"` every `createdAt` stays at that initial value, so configurations before revision 4.1 have the same states as before.
- **Replication lag** (revision 4.1). Each operation of the stream records the instant it was appended only under `LagBound >= 1`; otherwise it records 0, which leaves configurations before revision 4.1 unchanged.
- **Bounds.** Each configuration bounds the replicas, the instants (`MaxTime`), the instant at which the tombstone's transaction starts (`T0Max`) and the instants until its commit and `effective_at` (`MaxTombGap`), the Redis commands in flight (`MaxNet`), the faults, and the replication stream (`MaxLog`, the state constraint `LogBound`, which drops behaviors whose stream holds more operations). A writer does not send a Redis script whose deadline Redis has already passed, which Redis would refuse; this only shrinks the state space.

## Properties

| Property | Formula | What it states |
| :-- | :-- | :-- |
| S1 | `ReceiptClean` | When user erasure writes its receipt, or tenant deletion enters Phase 5, no Redis key on the primary or the replica and no committed Postgres row names the subject. |
| S2 | `NoRecordAfterReceipt` | After the receipt, no record names the subject: no write recreates one from data read or produced before the deletion, also after the user tombstone is deleted. |
| S3 | `CleanAfterQualifyingRun` | Once a qualifying run has completed, no record names the subject, then and in every later state. For a budget tombstone, which has no wait, this is the guarantee of the budget deletion. |
| S4 | `CleanAfterRetire` | Once the tombstone retires, no record names the subject. |
| S5 | `FreshNeverFiltered` | The filter never drops a write of the returning user (L7), and, under `CreatedAt # "off"`, no partition the returning user creates counts as a leftover. |
| (cost) | `FreshNotMixed` | The returning user's write never lands in a key restored from before the erasure. It is checked to show that BE-14 (d)'s cost can occur: the next orphan scan deletes such a key with the returning user's charge in it. |
| S6 | `CleanAfterFailoverScan` | S3 on a backend without `WAIT`: once a qualifying run has completed, no key on the Redis primary and no committed Postgres row names the subject, except between a Redis failover and the next orphan scan. The Redis replica is left out, because without `WAIT` it holds a deleted key until it applies the deletion; a failover that promotes it opens the window. This is the bound that revision 4 states for a backend without `WAIT` (BE-10). S1, S2, S3, and S4 fail there by design: S1 and S2 read the replica, and S3 and S4 allow no window. |
| L1 | `JobCompletes` | Under fairness, user erasure writes its receipt, tenant deletion reaches Phase 5, and a budget tombstone gets a qualifying run. |

The clock is bounded, so L1 cannot require more than that the job waits for nothing but the clock: `JobCompletes` holds when the job completes, or when the behavior reaches `MaxTime` while no run can still start after the horizon or revision 3's wait for the replicas' lists has not passed (`WaitsOnClock`). The fairness of L1 (`LiveSpec`): time advances to `MaxTime`; the tombstone's transaction starts and commits and `effective_at` is set; the pass starts, waits, deletes, and finishes runs; replication applies the stream; every Postgres transaction that has written ends; and the job ends once it may. Writers, deliveries, the orphan scan, and faults have no fairness, and the faults are bounded.

## Configurations

Every configuration fixes D = 1, M = 1, `HorizonTicks` = 3, `StaleAge` = 1, `MaxTombGap` = 1, and the tombstone's transaction starting at instant 0 (`T0Max` = 0). Every configuration before revision 4 sets `Backing = "none"`. Every configuration before revision 4.1 sets `Expire = FALSE`, `AssumedLag = 1`, `LagBound = 0`, and `CreatedAt = "off"`. Every configuration sets `ReceiptWait = 2`, revision 4's wait, except `r41_user_pgfo_wait`, `r3_user_large`, and `r3_live_user_large`, which include a Postgres failover and set revision 4.1's wait of 3. Each configuration file starts with a comment that states its purpose.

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
| `r41_user_pgfo` | 4.1 | user | 1 | 8 | `r3_user_small` with revision 4's charge rule (`Inputs = "snapcharges"`) and one Postgres failover in place of the Redis loss, with revision 4's wait before the receipt | Fails S5 (F8); S1 to S4 hold |
| `r41_user_pgfo_wait` | 4.1 | user | 1 | 8 | `r41_user_pgfo` with revision 4.1's wait (`ReceiptWait = 3`) | Holds |
| `r41_user_orphan` | 4.1 | user | 1 | 8 | `r3_user_small` with revision 4's charge rule and the orphan key `"o"` | Holds |
| `r41_user_d` | 4.1 | user | 1 | 8 | `r4_user_nowait` with BE-14 (d), the cutoff recorded when the run qualifies (`CreatedAt = "qualified"`) | Holds S5 and S6; fails `FreshNotMixed` (the cost) |
| `r41_user_d7` | 4.1 | user | 1 | 7 | `r41_user_d` to instant 7 | Holds S5 and S6 |
| `r41_user_d_small` | 4.1 | user | 1 | 7 | `r41_user_d7` with a replication stream of at most two operations (`MaxLog = 2`) | Holds S5 and S6 |
| `r41_user_d_completed` | 4.1 | user | 1 | 7 | As `r41_user_d7`, with the cutoff visible only once the job has completed | Fails S6 |
| `r41_budget_wait_failover` | 4.1 | budget | 1 | 7 | `r4_budget_retire` (`WAIT`, no retained identifier, a retention of 0) with one Redis failover (BE-15 (a)) | Holds |
| `r41_budget_expire` | 4.1 | budget | 1 | 8 | `r4_budget_nowait` with a retention of 0 and the retained identifier expiring after a scan that finds nothing (`Expire`), with a replica lag of at most the assumed 1 tick (BE-15 (b)); the computed key only and no charge after the tombstone commits, to fit the hour | Holds S6 |
| `r41_budget_expire_nolag` | 4.1 | budget | 1 | 7 | As `r41_budget_expire` to instant 7, with a replica whose lag the assumption does not bound (`LagBound = 0`) | Fails S6 |

Every safety configuration checks `TypeOK` and S1 to S5 and uses `SYMMETRY Symmetry`, except the configurations of a backend without `WAIT` (`r4_*_nowait*`, `r41_user_d*`, and `r41_budget_expire*`), which check `TypeOK`, S5, and S6; every liveness configuration checks L1 without symmetry. Every configuration applies the state constraint `LogBound`.

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4`, from `https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar`, and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs. It runs TLC on the host's Java: `TLC_JAVA` names the `java` binary, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`. `TLC_DOCKER=1` runs TLC in an `eclipse-temurin:21-jdk` container with no network instead, with the model directory and the jar mounted read-only.

```sh
tests/formal/erasuretombstones/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> [property ...]
tests/formal/erasuretombstones/run.sh <path-to-tla2tools.jar> <output-dir> all
```

With no property named, TLC checks every invariant and property the configuration lists; with properties named, it checks only those. `all` runs every configuration in turn. TLC stops at the first violation, so a run that finds one is repeated with the other checks named. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the JVM heap (default 12g), `TLC_LNCHECK=final` checks the temporal properties once at the end of the run, `TLC_NODEADLOCK=1` turns off TLC's deadlock check, and with `TLC_DOCKER=1`, `TLC_DETACH=1` starts each container detached. The time is bounded and `Refresh` is always enabled, so a deadlock cannot occur and the runs below pass `TLC_NODEADLOCK=1`. On the host, the runner removes its work directory and the TLC state in it when the run ends, including a run stopped by INT or TERM, and it refuses to start when the volume holding the directory that `mktemp -d` makes has less than `TLC_MIN_FREE_GB` GiB free (default 100). The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, the checks, and the start and finish times.

The model belongs to no gate and is run ad hoc. On the owner's workstation, take the shared lock before a run and stop any run at one hour, as `.claude/rules/working-practices.md` states.

## Results

The runs of 2026-11-30 and 2026-12-01 used TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21 (Temurin 21.0.13.1), 8 workers, a 12 GB heap, and `TLC_LNCHECK=final`, one configuration at a time under the workstation lock, each stopped at one hour. The time is the wall time of the run, the JVM's start included. A run that found a violation stopped there, and its state count is the count at that point.

The runs under "Revision 2", "Revision 3", and "Liveness" used the module of revision 3 (commit `1193e6de1`). The runs under "Revision 4" used the module and configurations committed with this README; `r4_budget_nowait_norows`, `r4_budget_nowait`, and the first runs of `r4_user_nowait` started before the change to the scan of an erased user, which does not apply to a budget, and the final run of `r4_user_nowait` used the committed module. "Changes to the module in revision 4" states what changed and why the earlier verdicts stand. The runs under "Revision 4.1" used the module and configurations committed with revision 4.1 of this README, and "Changes to the module in revision 4.1" states why the earlier verdicts stand under it.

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
- **F8. The wait before the receipt across a Postgres failover** (`r41_user_pgfo`, S5). The job deletes the user tombstone at instant 4 on the old primary's clock. A replica whose clock is one tick ahead read its list in the same instant, before the deletion. A Postgres failover promotes a standby whose clock is one tick ahead of the old primary's, so revision 4's wait, the stale-list age plus m, ends one tick early in true time. The job writes the receipt while the replica's list, read before the deletion, is still fresh, and the replica drops the returning user's write. S1 to S4 hold in the same configuration. Revision 4.1 waits the stale-list age plus 2m (`ReceiptWait = 3`), and `r41_user_pgfo_wait` holds.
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

### Changes to the module in revision 4.1

- The constants `CreatedAt` (BE-14 (d)), `Expire` and `AssumedLag` (BE-15 (b)), `LagBound`, and `ReceiptWait`, with the variables `rpc`, `rrc`, `wc`, `pgc`, `cut`, `lastDel`, and `freshMixed`, the action `ExpireScan`, the tombstone state `"expired"`, and the check `FreshNotMixed`. "Revisions and variants" and "Actions and the proposal" describe them.
- Every configuration before revision 4.1 sets the new constants to values under which each new variable keeps its initial value: `CreatedAt = "off"`, `Expire = FALSE`, and `LagBound = 0`, with `ReceiptWait = 2`, revision 4's wait. The operations of the replication stream carry two more fields, which stay constant under those values. Those configurations therefore have the states they had under the revision-4 module, which the rerun of `r3_wait_failover` confirms (45,773,185 distinct states in 3 min 11 s, the count of its revision-4 run, with no violation).
- `ReceiptWait` was added after F8. The runs of revision 4.1 that started before it (`r41_user_pgfo`, both forms; `r41_user_orphan`; `r41_user_d`; `r41_user_d7`; `r41_user_d_completed`; and `r41_user_d` with `FreshNotMixed`) used the module's earlier wait of `StaleAge + M`, which is `ReceiptWait = 2`, the value their committed configurations set.
- A first version of the module counted a hash as a leftover while no cutoff was recorded. Its runs of `r41_user_d_completed` (128,264,624 distinct states, no violation) and of `r41_user_d` with `FreshNotMixed` were discarded and rerun under the committed module.

### Revision 4.1

| Configuration | Distinct states | Time | Verdict |
| :-- | --: | --: | :-- |
| `r41_user_pgfo` | 36,936,659 | 2 min 15 s | `FreshNeverFiltered` (S5) |
| `r41_user_pgfo`, S1 to S4 only | 161,351,809 | 11 min 23 s | None |
| `r41_user_pgfo_wait` | 159,678,353 | 11 min 18 s | None |
| `r41_user_orphan` | 318,191,070 | 35 min 3 s | None |
| `r41_user_d`, `TypeOK` and `FreshNotMixed` | 23,135,873 | 2 min 21 s | `FreshNotMixed` |
| `r41_user_d` | 462,752,145 | 60 min, stopped | None found; depth 28, 93,723,600 on the queue |
| `r41_user_d7` | 567,489,998 | 60 min, stopped | None found; depth 32, 51,548,886 on the queue |
| `r41_user_d_small` | 483,679,101 | 49 min 21 s | None |
| `r41_user_d_completed` | 3,154,733 | 15 s | `CleanAfterFailoverScan` (S6) |
| `r41_budget_wait_failover` | 418,041,706 | 47 min 30 s | None |
| `r41_budget_expire` | 54,803,379 | 3 min 30 s | None |
| `r41_budget_expire_nolag` | 83,093,822 | 4 min 56 s | `CleanAfterFailoverScan` (S6) |
| `r41_budget_expire_nolag`, first form | 324,268,632 | 42 min 3 s | Stopped: the disk filled with TLC's queue; no violation found to depth 22 |

The first form of `r41_budget_expire_nolag` had the orphan key and charges until the replica's list names the budget; the committed form has the computed key only and no charge after the tombstone commits, as `r41_budget_expire` has, and found its counterexample at depth 23.

The items of revision 4.1:

| Item | Configurations | Result |
| :-- | :-- | :-- |
| F8, the wait before the receipt across a Postgres failover | `r41_user_pgfo`, `r41_user_pgfo_wait` | With the stale-list age plus m, S5 fails and S1 to S4 hold; with plus 2m, all hold. |
| User erasure with the orphan key under revision 4's charge rule (T7) | `r41_user_orphan` | Holds. |
| BE-14 (d) | `r41_user_d_small`, `r41_user_d7`, `r41_user_d`, `r41_user_d_completed` | With the cutoff recorded when the run qualifies, S5 and S6 hold to instant 7 with a stream of two operations (`r41_user_d_small`); with a stream of three, to instants 7 and 8, no violation was found before the one-hour cap. With the cutoff visible only once the job has completed, S6 fails: a failover restores the user's key after the qualifying run, the job deletes the tombstone, and an orphan scan before the job completes does not recognize the key. |
| BE-14 (d)'s cost | `r41_user_d` with `FreshNotMixed` | The returning user's charge lands in the restored hash: the failover restores the user's key after the qualifying run, the job deletes the tombstone and completes, and the returning user writes before any orphan scan. |
| BE-15 (a), no retained identifier with `WAIT` | `r41_budget_wait_failover` | S1 to S5 hold for budget deletion with a Redis failover and no retained identifier, because the qualifying run confirmed that the replica applied its deletions. |
| BE-15 (b), expiry after a scan that finds nothing | `r41_budget_expire`, `r41_budget_expire_nolag` | S6 holds when the replica's lag is within the assumed bound. Without the bound, S6 fails. The counterexample without the assumption: the qualifying run's deletion is never applied by the replica, the identifier expires at instant 7 after a scan that finds nothing, a failover restores the key, a writer whose new snapshot no longer names the budget reads it, the orphan scan deletes it, and the writer's script writes it again after the scan. |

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
| `r41_budget_expire` with the orphan key and charges until the replica's list names the budget | The form of `r4_budget_nowait`. The first form of `r41_budget_expire_nolag`, with those, reached 324,268,632 distinct states in 42 minutes and stopped when TLC's queue filled the disk. No configuration file is committed for it. |
| `r41_user_d`, `r41_user_d7` | BE-14 (d) with a replication stream of three operations, to instants 8 and 7: stopped at the one-hour cap with no violation found, at 462,752,145 distinct states (depth 28, 93,723,600 on the queue) and 567,489,998 (depth 32, 51,548,886 on the queue). `r41_user_d_small`, with a stream of two operations, finished. |
| `r3_user_two` | Run under the revision-3 module and stopped at the one-hour cap with no violation found: 535,777,284 distinct states, 158,098,032 on the queue, and depth 21 at the last progress report. The second replica multiplies the state space of `r3_user_small` by more than twenty. It was not rerun under the revision-4 module, whose user scan enlarges the state space further. |
| `r3_budget_small` | Its counterexample, F5, was found on 2026-11-30 by a run of an earlier version of this module whose orphan scan deleted the orphan key alone, on a configuration with a last instant of 9, a Redis loss, and a retention of 5 ticks (171,064,332 distinct states when it stopped at the violation, 16 min 55 s). The final module's scan does not reach the hash that the flush after the retirement writes until its next run, so the counterexample stands, and the run was not repeated (`.claude/rules/working-practices.md`, "The owner's workstation"). |

Before the runs above, a version of the module with a `Drop` action and two replicas in every configuration reached 42,758,943 distinct states with 17,973,088 on the queue in 16 minutes on `r2_h1` without finishing, and a version of `r3_tenant_small` with a last instant of 8 and a Redis loss reached 266,561,944 distinct states in 38 minutes; both were stopped, and the committed configurations are smaller. A first liveness run (`r3_live_user_small`) failed because the clock bound ended the behavior while revision 3's wait for the replicas' lists was still running; `JobCompletes` now names that case, as "Properties" states.

## Restore catch-up (`ErasureCatchup.tla`)

### Why a separate module

"Validation owed" in `changes/0195-retire-lenny-ops/steps.md` asks this model to gain the counter rebuild of the restore catch-up of O25 (c) and the replayed erasure, and to rerun the configurations that check the write filter and the cleanup pass. `ErasureTombstones.tla` models candidate B, which change 0170 adopts only when the owner settles BE-1 as (b). On 2026-12-02 BE-1 is open on the M3 readiness decision page, no change records it, and `changes/0170-budgets/decisions.md` holds no tombstone, filter, or cleanup pass. 0170 as written fences each writer instead: the fences of "BG-9" **User erasure.** (BGR-15 to BGR-18) read the user's `processing_restricted` flag and completed erasure jobs on the Postgres primary, and the rebuild of **A Redis loss.** takes the larger of the checkpoint and the durable records. The revision-6 entry of `changes/0195-retire-lenny-ops/review-history.md` ("Found while revising") records the same.

`ErasureTombstones.tla` cannot represent that design. Its writers are filtered by a list of tombstones and bounded by a write deadline, its cleanup pass waits for a horizon, and it has no user row, no restriction flag, no job row, and no row lock. `ErasureCatchup.tla` therefore models the catch-up against 0170 as written. The configurations of `ErasureTombstones.tla` were not rerun, because that module is unchanged. `run.sh` checks a configuration whose name starts with `cu_` against `ErasureCatchup.tla`, and every other configuration against `ErasureTombstones.tla`.

If BE-1 is settled as (b), the catch-up maps onto behaviors `ErasureTombstones.tla` already checks. The restored checkpoint is the committed row that `Init` holds (`pg = TRUE`). Step 4's rebuild is a writer that reads that row and writes the user's key before the replayed tombstone commits (`Read` and `SendRedis` before `BeginTombstone`), and its write carries the write deadline as every budget write does. The replayed erasure is the job from `"pre"`. The writers wait during the catch-up, which removes behaviors and adds none. The one new case is spend of the returning user that Redis already holds when the replay starts, which the replayed cleanup pass deletes. That is the cost that `cu_fresh` below finds under 0170 as written.

### Sources

| Source | Revision |
| :-- | :-- |
| `changes/0195-retire-lenny-ops/change.md`, "LR-6 proposed revision (O25 (c)): catch-up at startup": "Who waits", "Catch-up" (fencing and steps 1 to 8), the table "Redis after a rewind", and "Formal models" | Revision 9, 2026-12-02 |
| `changes/0195-retire-lenny-ops/steps.md`, "Validation owed" | 2026-12-02 |
| `changes/0170-budgets/change.md`, "BG-9": **User erasure.** (the periodic checkpoint, the rebuild, the fail-open flush, the recovery sweep, and order), **A Redis loss.**, and BGR-10 and BGR-15 to BGR-18 | `main`, 2026-12-02 |
| `spec/12_storage-architecture.md`, §12.4 **Quota counter reconciliation after fail-open:** and §12.8 **Lifecycle fence and drain.** (*Periodic writers.*) | `main`, 2026-12-02 |

### What the module covers

Postgres has been restored to a time T before the erasure of user u completed, and the journal holds the erasure's entry that the restored database lacks. Redis was not restored. It holds what it held when the deployer stopped Lenny, after the original erasure deleted u's counters. Two partitions are modelled: `"u"`, a partition that names u, whose content is a set of tags (`"old"`, data from before the erasure, and `"fresh"`, spend of the returning user after the erasure), and `"v"`, a partition of a user who is not erased, whose counter is a number. The restored database holds u's checkpoint (`pgu = {"old"}`) and v's checkpoint at T (1). Redis holds v's counter at the stop (2), one unit having been spent after T.

| Action | Source | What it does |
| :-- | :-- | :-- |
| `Step4(p)` | Step 4 and "Redis after a rewind" | Sends the rebuild of partition `p` as the larger of the Redis value and the restored checkpoint, unless the fence of BGR-15, read on the restored database, holds for u. Under `SkipErased` it leaves u out. |
| `Replay` | Steps 5 and 6 | Deletes u's budget rows (BGR-16), clears the flag, leaves a completed job row under `ReplayJobRow`, and deletes u's Redis counters on the primary under `ReplayRedis`. |
| `WaitDone` | (option) | Under `CatchupWait`, returns once the replica has applied the deletion. A Redis loss or failover while it waits sends the catch-up back to the replay. |
| `Finish` | Step 8 | Sends the rebuild of u's counter under the fence, and finishes the catch-up. |
| `Deliver`, `Replicate`, `RedisLoss`, `RedisFailover` | Redis | A command runs on the primary, which replicates its effect. A loss empties every copy. A failover promotes the replica with what it has applied. |
| `ChargeV` | Writers | A charge to v, after the catch-up, or during it from a writer that a skipped step 1 left running (`OldPods`, sub-choice B13). |
| `CheckpointU` | **The periodic checkpoint.** | Copies u's counter into Postgres after the catch-up unless the flag is set. Its job read compares the completion with the pass start minus the margin, so a replayed completion fences no later pass. |
| `RebuildU` | **The rebuild.** | Rebuilds u's counter after the catch-up, after a Redis loss or on a reconcile, unless the flag is set or a completed job row exists. The period in which the erasure completed stays open in every behavior. |

The constants select the design as written and the options below.

| Constant | Design as written | Option |
| :-- | :-- | :-- |
| `SkipErased` | `FALSE` | `TRUE`: step 4 leaves out every partition that names a user whose erasure entry step 1 recorded as missing. |
| `ReplayRedis` | `TRUE` ("the partitions of an erased user are deleted by the replay (step 6)") | `FALSE`: the replay deletes no Redis counter. |
| `ReplayJobRow` | `FALSE` (the design does not say) | `TRUE`: the replay leaves a completed erasure job row. |
| `CatchupWait` | `FALSE` (the design names no `WAIT`) | `TRUE`: `WAIT` after the replay's deletion. |
| `Atomic` | `FALSE` (§12.4 writes `MAX(...)` as a value) | `TRUE`: the script that writes the counter takes the larger of the counter and the value it carries. |
| `LateDelivery` | `TRUE` (0170 "Order": a command that reaches Redis after the client's timeout) | `FALSE`: every step waits for its replies. |
| `OldPods` | `FALSE` (step 1 is done) | `TRUE`: a skipped step 1. |
| `Leftover`, `Fresh`, `RestoredRestricted` | `FALSE` | Redis holds a leftover of u, or the returning user's spend, when Lenny stops; the restored database holds u's row with the flag set (T fell inside the erasure job). |

### Abstractions

- **Values.** u's data is a set of tags and v's counter a number up to `MaxSpend` (4). The larger of two tag sets is their union.
- **A catch-up restart and a stale owner.** Each step is keyed to the rewind and idempotent, so a restart repeats an unfinished step, which the model's steps already allow. The fencing generation stops a stale owner's Postgres transactions, and its Redis commands are the commands in flight, which `LateDelivery` lets land at any later instant.
- **Time.** The model has no clock. The fence's comparison with the pipeline wait margin is reduced to two cases: a completed job row fences the rebuild for the period, and it fences no periodic checkpoint after the catch-up.
- **Writers of u after the catch-up** are the periodic checkpoint and the rebuild. The returning user's charges after the catch-up are left out, because nothing deletes them after the catch-up.
- **Bounds.** `MaxNet` = 2, `MaxLog` = 3 (`LogBound`, a state constraint, as in `ErasureTombstones.tla`), and at most one Redis loss and one Redis failover.

### Properties

| Name | Property |
| :-- | :-- |
| C1 `CatchupClean` | When the catch-up finishes, no datum of u from before the erasure is on the Redis primary, on the Redis replica, or in Postgres. |
| C2 `CleanAfterCatchup` | After the catch-up, no such datum is in any store or in a Redis command in flight. |
| C3 `FenceHolds` | No periodic checkpoint and no rebuild after the catch-up writes u's data from before the erasure: the fences of BGR-15 still refuse it. |
| C4 `NoSpendLost` | Unless a Redis fault lost spend, v's counter is at least the spend Lenny accepted: the larger-of rule keeps the spend after T. |
| C5 `FreshKept` | (cost) No step of the catch-up deletes or overwrites the returning user's spend. |
| L1 `CatchupFinishes` | The catch-up finishes, under weak fairness of its steps, `Deliver`, and `Replicate`. |

### Results of 2026-12-02

TLC `v1.7.4` (SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`), Java 21 (Temurin 21.0.13.1), 8 workers, a 12 GB heap, and `TLC_NODEADLOCK=1`, one configuration at a time under the workstation lock. The time is the wall time of the run, the JVM's start included. A run that found a violation stopped there, and its state count is the count at that point. Every configuration has at most one Redis loss and one Redis failover unless its row says "no fault", and the design as written has late commands and no `WAIT`.

| Configuration | Constants changed from the design as written | Distinct states | Time | Verdict |
| :-- | :-- | --: | --: | :-- |
| `cu_design_wait` | `WAIT`, no late command | 1,305 | 2 s | Holds C1 to C4 |
| `cu_live` | as `cu_design_wait`, `LiveSpec` | 1,305 | 1 s | Holds L1 |
| `cu_design_nowait` | no late command | 213 | 1 s | Fails C1 (K1) |
| `cu_design_late` | `WAIT`; no fault | 94 | 1 s | Fails C2 (K2) |
| `cu_skip_nowait` | `SkipErased`, `Atomic` | 1,980 | 1 s | Holds C1 to C4 |
| `cu_skip_leftover_nowait` | as `cu_skip_nowait`, `Leftover` | 79 | 1 s | Fails C1 (K3) |
| `cu_skip_leftover_wait` | as `cu_skip_leftover_nowait`, `WAIT` | 1,968 | 1 s | Holds C1 to C4 |
| `cu_fresh` | as `cu_design_wait`, `Fresh` | 121 | 1 s | Fails C5 (K4) |
| `cu_fresh`, C1 to C4 only | as `cu_design_wait`, `Fresh` | 2,149 | 1 s | Holds C1 to C4 |
| `cu_fresh_keep` | `Fresh`, `SkipErased`, no Redis deletion in the replay, `Atomic` | 10,780 | 2 s | Holds C1 to C5 |
| `cu_keep_leftover` | as `cu_fresh_keep`, `Leftover` and no `Fresh` | 90 | 1 s | Fails C1 (K5) |
| `cu_oldpods` | as `cu_design_wait`, `OldPods`; no fault | 96 | 0 s | Fails C4 (K6) |
| `cu_oldpods_atomic` | as `cu_oldpods`, `Atomic` | 290 | 1 s | Holds C1 to C4 |
| `cu_late_v` | `SkipErased`, `WAIT`; no fault | 122 | 1 s | Fails C4 (K7) |
| `cu_restricted` | `RestoredRestricted`, no late command | 1,230 | 1 s | Holds C1 to C4 |
| `cu_jobrow_nowait` | `ReplayJobRow`, no late command; C3 only | 339 | 1 s | Fails C3 (K8) |

### Counterexamples

- **K1. The replica keeps the counter that step 4 rebuilt** (`cu_design_nowait`). Step 4 reads u's checkpoint in the restored database, whose fence finds neither the flag nor a completed job, and writes u's counter, which the replica applies. The replay deletes the counter on the primary, and the catch-up finishes before the replica applies the deletion. A failover then promotes the replica, and u's pre-erasure counter is back after the catch-up. 0170 has no orphan scan for a partition of a budget that still exists, so the counter stays until its period closes, or for the budget's life when the budget has no schedule.
- **K2. A late command of step 4** (`cu_design_late`). Step 4's write of u's counter reaches Redis after the replay deleted it, as 0170 "Order" allows for a command past the client's timeout. `WAIT` does not prevent it.
- **K3. A leftover and no `WAIT`** (`cu_skip_leftover_nowait`). With step 4 leaving u out, Redis can still hold a leftover of u that the original erasure's stated limits allow. The replay deletes it on the primary, and a failover restores it from the replica.
- **K4. The returning user's spend** (`cu_fresh`). Redis holds spend of the returning user, recorded after the erasure and after T. The replay deletes u's counter and the spend with it, and the Postgres records of that spend were lost with the rewind. The user's per-user limits then count from zero in that period. 0170 "Cost" accepts a cost of this kind for a returning user after a Redis loss; every restore that replays the erasure makes it certain.
- **K5. A replay that deletes nothing in Redis** (`cu_keep_leftover`). Keeping the returning user's spend (C5) leaves a leftover of the original erasure in place. No option of this model keeps both, because a counter does not tell data from before the erasure from data after it.
- **K6. A skipped step 1 and the larger-of written as a value** (`cu_oldpods`). Step 4 reads v's counter (2) and sends the larger of it and the checkpoint as a value. A writer left running charges v (3), and the write then lands and sets 2. One unit of spend after T is lost.
- **K7. A late write of v** (`cu_late_v`). The same write lands after the catch-up and after a new charge, and lowers the counter.
- **K8. A completed job row does not fence the periodic checkpoint** (`cu_jobrow_nowait`). After K1's failover, the periodic checkpoint copies the restored counter into `budget_checkpoints`, because its job read compares the completion with the pass start minus the margin. The rebuild's fence holds through the period.

### Options

The recommendation is first in each list.

- **K1 and K2 (step 4 writes an erased user's counter).** (a) Step 4 leaves out every partition that names a user whose erasure, restriction, or tenant deletion is among the missing entries, and step 8 rebuilds those partitions after the replay under the fence (`cu_skip_nowait` holds with late commands and no `WAIT`). (b) Keep step 4, add `WAIT` after the replay's Redis deletion, and state K2 as a limit beside 0170's limit for a late command (`cu_design_wait` holds without late commands). (c) Run the replay before step 4, which conflicts with the table's rule that the billing stream drains before any other step writes.
- **K3 (a leftover restored by a failover).** (a) `WAIT` after the replay's Redis deletion, with the step repeated when `WAIT` fails (`cu_skip_leftover_wait` holds). On a backend without `WAIT` the leftover stays until a later deletion, as issue ERASE-I34 records for erasure itself. (b) State it as a limit.
- **K4 and K5 (the returning user's spend against a leftover).** (a) Keep the replay's Redis deletion, and state the loss of the returning user's spend in the documentation and in 0170 "Cost", because 0170's verification states that no counter of the user remains. (b) Make the replay leave Redis alone and rely on the original erasure's Redis deletion, which Redis kept through the rewind. A leftover of the original erasure then stays (K5). (c) Tag each counter with its creation time, as BE-14 (d) of the erasure redesign does.
- **K6 and K7 (the larger-of rule).** (a) Compute the larger-of inside the script that writes the counter, for step 4, step 8, and the §12.4 restore (`cu_oldpods_atomic` and `cu_skip_nowait` hold). (b) Keep the value write, and state that a skipped step 1 and a late command can lower a counter.
- **K8.** Option (a) of K1 removes it, because no failover can restore a counter that step 4 never wrote. With option (b) of K1, the replay could leave the completed job row with the catch-up's time as its completion, so the periodic checkpoint's fence holds for one margin after it, which does not cover a later failover.

### Ambiguities in the sources

- Whether step 4's larger-of is computed in Redis or written as a value. §12.4 writes `MAX(postgres_checkpoint, in_memory_counter)` as the authoritative value, and the model's design default follows it.
- Whether the replay of a completed erasure leaves a completed job row, and with which completion time. 0195 says only that it is "replayed with the idempotent `DeleteByUser`".
- Whether the replayed erasure runs 0170's verification. A verification at the replay would not find K1, which happens after it.
- Step 8 rebuilds "the counters of step 4 that depend on the replay" without naming them. The model rebuilds u's.
- A reset or an adjustment of a counter after T. The larger-of keeps the larger value from before the reset, so the restore undoes the reset and over-counts. Over-counting loses no spend, and the model leaves it out.
