---
id: LOPSSVC-I1
status: closed
kind: build-gap
severity: high
requirements: []
closed: fixed
closed-by: fix/ops-reconcile-redis-errors
legacy: F-25.4.32
---

# The recovery reconciliation reads a failed Redis read as an empty Tier 2 and commits in Postgres

## Specification

[§25.4](../../../spec/25_agent-operability.md#tier-transitions-and-split-brain-prevention) (The `lenny-ops` Service), **Tier Transitions and Split-Brain Prevention**: when Postgres recovers, the reconciliation pass reads the maximum of the Redis and Postgres outage epochs, writes it to Postgres, copies the active Redis locks into Postgres, and applies the deterministic split-brain resolution rule. [§12.4](../../../spec/12_storage-architecture.md#124-redis-ha-and-failure-modes) (Redis HA and Failure Modes), **Shared Redis topology.**: every Redis failure path is bounded and ends in the fallback or the fail-closed state that the section owning the store states.

## Evidence

- `Service.Reconcile` in `pkg/ops/coordination/service.go` left the Redis epoch at 0 when `Epoch` failed and the Redis lock list empty when `ActiveLocks` failed, passed both to the Postgres reconciler, and then cleared the Postgres-down state.
- The Redis store maps every Redis error to `coordination.ErrStoreUnavailable` (`pkg/ops/coordination/redisstore/redisstore.go`).
- The leader runs the pass every `LockEpochReconcileInterval` (`pkg/ops/opsservice/reconcile.go`, wired in `cmd/lenny-ops/servicebody.go`).
- Filed in `BUILD-GAPS.md` as F-25.4.32 from the proposal 0099 audit of the **Shared Redis topology.** conditions, 2026-10-24.

## Gap

When Redis could not be read at the moment Postgres recovered, the pass committed a Postgres epoch that omitted the Redis epoch and copied no Tier 2 lock into Postgres, and reported success. The finding also named the discarded errors of the two Redis writes that follow the Postgres transaction, `SetEpoch` and `RemoveByID`.

## Suggested resolution

Return the read error and keep the Postgres-down state when a configured Redis store fails `Epoch` or `ActiveLocks`, so the next pass retries, and return or record the `SetEpoch` and `RemoveByID` errors.

## Resolution

Fixed on `fix/ops-reconcile-redis-errors` (2026-11-30), as the owner approved under RP-15 option (a). `Service.Reconcile` reads the Redis tier through `readRedisTier` before it calls the Postgres reconciler. When `Epoch` or `ActiveLocks` fails, the pass runs no Postgres transaction, keeps the Postgres-down state and the tracked epoch, and returns the read error wrapped with `ErrStoreUnavailable`, joined with the error of any pending loser removal that failed again; the reconcile loop logs it, and the next pass retries the reads. The `SetEpoch` and `RemoveByID` errors were already returned and retried by the fix of F-25.4.35 (0ae8a114e).

Tests: `TestReconcileDefersWhenARedisReadFails` and `TestReconcileReadFailureReportsPendingRemovalRetry` (`pkg/ops/coordination/reconcile_errors_test.go`), and the component test `TestReconcileWaitsForAnUnreachableRedisTier` (`tests/component/coordination/reconcile_redis_outage_test.go`), which makes a real Redis unreadable to the store, entirely and for the lock scan alone, and checks that Postgres commits nothing until Redis answers. The existing `SetEpoch` and `RemoveByID` failure tests in `reconcile_errors_test.go` cover the two writes.

This fix stops the pass from committing without the Redis tier. It does not stop Tier 1 from granting acquisitions before the pass commits, because `Service.Acquire` reaches Postgres whenever Postgres answers; that remainder is [LOPSSVC-I3](../../LOPSSVC/LOPSSVC-I3-tier-1-acquisitions-do-not-wait-for-the-recovery-reconciliation.md). Which rule applies while Redis stays unreachable after Postgres recovers is the owner's question [LOPSSVC-I2](../../LOPSSVC/LOPSSVC-I2-which-rule-applies-when-postgres-recovers-and-redis-stays-down.md).
