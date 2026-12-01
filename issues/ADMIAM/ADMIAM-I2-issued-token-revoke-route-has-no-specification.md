---
id: ADMIAM-I2
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-15.1.59
---

# The gateway serves `POST /v1/admin/issued-tokens/{jti}/revoke`, and no specification section names it

## Specification

§15.1 REST API, the admin endpoint table, which lists no issued-token route.

## Evidence

- `pkg/gateway/api/admin/routes.go` registers `POST /v1/admin/issued-tokens/{jti}/revoke`, and the OpenAPI document and the `lenny-ops` MCP tool table expose it.
- `git grep issued-tokens -- spec docs` finds no match on 2026-11-30.
- BUILD-GAPS F-15.1.59 records the defect, filed from proposal 0102 on 2026-10-26.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

An operator-facing revocation endpoint has no specified request body, response, error codes, required role, or audit event, so only the code and the generated OpenAPI entry define its contract.

## Suggested resolution

Awaits the ADMIAM area's M3 triage under v1 decision 9. The fix adds a §15.1 row for the endpoint with its body, response, error codes, required role, and audit event, or retires the route.
