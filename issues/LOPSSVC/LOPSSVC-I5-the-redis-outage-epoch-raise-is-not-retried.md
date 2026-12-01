---
id: LOPSSVC-I5
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0184.S2
---

# The Redis outage epoch is raised once per outage and not retried, and the Tier 3 increment is not built

## Specification

[§25.4](../../spec/25_agent-operability.md#tier-transitions-and-split-brain-prevention) (The `lenny-ops` Service), **Tier Transitions and Split-Brain Prevention**, **Outage epochs.**: "On Postgres → Tier 2 transition: the service increments the Redis-side epoch via `INCR ops:{lock}:epoch`, stamps the new value onto every Tier 2 acquisition." "On Tier 3 (both stores down) operation: `lenny-ops` records the outage start time and an in-memory `pendingEpochIncrement` flag. When **either** Redis or Postgres recovers first, the recovering store's epoch counter is incremented by 1 and stamped with the outage start time." The split-brain rule assumes `E_post > E_pre`.

## Evidence

- `Service.onPostgresUnavailable` (`pkg/ops/coordination/service.go`) sets `pgDown` and then calls `IncrementEpoch` on Redis. When the call fails, it does not record the failure, and later observations return early because `pgDown` is set, so no raise is attempted until `pgDown` clears.
- The Redis acquire script stamps the stored epoch on each Tier 2 lock (`redisstore.Store.Acquire`, `pkg/ops/coordination/redisstore/redisstore.go`), so a lock written after a failed raise carries the epoch of the last reconciliation.
- No code records an outage start time or a `pendingEpochIncrement` flag, and `setActive(StorePostgres)` clears `pgDown` on the first Tier 1 acquisition after a recovery without incrementing the Postgres epoch.
- `pgstore.Store.SetEpoch` mirrors the reconciled epoch to Redis after the pass, and a failed mirror leaves the Redis epoch below the Postgres epoch until the next pass.
- Found by reading the code at `e71525278` while writing change 0184, 2026-11-30. Not reproduced by a test.

## Gap

In a dual outage, or when the first raise fails, the Tier 2 locks of the outage carry an epoch no higher than the Postgres epoch, so `E_post > E_pre` does not hold, and a design that detects a pending pass from the Redis epoch exceeding the Postgres epoch misses the outage. The Tier 3 rule's increment for the first store to recover is not built for either order, and the outage start time it stamps has no reader in the specification.

## Suggested resolution

Change [0184](../../changes/0184-lenny-ops-lock-tier-recovery/change.md), LT-5: before its first Tier 2 write of an outage, a replica raises the Redis epoch to one more than the larger of the stored value and the highest Postgres epoch it has read, writes no Tier 2 lock until the raise succeeds, and retries it on the next Tier 2 acquisition. The Postgres-first increment follows decision 2 of 0184 and its open decision O5, and the outage start time its open decision O6. Step 0184.S2 builds it.
