---
id: TIMEOUT-I3
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-7.1.32
---

# The §7.1 `starting_timeout` failure-class row links §6.3, which does not define `STARTING_TIMEOUT`

## Specification

§7.1 Normal Flow, the `starting_timeout` row of the failure-class table ("`STARTING_TIMEOUT` expired during agent-runtime launch (`starting → failed`, see §6.3)"); §6.2 Pod State Machine, the `starting` row of the timer table, which defines the `maxStartingTimeoutSeconds` watchdog.

## Evidence

- `spec/07_session-lifecycle.md` still links the row to §6.3 Startup Latency Analysis, checked on 2026-11-30.
- BUILD-GAPS F-7.1.32 records the defect, filed from proposal 0105 on 2026-10-27.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" makes it a plain commit.

## Gap

The row sends a reader to a section that does not state the timeout.

## Suggested resolution

Plain commit: link the §7.1 row to §6.2. The edit changes no requirement.
