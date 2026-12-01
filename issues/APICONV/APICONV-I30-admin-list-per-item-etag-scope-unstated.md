---
id: APICONV-I30
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-15.1.60
---

# §15.1 requires a per-item `etag` on every admin list, while lists over unversioned rows carry none

## Specification

§15.1 REST API, **ETag-based optimistic concurrency.**, the **GET responses.** bullet: "List responses include per-item ETags in the response body (`"etag": "3"` on each object)"; and the endpoint row for `GET /v1/admin/tenants/{id}/users` ("Returns `user_id`, `role`, `assignedAt`, `assignedBy`").

## Evidence

- `issued_tokens` has no `version` column, and `handleListImpersonation` (`pkg/gateway/api/admin/impersonation.go`) returns items with no `etag`.
- The tenant users list serializes an `etag` field (`pkg/gateway/api/admin/tenant_user_roles.go`, `ETag string \`json:"etag,omitempty"\``) that the §15.1 row does not list.
- BUILD-GAPS F-15.1.60 records the defect, filed from proposal 0102 on 2026-10-26. Re-checked on 2026-11-30.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

§15.1 states a per-item `etag` for every admin list without saying how a list over rows that have no `version` column meets it, and the users row and the code disagree on whether the field is returned.

## Suggested resolution

Awaits the APICONV area's M3 triage under v1 decision 9. The fix scopes the per-item `etag` to versioned resources or names the lists exempt from it, and adds `etag` to the `GET /v1/admin/tenants/{id}/users` row.
