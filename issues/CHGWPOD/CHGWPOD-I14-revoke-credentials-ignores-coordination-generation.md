---
id: CHGWPOD-I14
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0188.S3
---

# RevokeCredentials does not check the coordination generation

## Specification

§28.5.1 (Gateway-to-pod), `CH-ATTACH` **Preconditions.**: "The pod validates the `coordination_generation` stamp on every gateway-to-pod RPC and rejects a stale one". §10.1.2 (Coordinator Handoff Protocol) states the generation gate the pod applies.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "RevokeCredentialsRequest.coordination_generation generation fence field", status `UNWIRED`, anchor `#2851-gateway-to-pod`, deferral `R16`.
- Surface recorded on the row: "schemas/lenny-adapter.proto".
- Note recorded on the row: "the field is carried on the request and no production reader compares it until the generation fence lands".
- In production only `CoordinatorFence`, `CheckpointBarrier` (`pkg/adapter/coordination.go`), and `SealSession` and `UnsealSession` (`pkg/adapter/sessionseal.go`) compare the generation a request carries; no other adapter handler reads the field (triage, 2026-11-17).

## Gap

`RevokeCredentialsRequest` carries `coordination_generation`, and the adapter's `RevokeCredentials` handler does not compare it with the generation the pod holds for the session, so a request from a replica that has lost coordination is served.

## Suggested resolution

Step 0188.S3 of [0188](../../changes/0188-coordination-generation-and-fences/change.md) closes it (GC-3): the adapter client stamps the coordinating replica's generation on `RevokeCredentialsRequest`, and the adapter checks it through the pod's generation check helper that step 0188.S2 builds, refusing a stamp that differs from the session's fenced generation with `FailedPrecondition` and the `GENERATION_STALE` reason. A `contract` test sends the RPC at a lower stamp after a fence and asserts the refusal. The claim-register row deferred the work to step R16 of `gateway-runtime-comms-remediation.md`, which no longer carries it. If 0133's validation item finds no VCS path that uses the adapter's credentials file, 0133.S2 removes the RPC and closes this issue as obsolete with CHINTRA-I1, and step 0188.S3 leaves the RPC out.
