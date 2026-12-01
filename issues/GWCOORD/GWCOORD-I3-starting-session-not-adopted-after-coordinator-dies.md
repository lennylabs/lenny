---
id: GWCOORD-I3
status: open
kind: spec-defect
severity: medium
requirements: []
legacy: F-10.1.26
---

# No replica takes over a `starting` session after its coordinating replica dies

## Specification

§10.1.1 **Primary:** (when the coordinating replica dies, another picks up after TTL expiry) and §10.1.7 (every inherited session triggers a coordinator handoff).

## Evidence

- `adoptedState` in `pkg/gateway/core/coordination/coordination/coordination.go` admits `resume_pending`, `awaiting_client_action`, and a row whose pod assignment names a pod; its doc comment excludes `created`, `finalizing`, `ready`, and `starting` "because the spec states no adoption for them".
- BUILD-GAPS F-10.1.26 records the defect, filed by proposal 0091 on 2026-10-07; proposal 0092 closed its `suspended` half. Change 0188 leaves it out of its scope, because it concerns adoption rather than the generation (0188 "Scope").
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

A `starting` session whose coordinating replica dies is coordinated by no replica, and its pod stays held until the watchdog.

## Suggested resolution

Awaits the GWCOORD area's M3 triage under v1 decision 9. The fix states in §10.1.1 whether a `starting` session is adopted and, if it is, implements it in `adoptedState` with a handoff that re-adopts the pod, with a chaos-tier test that kills the coordinating replica of a `starting` session.
