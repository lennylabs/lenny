---
id: GWBARRIER-I1
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0131.S7
---

# The CheckpointBarrier acknowledgement metrics are catalogued and never emitted

## Specification

[§16.1](../../spec/16_observability.md#161-metrics) (Metrics): `lenny_checkpoint_barrier_ack_total`, "counter labeled by `pool`, `outcome`: `success`, `timeout`, `partial_captured`, `error`", and `lenny_checkpoint_barrier_ack_duration_seconds`, "wall-clock time from `CheckpointBarrier` send to `CheckpointBarrierAck` receipt per pod".

## Evidence

- `pkg/observability/metrics/catalog.go` lists both metrics, and no code under `pkg/` or `cmd/` records either, checked on 2026-11-30.
- `pkg/gateway/core/session/adapterclient/client.go` decodes `quiesced_ms` from the barrier response, and nothing reads it.
- 0193's metric bijection (G2c, in 0145.S1) covers the adapter's metrics only.
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §4.6 (Gateway drain). Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D3).

## Gap

An operator cannot see how a rolling update's barrier ends or how much of the grace period checkpoint flushing takes.

## Suggested resolution

0131.S7, which rewrites the acknowledgement wait of §10.1.8 and settles its surface under D45, records both metrics where the gateway receives the acknowledgement, on whichever surface D45 chooses, with a unit case per `outcome`.
