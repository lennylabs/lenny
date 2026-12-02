# Lock-tier recovery model

`LockRecovery.tla` is a TLA+ model of the `lenny-ops` remediation locks of §25.4 (The `lenny-ops` Service), **Storage Tiers** and **Tier Transitions and Split-Brain Prevention**, across outages of Postgres (Tier 1) and Redis (Tier 2) and the recovery that follows them. The owner asked on 2026-11-30 for a model of change 0184 (`changes/0184-lenny-ops-lock-tier-recovery/`) and of a simplified design before deciding its open decisions O1 to O8. The constant `Design` selects the code on `main`, the design of 0184 revision 1, or the simplified design, and the other constants turn one safeguard off at a time.

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. A change that adopts one of the designs, or edits a rule the model describes, updates the model and reruns it, as "Formal models first" in `.claude/rules/working-practices.md` states.

## Sources the model was read against

| Source | Revision |
| :-- | :-- |
| §25.4 **Storage Tiers**, **Tier Transitions and Split-Brain Prevention**, **Clock Source**, and **Multi-Replica Behavior** | `main` at `90a452b55` |
| `pkg/ops/coordination/service.go`, `pkg/ops/coordination/pgstore/pgstore.go`, `pkg/ops/coordination/redisstore/redisstore.go`, `pkg/ops/opsservice/reconcile.go`, and `cmd/lenny-ops/servicebody.go` | `main` at `90a452b55` (the lock code is unchanged since `e71525278`) |
| Change 0184, `change.md` LT-1 to LT-5, and `decisions.md` (decision 2 and open decisions O1 to O8) | Revision 1, 2026-11-30 |
| The analysis that proposes the simplified design (`0184-analysis.md`, outside the repository) | 2026-11-30 |

## Plain TLA+

The module is plain TLA+, as the other models under `tests/formal/` are. Each action is one guarded step of an agent's request on a replica, a store, a fault, or a recovery step.

## Designs

| `Design` | What it models |
| :-- | :-- |
| `"today"` | The code on `main`. A lock operation tries Postgres first and falls through to Redis (`allTiers`); a Tier 1 acquisition takes no advisory lock and waits for nothing. The first observation of a Postgres failure raises the Redis epoch once and does not retry the raise (LOPSSVC-I5). A pass on a timer reads Redis, copies each Redis lock whose scope has no Postgres row, resolves a scope held in both stores without comparing lock IDs, removes a losing Redis lock, keeps a failed removal in the replica's memory (`pendingRemovals`), leaves each copy in Redis (LOPSSVC-I4), and mirrors the epoch. |
| `"d0184"` | Change 0184 revision 1. LT-1: a replica that saw Postgres fail marks `recovery_state` `pending` with `recovery_observed_at` in the transaction of its first Postgres statement (action `Mark`). LT-2: a Tier 1 operation runs only when no pass is owed, or, while Redis cannot be read, an operation other than an acquisition runs in Postgres alone; a lock found only in Redis reads as absent. LT-3: any replica runs the pass when it is owed, the pass copies, resolves, and removes the copy, sets `redis_owed`, removes from Redis after the commit, mirrors the epoch, and returns to `none` guarded by the epoch it committed. LT-4: the bounded commit. LT-5: the epoch raise before the first Tier 2 acquisition of an outage. |
| `"drain"` | The simplified design of the analysis. Tier 2 locks are never copied into Postgres. A replica that saw Postgres fail moves a drain deadline `t2u` in Postgres to at least the longest TTL plus the margin from now on the Postgres clock (action `Mark`). A Tier 1 acquisition reads the scope key in Redis and answers `409` when a live Tier 2 lock that is not a recorded loser holds the scope; while Redis cannot be read it is refused until the deadline. An operation on a lock that Postgres does not hold is served from Redis while Redis answers: it refuses a recorded loser, resolves a lock whose scope Postgres holds under another ID (Postgres wins), and caps an extension at the deadline. A sweep on any replica records the losers and removes them from Redis, and may end the window once Redis holds no lock and the margin has passed since the last mark. |

## What the model covers

### Scope, agents, and locks

One lock scope, because the stores keep one row and one scope key per scope and the recovery rules act on each scope alone. Agents (constant `Agents`) acquire, extend, and release locks through any replica (constant `Replicas`); steals and reads without a change are left out. Each grant gets a new lock ID, up to `MaxIds`. Every lock asks for `MaxTTL`, the longest TTL `coordination.NormalizeTTL` allows, which is the worst case for every bound. An agent's belief `hold[a]` is the lock it acts on: it starts at the grant, moves on each successful extension, and ends when the agent releases it, when a call tells the agent that it no longer holds it (`404`, or `409` with `splitBrain`), or when its TTL runs out in true time.

The Postgres row `pg` and the Redis record `rd` hold the lock ID, the expiry on their own store's clock, and the epoch stamped on them. The epochs `P` (`ops_lock_epoch.current`) and `R` (`ops:{lock}:epoch`) are modelled under `"today"` and `"d0184"`; nothing in `"drain"` reads them.

### Time and clocks

`now` is the true time, a discrete clock that `Tick` advances by one instant up to `MaxTime`. Several steps run at one instant, in any order. Postgres reads its clock with a fixed offset `pgOff` and Redis with `rOff`, each chosen in `-Skew..Skew` in the initial state. A store computes a lock's expiry as its own `now` plus the TTL, and a lock is live while that store's clock is before the expiry, so a lock lives `MaxTTL` ticks of true time in the store that wrote it. An offset changes a lifetime only when a store reads an expiry that another store wrote: the copy of a Redis lock into Postgres under `"today"` and `"d0184"`. The deadline of `"drain"` and the bound of `"d0184"` are durations from a reading of the Postgres clock, compared with later readings of the same clock. A clock that steps or drifts during an outage is left out (see "Abstraction choices").

### Faults

- `PgFail` and `PgRecover`, `RFail` and `RRecover`: each store goes down and comes back, up to `MaxPgOut` and `MaxRedisOut` outages, in any order and overlap.
- `Failover`: Sentinel promotes the Redis replica, which holds what the last `Replicate` step copied; every later write, a lock, an extension, a removal, or an epoch raise, is lost. Up to `MaxFailover`.
- `CutOff` and `Reconnect`: one replica loses Postgres while the others keep it, up to `MaxCut` times.
- `Crash`: a replica restarts with empty memory, up to `MaxCrash` times. With `StartDown`, a restarted replica starts as if it had seen Postgres fail, so it marks a recovery on its first Postgres statement.
- `Late` and `InFlight`: a Tier 2 acquisition is two steps, the replica's failed Postgres attempt (`T2Start`, which under `"d0184"` as written raises the epoch) and the acquire script in Redis (`T2Land`). With `Late = FALSE` the script runs while that replica still cannot reach Postgres; with `Late = TRUE` it runs up to `InFlight` ticks after the attempt, also after Postgres recovered and after a mark or a pass. Redis runs a script that a client sent whenever it arrives, also after the client gave up.

### Actions

| Action | Actor | Design text |
| :-- | :-- | :-- |
| `ObservePgDown(r)` | replica | A Postgres statement fails; the replica sets `pgDown`. Under `"today"`, `onPostgresUnavailable` raises the Redis epoch once. |
| `Mark(r)` | replica | `"d0184"`: LT-1 with open decision O3 (`O3`). `"drain"`: the deadline moves to `max(t2u, now + MaxTTL + Margin)`. Every Tier 1 operation of a replica with `pgDown` set waits for the mark, which LT-1 puts in the same transaction. |
| `T2Start`, `T2Land`, `T2Extend`, `T2Release` | agent, Redis | The Tier 2 path while the replica cannot reach Postgres (`Service.Acquire`, `allTiers`, and the Redis scripts). LT-5's raise under `"d0184"`. |
| `T1Acquire`, `T1Extend`, `T1Release` | agent, Postgres | The Tier 1 path of each design. `T1AcqHeldInRedis` is the `"drain"` acquisition that finds a live Tier 2 lock and opens a window when none is open; `T1AcqBlockedByReleased` records an acquisition refused by a released lock. |
| `PassRead`, `PassCommit`, `PassAbort`, `PassRemove`, `PassRemoveFails` | any replica | The pass of `"today"` and of `"d0184"` (LT-3): the Redis read, the Postgres transaction, and the Redis writes after it. Any replica may run it at any time it is wanted, which covers the leader's loop, a leader change mid-pass, and two replicas that both act as leader. |
| `BoundedCommit`, `Mirror` | any replica | LT-4, and the mirror of LT-3. |
| `SweepCommit`, `SweepRemove`, `SweepRemoveFails` | any replica | The sweep of `"drain"`. |

### Safeguard switches

| Constant | Design | Value that follows the design | Other value |
| :-- | :-- | :-- | :-- |
| `O1` | `"d0184"` | `"d"`: the recovery state and a read of R (O1 (d)) | `"state"`: no read of R; `"R"`: no recovery state (with `MarkOn = FALSE`) |
| `O3` | `"d0184"` | `"latest"` (O3 (b)) | `"first"` (O3 (a)) |
| `CopyRel` | `"d0184"` | `FALSE`: the copy keeps the absolute Redis-clock expiry, as written | `TRUE`: the copy keeps the remaining TTL (repair of F4) |
| `FixHandled`, `FixMerge` | `"d0184"` | `FALSE`, as written | `TRUE`: the pass never copies an ID it copied before; a same-ID Redis record with a later expiry extends the row (repairs for F3) |
| `FixAtomicRaise` | `"d0184"` | `FALSE`: LT-5's raise is a separate command before the acquire script | `TRUE`: the raise runs inside the acquire script (repair of F1) |
| `FixOwedAny` | `"d0184"` | `FALSE`: R above P owes a pass only in state `none` (LT-2) | `TRUE`: in every state (repair of F2) |
| `MarkOn` | both | `TRUE`: an observer marks the recovery | `FALSE`: no mark |
| `MarkWait` | both | `FALSE` in 0184 as written; `TRUE` in the analysis | `TRUE`: an acquisition that cannot read Redis waits until every observer that reaches Postgres has marked, which stands for one period of the mark loop (repair of F5) |
| `StartDown` | both | `FALSE` in 0184 as written; `TRUE` in the analysis | `TRUE`: a restarted replica marks a recovery (repair of F6) |
| `Margin` | both | 1 tick (O4 (a)) | 0 |
| `ScopeCheck`, `Window`, `Cap`, `LoserCheck`, `Bounded` | `"drain"` | `TRUE` | `FALSE` removes the scope-key read, the wait while Redis is unreadable, the cap on extensions, the loser check, or the bound on the wait |
| `CloseEarly`, `CloseMargin` | `"drain"` | `TRUE` | the sweep never ends a window early; or it ends one without waiting the margin |

The repairs come from the analysis; 0184 revision 1 has none of them. A configuration named `d0184_written_*` or `d0184_markgap` runs 0184 as written; one that says "with every repair" sets `CopyRel`, `FixHandled`, `FixMerge`, `FixAtomicRaise`, `FixOwedAny`, and `MarkWait`.

### Abstraction choices

- **Tier 3** is left out. An acquisition that reaches neither store, or that a design refuses during a wait, is a refusal, as under `ops.locks.memoryTier: never` or a multi-replica deployment under `single-replica-only`. §25.4 defines Tier 3 as advisory and not reconciled upward, so its locks are outside the properties.
- **Steals and reads** are left out: a steal is an audited override that ends the previous holder's exclusivity by design, and a read changes nothing. Extensions and releases are the operations that move or end a lock.
- **One scope.** The pass and the sweep act on each scope alone. The gate of `"d0184"` is global (a pass owed for any scope blocks every scope), which one scope cannot show; it only makes `"d0184"` wait more.
- **Atomic requests.** Each request is one step, except the Tier 2 acquisition (`InFlight`). A `"drain"` acquisition reads Redis and inserts in Postgres in one step; the build has to make the read follow the insert inside the transaction, so that a Tier 2 lock written after the read counts as written after the grant. The sweep's Redis read and Postgres write are one step. Under `"d0184"`, the pass's Redis read, its transaction, and its Redis writes are separate steps.
- **Clocks.** Offsets are fixed per behavior. A clock that steps or drifts during an outage is left out; the margin of O4 is the allowance for it.
- **The resolution's clock.** The model classifies each lock as expired on its own store's clock. `Service.Reconcile` passes the replica's `time.Now()` to `resolveSplitBrain`, a third clock; the analysis lists it.
- **Bounds.** Each configuration bounds the replicas, agents, lock IDs, instants, outages, failovers, restarts, and cut-offs.

## Properties

| Property | Formula | What it states |
| :-- | :-- | :-- |
| Mutual exclusion | `Mutex` | Two agents act on locks of the scope at once only when the overlap is excused: one lock is a Tier 2 lock granted while the other was held (the outage split brain that §25.4 resolves: Tier 2 cannot see Postgres), one lock is a recorded loser of a resolution (its holder learns it on its next call), or a Redis failover lost or brought back one of the records. A Tier 1 grant while a live Tier 2 lock holds the scope is never excused (LOPSSVC-I3). |
| No lost release | `NoLostRelease` | No Postgres row holds a released lock ID, and no acquisition is refused because a store holds the scope under a released ID (LOPSSVC-I4). |
| Losers learn | `LoserNotServed` | A lock recorded as the loser of a resolution is not extended while Postgres answers. |
| No self-conflict | `NoSpuriousConflict` | A pass never records a conflict between a lock and its own copy (LOPSSVC-I4). |
| Epoch order | `EpochMonotonic` | The Postgres epoch never decreases. |
| LT-5's claim | `RaiseAboveP` | Every Tier 2 lock carries an epoch above the Postgres epoch. Defined for `"d0184"`; no configuration checks it, because no decision of the recommended design reads an epoch. |
| Bounded wait | `WaitEnds` | Once Postgres stays reachable from every replica, Tier 1 serves acquisitions again, unless the behavior ends at `MaxTime` while the wait is only for the clock (Redis unreadable and the bound not elapsed). Under fairness of time, the marks, the passes, the bounded commit, and the sweep. |
| Recovery finishes | `RecoveryFinishes` | Once both stores stay reachable, `"d0184"` returns to `none`, and `"drain"` leaves no recorded loser and no unresolved scope held in both stores in Redis. |

## Configurations

Every configuration has two replicas, two agents (`a1`, `a2`), three lock IDs (two in the liveness configurations), `MaxTTL = 2`, and `MaxTime = 5` unless its file says otherwise; the file's leading comment states its purpose. Safety configurations use `SYMMETRY Symmetry`; liveness configurations use `LiveSpec` without symmetry.

| Configuration | Design | Purpose | Checks |
| :-- | :-- | :-- | :-- |
| `today_basic` | `today` | Today's code: one Postgres outage, no Redis outage. Expected to fail Mutex (LOPSSVC-I3). | `Mutex`, `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `today_copy` | `today` | Today's code: the copy the pass leaves in Redis (LOPSSVC-I4). Mutex is left out, because LOPSSVC-I3 breaks it first. | `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `d0184_written_mutex` | `d0184` | 0184 revision 1 as written (O1 d, O3 b, O4 a), plus the mark wait (MarkWait) so that the limit d0184_markgap shows does not hide other defects: two Postgres outages, one Redis outage, no skew; Mutex only. | `Mutex` |
| `d0184_written_release` | `d0184` | 0184 revision 1 as written (O1 d, O3 b, O4 a), plus the mark wait (MarkWait) so that the limit d0184_markgap shows does not hide other defects: two Postgres outages, one Redis outage, no skew; NoLostRelease only. | `NoLostRelease` |
| `d0184_markgap` | `d0184` | 0184 as written, where an acquisition does not wait for the marks: Redis down when Postgres recovers, before the observer marks. Expected to fail Mutex: the limit 0184 states. | `Mutex` |
| `d0184_inflight` | `d0184` | 0184 with the copy fixes and the atomic raise, as-written owed rule, and a Tier 2 acquire script that runs after Postgres recovered (InFlight 0). | `Mutex` |
| `d0184_skew` | `d0184` | 0184 with FixHandled and FixMerge, the copy of the absolute expiry as written, and clocks off by up to one tick. Expected to fail Mutex. | `Mutex` |
| `d0184_o3first` | `d0184` | 0184 with every repair and O3 = first. Expected to fail Mutex. | `Mutex` |
| `d0184_crash` | `d0184` | 0184 with every repair, one replica restart that does not mark a recovery, as written. Expected to fail Mutex: the limit 0184 states for an observer that stops while Redis is down. | `Mutex` |
| `d0184_crash_state` | `d0184` | 0184 with every repair, O1 = state (no read of R), one restart, Redis never down. Expected to fail Mutex. | `Mutex` |
| `d0184_crash_up` | `d0184` | 0184 with every repair, one replica restart, Redis never down: the read of R catches the outage of a stopped observer. | `Mutex`, `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `d0184_fixed` | `d0184` | 0184 with every repair of the analysis (relative copy, copied IDs, same-ID merge, atomic raise, a pass owed in every state), skew of one tick, two Postgres outages, one Redis outage. | `Mutex`, `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `d0184_fixed_mutex` | `d0184` | As d0184_fixed, without NoLostRelease, which a Tier 2 release of a copy breaks. | `Mutex`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `d0184_fixed_late` | `d0184` | 0184 with every repair, scripts that run one tick late, one outage of each store; NoLostRelease left out (F3). | `Mutex`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `d0184_raise` | `d0184` | 0184 with the copy fixes but the epoch raise outside the acquire script, as written. Expected to fail Mutex. | `Mutex` |
| `d0184_live` | `d0184` | 0184 with every repair: liveness (WaitEnds, RecoveryFinishes). | `WaitEnds`, `RecoveryFinishes` |
| `drain_small` | `drain` | The simplified design: two Postgres outages, one Redis outage, skew of one tick, scripts that run one tick late, Margin 1, close-early. | `Mutex`, `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `drain_crash` | `drain` | drain_small with one replica restart (a restarted replica marks a recovery) and no skew. | `Mutex`, `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `drain_failover` | `drain` | drain with one Redis failover that loses unreplicated writes. | `Mutex`, `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `drain_skew_margin0` | `drain` | drain with Margin 0, clocks off by up to one tick, and scripts that run while their replica cannot reach Postgres: constant clock offsets need no margin. | `Mutex`, `NoLostRelease`, `LoserNotServed`, `NoSpuriousConflict`, `EpochMonotonic` |
| `drain_live` | `drain` | drain: liveness (WaitEnds, RecoveryFinishes). | `WaitEnds`, `RecoveryFinishes` |
| `drain_noscope` | `drain` | drain without the scope check on a Tier 1 acquisition. Expected to fail Mutex (the LOPSSVC-I3 class). | `Mutex` |
| `drain_nowindow` | `drain` | drain without the wait while Redis is unreadable (LOPSSVC-I2 option 3). Expected to fail Mutex. | `Mutex` |
| `drain_nocap` | `drain` | drain without the cap on Tier 2 extensions while Postgres answers. Expected to fail Mutex. | `Mutex` |
| `drain_nomark` | `drain` | drain without the recovery mark. Expected to fail Mutex. | `Mutex` |
| `drain_noloser` | `drain` | drain without the loser check on operations served from Redis. Expected to fail LoserNotServed. | `LoserNotServed` |
| `drain_margin0` | `drain` | drain with Margin 0 and scripts that run one tick late. Expected to fail Mutex. | `Mutex` |
| `drain_closenomargin` | `drain` | drain whose sweep ends the window without waiting the margin. Expected to fail Mutex. | `Mutex` |
| `drain_markgap` | `drain` | drain where an acquisition that cannot read Redis does not wait for the marks. Expected to fail Mutex. | `Mutex` |
| `drain_crash_nostart` | `drain` | drain with a restart that does not mark a recovery (StartDown FALSE). Expected to fail Mutex: the limit 0184 states. | `Mutex` |
| `drain_partition` | `drain` | drain with one replica cut off from Postgres while the others reach it. Expected to fail Mutex: the documented partition limit. | `Mutex` |
| `drain_live_unbounded` | `drain` | drain_live where Tier 1 waits for Redis without bound (LOPSSVC-I2 option 1). Expected to fail WaitEnds. | `WaitEnds` |

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4`, from `https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar`, and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs. It runs TLC on the host's Java (`TLC_JAVA`, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`), or in an `eclipse-temurin:21-jdk` container with no network when `TLC_DOCKER=1`.

```sh
TLC_NODEADLOCK=1 tests/formal/lockrecovery/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> [property ...]
TLC_NODEADLOCK=1 tests/formal/lockrecovery/run.sh <path-to-tla2tools.jar> <output-dir> all
```

With no property named, TLC checks the invariants and properties the configuration lists; with names, only those. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the JVM heap (default 12g), `TLC_LNCHECK` TLC's `-lncheck` option (default `final`), and `TLC_MAXSECONDS` the wall time after which the runner stops TLC on the host (default 3600). Time is bounded, so a behavior can reach a state with no enabled step once `MaxTime` has passed, and the runs pass `TLC_NODEADLOCK=1`. On the host, the runner removes its work directory and the TLC state in it when the run ends, including a run stopped by INT or TERM, and it refuses to start when the volume holding the directory that `mktemp -d` makes has less than `TLC_MIN_FREE_GB` GiB free (default 100). The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, the checks, and the start and finish times.

The model belongs to no gate and is run ad hoc. On the owner's workstation, take the shared lock before a run and stop any run at one hour, as `.claude/rules/working-practices.md` states.

## Results

The runs of 2026-11-30 and 2026-12-01 used TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21 (Temurin 21.0.13.1), 8 workers, a 12 GB heap, `TLC_LNCHECK=final`, and `TLC_NODEADLOCK=1`, one configuration at a time under the workstation lock. The time is TLC's own; a run that found a violation stopped there, and its state count is the count at that point.

| Configuration | Distinct states | Time | Verdict |
| :-- | --: | --: | :-- |
| `today_basic` | 960 | 00s | `Mutex` violated |
| `today_copy` | 5,406 | 00s | `NoLostRelease` violated |
| `d0184_written_mutex` | 28,609 | 01s | `Mutex` violated |
| `d0184_written_release` | 10,717 | 00s | `NoLostRelease` violated |
| `d0184_markgap` | 1,558 | 00s | `Mutex` violated |
| `d0184_inflight` | 3,396 | 00s | `Mutex` violated |
| `d0184_skew` | 12,338 | 00s | `Mutex` violated |
| `d0184_o3first` | 79,205 | 01s | `Mutex` violated |
| `d0184_crash` | 3,976 | 00s | `Mutex` violated |
| `d0184_crash_state` | 790 | 01s | `Mutex` violated |
| `d0184_crash_up` | 7,413,985 | 02min 40s | None |
| `d0184_fixed` | 36,325 | 01s | `NoLostRelease` violated |
| `d0184_fixed_mutex` | 507,751 | 02s | `Mutex` violated |
| `d0184_fixed_late` | 15,515 | 00s | `Mutex` violated |
| `d0184_raise` | 22,146 | 00s | `Mutex` violated |
| `d0184_live` | 10,158,904 | 08min 56s | None |
| `drain_small` | 13,955,400 | 05min 07s | None |
| `drain_crash` | 3,666,273 | 01min 32s | None |
| `drain_failover` | 2,182,015 | 29s | None |
| `drain_skew_margin0` | 913,617 | 07s | None |
| `drain_live` | 69,071 | 03s | None |
| `drain_noscope` | 501 | 00s | `Mutex` violated |
| `drain_nowindow` | 2,400 | 01s | `Mutex` violated |
| `drain_nocap` | 33,605 | 03s | `Mutex` violated |
| `drain_nomark` | 971 | 00s | `Mutex` violated |
| `drain_noloser` | 1,935 | 01s | `LoserNotServed` violated |
| `drain_margin0` | 8,243 | 01s | `Mutex` violated |
| `drain_closenomargin` | 4,628 | 01s | `Mutex` violated |
| `drain_markgap` | 1,380 | 00s | `Mutex` violated |
| `drain_crash_nostart` | 3,713 | 01s | `Mutex` violated |
| `drain_partition` | 635 | 00s | `Mutex` violated |
| `drain_live_unbounded` | 64,226 | 02s | `WaitEnds` violated |

The model grew switches while the runs went on (`MarkWait`, `FixAtomicRaise`, `FixOwedAny`, and `Bounded`), and gained the guard on lock IDs in `T2Land` and the vacuous `MarksDone` without marks. The runs of `today_basic`, `today_copy`, `drain_noscope`, `d0184_written_mutex`, `d0184_written_release`, `d0184_markgap`, `d0184_inflight`, `d0184_skew`, `d0184_crash`, `d0184_crash_state`, `drain_markgap`, `drain_nowindow`, `drain_nocap`, and `drain_noloser` used an earlier revision. Their counterexamples are behaviors of the committed module, because the value each configuration gives the new switches leaves every step of the trace unchanged (each acquisition in them either reads Redis or follows the marks, and no trace exhausts the lock IDs); their state counts are those of the earlier revision. The other runs used the committed module, apart from `drain_margin0` through `drain_failover`, which ran before `Bounded` was added; with `Bounded = TRUE` the safety checks are the same.

### What the runs show

F1 to F10 name the findings of the analysis (`0184-analysis.md`, section 2).

- **Today's code.** `today_basic` reproduces LOPSSVC-I3: Postgres returns and a Tier 1 grant overlaps the live Tier 2 lock. `today_copy` loses a release: the timer pass reads Redis, the holder releases the lock through the Redis fall-through, and the pass's transaction copies the released lock into Postgres from its stale read.
- **0184 as written.** `d0184_written_mutex` (F1): the pass reads Redis after LT-5's raise and before the acquire script, commits P = R, and misses the lock; Tier 1 grants over it with both stores up. `d0184_written_release` (F3): the pass copies a lock, Postgres fails before the removal, and the holder's release at Tier 2 deletes only the Redis copy, so the released lock keeps the scope in Postgres. `d0184_markgap` (F5): Redis fails just as Postgres returns, before the observer marks, and another replica grants. `d0184_inflight` (F2): a script that runs after the pass raises R above P while the state is `redis_owed`, which LT-2 ignores. `d0184_skew` (F4): the copied absolute expiry has passed on the Postgres clock while the holder's TTL has not. `d0184_o3first` (F9): the pass's read precedes a script that runs in a second outage, and its commit leaves `redis_owed` while Redis is down. `d0184_crash` (F6) and `d0184_crash_state` (F7): an observer that restarts before it marks, and the mark gap without a read of R.
- **0184 with the repairs.** `d0184_crash_up` and `d0184_live` hold. `d0184_fixed` still loses a release (F3), and `d0184_fixed_mutex` still breaks mutual exclusion through F9: a script sent in the first outage runs in a second one after the pass has left `redis_owed`, and Redis then fails.
- **The drain design.** `drain_small`, `drain_crash`, `drain_failover`, and `drain_skew_margin0` hold every safety property, and `drain_live` holds both liveness properties. Each safeguard fails when removed: the scope read (`drain_noscope`), the wait while Redis is unreadable (`drain_nowindow`), the cap (`drain_nocap`), the mark (`drain_nomark`), the loser check (`drain_noloser`), the margin against late scripts (`drain_margin0`), the margin before an early close (`drain_closenomargin`), the mark wait (`drain_markgap`), the restart mark (`drain_crash_nostart`), and the bound itself for liveness (`drain_live_unbounded`). `drain_partition` fails as §25.4 and 0184 state for a replica cut off from Postgres.

`d0184_fixed_late` and `d0184_raise` ran on 2026-12-01, after the other runs. `d0184_fixed_late` (every repair of 0184, scripts that run one tick late) breaks mutual exclusion through F9 with a single Postgres outage: an acquire script sent during the outage lands after the pass has committed and left `redis_owed`, Redis then fails, and a Tier 1 grant overlaps the lock. A late script alone is enough, without the second Postgres outage of `d0184_fixed_mutex`. `d0184_raise` (the copy repairs, with the epoch raise outside the acquire script and the narrow owed rule, as written) breaks mutual exclusion through F9's path as well, a pass read taken before a second Postgres outage, before it reaches F1. No configuration reached the one-hour cap, so none is left for a larger machine on that account. Larger bounds for the drain design, such as three agents and four lock IDs, or `MaxTime = 7` with `MaxTTL = 3`, have not been run and are the next configurations for the owner's other machine.
