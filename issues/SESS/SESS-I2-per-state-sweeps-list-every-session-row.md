---
id: SESS-I2
status: open
kind: build-gap
severity: medium
requirements: []
legacy: F-10.1.36
---

# The per-state sweeps list every session row of every tenant

## Specification

§10.1 Horizontal Scaling.

## Evidence

- `pkg/gateway/core/coordination/coordination/coordination.go` and `pkg/gateway/core/checkpoint/checkpointer/freshness.go` list sessions with an empty `sessionstore.ListFilter{}`, and the watchdog's `sweepMaxAge` and `sweepExpiryWarning` (`pkg/gateway/core/session/watchdog/watchdog.go`) read every row of the tenant, terminal history included.
- No `sessions` index keys `state`.
- BUILD-GAPS F-10.1.36 records the defect, filed by proposal 0092 on 2026-10-15. Change 0188 leaves it out of its scope (0188 "Scope").
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The cost of every sweep grows with the tenant's whole session history rather than with the rows in the swept state.

## Suggested resolution

Awaits the SESS area's M3 triage under v1 decision 9. The fix filters each list by the states it acts on, indexes `sessions` by state, and stops re-marking released mirrors of terminal rows.
