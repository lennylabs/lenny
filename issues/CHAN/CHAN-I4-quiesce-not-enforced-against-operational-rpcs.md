---
id: CHAN-I4
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0188.S5
---

# Barrier quiescence is not enforced against operational RPCs

## Specification

§28.5.1 (Gateway-to-pod), `CH-BARRIER` **Messages.**: "The adapter quiesces tool-call dispatch and holds quiescence while the gateway drives the `Checkpoint` stream against the held pod". §28.6 (Exclusivity and concurrency model) states the barrier's exclusion.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Quiesce enforcement against operational RPCs", status `ABSENT`, anchor `#286-exclusivity-and-concurrency-model`, deferral `R16`.
- Surface recorded on the row: "`coord.quiesced` has no reader in any handler".
- `CheckpointBarrier` sets the quiesced state, and only the test helper `isQuiescedForBarrier` reads it (triage, 2026-11-17).

## Gap

Tool-call dispatch and the other operational RPCs run while a barrier holds the session quiesced.

## Suggested resolution

Step 0188.S5 of [0188](../../changes/0188-coordination-generation-and-fences/change.md) closes it (GC-4): while a barrier holds a session quiesced, the adapter dispatches no new tool call for the session and refuses `Interrupt`, `ExportPaths`, and `SignalDeadline` for it with `UNAVAILABLE` and a `SESSION_QUIESCED` reason until quiescence is released. The step lands after 0139.S2, which moves tool calls onto `CH-MSGSOCK` frames. The claim-register row deferred the work to step R16 of `gateway-runtime-comms-remediation.md`, which no longer carries it.
