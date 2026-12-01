---
id: PG-I3
status: planned
kind: build-gap
severity: high
requirements: []
change: 0149.S1
legacy: F-12.3.30
---

# A Postgres primary outage refuses every authenticated route at the environment middleware

## Specification

§12.3 Postgres HA Requirements, **Behavior during Postgres failover:**: "Existing sessions with cached coordination state continue". §10.6 Environment Resource and RBAC Model states transparent filtering by environment.

## Evidence

- `environmentmw.Wrap` (`pkg/gateway/middleware/environment/environment.go`) runs after authentication on the gateway's handler chain (`cmd/lenny-gateway/httpsurface.go`). It calls `Resolve`, which lists the tenant's environments through `environmentstore.Store`, and it answers `500 INTERNAL_ERROR` when that read fails.
- `cmd/lenny-gateway/auxstores.go` builds the store on the primary pool alone, so `--postgres-read-dsn` does not change the outcome.
- `BUILD-GAPS.md` records the defect as the High finding F-12.3.30, found by the review of proposal 0114 on 2026-11-01. The same file gives the identifier F-12.3.30 to a second, Medium finding on `GET /v1/sessions?tenant=`, which `0142-security-oversight` closes in 0142.S4. This issue gives the High finding its own identifier.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the carry-over approved by the owner on 2026-11-30 places it in 0149.S1, whose TS-1 states the environment middleware's failure behaviour.

## Gap

During a loss of the Postgres primary, a request on an existing session answers `500` ahead of every handler, which contradicts the §12.3 statement that existing sessions continue.

## Suggested resolution

0149.S1 states what a request on an existing session reads during a primary loss and when the middleware still refuses, under open decision 48 of `changes/0149-tenant-scoping-identity/decisions.md`, and adds a `chaos` test that loses the primary with a session open.
