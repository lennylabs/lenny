---
id: CHGWPOD-I11
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0118.S4
---

# Agent pod containers carry no liveness or startup probe

## Specification

§28.5.1 (Gateway-to-pod), `CH-PODHEALTH` **Exclusivity.**: "the consumer of the result is the warm pool controller, which marks a pod `idle` only once the health check passes". §28 states no kubelet probe.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Kubelet probes on agent-pod containers", status `ABSENT`, anchor `#2851-gateway-to-pod`, deferral `R6`.
- Surface recorded on the row: "no probe field anywhere in `podspec.go`".
- Since commit `0c6e34e49` (2026-10-24), `adapterReadinessProbe` in `pkg/controller/sandbox/podspec/sidecar.go` adds a TCP readiness probe on the adapter's `grpc` port to every sidecar pod, and the runtime container carries no probe. No liveness or startup probe exists (triage, 2026-11-17).

## Gap

The row recorded that the pod spec carries no probe. The readiness probe has landed; the agent pod's containers still carry no liveness or startup probe, and §28 does not state whether they need one.

## Suggested resolution

The claim register deferred this row to a step of `gateway-runtime-comms-remediation.md`, which the v1 program retires; the owner approved on 2026-11-30 the carry-over of the plan's remaining items into v1 changes. Planned for 0118.S4 of `changes/0118-agent-pod-layout/steps.md`, which renders the agent pod and lists this issue under `closes`. Which probes the agent pod's containers carry is open decision O20 of that change, which recommends a startup probe on the adapter's gRPC health service and no liveness probe.
