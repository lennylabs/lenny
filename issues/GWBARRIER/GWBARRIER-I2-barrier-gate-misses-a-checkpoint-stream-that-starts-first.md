---
id: GWBARRIER-I2
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0131.S7
---

# A checkpoint stream that reaches the adapter before the barrier is not linked, and the barrier waits out its deadline

## Specification

[§10.1.8](../../spec/10_gateway-internals.md#1018-rolling-updates-and-the-checkpointbarrier-protocol) (Rolling Updates and the CheckpointBarrier Protocol), step 3 **Checkpoint flush:**: "The gateway's barrier dispatcher opens the `Checkpoint` stream for each quiesced session **concurrently with** the in-flight `CheckpointBarrier` RPC", and "The adapter returns `CheckpointBarrierAck(barrier_id, checkpoint_ref, quiesced_ms)` only after that gateway-driven stream terminates".

## Evidence

- `pkg/gateway/core/checkpoint/barrier/barrier.go`: `dispatchOne` starts the `Checkpoint` stream in a goroutine and then sends the barrier, so either can reach the adapter first, checked on 2026-11-30.
- `pkg/adapter/coordination.go`: `barrierGate.link` returns false when no barrier is waiting, and `pkg/adapter/checkpoint.go` then neither records the stream's `checkpoint_id` nor calls `complete`, so a barrier that opens afterwards waits for a stream that has already ended.
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §4.6 (Gateway drain): "The gate link is racy". F-10.1.46 records a different cause, a barrier with no stream at all. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D4).

## Gap

On a drain, a session whose checkpoint stream wins the race holds its barrier until `checkpointBarrierAckTimeoutSeconds` and is counted as a timeout, which spends the drain's grace period.

## Suggested resolution

0131.S7, which changes how long the barrier holds (IC-7, **Barrier hold.**), has a stream that arrives before the barrier recorded on the slot's gate so the barrier links to it when it opens, and adds an `integration` case for each arrival order.
