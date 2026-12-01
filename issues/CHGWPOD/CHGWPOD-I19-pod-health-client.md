---
id: CHGWPOD-I19
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0118.S2
---

# No client calls the pod's gRPC health service

## Specification

§28.5.1 (Gateway-to-pod), `CH-PODHEALTH` **Degradation.**: a pod whose health check has not passed is not marked `idle` and so is not offered to a session (§4.7).

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "`grpc.health.v1.Health` service on the pod (client)", status `ABSENT`, anchor `#2851-gateway-to-pod`, deferral `R23`.
- Surface recorded on the row: "`pkg/adapter/transport.go:52-54`; no health client anywhere in the gateway or the controller".
- The adapter serves `grpc.health.v1.Health` (`pkg/adapter/transport.go`), and no gateway or controller code calls it. Pod readiness uses the kubelet TCP probe and the readiness gate instead (triage, 2026-11-17).

## Gap

The warm pool controller marks a pod `idle` without the gRPC health check the card and §4.7 (Runtime Adapter), **Health check:**, state.

## Suggested resolution

The claim register deferred this row to a step of `gateway-runtime-comms-remediation.md`, which the v1 program retires; the owner approved on 2026-11-30 the carry-over of the plan's remaining items into v1 changes. Planned for 0118.S2 of `changes/0118-agent-pod-layout/steps.md`, which lands the warm-pod criterion of D9 and lists this issue under `closes`. Which component calls the health service is open decision O20 of that change, which recommends the kubelet, through a native gRPC readiness probe that answers `SERVING` only once the pod meets D9.
