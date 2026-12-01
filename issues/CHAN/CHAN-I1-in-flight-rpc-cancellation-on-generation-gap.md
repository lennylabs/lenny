---
id: CHAN-I1
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0188.S3
---

# In-flight RPCs are not cancelled on a generation gap

## Specification

§28.6 (Exclusivity and concurrency model): a replica whose stream is rejected on the generation stamp "cancels every in-flight RPC for that session without retrying and discards its cached in-memory streams". §10.1.2 (Coordinator Handoff Protocol), **Gap detection on the pod:**, states the pod's half: the adapter cancels and discards the in-flight RPCs it received for that session after the last fenced generation.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "In-flight RPC cancellation on a generation gap", status `ABSENT`, anchor `#286-exclusivity-and-concurrency-model`, deferral `R16`.
- Surface recorded on the row: "conceded at `pkg/adapter/coordination.go:81-82`".

## Gap

The adapter detects a generation gap and leaves the in-flight RPCs of the session running.

## Suggested resolution

Step 0188.S3 of [0188](../../changes/0188-coordination-generation-and-fences/change.md) closes it (GC-3): when the pod accepts a fence that raises a session's generation, the adapter cancels every in-flight request of the session that carries a lower stamp and closes every open stream of the session at a lower stamp, with `GENERATION_STALE`. The specification's gap-detection rule (a) of §10.1.2 is restated to cover every raise. The claim-register row deferred the work to step R16 of `gateway-runtime-comms-remediation.md`, which no longer carries it.
