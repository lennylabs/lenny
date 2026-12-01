---
id: LOPSSVC-I2
status: closed
kind: question
severity: medium
requirements: []
closed: fixed
closed-by: 0184
---

# Which rule applies when Postgres recovers and Redis stays unreachable

## Specification

[§25.4](../../../spec/25_agent-operability.md#tier-transitions-and-split-brain-prevention) (The `lenny-ops` Service), **Tier Transitions and Split-Brain Prevention**: on recovery from Tier 2, the service reads the maximum of the Redis and Postgres outage epochs, writes it to Postgres in the reconciliation transaction, and resumes Tier 1 service; the reconciliation pass runs before any new Tier 1 acquisition. For Tier 3 operation (both stores down), the store that recovers first has its epoch incremented, and the second store's recovery runs the standard reconciliation. [§12.4](../../../spec/12_storage-architecture.md#124-redis-ha-and-failure-modes) (Redis HA and Failure Modes), **Shared Redis topology.**: every Redis failure path is bounded and ends in the fallback or the fail-closed state that the section owning the store states.

## Evidence

- After [LOPSSVC-I1](LOPSSVC-I1-reconcile-reads-a-failed-redis-read-as-an-empty-tier-2.md), `Service.Reconcile` (`pkg/ops/coordination/service.go`) returns an error and commits nothing while Redis cannot be read, and the leader retries every `LockEpochReconcileInterval` (one minute, `pkg/ops/opsservice/reconcile.go`). The Postgres-down state stays set until the pass commits or until a Tier 1 acquisition succeeds, which clears it (`Service.setActive`).
- The Tier 3 rule in §25.4 covers a recovery order only when both stores were down. A Postgres outage during which Redis served Tier 2 and then became unreachable before Postgres recovered matches neither the Tier 2 recovery rule, which reads the Redis epoch and locks, nor the Tier 3 rule.
- Found while fixing F-25.4.32; the owner approved the fix on 2026-11-30 ("RP-15: (a)") and asked for this question to be filed.

## Gap

§25.4 does not state what `lenny-ops` does when one store recovers while the other stays down after a Tier 2 period. With the fix, the reconciliation pass waits for Redis without bound, the Tier 2 locks taken during the outage are not copied into Postgres, and the Postgres epoch is not raised to the Redis epoch. Tier 1 acquisitions continue in the meantime, which [LOPSSVC-I3](../../LOPSSVC/LOPSSVC-I3-tier-1-acquisitions-do-not-wait-for-the-recovery-reconciliation.md) records.

## Options

1. Tier 1 waits for the reconciliation pass without bound: acquisitions do not go to Postgres until Redis answers and the pass commits, so they fall through to the in-memory tier under the `ops.locks.memoryTier` policy or refuse with `REMEDIATION_LOCK_NO_COORDINATION`. This keeps Postgres exclusivity and stops durable remediation locks for the length of the Redis outage.
2. Tier 1 waits for at most the longest TTL a Tier 2 lock can carry, measured from the observed Postgres recovery. After that bound every Tier 2 lock has expired, so the pass increments the Postgres epoch as the Tier 3 rule does for the first store to recover, commits without the Redis locks, and Tier 1 resumes; the standard reconciliation runs when Redis returns.
3. Apply the Tier 3 first-recovery rule at once: increment the Postgres epoch, commit without the Redis locks, and resume Tier 1. A live Tier 2 holder can then overlap a new Tier 1 holder until its lock expires.

## Recommendation

Option 2. It bounds the wait, as **Shared Redis topology.** requires of a Redis failure path, and resumes Tier 1 only when no Tier 2 lock can still be live. It needs a §25.4 edit through a change, and it depends on the Tier 1 gate that LOPSSVC-I3 asks for.

## Suggested resolution

The owner picks a rule. A change then states it in §25.4 **Tier Transitions and Split-Brain Prevention** and builds it with LOPSSVC-I3.

The owner chose option 2 on 2026-11-30 ("yes" to option 2, in chat). Decision 2 of change [0184](../../../changes/0184-lenny-ops-lock-tier-recovery/decisions.md) records it, with options 1 and 3 as the options not taken, and LT-4 of its design states the rule. Step 0184.S2 writes it into §25.4 **Tier Transitions and Split-Brain Prevention** and the §12.4 failure-behavior table and builds it with LOPSSVC-I3. Open decisions O3 to O5 of 0184 define the instant of the observed recovery, the margin for clock skew, and whether the rule also covers a dual outage in which Postgres recovers first.
