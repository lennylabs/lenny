---
id: CHGWPOD-I16
status: open
kind: build-gap
severity: medium
requirements: []
---

# SendMessage does not check the coordination generation

## Specification

§28.5.1 (Gateway-to-pod), `CH-ATTACH` **Preconditions.**: "The pod validates the `coordination_generation` stamp on every gateway-to-pod RPC and rejects a stale one". §10.1.2 (Coordinator Handoff Protocol) states the generation gate the pod applies.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "SendMessageRequest.coordination_generation generation fence field", status `UNWIRED`, anchor `#2851-gateway-to-pod`, deferral `R16`.
- Surface recorded on the row: "schemas/lenny-adapter.proto".
- Note recorded on the row: "the field is carried on the request and no production reader compares it until the generation fence lands".
- In production only `CoordinatorFence`, `CheckpointBarrier` (`pkg/adapter/coordination.go`), and `SealSession` and `UnsealSession` (`pkg/adapter/sessionseal.go`) compare the generation a request carries; no other adapter handler reads the field (triage, 2026-11-17).

## Gap

`SendMessageRequest` carries `coordination_generation`, and the adapter's `SendMessage` handler does not compare it with the generation the pod holds for the session, so a request from a replica that has lost coordination is served.

## Suggested resolution

The claim register deferred this row to a step of `gateway-runtime-comms-remediation.md`, which the v1 program retires; the owner approved on 2026-11-30 the carry-over of the plan's remaining items into v1 changes. Item 3 of open decision O19 of `changes/0135-message-delivery/decisions.md` decides it. Under its option (a), which the decision recommends, 0135.S1 deletes the unary `SendMessage` RPC, whose writes `Deliver` replaces on the `CH-ATTACH` stream ("MD-6"), and closes this issue as obsolete; under option (b), 0135.S1 keeps the RPC and adds the generation check.
