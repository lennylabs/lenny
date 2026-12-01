---
id: LOPSSVC-I3
status: planned
kind: build-gap
severity: high
requirements: []
change: 0184.S2
---

# Tier 1 acquisitions do not wait for the recovery reconciliation

## Specification

[§25.4](../../spec/25_agent-operability.md#tier-transitions-and-split-brain-prevention) (The `lenny-ops` Service), **Tier Transitions and Split-Brain Prevention**: when Postgres recovers, the service runs the reconciliation pass before it serves any new Tier 1 acquisition. The pass runs in one Postgres transaction that holds the reconciliation advisory lock, new Tier 1 acquisitions block on that advisory lock until the pass commits, and they then read the updated epoch.

## Evidence

- `Service.Acquire` (`pkg/ops/coordination/service.go`) tries Postgres first on every call and serves a Tier 1 acquisition as soon as Postgres answers. Nothing records that a recovery reconciliation is owed, and a successful Tier 1 acquisition clears the Postgres-down state (`Service.setActive`).
- The reconciliation runs only on the leader, once per `LockEpochReconcileInterval` (one minute, `pkg/ops/opsservice/reconcile.go`), so a replica can grant Tier 1 acquisitions for up to that interval after Postgres recovers, and for as long as the pass keeps failing.
- `pgstore.Store.Acquire` (`pkg/ops/coordination/pgstore/pgstore.go`) takes no advisory lock and writes `epoch = 0` on the new row, ignoring the epoch argument; only `pgstore.Store.Reconcile` takes the advisory lock.
- Found while fixing F-25.4.32 ([LOPSSVC-I1](../closed/LOPSSVC/LOPSSVC-I1-reconcile-reads-a-failed-redis-read-as-an-empty-tier-2.md)), 2026-11-30. The F-25.4.32 gap names this outcome ("`lenny-ops` resumes Tier 1"), and the fix of LOPSSVC-I1 does not change it: the pass no longer commits without the Redis tier, but Tier 1 does not wait for the pass.

## Gap

After a Postgres outage, a scope that a live Tier 2 lock holds can be acquired again at Tier 1 before the reconciliation copies the Tier 2 lock into Postgres, so two holders run until a later pass resolves them. A Tier 1 lock carries epoch 0 rather than the current outage epoch, so the split-brain rule compares a Tier 2 epoch against 0 for a lock taken after an earlier reconciliation.

## Suggested resolution

Gate Tier 1 on the reconciliation across replicas. Postgres cannot record the owed pass while it is down, so the signal comes from the epochs: a Postgres epoch below the Redis epoch means a pass is owed. One design has `pgstore.Store.Acquire` take the reconciliation advisory lock in shared mode, compare the Postgres epoch with the Redis epoch the replica last read, and refuse while the Postgres epoch is lower; the pass raises the Postgres epoch in its transaction. The design goes through a change, because it decides how a replica learns the Redis epoch and what an acquisition returns while it waits. Stamp the current Postgres epoch onto each Tier 1 row. The bound on the wait follows the owner's answer to [LOPSSVC-I2](../closed/LOPSSVC/LOPSSVC-I2-which-rule-applies-when-postgres-recovers-and-redis-stays-down.md). Add unit and component tests of an acquisition during a pending reconciliation.

Change [0184](../../changes/0184-lenny-ops-lock-tier-recovery/change.md) carries this design, and step 0184.S2 builds it: the recovery state in `ops_lock_epoch` (LT-1), the shared check of the advisory lock and the stamp of the Postgres epoch on each Tier 1 row (LT-2), and the pass that any replica runs when it finds the pass owed (LT-3). The owner settled the bound under LOPSSVC-I2 (0184 decision 2). How a replica learns the Redis epoch and what a lock request receives while the pass is owed are open decisions O1 and O2 of 0184.
