---
id: LOPSSVC-I4
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0184.S2
---

# The reconciliation pass leaves each lock it copies into Postgres in Redis

## Specification

[§25.4](../../spec/25_agent-operability.md#tier-transitions-and-split-brain-prevention) (The `lenny-ops` Service), **Tier Transitions and Split-Brain Prevention**: the pass copies each active Redis lock into Postgres with `INSERT ... ON CONFLICT (scope) DO NOTHING`, and applies the **deterministic split-brain resolution rule** when "both a Postgres lock (epoch `E_pre`) and a Redis lock (epoch `E_post`, `E_post > E_pre`) exist on the same scope at reconciliation time". `ops_lock_conflicts` "records every conflict for post-incident audit", and `OpsLockSplitBrainDetected` fires on `lenny_ops_lock_split_brain_detected_total` ([§16.5](../../spec/16_observability.md#165-alerting-rules-and-slos)).

## Evidence

- `pgstore.Store.Reconcile` (`pkg/ops/coordination/pgstore/pgstore.go`) inserts a Redis lock whose scope has no Postgres row through `insertLockTx`, keeping the lock's ID, and calls `resolveSplitBrain` for a scope that has a row. `resolveSplitBrain` does not compare the two lock IDs.
- `Service.Reconcile` (`pkg/ops/coordination/service.go`) removes a Redis lock only when it lost a resolution (`removeLoser`). Nothing removes a lock the pass copied, and `redisstore.Store.ActiveLocks` (`pkg/ops/coordination/redisstore/redisstore.go`) returns it until its key expires.
- The leader runs the pass on every tick of `LockEpochReconcileInterval` (one minute, `pkg/ops/opsservice/reconcile.go`), whether or not an outage happened.
- `Service.Get`, `List`, `Extend`, `Release`, and `Steal` walk `allTiers` and fall through to Redis when Postgres reports a lock absent.
- No test runs the pass twice: `TestTierTransitionSplitBrainReconciliation_spec_25_4` (`tests/component/coordination/tier_transition_test.go`) runs it once.
- Found by reading the code at `e71525278` while writing change 0184, 2026-11-30. Not reproduced by a test.

## Gap

On the tick after a pass that copied a lock, the pass reads the copy from Redis, finds the copied row on the same scope, and resolves the lock against itself: both are live, so it records a `pre_outage` conflict with an active loser in `ops_lock_conflicts`, raises `lenny_ops_lock_split_brain_detected_total`, emits `remediation.lock_split_brain_detected`, which fires the critical `OpsLockSplitBrainDetected`, and removes the Redis copy. After the row expires, a `Get` of the lock returns the split-brain `409` that names its own holder as the winner.

When the holder releases the copied row in Postgres before that tick, `Get`, `List`, and `Extend` serve the copy from Redis, and the tick finds no row on the scope and copies the released lock back into Postgres with its old expiry, so the scope stays held until then. A copy left in Redis also holds its scope at Tier 2 if Postgres fails again before the key expires.

## Suggested resolution

Change [0184](../../changes/0184-lenny-ops-lock-tier-recovery/change.md), LT-2 and LT-3: the pass removes each lock it copies or resolves from Redis after its commit, a Redis lock whose ID a Postgres row already holds is removed without a conflict, the pass runs only when it is owed, and the service reads and changes locks in Postgres only while Postgres answers and no pass is owed. Step 0184.S2 builds it.
