---
id: PLAY-I6
status: open
kind: build-gap
severity: low
requirements: []
legacy: F-27.3.18
---

# The playground error page answers 200 for a tenant-claim rejection

`BUILD-GAPS.md` files two findings under F-27.3.18. This issue is the Low finding on the error page's status. The High finding on the session cookie's path is closed by 0149.S7.

## Specification

[§27.3.1](../../spec/27_web-playground.md#2731-oidc-cookie-to-mcp-bearer-exchange) (OIDC cookie-to-MCP-bearer exchange), **Tenant-claim rejection codes (OIDC callback).**: "the HTTP status column records the status emitted on the final response to the browser (the redirect itself is a 302, and the error page renders with the status below once followed)", with 401 for `TENANT_CLAIM_MISSING` and `TENANT_CLAIM_INVALID_FORMAT` and 403 for `TENANT_NOT_FOUND`.

## Evidence

- `pkg/gateway/playground/auth.go`: `handleAuthError` calls `w.WriteHeader(http.StatusOK)` for every `error` query value, and the callback reaches it through `redirectAuthError`, checked on 2026-11-30.
- `BUILD-GAPS.md` F-27.3.18 (Low), found by the review of proposal 0114 on 2026-11-01.
- 0149.S7 closes the High finding under the same identifier and stated that the identifier enters its `closes` once one of the two findings is renumbered. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice D, finding D1).

## Gap

A browser whose sign-in is refused receives 200, which contradicts the status column of the §27.3.1 table.

## Suggested resolution

Map each tenant-claim code to its §27.3.1 status in `handleAuthError`, keep 200 for a code the table does not list, and add a unit case for each table row. Awaits the PLAY area's M3 triage under v1 decision 9.
