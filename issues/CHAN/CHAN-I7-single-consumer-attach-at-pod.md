---
id: CHAN-I7
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0188.S3
---

# The pod does not enforce a single Attach consumer per session

## Specification

§28.6 (Exclusivity and concurrency model): "The holding replica holds one `CH-ATTACH` stream per session". §28.5.1 (Gateway-to-pod), `CH-ATTACH`: "The gateway holds one `Attach` stream for a session from its first message delivery until it releases the session's binding".

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Single-consumer enforcement on `Attach` at the pod", status `ABSENT`, anchor `#286-exclusivity-and-concurrency-model`, deferral `R20`.
- Surface recorded on the row: "no registry or counter anywhere in `pkg/adapter/attach.go`".
- `pkg/adapter/attach.go` keeps no registry or counter of open streams per session (triage, 2026-11-17).

## Gap

The pod accepts a second `Attach` stream for a session that already has one.

## Suggested resolution

Step 0188.S3 of [0188](../../changes/0188-coordination-generation-and-fences/change.md) closes it (GC-3, decision 11, which settled O9 as (a) on 2026-11-30): the pod keeps one `Attach` stream per session, and a new stream that passes the generation check replaces the open one, which the adapter closes with `ABORTED` and a `STREAM_REPLACED` reason. A stream at a lower stamp is refused by the check. The claim-register row deferred the work to step R20 of `gateway-runtime-comms-remediation.md`, which no longer carries it.
