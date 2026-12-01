---
id: GWCOORD-I4
status: planned
kind: build-gap
severity: low
requirements: []
change: 0188.S4
---

# A replica that cannot re-adopt after a crash takeover keeps renewing the session's lease

## Specification

[§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) (Coordinator Handoff Protocol): a replica that takes over a session re-establishes the serving binding before it serves, and a handoff it cannot complete leaves the session to the next adopter.

## Evidence

- `cmd/lenny-gateway/coordination_seams.go`: `ReadoptAndFence` returns an error before `readoptAndFence` runs when a collaborator is nil, so the lease the Sweeper acquired is not released. Its doc comment states that "a peer replica that has the seams re-adopts the pod", checked on 2026-11-30.
- `pkg/gateway/core/coordination/coordination/coordination.go`: `takeover` records an adoption backoff on that error and does not release the lease, and on the next sweep `priorHolder == replicaID` renews it, so no peer adopts the session.
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §4.7 (Coordinator handoff and crash takeover). Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D7).

## Gap

On a replica wired without the re-adopt collaborators, a crashed coordinator's session stays pinned to a replica that cannot serve it, which the doc comment contradicts.

## Suggested resolution

0188.S4, which owns the coordination lease and its release, releases the lease on every re-adopt failure, corrects the doc comment, and adds a unit case with a nil collaborator in which a peer adopts the session.
