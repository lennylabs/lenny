---
id: LOPSKRES-I2
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-25.4.34
---

# The §25.4 probe YAML sets no `timeoutSeconds`, which implies kubelet's 1 s default against the 2 s dependency probes

## Specification

§25.4 The `lenny-ops` Service, **Probes** (the `startupProbe`, `readinessProbe`, and `livenessProbe` YAML); §25.6 **Data Sources** ("parallel dependency probes ... with 2s timeouts").

## Evidence

- The §25.4 YAML gives `failureThreshold` and `periodSeconds` only, checked on 2026-11-30.
- The chart now renders `timeoutSeconds: 3` on each probe (`charts/lenny/templates/ops-deployment.yaml`), so the chart half of the finding is fixed and the specification half remains.
- BUILD-GAPS F-25.4.34 records the defect, filed from proposal 0097 on 2026-10-25.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

A reader who follows the YAML in the specification gets a probe that times out before a 2 s dependency probe returns, and the YAML disagrees with the chart.

## Suggested resolution

Awaits the LOPSKRES area's M3 triage under v1 decision 9. The fix adds `timeoutSeconds: 3` to each probe in the §25.4 YAML and aligns its other values with the chart.
