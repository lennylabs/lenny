---
id: APICONV-I16
status: open
kind: build-gap
severity: medium
requirements: []
---

# lenny-ops idempotency stores and replays the impersonation bearer to any caller with the same subject

## Specification

§25.4 The `lenny-ops` Service, **Idempotency**: `lenny-ops` keys a record by `(key, caller_id)`, where `caller_id` is the OIDC `sub` claim of the requesting service account, and returns the stored response without executing again. §11.5 **Stored credentials.** keeps credentials out of the gateway's stored responses; §25.4 states no such rule.

## Evidence

- `opsidem` wraps every POST to `lenny-ops`, including `/mcp/management` (`pkg/ops/opsserver/opsserver.go`), and stores the response as JSONB keyed by `(key, caller_id)` (`pkg/ops/opsidem/opsidem.go`).
- The management MCP tool `admin.start_impersonation` (`pkg/ops/mcp/generated_tools.go`) proxies `POST /v1/admin/impersonation`, whose response carries `bearerToken` (`pkg/gateway/api/admin/impersonation.go`), and `invokeGateway` passes the body through unchanged (`pkg/ops/opsserver/mcp.go`).
- Found by the security review of design C of change 0178 on 2026-11-27 (M1). The defect predates 0178 and no design of 0178 touches it, because 0178 leaves the `lenny-ops` records out of scope.

## Gap

Any holder of a token with the same service-account `sub` that knows the key replays a live impersonation bearer, and no `admin.impersonation_started` audit row is written for the replay.

## Suggested resolution

State in §25.4 that a response carrying a credential is not stored, as §11.5 does, and have `opsidem` skip storing a response that a handler marks as carrying a credential, with the impersonation proxy and any tool whose response carries a token marked; add a test that a replay of `admin.start_impersonation` executes again and writes its audit row.
