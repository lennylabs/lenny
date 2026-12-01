---
id: SCREATE-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-6.2.33
---

# §6.2 and §7.2 state the pre-attached retry boundary as `attached`, which the pod state machine no longer defines

## Specification

§6.2 Pod State Machine, **Pre-attached failure retry policy:** ("Failures in any state before `attached` trigger automatic retry"), its **Client visibility:** bullet, and the `resuming` paragraph's "every pre-attached pod state"; §7.2 **Pre-attached vs. post-attached failure visibility.**

## Evidence

- The §6.2 diagram and the `AgentPod.status.phase` enum define no `attached` phase, and `pkg/sandbox/state/state.go` defines no `attached` constant.
- `spec/06_warm-pod-model.md` and `spec/07_session-lifecycle.md` still use the boundary, checked on 2026-11-30.
- BUILD-GAPS F-6.2.33 records the defect, filed from proposal 0085 on 2026-10-29.
- Change 0190 (start and resume retries) edits the §6.2 **Pre-attached failure retry policy:** paragraph and does not restate the boundary.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The boundary that decides which failures the §6.2 retry covers, and which the client sees as session transitions, names a state neither the specification nor the code defines.

## Suggested resolution

Awaits the SCREATE area's M3 triage under v1 decision 9, or joins 0190 if the owner places it there, since 0190 edits the same paragraph. The fix restates the boundary in session terms at each site, or defines `attached` once and cites it.
