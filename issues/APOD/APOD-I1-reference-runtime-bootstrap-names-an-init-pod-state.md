---
id: APOD-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-26.3.11
---

# §26.3 bootstrap step 1 starts the `claude-code` pod "in INIT state", a state the §6.2 pod state machine does not define

## Specification

§26.3 `claude-code`, bootstrap list step 1 ("Warm-pool controller pulls the image and starts the pod in INIT state"); §6.2 Pod State Machine.

## Evidence

- `spec/26_reference-runtime-catalog.md` still reads "starts the pod in INIT state", checked on 2026-11-30; §6.2 defines no `INIT` pod state.
- BUILD-GAPS F-26.3.11 records the defect, filed from proposal 0086 on 2026-10-28.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The reference-runtime bootstrap names a pod state the specification does not define.

## Suggested resolution

Awaits the APOD area's M3 triage under v1 decision 9. The fix names the §6.2 state the pod is in while the image is pulled and the adapter starts.
