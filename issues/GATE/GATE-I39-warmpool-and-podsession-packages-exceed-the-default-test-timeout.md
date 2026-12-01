---
id: GATE-I39
status: open
kind: test-gap
severity: low
requirements: []
---

# The `warmpool` and `podsession` unit packages exceeded the default 10-minute `go test` timeout

## Specification

`TESTING.md` states the unit tier's budget, and `.claude/rules/test-coverage.md` states what each tier runs.

## Evidence

- The final verification of proposal 0079 (2026-10-03), recorded only in `gateway-runtime-comms-remediation.md` §10.2, found that `pkg/controller/warmpool` and `pkg/gateway/podlifecycle/podsession` (today `pkg/gateway/core/session/podsession`) exceed `go test`'s default 10-minute timeout and need `-timeout 40m`, on the base commit as well.
- Not re-run on 2026-11-30. The gate's unit tier passes on `main`, so the harness's own timeout may already cover the packages.
- Filed on 2026-11-30 from the plan, which the v1 program retires, so that the record outlives it.

## Gap

A plain `go test ./...` on those packages fails on its timeout, and nothing states whether the packages still take that long.

## Suggested resolution

Time both packages on the gate image. If either still passes 10 minutes, find the slow tests and shorten them or move them to the tier their cost belongs to; otherwise close the issue as fixed. Awaits the GATE triage.
