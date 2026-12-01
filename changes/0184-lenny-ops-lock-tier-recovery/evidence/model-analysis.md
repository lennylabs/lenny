# Change 0184 (lenny-ops lock-tier recovery): design analysis

Status: for the owner, 2026-12-01. It answers the owner's request of 2026-11-30: "0184's O1-O8: use an agent(s) to analyze the design + your recommendations and come up with a simplified solution, if any. Build and run a TLA+ model". It reads `changes/0184-lenny-ops-lock-tier-recovery/` at revision 1, §25.4 and §12.4 **Shared Redis topology.** on `main` at `90a452b55`, and the code under `pkg/ops/coordination`, `pkg/ops/opsservice/reconcile.go`, and `cmd/lenny-ops/servicebody.go`. The model is `tests/formal/lockrecovery/` on branch `model/lock-tier-recovery`; its `README.md` states the abstractions and the results. Nothing here edits the 0184 records.

## Summary

- **Properties.** The lock tiers must keep at most one holder acting on a scope at a time, except for the overlaps §25.4 accepts (a Tier 2 lock granted blind to a Tier 1 lock during the outage, a recorded loser until its next call, and a lock a Sentinel failover lost); never lose a release; never record a lock against its own copy; never move the Postgres epoch back; and, under decision 2, serve Tier 1 again within the longest Tier 2 TTL plus a margin once Postgres is back, at once while Redis answers.
- **0184 as written does not meet them.** The model finds ten defects or gaps in LT-1 to LT-5 (section 2). Two are of high severity: the epoch raise of LT-5 is not atomic with the lock it covers, so a pass can absorb the raise and miss the lock (F1); and a Redis epoch above the Postgres epoch owes a pass only in state `none` (F2). Both let Tier 1 grant over a live Tier 2 lock while both stores answer, which is LOPSSVC-I3 through another path. The copy of Tier 2 locks into Postgres, which 0184 keeps from §25.4, causes a lost release that no repair inside the design removes (F3), a skewed expiry (F4), and a stale-read path that clears the pending state (F9).
- **Simpler design.** Do not copy Tier 2 locks into Postgres. A Tier 2 lock stays in Redis until it expires, a Tier 1 acquisition reads its own scope key in Redis, and Postgres keeps one timestamp, the drain deadline, that bounds how long a Tier 2 lock can still live when Redis cannot be read (section 3). It replaces `recovery_state`, `recovery_observed_at`, the shared advisory lock on every operation, the epoch read on every operation, the inline pass, the bounded commit, `redis_owed` and its return, the copy, and the epoch raise retry, with one column, one `HGET` per acquisition, three rules on operations served from Redis, and one sweep. It keeps decision 2's bound and starting point.
- **Model.** `tests/formal/lockrecovery/` on branch `model/lock-tier-recovery` models today's code, 0184 as written, 0184 with repairs, and the drain design. The drain design holds every safety property in every configuration that keeps its assumptions, and each of its safeguards fails when removed. Section 6 lists the runs.
- **Recommendation.** Adopt the drain design (question E1), add the mark wait and the restart mark under either design (E5), and answer O1 to O8 as section 5 states.

## 1. What the lock tiers must guarantee

### Terms

- **Holder belief.** An agent acts on a lock from its grant until it releases it, until a call tells it that it no longer holds it (`404 REMEDIATION_LOCK_NOT_FOUND`, or `409 REMEDIATION_LOCK_CONFLICT` with `splitBrain: true`), or until its TTL runs out. The guarantees below are stated over holder beliefs, because an agent acts on what the service told it rather than on what a store holds.
- **Blind Tier 2 grant.** A Tier 2 lock granted while another agent held a Tier 1 lock on the same scope. Tier 2 cannot read Postgres, so every Tier 2 grant is blind to Tier 1; §25.4 accepts the overlap and resolves it at the next pass ("pre-outage wins").
- **Observer.** A replica that saw a Postgres statement fail.

### Safety

- **S1 Mutual exclusion.** For each scope, at most one holder belief is in force at any instant, except for three overlaps that §25.4 accepts: (a) a blind Tier 2 grant and the Tier 1 lock it could not see; (b) a lock that a resolution has recorded as the loser, until its holder's next call; (c) a lock whose Redis record a Sentinel failover lost or brought back (§25.4 **Consistency Model**: "within Redis's own consistency guarantees"). A Tier 1 grant made while a live Tier 2 lock holds the scope is never excused: that is LOPSSVC-I3.
- **S2 No lost release.** After a holder releases a lock, no store holds that lock ID live, and no acquisition is refused because of it (LOPSSVC-I4's second half).
- **S3 Losers learn.** A lock recorded as the loser of a resolution is never extended or released as if held while Postgres answers.
- **S4 No self-conflict.** The pass never records a lock and its own copy as a split brain (LOPSSVC-I4's first half, which fires the critical `OpsLockSplitBrainDetected`).
- **S5 Epoch order.** `ops_lock_epoch.current` never decreases. The Redis epoch can decrease only through a Sentinel failover.

The guarantee holds under these assumptions, which every design here shares: no replica is cut off from Postgres while the others reach it (a cut-off replica grants Tier 2 locks behind the others' backs; §25.4 cannot exclude this and 0184's "Limits" names it); clocks do not step during an outage by more than the margin; and a replica that stops restarts (Kubernetes replaces the pod).

### Liveness

- **L1 Bounded wait (decision 2, LOPSSVC-I2 option 2).** Once Postgres stays reachable, Tier 1 serves acquisitions again: at once when Redis answers, and otherwise within the longest Tier 2 TTL plus the margin, measured from the last observer's recovery on the Postgres clock.
- **L2 The recovery finishes.** Once both stores stay reachable, the recovery state returns to its resting value: no pass owed, nothing left to remove from Redis.

## 2. The 0184 design against those properties

The model runs 0184 revision 1 as written (`Design = "d0184"`, O1 (d), O3 (b), O4 (a)). The findings below cite the configuration that shows each one; section 6 gives the runs.

### Findings

Severity follows the issue scale of `issues/README.md`. "Shown by" names the configuration whose counterexample demonstrates the finding; each trace is in the run's log.

| # | Severity | Finding | Shown by | Repair inside 0184 |
| :-- | :-- | :-- | :-- | :-- |
| F1 | High | **The epoch raise is a separate Redis command before the acquire script (LT-5).** A pass whose Redis read falls between the raise and the script reads the raised epoch and no lock; the script runs; the pass commits P = R and sets `redis_owed`. R is not above P, so no replica owes a pass, and a Tier 1 grant on the scope overlaps the live Tier 2 lock while both stores answer. This is LOPSSVC-I3 again, through the detection that O1 (d) relies on. | `d0184_written_mutex` | Raise inside the acquire script, atomically with the write (`FixAtomicRaise`). |
| F2 | High | **"R above P" owes a pass only in state `none` (LT-2).** A Tier 2 lock written while the state is `redis_owed`, by a script that runs after the pass (the Redis client resends; Redis runs a script whenever it arrives) or by a replica cut off from Postgres, raises R above P, and LT-2 ignores it; Tier 1 grants over it. | `d0184_inflight` (with F1's repair) | R above P owes a pass in every state (`FixOwedAny`). |
| F3 | Medium | **A copied lock lives in both stores until its removal succeeds, and Tier 2 serves the Redis copy.** The pass copies a lock and commits; Postgres fails again before the removal; the holder releases (or extends, or a steal takes over) at Tier 2 against the Redis copy. The release succeeds, and the Postgres row stays: when Postgres returns, the released lock holds the scope until its expiry. An extension through the copy is dropped by step 3, so the holder believes in a lease Postgres does not have (repaired by `FixMerge`); a steal through the copy leaves two holders (by reading; the model has no steals). LOPSSVC-I4's copy-back has the same root: step 3 recognizes a left-over copy only while its Postgres row exists, so a copy whose row was released is copied back. | `d0184_written_release`, `d0184_fixed` | Partial only. `FixHandled` (record every copied ID, never copy one again) stops the copy-back; `FixMerge` keeps an extension. No repair inside a copy design stops Tier 2 from serving the copy while Postgres is down, because Tier 2 cannot read Postgres. |
| F4 | Medium | **The copy keeps the Redis-clock expiry and Postgres reads it on its own clock.** With the Postgres clock ahead of Redis by d, the copied lock expires d early in Postgres, and Tier 1 grants the scope while the holder still holds it. The skew alert fires above 10 seconds, so d can reach 10 seconds without an alert. | `d0184_skew` | Copy the remaining TTL onto `now()` (`CopyRel`). The resolution's expiry test uses the replica's `time.Now()`, a third clock (`Service.Reconcile`); it needs the same treatment and is not modelled. |
| F5 | Medium | **Mark gap.** Between Postgres's return and the observer's mark, a replica that did not see the outage and cannot read Redis grants Tier 1 locks over a live Tier 2 lock. 0184 lists it under "Limits". The model confirms it in both designs. | `d0184_markgap`, `drain_markgap` | An acquisition that cannot read Redis and finds no pass owed waits one period of the mark loop (5 seconds) and reads the state again (`MarkWait`). With it, the gap closes for every observer that is alive. |
| F6 | Medium | **An observer that restarts before it marks.** With Redis down, its outage is invisible to every other replica (0184 "Limits"). | `d0184_crash`, `drain_crash_nostart` | A replica starts with `pgDown` set (`StartDown`), so a restarted observer marks. It costs a pass, or a drain window, after every restart; the pass is empty and fast when Redis answers. `drain_crash` holds with it. A replica that stops for good before it marks (scale-down) remains a limit. |
| F7 | Low | **O1 needs its read of R.** Without it (recovery state alone) a non-observer grants during the mark gap even while Redis answers. | `d0184_crash_state` fails; `d0184_crash_up` holds with O1 (d) | None needed: O1 (d) as recommended. |
| F8 | Low | **The margin of O4 has to cover a late acquire script; constant clock offsets need none.** Lock lifetimes and the bound are both durations read on one clock each, so a constant offset between the Postgres and Redis clocks cancels: `drain_skew_margin0` holds with offsets of one tick and no margin. A script that runs n ticks after its replica's failed Postgres attempt outlives a bound without a margin of n. | `drain_margin0` fails; `drain_skew_margin0` holds | The margin covers the longest time a Tier 2 acquire script can run after the Postgres attempt (the Redis client's timeout and retries) plus clock steps; or the acquire script carries a deadline and refuses after it. |
| F9 | Medium | **The pass decides on a Redis read taken before its transaction, and its commit moves `pending` to `redis_owed`.** A pass reads Redis; Postgres fails; an acquire script sent during the first outage runs; Postgres returns and Redis fails; the pass commits on its stale read and leaves `redis_owed`, which does not gate Tier 1. Nothing then records that a Tier 2 lock exists, and Tier 1 grants over it. The repairs of F1 and F2 do not help, because R cannot be read. | `d0184_o3first` (found there before any O3 effect) | None found inside 0184 short of gating Tier 1 on `redis_owed` with its own bound while Redis is unreadable. The drain design has no state that a stale read can clear; its early close waits the margin after the last mark, and the mark wait covers a later outage. |
| F10 | Low | **O3 (a)** keeps the first observation, so a second Postgres outage while the state is `pending` writes Tier 2 locks that the bound measured from the first observation does not cover. | Not shown separately: `d0184_o3first` stops at F9 first | O3 (b), as recommended. |

The model reproduces the defects of the code on `main` that 0184 sets out to fix: LOPSSVC-I3 (`today_basic`: a Tier 1 grant right after Postgres returns overlaps a live Tier 2 lock), and a lost release (`today_copy`: the timer pass reads Redis, the holder releases the lock through the Redis fall-through, and the pass's transaction copies the released lock into Postgres from its stale read).

With every repair of the table (F1, F2, F4, `FixHandled` and `FixMerge` for F3, the mark wait of F5) and O1 (d), 0184 still fails: it loses a release through F3 (`d0184_fixed`), and Tier 1 grants over a live Tier 2 lock through F9 (`d0184_fixed_mutex`: a script sent in the first outage runs in a second one after the pass has left `redis_owed`, and Redis then fails). It holds with one restart while Redis stays up (`d0184_crash_up`), and its liveness holds (`d0184_live`). With every repair and acquire scripts that run late, it fails through F9 with a single Postgres outage, because a script sent during the outage can land after the pass has left `redis_owed` (`d0184_fixed_late`).


## 3. A simpler design: let Tier 2 locks drain

### Idea

0184 keeps the copy of §25.4: the pass moves every Tier 2 lock into Postgres, and the Redis copy has to be removed afterwards. Postgres and Redis share no transaction, so the copy and its removal are two writes that can be separated by any fault. Most of 0184's machinery follows from that gap: the `redis_owed` state, the guarded return to `none`, steps 3 and 4 of the pass, and the removals after the commit. F3 and F4 follow from it as well. F1 and F2 follow from the other half of the design, which detects a pending copy through the epochs.

The simpler design does not copy. A Tier 2 lock stays in Redis for the rest of its life, which is at most `ops.locks.maxTTLSeconds`. Postgres keeps one value that bounds that life, and a Tier 1 acquisition asks Redis about its own scope before it grants it.

### The design

- **D1 Drain deadline.** `ops_lock_epoch` gains one column, `tier2_drain_until TIMESTAMPTZ` (null when no drain is open). An observer's first Postgres statement after a failure, in the same transaction as the operation that carries it, sets it to `GREATEST(tier2_drain_until, now() + maxTTLSeconds + margin)`; a loop on every replica makes the same write every 5 seconds while the replica has `pgDown` set (0184's LT-1 loop, unchanged). A replica starts with `pgDown` set, so a restarted observer marks too.
- **D2 Tier 1 acquisition.** In its transaction, after the insert that claims the scope and before the commit, the acquisition reads the Redis scope key of its scope (one `HGET`). A live record whose ID `ops_lock_conflicts` does not record as a loser means the scope is held: the transaction rolls back and the caller receives `409 REMEDIATION_LOCK_CONFLICT` naming that holder, which is §25.4's **Grace period for same-epoch Redis acquisitions** as written. When Redis cannot be read, the acquisition proceeds only when `now() >= tier2_drain_until` (or the column is null); otherwise it is refused under the deployer's `ops.locks.memoryTier` (O2). When the read finds a live record and no drain is open, the same transaction opens one, because a Tier 2 lock exists that no observer marked.
- **D3 Operations by ID.** `Get`, `Extend`, `Release`, and `Steal` look in Postgres first and, when Postgres does not hold the lock, in Redis, as `allTiers` does today, with three rules while Postgres answers: a lock ID that `ops_lock_conflicts` records as a loser answers `409 splitBrain` (the query `splitBrainLoserConflict` already makes, moved before the Redis read); a Redis lock whose scope Postgres holds under another live ID is resolved on the spot (Postgres wins, the conflict is recorded, the Redis lock is removed, the caller receives `409 splitBrain`); and an extension or steal of a Redis lock ends no later than `tier2_drain_until`, computed as the remaining duration `tier2_drain_until - now()` on the Postgres clock added to Redis `TIME`.
- **D4 Sweep.** The leader's `lock-epoch-reconcile` loop, and any replica that finds a drain open, scan Redis for live locks. A lock whose scope Postgres holds under another live ID is recorded as the loser and removed; a recorded loser still present is removed again. This is §25.4's resolution rule without the copy: when the Postgres row has expired, the Redis lock simply keeps the scope. Optionally (D4b), once Redis holds no live lock and the margin has passed since the last mark, the sweep clears `tier2_drain_until`, so that a later Redis outage does not hold Tier 1 for the rest of the hour.
- **D5 Epochs.** Nothing decides on an epoch. Tier 2 stamps the Redis epoch as today, Tier 1 stamps `ops_lock_epoch.current`, and the mark increments `current` once per outage (the Tier 3 rule's increment for the store that recovers). The raise retry of LT-5 and the mirror are not needed for safety.

### What it removes from 0184

| 0184 element | Drain design |
| :-- | :-- |
| `recovery_state` (three values) and `recovery_observed_at` | One nullable timestamp, `tier2_drain_until` |
| The bounded commit (LT-4), a transaction under the exclusive advisory lock | None: Tier 1 compares `now()` with the deadline |
| The shared advisory lock on every Tier 1 operation | None: no operation waits for a pass |
| A read of the Redis epoch on every Tier 1 operation (O1 (d)) | A read of one scope key on each Tier 1 acquisition only |
| The inline pass on any replica, plus the leader's pass | One sweep loop; an operation never runs a pass |
| The copy of Tier 2 locks into Postgres, and steps 3 and 4 of the pass | None |
| `redis_owed`, the removals after the commit, the guarded return to `none` | None: a failed removal of a loser is retried by the next sweep from `ops_lock_conflicts` |
| The epoch raise with its retry (LT-5) and the mirror | Not needed for safety (D5) |
| The Postgres-only read path while no pass is owed | `allTiers` as today, with the three rules of D3 |

It keeps 0184's mark and its loop (LT-1), O3 (b)'s `GREATEST`, decision 2's bound, the O2 answer for refused acquisitions, the conflict table and the split-brain alert, and the documentation and runbook work of LT-6.

### Against decision 2

Decision 2 reads: "Tier 1 waits for at most the longest TTL a Tier 2 lock can carry, measured from the observed Postgres recovery. After that bound every Tier 2 lock has expired, so the pass increments the Postgres epoch as the Tier 3 rule does for the first store to recover, commits without the Redis locks, and Tier 1 resumes; the standard reconciliation runs when Redis returns." The drain design keeps the wait, its length, and its starting point. It differs in three details, each a question for the owner rather than a change made here (section 5, E1 to E3): Tier 1 does not wait at all while Redis answers, because the scope read replaces the pass; the epoch increment happens at the mark rather than at the end of the wait, because nothing happens at the end of the wait; and "the standard reconciliation" when Redis returns is the sweep, which resolves conflicts and copies nothing.

### What the drain design costs

- **A Tier 2 lock is not moved into Postgres.** Its holder keeps extending it in Redis after Postgres recovers, up to the deadline: at most `maxTTLSeconds` plus the margin after the recovery, an hour with the chart's value. A remediation that holds a Tier 2 lock past that point loses it at the deadline and acquires a new one at Tier 1, which is what §25.4 **Tier 3 isolation** already asks of Tier 3 holders. Under 0184, a copied lock moves to Postgres and can be extended without limit.
- **Redis stays on the Tier 1 acquisition path**: one `HGET` per acquisition, and up to the Redis client's timeout per acquisition while Redis does not answer. 0184's O1 (d) has the same cost on every operation.
- **Reads by ID consult Redis** when Postgres does not hold the lock, as today.

## 4. Simplifications considered and not recommended

- **Remove Tier 2.** With no Redis tier, a Postgres outage falls to Tier 3: a single replica (the default topology) keeps exact in-process exclusion with the replica-local warning, and a multi-replica deployment under `single-replica-only` refuses. Epochs, the pass, the conflict table, the split-brain alert, LOPSSVC-I3 to I5, and this change disappear; a restarted replica forgets its Tier 3 locks, and multi-replica deployments lose locks for the length of a Postgres outage. This contradicts §25.4's tier model and the premise of decision 2, so it is listed as question E4 for the owner and is not recommended.
- **Wait the full bound after every recovery**, with no Redis read: every Postgres blip would stop Tier 1 for an hour. Rejected.
- **Keep 0184 and repair it.** The repairs of section 2 add a copied-ID record, an atomic raise, and a wider owed rule on top of 0184's machinery, and the model still finds F3 and F9 with all of them. A further repair for F9 would gate Tier 1 on `redis_owed` with its own bound while Redis is unreadable, which is the drain deadline under another name. This is the fallback only if the owner wants Tier 2 locks moved into Postgres.

## 5. Recommendation

Adopt the drain design of section 3 in place of LT-1 to LT-5, with the mark wait of F5 and the restart mark of F6. It holds every safety property in the model under the same assumptions as 0184 (`drain_small`, `drain_crash`, `drain_failover`, `drain_skew_margin0`), each of its safeguards is shown to be needed by a configuration that removes it and fails, and it has none of F1 to F4, because it has no copy and decides nothing on an epoch. 0184 with the repairs of section 2 is the fallback; it keeps F3 and F9.

### Answers to O1 to O8 under the drain design

| Decision | Answer | Reason |
| :-- | :-- | :-- |
| O1 How a replica learns that a pass is owed | No pass gates Tier 1. A Tier 1 acquisition reads its own scope key in Redis (D2); while Redis cannot be read, it reads `tier2_drain_until` in Postgres, written by observers (D1). This keeps the two halves of option (d), with the scope read in place of the epoch read. | The scope read answers the question the epoch read approximates, whether a live Tier 2 lock holds this scope, and needs no epoch invariant (F1, F2). |
| O2 What a request receives while it waits | (c), unchanged: the request is handled as at Tier 3 under `ops.locks.memoryTier`, and the description of `503 REMEDIATION_LOCK_NO_COORDINATION` gains the wait. | The wait now happens only while Redis cannot be read, which is the Tier 3 condition for the scopes Tier 2 may hold. |
| O3 Which observation sets the recovery time | (b): each observer moves the deadline forward with `GREATEST`. | A later observer's Tier 2 locks were written before its own recovery (F10). |
| O4 Margin | The margin covers the longest time a Tier 2 acquire script can run after its replica's failed Postgres attempt (the Redis client's command timeout, times its retries) and the clock steps the deployment tolerates; 10 seconds as recommended is adequate only when the Redis client's timeout and retries stay below it. Alternatively the acquire script carries a deadline (Redis `TIME` at the attempt plus a few seconds) and refuses after it, and the margin stays 10 seconds for clock steps. | F8: constant offsets cancel; late scripts do not. |
| O5 Dual outage, Postgres first | (a): the same deadline applies to every recovery. | No replica can tell the cases apart while Redis is down. |
| O6 "Stamped with the outage start time" | (a): remove the phrase. | Nothing reads it, under either design. |
| O7 Model before the build | (a): done. This model is step 0184.S1's model; 0184.S2's build runs `drain_small`, `drain_crash`, `drain_failover`, and the sensitivity configurations again after any change to the rules. | The model found F1 to F3, which reading the design did not. |
| O8 Milestone | (a), unchanged. | The defects are real but need an outage of a store; no deployment exists. |

### New questions for the owner

- **E1. Adopt the drain design in place of LT-1 to LT-5?** Recommended: yes. Tier 2 locks stay in Redis until they expire, at most `maxTTLSeconds` plus the margin after the recovery; a holder whose remediation runs past that loses the lock at the deadline and acquires a new one at Tier 1, as Tier 3 holders already do. The alternative is 0184 with the repairs F1, F2, F4, `FixHandled`, and `FixMerge`, which keeps F3 and F9.
- **E2. Decision 2's wording.** Under the drain design, Tier 1 does not wait at all while Redis answers, and nothing happens at the end of the wait. Recommended: record that decision 2's wait applies only while Redis cannot be read, and that "the pass increments the Postgres epoch" becomes the increment at the mark (D5), with the epochs kept as information in the lock record and the conflict table.
- **E3. Close the window early (D4b)?** Recommended: yes. Without it, a Redis outage that starts within an hour of any Postgres recovery holds Tier 1 until the deadline. The sweep may clear the deadline once Redis holds no live lock and the margin has passed since the last mark; `drain_small` holds with it and `drain_closenomargin` fails without the margin.
- **E4. Remove Tier 2 altogether?** Not recommended now (section 4); listed because it removes this change entirely.
- **E5. Mark wait and restart mark** (F5, F6). Recommended: yes under either design. Both close limits that 0184 states, for 5 seconds of latency on an acquisition while Redis is down, and one empty pass or drain window after each restart.

### Effect on the 0184 records (for the records step; this analysis edits nothing)

- `change.md` LT-1 to LT-5 are replaced by D1 to D5; LT-6 keeps the error description and the logs, and its gauge becomes `lenny_ops_lock_tier2_drain_open` (1 while `tier2_drain_until` is in the future) **[design]**.
- "Specification" drops the shared check, the bounded commit, the `recovery_state` values, the step-3 and step-4 additions, and the `redis_owed` return; it keeps the §12.4 row and the error description; the **Storage Tiers** "When used" column for Tier 2 says that Redis serves the Tier 2 locks of an outage until they expire, and the numbered steps of the pass become the sweep.
- Issues: LOPSSVC-I3 is closed by D2; LOPSSVC-I4 by the removal of the copy; LOPSSVC-I5 changes from a defect to "not needed" (D5), and its Tier 3 increment is the mark's increment; LOPSSVC-I7 and the F-25.4.36 step-2 half are unchanged (step 2 no longer exists).
- F1 to F4 are defects of the 0184 draft rather than of the tree, so they need no issue if the drain design is adopted; if the owner keeps 0184, each becomes an open decision of the change, as "Formal models first" requires of a counterexample.

## 6. Model runs

TLC `v1.7.4` on the host's Java 21, 8 workers, a 12 GB heap, one configuration at a time under the workstation lock, on 2026-11-30 and 2026-12-01. `tests/formal/lockrecovery/README.md` states what each configuration checks, the abstractions, and which runs used an earlier revision of the module. A violation stops TLC, so a failing run's state count is the count at that point.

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
| `d0184_fixed_late` | 15,515 | 00s | `Mutex` violated (F9, one Postgres outage) |
| `d0184_raise` | 22,146 | 00s | `Mutex` violated (F9's path) |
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

`d0184_fixed_late` and `d0184_raise` ran on 2026-12-01, after the rest. No configuration reached the one-hour cap. Larger bounds for the drain design (three agents and four lock IDs; `MaxTime = 7` with `MaxTTL = 3`) are the next runs for the owner's other machine.

## 7. Limits of this analysis

- The model has one scope, two replicas, two agents, and two- or three-tick TTLs; it has no steals and no Tier 3 locks. Findings that need more (the steal half of F3, the third clock of F4) come from reading the code and the design.
- The drain design is checked with each acquisition's Redis read and Postgres insert as one step, and with the sweep's read and write as one step. The build has to put the Redis read after the insert, inside the acquisition's transaction, so that a Tier 2 lock written after the read counts as written after the grant (D2).
- Every finding assumes no replica is cut off from Postgres while the others reach it (`drain_partition`, and 0184's own "Limits").
