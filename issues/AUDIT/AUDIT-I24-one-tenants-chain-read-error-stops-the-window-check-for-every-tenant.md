---
id: AUDIT-I24
status: open
kind: build-gap
severity: medium
requirements: []
---

# One tenant's chain read error stops the periodic window check for every tenant

## Specification

§11.7 (Audit Logging), item 2, **Periodic background integrity check**, and §12.3 (Postgres HA Requirements), **Startup chain-continuity check**: the check walks every tenant's chain and reports each break.

## Evidence

- `CheckChainContinuityRecent` in `pkg/audit/integrity/continuity.go` returns `nil, err` as soon as `loadRecentChainRows` or `windowReceipts` fails for one tenant, so the tenants after it are not checked.
- `PeriodicCheck.CheckOnce` in `pkg/audit/integrity/periodic.go` logs "periodic chain-continuity sample could not run" and reports no drift for that cycle.
- A row that the gateway cannot scan fails the read every cycle. The security review of step 0180.S3 on 2026-11-29 (finding F2 (b)) named a `created_at` of `-infinity`, which pgx refuses to scan into `time.Time`; step 0180.S3 makes the trigger refuse a `created_at` that is not finite, so that row can no longer be inserted except by a superuser, but any other row that fails to scan, or a read error on one tenant, still hides a break in every other tenant.

## Gap

One unreadable tenant chain, the `platform` chain included, blinds the periodic window check for every tenant, and the cycle raises no alert.

## Suggested resolution

Record a read error of one tenant as that tenant's result, counted as drift, and continue with the other tenants.
