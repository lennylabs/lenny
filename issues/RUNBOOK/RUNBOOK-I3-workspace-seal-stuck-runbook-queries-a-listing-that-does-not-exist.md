---
id: RUNBOOK-I3
status: open
kind: doc-gap
severity: medium
requirements: []
legacy: F-17.7.13
---

# The `workspace-seal-stuck` runbook's first diagnosis step queries a session listing and a `sealing` state that do not exist

## Specification

§17.7 Operational Runbooks (each runbook's diagnosis steps name commands the platform provides); §24.11 Session Investigation (the admin session surface is `GET /v1/admin/sessions/{id}` and `POST /v1/admin/sessions/{id}/force-terminate`).

## Evidence

- `docs/runbooks/workspace-seal-stuck.md` Diagnosis Step 1 issues `GET /v1/admin/sessions?state=sealing&ageSeconds=gt:<maxSealSeconds>`, checked on 2026-11-30.
- The admin router registers no session listing, and no session state `sealing` exists. The `WorkspaceSealStuck` alert carries no session identifier.
- BUILD-GAPS F-17.7.13 records the defect, filed from proposal 0100 on 2026-10-25.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The first diagnosis step returns 404, and the later steps depend on its output.

## Suggested resolution

Awaits the RUNBOOK area's M3 triage under v1 decision 9. The fix needs a decision on an admin session listing that selects sessions with a seal in progress (a §15.1 and §24.11 surface), or another way to identify them, and then rewrites the step.
