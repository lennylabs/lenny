---
id: UPGRADE-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-10.5.17
---

# The schema-migration Job has no run-time budget

## Specification

§10.5 Upgrade and Rollback Strategy states no run-time budget for the schema-migration Job.

## Evidence

- `charts/lenny/templates/migrate-job.yaml` sets `backoffLimit` and no `activeDeadlineSeconds`, checked on 2026-11-30, while the preflight, crd-validate, and backup Jobs each set one.
- `docs/runbooks/schema-migration-failure.md` states no expected or maximum run time.
- BUILD-GAPS F-10.5.17 records the defect, filed on 2026-10-28 from proposal 0080.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

An operator cannot size a maintenance window, and nothing distinguishes a slow migration from a stuck one.

## Suggested resolution

Awaits the UPGRADE area's M3 triage under v1 decision 9. The fix states the Job's budget in §10.5, renders it as `activeDeadlineSeconds`, and states the expected and maximum run time in the runbook and the upgrade guide.
