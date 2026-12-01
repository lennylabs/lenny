---
id: SETUP-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-5.1.24
---

# The setup timeout has two names and two defaults

## Specification

§6.2 Pod State Machine, the `finalizing` timer row ("The setup-command timeout (300s, `runtime.setupTimeoutSeconds`)" and "`maxFinalizingTimeoutSeconds` must be ≥ `setupTimeoutSeconds`"); §5.1 Runtime (`setupPolicy.timeoutSeconds` and its **Maximum** merge rule).

## Evidence

- `spec/06_warm-pod-model.md` still names `runtime.setupTimeoutSeconds`, checked on 2026-11-30, while the runtime record's field is `SetupPolicy.TimeoutSeconds`, and the gateway applies a 300 s default when the runtime declares none.
- The §6.2 check against `maxFinalizingTimeoutSeconds` has no input.
- BUILD-GAPS F-5.1.24 records the defect, filed from proposal 0086 on 2026-10-28.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

A runtime author reading §5.1 expects an absent `setupPolicy.timeoutSeconds` to leave setup unbounded, while the gateway caps it at 300 s, and the §6.2 name matches no field.

## Suggested resolution

Awaits the SETUP area's M3 triage under v1 decision 9. The fix states one field name and one default, and states whether the `maxFinalizingTimeoutSeconds` check is a configuration check and where it runs.
