# lenny-ops lock-tier recovery

Status: `Draft`, revision 1, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

`lenny-ops` keeps its remediation locks in tiers: Postgres (Tier 1), Redis (Tier 2), and the memory of each replica (Tier 3). [§25.4](../../spec/25_agent-operability.md#tier-transitions-and-split-brain-prevention) (The `lenny-ops` Service) **Tier Transitions and Split-Brain Prevention** states how locks taken in Redis during a Postgres outage are brought back into Postgres: a reconciliation pass runs before any new Tier 1 acquisition, in one transaction that holds the reconciliation advisory lock, and new Tier 1 acquisitions block on that lock until the pass commits.

The tree does not meet that rule, and the rule leaves one recovery order unstated:

- Tier 1 acquisitions do not wait for the pass. A replica grants a Tier 1 lock as soon as Postgres answers, so a scope that a live Tier 2 lock holds can be acquired again in Postgres before the pass copies the Tier 2 lock, and two holders run until a later pass resolves them ([LOPSSVC-I3](../../issues/LOPSSVC/LOPSSVC-I3-tier-1-acquisitions-do-not-wait-for-the-recovery-reconciliation.md), high). A Tier 1 lock carries epoch 0 rather than the current outage epoch.
- §25.4 does not say what happens when Postgres recovers while Redis, which served Tier 2 during the outage, is unreachable ([LOPSSVC-I2](../../issues/closed/LOPSSVC/LOPSSVC-I2-which-rule-applies-when-postgres-recovers-and-redis-stays-down.md)). Since the fix of [LOPSSVC-I1](../../issues/closed/LOPSSVC/LOPSSVC-I1-reconcile-reads-a-failed-redis-read-as-an-empty-tier-2.md) (merge `e71525278`), the pass waits for Redis without bound and commits nothing. The owner chose the rule on 2026-11-30 (decision 2).
- The pass leaves every lock it copies into Postgres in Redis. The next pass reads the copy, finds the same scope in Postgres, and records a split-brain conflict, which raises the critical alert `OpsLockSplitBrainDetected`. A copy whose Postgres row was released before that pass is read from Redis by `Get`, `List`, and `Extend`, and the pass copies it back into Postgres ([LOPSSVC-I4](../../issues/LOPSSVC/LOPSSVC-I4-the-reconciliation-pass-leaves-each-copied-lock-in-redis.md)).
- A replica raises the Redis outage epoch once, when it first sees Postgres fail, and does not retry a raise that fails. When Redis is down at that moment, or the raise fails for another reason, the Tier 2 locks of the outage carry the epoch of the last reconciliation. The Tier 3 rule that increments the epoch of the first store to recover is not built ([LOPSSVC-I5](../../issues/LOPSSVC/LOPSSVC-I5-the-redis-outage-epoch-raise-is-not-retried.md)). A design that reads a pending pass from the epochs needs every Tier 2 lock to carry an epoch above the Postgres epoch.
- §25.4 step 2 of the pass filters the Redis locks by "the epoch of the last reconciliation", which no store records (the step-2 half of F-25.4.36 in `BUILD-GAPS.md`).
- The split-brain runbook and the operator guide describe the split-brain with an endpoint and audit events that do not exist ([LOPSSVC-I7](../../issues/LOPSSVC/LOPSSVC-I7-split-brain-runbook-names-an-endpoint-and-audit-events-that-do-not-exist.md)).

The owner approved this change on 2026-11-30 as a single-topic change that closes LOPSSVC-I3 and states the LOPSSVC-I2 rule in §25.4 (decision 1).

## Scope

The change covers how the remediation locks recover across their tiers after an outage of Postgres, Redis, or both: when a reconciliation pass is owed and how every replica learns it, what a lock operation does while a pass is owed, who runs the pass, what it copies and removes, the bound on the wait when Redis stays unreachable after Postgres recovers, how the outage epoch is raised and stamped, and the metric, error description, and documentation of that behavior.

Besides LOPSSVC-I3 and the rule of LOPSSVC-I2, the change carries LOPSSVC-I4, LOPSSVC-I5, LOPSSVC-I7, and the step-2 half of F-25.4.36. Each concerns the same pass or the epochs it reads, and building them apart would rewrite the pass twice, which is the case for joining a change under the rule on the topic of a change in `.claude/rules/working-practices.md`. The owner has not yet reviewed this placement (`review-history.md`, revision 1).

It leaves out:

- The lock TTL policy. §25.4 **`lenny-ops` Helm Values** gives `ops.locks.minTTLSeconds` 10 and `maxTTLSeconds` 1800 and says a request outside them is rejected, while the code and the chart clamp to 0 and 3600, and the configuration reference names other keys and defaults ([LOPSSVC-I6](../../issues/LOPSSVC/LOPSSVC-I6-lock-ttl-bounds-differ-across-the-specification-the-chart-and-the-docs.md)). The recovery bound of this change reads the setting whatever its value, so it does not wait on that issue.
- The expression of `OpsLockSplitBrainDetected`, which tests a counter with `> 0` and so keeps firing after one event ([ALERTSLO-I2](../../issues/ALERTSLO/ALERTSLO-I2-the-lock-split-brain-alert-never-clears.md)). It belongs to the bundled alert set.
- The Redis Cluster durability statement of the Tier 2 guarantee, the other half of F-25.4.36.
- Tier 3 locks, which stay replica-local and are not reconciled upward, as **Tier 3 isolation** states.

## Terms

| Term | Meaning |
| :-- | :-- |
| Tier 1, Tier 2, Tier 3 | The lock stores of §25.4 **Storage Tiers**: Postgres (`ops_remediation_locks`), Redis (the `ops:{lock}:` keys), and the memory of one `lenny-ops` replica. |
| Postgres epoch | `ops_lock_epoch.current`, the outage epoch stored in Postgres. Written P below. |
| Redis epoch | The value of the key `ops:{lock}:epoch`. Written R below. |
| Reconciliation pass | The Postgres transaction of §25.4 that holds the reconciliation advisory lock (`pg_advisory_xact_lock(0xLOCK_EPOCH_RECONCILE)`), raises P to the larger of P and R, copies the active Tier 2 locks into Postgres, and applies the deterministic split-brain resolution rule. Called the pass below. |
| Recovery state | **[design]** The columns `recovery_state` and `recovery_observed_at` that this change adds to the `ops_lock_epoch` row. `recovery_state` is `none`, `pending`, or `redis_owed`. |
| Pass owed | A Tier 1 operation may not proceed until a pass commits: `recovery_state` is `pending`, or the replica read R above P. |
| Observed Postgres recovery | The Postgres-clock time stored in `recovery_observed_at`: the time at which a replica that had seen Postgres fail reached Postgres again (open decision O3 says which replica's time counts). |
| Recovery bound | The longest time Tier 1 waits for a pass while Redis cannot be read: `ops.locks.maxTTLSeconds`, the longest TTL a Tier 2 lock can carry, measured on the Postgres clock from the observed Postgres recovery (decision 2), with the margin that open decision O4 settles. |
| Bounded commit | **[design]** The transaction that ends the wait once the recovery bound has elapsed and Redis still cannot be read: it increments P, sets `recovery_state` to `redis_owed`, and commits without the Redis locks (decision 2). |
| Epoch raise | **[design]** The write that a replica makes to the Redis epoch before its first Tier 2 write after it sees Postgres fail: R becomes one more than the larger of R and the highest P the replica has read. |
| Shared check | **[design]** The read of the recovery state and P that each Tier 1 lock operation makes in its own transaction while it holds the reconciliation advisory lock in shared mode (`pg_advisory_xact_lock_shared`). |

## Resource owners

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| Tier 1 lock (an `ops_remediation_locks` row) | `pgstore.Store.Acquire`, called by `coordination.Service.Acquire` from the acquire handler; the pass, when it copies a Tier 2 lock | `Release` (the holder), `Steal` (transfers the holder), the reaper and the lazy takeover of an expired row, and the pass when the Redis lock wins over an expired Postgres row |
| Tier 2 lock (a scope key and an ID key under `ops:{lock}:`) | `redisstore.Store.Acquire`, called by `Service.Acquire` only while Postgres does not answer | `Release`, `Steal` (transfers), Redis key expiry, the pass's removal of a losing lock, and, under this change, the pass's removal of each lock it copied into Postgres |
| Tier 3 lock (a `MemStore` entry) | `Service.Acquire` when no durable tier answers and `ops.locks.memoryTier` allows it | `Release`, `Steal`, and the TTL wheel |
| Recovery state `pending` | The first Postgres statement of a replica that saw Postgres fail (LT-1) | The pass's commit, or the bounded commit, which moves it to `redis_owed` |
| Recovery state `redis_owed` | The bounded commit, or a pass whose Redis removals failed | The next pass whose Redis reads and removals succeed |
| Reconciliation advisory lock | The pass (exclusive) and each shared check (shared), in their own transactions | The commit or rollback of that transaction |

`lenny-ops` owns every resource in the table; no other component allocates or releases them.

## High-level design

Postgres records whether a pass is owed, because the replicas that saw the outage are not the only replicas that grant locks. A replica that saw Postgres fail marks the recovery as pending in Postgres on its first successful statement afterwards. Every Tier 1 lock operation reads that mark, and the Postgres epoch, in its own transaction while it holds the reconciliation advisory lock in shared mode, so it waits for a pass that is running and sees the result of a pass that has committed. When no mark is set, the operation also compares the Redis epoch it reads with the Postgres epoch, which catches an outage whose observing replica has not come back.

When a pass is owed and Redis answers, the replica runs the pass itself and then serves the operation in Postgres. The pass copies every active Tier 2 lock into Postgres, resolves the scopes held in both stores, and then removes the copied and losing locks from Redis, so Redis never holds a lock that Postgres already holds. While Postgres answers and no pass is owed, the service reads and changes locks in Postgres only.

When a pass is owed and Redis cannot be read, Tier 1 waits for the recovery bound: the longest TTL a Tier 2 lock can carry, from the observed recovery. Lock requests in the wait are handled as at Tier 3 (open decision O2). After the bound, every Tier 2 lock written before the recovery has expired, so a bounded commit increments the Postgres epoch and Tier 1 resumes. The standard pass runs when Redis answers again.

Every Tier 2 lock carries an epoch above the Postgres epoch, because a replica raises the Redis epoch above every Postgres epoch it has read before its first Tier 2 write of an outage, and retries the raise until it succeeds. Tier 1 locks carry the current Postgres epoch.

## Requirements

None by identifier. §25.4 and §12.4 are numbered sections, and the pages that will hold their requirements (REMED, LOPSSVC, and OPSREM) are placeholders.

## Current state

On `main` at `e71525278`:

- `Service.Acquire` (`pkg/ops/coordination/service.go`) tries Postgres first on every call and returns the Postgres lock as soon as `pgstore.Store.Acquire` succeeds. `setActive(StorePostgres)` then clears the replica's in-memory Postgres-down flag `pgDown`. Nothing in Postgres or Redis records that a pass is owed.
- `pgstore.Store.Acquire` (`pkg/ops/coordination/pgstore/pgstore.go`) runs one `INSERT ... ON CONFLICT (scope) DO UPDATE ... WHERE expires_at <= now()` with `epoch` 0 and ignores its epoch argument. It takes no advisory lock. Only `pgstore.Store.Reconcile` takes `pg_advisory_xact_lock(advisoryReconcileKey)`, so nothing blocks on it.
- The pass runs only on the leader, every `LockEpochReconcileInterval` (one minute, `pkg/ops/opsservice/reconcile.go`), through `LockEpochReconcile` in `cmd/lenny-ops/servicebody.go`. It runs on every tick whether or not an outage happened.
- `Service.Reconcile` reads R and every active Tier 2 lock through `readRedisTier`, and since LOPSSVC-I1 returns without a Postgres transaction when either read fails. `pgstore.Store.Reconcile` writes the larger epoch, inserts each Redis lock whose scope has no Postgres row, and calls `resolveSplitBrain` for a scope held in both. It does not compare lock IDs, so a lock it copied on an earlier pass is resolved as a conflict with itself. The service removes a losing Redis lock through `RemoveByID` and keeps failed removals in the in-memory `pendingRemovals`, which a new leader does not inherit. It removes no copied lock.
- `Service.Get`, `List`, `Extend`, `Release`, and `Steal` walk every tier through `allTiers` and fall through to Redis when Postgres reports a lock absent, so a Redis lock is read and changed while Postgres answers.
- `Service.onPostgresUnavailable` sets `pgDown` and calls `IncrementEpoch` on Redis once. When the call fails, nothing retries it until `pgDown` clears. No code records the outage start time or the `pendingEpochIncrement` flag of the Tier 3 rule, and no code increments the Postgres epoch when Postgres recovers first.
- The Redis acquire script stamps the Tier 2 lock with R (`redisstore.Store.Acquire`, `pkg/ops/coordination/redisstore/redisstore.go`). Every tier clamps the TTL through `coordination.NormalizeTTL`, whose ceiling `ops.locks.maxTTLSeconds` reaches `coordination.SetTTLBounds` through `--locks-max-ttl-seconds` (`cmd/lenny-ops/deps_setup.go`); the chart sets 3600 (`charts/lenny/values.yaml`).
- The Tier 3 gate `CoordinationGate.Evaluate` (`pkg/ops/coordination/gate.go`) applies `ops.locks.memoryTier` and yields `503 REMEDIATION_LOCK_NO_COORDINATION` when it refuses.
- No model under `tests/formal/` covers the remediation locks. The models there cover the audit chain, the session lifecycle, the token rules, and the upload credential.

## Detailed design

### LT-1 The recovery state in Postgres

A migration adds these columns to `ops_lock_epoch`: `recovery_state TEXT NOT NULL DEFAULT 'none'`, constrained to `none`, `pending`, and `redis_owed`, and `recovery_observed_at TIMESTAMPTZ` (null while the state is `none`). Both have a server default or allow null, as §10.5 requires of a column added to a table that older replicas write.

A replica that saw a Postgres statement fail keeps its in-memory `pgDown` flag. Its first Postgres statement that succeeds afterwards, whatever lock operation carries it, is preceded in the same transaction by a write that sets `recovery_state` to `pending` and sets `recovery_observed_at` from Postgres `now()`. Open decision O3 settles whether a later replica's write moves `recovery_observed_at` forward. A state of `redis_owed` becomes `pending` again, because a new outage has begun. The replica then clears `pgDown`. So that the mark does not wait for a lock request, every replica, leader or not, runs a loop that tries the write every 5 seconds **[design]** while `pgDown` is set.

### LT-2 The Tier 1 gate

Each Tier 1 lock operation (acquire, get, list, extend, release, and steal) runs in a transaction that first takes the reconciliation advisory lock in shared mode and reads `current`, `recovery_state`, `recovery_observed_at`, and `now()` from `ops_lock_epoch`. A running pass holds the lock in exclusive mode, so the operation waits for it to commit and then reads its result, as §25.4 already requires of acquisitions.

A pass is owed when `recovery_state` is `pending`, or when it is `none` and the replica read R above P. How the replica learns R is open decision O1. The recommended answer reads R from Redis before each Tier 1 operation, with the Redis client's timeouts, and treats a failed read as no evidence of a pass.

When a pass is owed:

1. When the replica can read Redis, it runs the pass (LT-3) and repeats the operation.
2. When it cannot, and `now()` is at least the recovery bound past `recovery_observed_at`, it runs the bounded commit (LT-4) and repeats the operation.
3. Otherwise an acquisition does not reach Tier 1: it is handled as a Tier 3 acquisition under `ops.locks.memoryTier` (open decision O2). A read, extension, release, or steal of a lock that Postgres already holds proceeds in Postgres, because a live Postgres lock keeps its scope under the deterministic split-brain resolution rule. A lock held only in Redis cannot be reached and reads as absent, as it does today while Redis is down.

An acquisition that proceeds stamps the new row with P in place of 0.

When no pass is owed and Postgres answers, the service reads and changes locks in Postgres and in the in-memory tier only. A lock found only in Redis is treated as absent, because every Tier 2 lock of the last outage is in Postgres once the pass has committed. Redis is consulted for lock records only while Postgres does not answer, and by the pass.

### LT-3 The reconciliation pass

Any replica runs the pass when LT-2 finds it owed, and the leader's `lock-epoch-reconcile` loop runs it as well. The pass runs in one transaction that holds the advisory lock in exclusive mode, so concurrent passes run one after the other. The replica reads R and the active Tier 2 locks before it opens the transaction, as `Service.Reconcile` does now. Inside the transaction, the pass reads the recovery state again, and it ends without a write when the state is `none` and R does not exceed P, because another pass has committed.

Within the transaction the pass:

1. Writes the larger of R and P to `ops_lock_epoch.current`.
2. Takes every active Tier 2 lock, whatever its epoch. This replaces the step-2 filter "with epoch ≥ the epoch of the last reconciliation" (the step-2 half of F-25.4.36).
3. For a Tier 2 lock whose ID a Postgres row of the same scope already holds, records nothing and marks the Redis lock for removal. This is the copy of an earlier pass whose removal failed.
4. For a Tier 2 lock whose ID `ops_lock_conflicts` records as the loser of an earlier resolution, records nothing and marks it for removal. This replaces the in-memory `pendingRemovals`, so a new leader finishes the removals of the old one.
5. Copies each other Tier 2 lock whose scope has no Postgres row, stamped with the new P, and marks it for removal.
6. Applies the deterministic split-brain resolution rule to each scope held in both stores, as §25.4 states, and marks the Redis lock for removal whichever lock wins.
7. Sets `recovery_state` to `redis_owed` and commits.

After the commit, the replica removes each marked lock from Redis by ID (`RemoveByID` deletes only a lock whose stored ID matches), and mirrors the new P to the Redis epoch. When every removal and the mirror succeed, it sets `recovery_state` to `none` in a second statement, guarded by the state and `current` it committed, so a newer outage's `pending` is kept. When any of them fails, the state stays `redis_owed`, which does not gate Tier 1, and the next pass repeats them.

The leader's loop runs the pass on its tick only when the recovery state is `pending` or `redis_owed`, or when it reads R above P. It also mirrors P to the Redis epoch whenever it reads R below P.

### LT-4 The bound when Redis stays unreachable

This is the rule of decision 2. When a pass is owed, `recovery_state` is `pending`, and Redis cannot be read, Tier 1 waits until the recovery bound has elapsed from `recovery_observed_at` on the Postgres clock. The bound is `ops.locks.maxTTLSeconds`, which `coordination.NormalizeTTL` applies to every Tier 2 acquisition, extension, and steal, plus the margin of open decision O4.

The bound is long enough because no replica that reaches Postgres writes a Tier 2 lock after its own observed recovery: an acquisition goes to Postgres while Postgres answers (LT-2), and an extension or steal of a Tier 2 lock is not attempted while Postgres answers. Every Tier 2 lock written by such a replica was written before its recovery, so it expires within `maxTTLSeconds` of that time on the Redis clock.

Once the bound has elapsed, the first replica whose Tier 1 operation finds the pass owed, or the leader's loop, runs the bounded commit: a transaction that holds the advisory lock in exclusive mode, checks that the state is still `pending` and the bound has still elapsed, increments `ops_lock_epoch.current` by one, as the Tier 3 rule does for the first store to recover, sets `recovery_state` to `redis_owed`, and commits without any Redis lock. Tier 1 then serves operations again. When Redis answers, the pass of LT-3 runs from the `redis_owed` state, copies or resolves any Tier 2 lock that is still active, and removes it from Redis.

A dual outage in which Postgres recovers first looks the same to every replica, because none of them can read Redis to learn whether it served Tier 2 locks. Open decision O5 asks whether the bound applies there too, in place of the immediate increment of the Tier 3 rule.

### LT-5 The epoch raise

Before a replica writes its first Tier 2 lock after it sets `pgDown`, it raises the Redis epoch with one script over `ops:{lock}:epoch`: the new value is one more than the larger of the stored value and the highest P that the replica has read, and the script returns it. The replica stamps that value on its Tier 2 locks. When the raise fails, the replica writes no Tier 2 lock, treats Redis as unavailable for the acquisition, and tries the raise again on its next Tier 2 acquisition. A Redis client that resends a lost raise advances the epoch twice, which keeps it monotonic.

The raise is also the increment that the Tier 3 rule gives the first store to recover when Redis recovers first: during a dual outage the raise fails, so it happens on the first Tier 2 acquisition after Redis answers. The phrase "stamped with the outage start time" in the Tier 3 rule has no reader in the specification and no code; open decision O6 asks whether to remove it.

Every Tier 2 lock therefore carries an epoch above every Postgres epoch its replica has read, and P never moves backward. A replica reads P on each Tier 1 operation (LT-2), so a lock it writes after the last pass carries an epoch above that pass's P.

### LT-6 Metric, error description, and logs

- **[design]** The gauge `lenny_ops_lock_recovery_pending` is 1 while the replica last read `recovery_state` as `pending`, and 0 otherwise. Its help text names the recovery bound. `lenny_ops_lock_outage_epoch` shows the epoch after a pass or a bounded commit.
- The description of `503 REMEDIATION_LOCK_NO_COORDINATION` in the §25.4 error table gains the wait: Postgres answers, a pass is owed, Redis cannot be read, the recovery bound has not elapsed, and the in-memory tier is not permitted. Under open decision O2, option (b), a new code takes its place.
- A replica logs the start of the wait, the bounded commit with the epoch it wrote, each pass with the counts it copied, resolved, and removed, and each failed removal.

## Worked example

Two replicas, A and B, run with `ops.locks.memoryTier` at `single-replica-only` and `ops.locks.maxTTLSeconds` at 3600, the chart's value. P and R are 4, and the recovery state is `none`.

1. At 10:00 Postgres stops answering. A's acquisition for bob on `pool:alpha` fails in Postgres. A sets `pgDown`, raises R to 5 (LT-5), and writes bob's lock to Redis with epoch 5 and `ttlSeconds` 600, so it expires at 10:10 on the Redis clock.
2. At 10:05 Redis stops answering as well.
3. At 10:07 Postgres answers. Within 5 seconds A's mark loop sets `recovery_state` to `pending` and `recovery_observed_at` to 10:07:00.
4. At 10:20 carol asks B for `pool:alpha`. B's shared check finds the state `pending`, B cannot read Redis, and 10:20 is before the bound. B handles the request as at Tier 3: two replicas run, so the gate answers `503 REMEDIATION_LOCK_NO_COORDINATION`. `lenny_ops_lock_recovery_pending` is 1 on both replicas.
5. At 11:07:10, the bound with the 10-second margin of option O4 (a), the leader's loop runs the bounded commit: P becomes 5 and the state `redis_owed`. Carol's next request takes `pool:alpha` at Tier 1 with epoch 5.
6. At 12:00 Redis answers. The leader's loop runs the pass from `redis_owed`: R is 5, bob's lock expired at 10:10 and is not active, so the pass copies nothing, P stays 5, the mirror writes 5 to Redis, and the state becomes `none`.

Had Redis answered at step 3, A's first Tier 1 operation would have run the pass at once: bob's lock would be copied into Postgres with epoch 5 and removed from Redis, and carol would receive `409 REMEDIATION_LOCK_CONFLICT` naming bob until 10:10.

## Limits, and alternatives rejected

Limits:

- The bound covers the Tier 2 locks written by every replica that reaches Postgres again. A replica that cannot reach Postgres but can reach Redis after another replica's observed recovery, such as one behind a network partition, keeps writing Tier 2 locks, and one of them can outlive the bound. The pass that runs when Redis answers resolves it under the deterministic split-brain resolution rule, in which the Postgres lock wins while both are live. The same holds for a replica that wrote Tier 2 locks and stopped before it reached Postgres again.
- Between Postgres's return and the first mark, up to the period of the mark loop of LT-1, a replica that did not see the outage and cannot read Redis finds no pass owed and grants Tier 1 locks.
- A replica that saw the outage and stops before it reaches Postgres again writes no `pending` state. Its outage is detected from R above P while Redis answers, and is not detected while Redis does not answer.
- The wait of LT-4 lasts up to `ops.locks.maxTTLSeconds` plus the margin, 3600 seconds and more with the chart's value. During it, durable locks are unavailable, and acquisitions follow `ops.locks.memoryTier`.
- A change of `ops.locks.maxTTLSeconds` during an outage changes the bound. A Tier 2 lock written under a larger value can outlive a bound computed from a smaller one.
- During a rolling upgrade that crosses this change, a replica of the previous release does not make the shared check. Lenny has no deployment outside the project, so the change adds no compatibility mode.
- Each Tier 1 operation reads the Redis epoch under the recommended answer to O1, which adds a Redis round trip to each lock operation, and up to the Redis client's timeout while Redis does not answer.

Alternatives rejected:

- Options 1 and 3 of LOPSSVC-I2, which the owner did not choose (decision 2).
- Gating Tier 1 on the in-memory `pgDown` flag of each replica. A replica that did not see the outage would grant Tier 1 locks at once.
- Keeping the leader-only pass and making acquisitions wait for its next tick, which adds up to `LockEpochReconcileInterval` to every acquisition after a recovery.
- Removing copied locks from Redis inside the pass's transaction. Redis cannot join the Postgres transaction, so the removal follows the commit and is retried from the recovery state.

## Specification and non-specification changes

### Specification

Step 0184.S2 writes these edits. The statements of §25.4 are under **The `lenny-ops` Service**.

- §25.4 **Remediation Coordination**, **Storage Tiers**: the table's "When used" column for Tier 2 states that Redis serves lock reads and changes only while Postgres does not answer. The paragraph after the Tier 1 schema replaces "Acquisitions at Tier 1 use `epoch = 0` (reserved for the Postgres tier)" with the stamp of the current Postgres epoch, and states the shared check of LT-2. The `ops_lock_epoch` schema gains `recovery_state` and `recovery_observed_at` **[design]**.
- §25.4 **Tier 3 — In-memory**: the `ops.locks.memoryTier` policy also governs acquisitions during the wait of LT-4 (open decision O2).
- §25.4 **Tier Transitions and Split-Brain Prevention**, **Outage epochs.**: the first bullet states the epoch raise of LT-5 in place of "increments the Redis-side epoch via `INCR ops:{lock}:epoch`"; the second bullet states the recovery state of LT-1 and the gate of LT-2; the Tier 3 bullet states that the raise is the Redis-first increment, states the Postgres-first case under open decision O5, and drops or defines "stamped with the outage start time" under open decision O6.
- §25.4 **Tier Transitions and Split-Brain Prevention**: the sentence "Because both stores hold the epoch and reconciliation uses the maximum, the system is **safe under any single-store outage and any out-of-order recovery sequence**" is restated with the partition limit above.
- §25.4 **Tier Transitions and Split-Brain Prevention**, the paragraph "When Postgres recovers, the service performs a **reconciliation pass**": states when a pass is owed, that any replica runs it, that every Tier 1 lock operation makes the shared check, and the recovery bound and the bounded commit of LT-4 (decision 2).
- The numbered steps of the pass: step 2 takes every active Tier 2 lock (F-25.4.36, step-2 half); new steps state the removal of copies and of recorded losers, and the `redis_owed` state; step 5 states the removal from Redis after the commit and the return to `none`.
- **Grace period for same-epoch Redis acquisitions:** unchanged in effect; it names the pass as the point at which the Tier 2 locks reach Postgres.
- §25.4 **Multi-Replica Behavior**: Tiers 1 and 2 recover across replicas through the recovery state.
- §25.4 **Error Codes**: the description of `REMEDIATION_LOCK_NO_COORDINATION` gains the wait of LT-4, or a new code under O2 (b).
- §25.4 **Metrics**: the gauge `lenny_ops_lock_recovery_pending` **[design]**.
- §25.4 **Leader Election**: the bullet "lock outage epoch reconciliation" states that the leader's loop is a backstop and that any replica runs a pass it finds owed.
- §25.4 **Dependencies**: the Postgres and Redis rows state the wait for the pass after a Postgres recovery and its bound.
- §25.4 **Multi-Replica Lenny-Ops Scaling**, **In-memory lock tier becomes per-replica.**: the wait of LT-4 joins the dual outage as a period in which the in-memory tier policy applies.
- §12.4 (Redis HA and Failure Modes), the failure-behavior table after **Security:**: a row for the remediation locks: while Redis is unavailable, locks are served from Postgres; after a Postgres outage, Tier 1 waits for the pass at most the recovery bound and then resumes; §25.4 states the rule. This states the bounded failure path that **Shared Redis topology.** requires of each Redis store.
- §16.1: the list of `lenny-ops` remediation lock metrics gains `lenny_ops_lock_recovery_pending`.
- §15.1: no edit. The remediation lock codes are in the §25.4 error table, which gains a code only under O2 (b).

The edits that would apply under the options not recommended are named in each open decision.

### Non-specification changes

- A migration adds `recovery_state` and `recovery_observed_at` to `ops_lock_epoch`.
- `pkg/ops/coordination`: `Service` gains the recovery mark of LT-1 and its loop on every replica, the gate of LT-2, the inline pass and bounded commit, the Postgres-only read and change path while Postgres answers, and the epoch raise with its retry; `pendingRemovals` is removed; the `Metrics` interface gains the recovery gauge.
- `pkg/ops/coordination/pgstore`: each lock operation runs in a transaction with the shared check; `Acquire` stamps P; `Reconcile` gains steps 3, 4, and 7 and returns the IDs to remove; new methods for the recovery mark, the bounded commit, and the return to `none`.
- `pkg/ops/coordination/redisstore`: the epoch raise script.
- `pkg/ops/opsservice/reconcile.go` and `cmd/lenny-ops/servicebody.go`: the loop runs the pass only when it is owed, and runs the bounded commit; `cmd/lenny-ops/locks.go` registers the gauge.
- `pkg/alerting/rules`: no change.
- A model under `tests/formal/` when open decision O7 settles on option (a).

## Documentation

- `docs/operator-guide/agent-operability.md` (operator): the "Remediation locks" section gains how locks recover after an outage of Postgres, Redis, or both, the wait while Redis stays unreachable after Postgres recovers with its bound and the setting that sets it, what an agent receives during the wait under each `ops.locks.memoryTier` value, the gauge, and the partition limit. Its sentence that describes a split-brain as a steal while the holder was live is replaced by the outage case. The "Postgres down", "Redis down", and "Postgres + Redis both down" rows of the degradation table state the recovery behavior.
- `docs/runbooks/ops-lock-split-brain.md` (operator): the diagnosis reads `GET /v1/admin/remediation-locks`, the audit event `remediation.lock_split_brain_detected`, and the `ops_lock_conflicts` table in place of the endpoint and events that do not exist (LOPSSVC-I7); the page explains the cause (a Tier 2 lock and a Postgres lock on one scope after an outage, or a Tier 2 lock written behind a partition past the bound) and names the gauge for a recovery that is still waiting.
- `docs/runbooks/postgres-failover.md` and `docs/runbooks/redis-sentinel-failover.md` (operator): a note that `lenny-ops` remediation locks wait for the pass after a Postgres recovery, up to the bound when Redis is also down, with a link to the operator guide.
- No reader-facing behavior changes: OPSREM. The remediation lock endpoints keep their paths, bodies, and codes.

## Tests

Each test carries a `// spec:` annotation for §25.4 (The `lenny-ops` Service), or §12.4 for the bounded failure path, as `spec-annotations.md` states for a page that has not landed.

### Paths and faults

The change allocates and releases locks, so the tests follow "Releases and terminal transitions" in `.claude/rules/test-coverage.md`. The table lists each path that reaches a lock's release or its copy into Postgres, and each step at which a fault is injected. A fault is a Postgres or Redis error, a replica stop, or a leader change.

| Path | Steps where a fault is injected | Expected state after the fault |
| :-- | :-- | :-- |
| Recovery mark (LT-1) | Before the mark is written; between the mark and the operation's statement | No Tier 1 operation proceeds without a shared check that reads the mark or R |
| Tier 1 acquire with the shared check | Before the shared lock; between the check and the insert; at commit | No row without a check; a row carries P; no advisory lock left held |
| Inline pass (LT-3) | Redis read of R; Redis read of the locks; each copy; each resolution; commit; each removal from Redis; the mirror; the return to `none` | Nothing committed, or the committed state with `redis_owed` until the removals and the mirror succeed; no lock both in Postgres and live in Redis after the next pass |
| Leader's pass | Leader change between the commit and the removals | The new leader removes the copies and the recorded losers without a new conflict row |
| Bounded commit (LT-4) | Before the bound; at the bound; Redis answering during the commit; commit | No commit before the bound; one increment of P after it; Tier 1 resumes only after the commit |
| Epoch raise (LT-5) | The raise script; a resent raise | No Tier 2 lock without a raise; R above every P the replica read |
| Release, extend, and steal while Postgres answers | A Redis-only lock with no pass owed; with a pass owed and Redis readable; with a pass owed and Redis unreadable; a Postgres-held lock during the wait | Redis is not changed; the lock is served from Postgres after the pass; `404` for the Redis-only lock; the Postgres-held lock is served |
| Release and expiry of a copied lock | Release in Postgres before the removal from Redis; a Postgres outage before the removal | The released lock is not served and is not copied back |

### Tiers

- **Unit** (`pkg/ops/coordination`, `pgstore`, and `redisstore`, with fakes of both stores): each row of the table; each outcome of the gate; the bound before, at, and after its end, with and without the margin of O4; the state transitions `none`, `pending`, and `redis_owed`; and the gauge. Randomized interleavings of acquire, release, extend, steal, the pass, the bounded commit, and outages across two and three `Service` values that share the fake stores run under `-race` in the gate image, since `-race` builds do not link on the macOS hosts.
- **Component** (`tests/component/coordination`, with Postgres and Redis containers and the slot guard): two and three `Service` values over one Postgres and one Redis; an acquisition on a second replica during a pending pass is held until the pass commits and then receives `409` for a scope that a Tier 2 lock holds (LOPSSVC-I3); a second pass records no conflict and leaves no copy in Redis, and a lock released in Postgres before the second pass is not copied back (LOPSSVC-I4); a raise that fails is retried and the Tier 2 lock carries an epoch above P (LOPSSVC-I5); Redis unreadable after Postgres recovers, with a TTL ceiling of a few seconds, keeps Tier 1 waiting until the bound and then resumes it, and the standard pass runs when Redis answers (decision 2); concurrent passes from several replicas commit one result; the shared and exclusive advisory locks interleave without a deadlock.
- **Chaos** (`tests/chaos`, under the `chaos` build tag, through the HTTP handler as `ops_lock_no_coordination_test.go` does): Postgres and Redis outages in each order with two replicas, the recovery bound shortened through `ops.locks.maxTTLSeconds`, and a leader failover during the pass.
- **Leak checks**: after each case, each scope has at most one live holder across Postgres and Redis once the state is `none`; no Redis key holds a lock that Postgres holds or that was released; `pg_locks` holds no advisory lock of the reconciliation key; and the recovery state is `none` once both stores answer and the pass has run.
- **Docs**: the documentation gates of the docs tier on the edited pages.
