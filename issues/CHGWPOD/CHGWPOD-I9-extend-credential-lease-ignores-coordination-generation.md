---
id: CHGWPOD-I9
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0133.S2
---

# ExtendCredentialLease does not check the coordination generation

## Specification

§28.5.1 (Gateway-to-pod), `CH-ATTACH` **Preconditions.**: "The pod validates the `coordination_generation` stamp on every gateway-to-pod RPC and rejects a stale one". §10.1.2 (Coordinator Handoff Protocol) states the generation gate the pod applies.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "ExtendCredentialLeaseRequest.coordination_generation generation fence field", status `UNWIRED`, anchor `#2851-gateway-to-pod`, deferral `R16`.
- Surface recorded on the row: "schemas/lenny-adapter.proto".
- Note recorded on the row: "the field is carried on the request and no production reader compares it until the generation fence lands".
- In production only `CoordinatorFence`, `CheckpointBarrier` (`pkg/adapter/coordination.go`), and `SealSession` and `UnsealSession` (`pkg/adapter/sessionseal.go`) compare the generation a request carries; no other adapter handler reads the field (triage, 2026-11-17).

## Gap

`ExtendCredentialLeaseRequest` carries `coordination_generation`, and the adapter's `ExtendCredentialLease` handler does not compare it with the generation the pod holds for the session, so a request from a replica that has lost coordination is served. The gateway calls `ExtendCredentialLease` today, so the gap is live until 0133.S2 removes the RPC.

## Suggested resolution

The claim register deferred this row to a step of `gateway-runtime-comms-remediation.md`, which the v1 program retires; the owner approved on 2026-11-30 the carry-over of the plan's remaining items into v1 changes. Planned for 0133.S2, which lists this issue under `closes`. 0133 ("LU-4 Removal") removes `ExtendCredentialLease` with direct delivery and the credentials file, and its non-specification changes remove the RPC from `schemas/lenny-adapter.proto`. Step 0133.S2 lands it.
