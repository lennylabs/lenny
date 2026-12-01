---
id: WSPLANIF-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-14.1.36
---

# The gateway returns `WORKSPACE_PLAN_SCHEMA_UNSUPPORTED` for a submitted plan, while §15.1 and §14.1 place the code only on read-back of a stored plan

## Specification

§14.1 WorkspacePlan Schema Versioning, **Gateway reconciliation**; §15.1 the `WORKSPACE_PLAN_SCHEMA_UNSUPPORTED` catalog row ("A stored `WorkspacePlan` uses a `schemaVersion` higher than this gateway version understands").

## Evidence

- `writeWorkspacePlanError` returns `422 WORKSPACE_PLAN_SCHEMA_UNSUPPORTED` when a plan submitted at create, create-and-start, or finalize carries a newer `schemaVersion`, as `schemas/workspaceplan-v1.json` states.
- The §15.1 row and §14.1 describe the code only for a stored plan, checked on 2026-11-30.
- BUILD-GAPS F-14.1.36 records the defect, filed from proposal 0086 on 2026-10-28.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The specification and the published schema disagree on whether plan intake returns the code, so a client built from §15.1 does not expect it on a create or finalize request.

## Suggested resolution

Awaits the WSPLANIF area's M3 triage under v1 decision 9. The fix adds plan intake to the §15.1 row and to §14.1, or moves intake to `WORKSPACE_PLAN_INVALID` and corrects the published schema.
