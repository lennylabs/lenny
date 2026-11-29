---
id: GATE-I25
status: open
kind: test-gap
severity: low
requirements: []
---

# The static tier's test packages also run in the unit tier of a gate run

## Specification

None: the tiers of the merge gate are defined in `TESTING.md` ("Merge gate" and "Static (`static`)"). The issue is filed under `GATE`.

## Evidence

- A full run's unit tier runs every module package except those in `gateFullRunUnitExcludes` (`cmd/lenny-test/cmd_gate.go`), which lists `tests/docs` alone, and `TestGateFullRunUnitTierLeavesOutTestsDocs` in `cmd/lenny-test` expects `tests/static/build` in the unit list.
- A selected run whose unit selection reaches a package under `tests/static/` runs it in the unit tier as well.
- The static tier runs `go test` over each package under `tests/static/` in every gate run (`staticPackageChecks` in `cmd/lenny-test/cmd_run.go`).
- Step 0181.S3 moved the embedded-manifest sync check, which renders the chart with helm, into `tests/static/build`, so the render now runs in both tiers. Found by the general review of step 0181.S3 (2026-11-28).

## Gap

Each static-tier package runs twice in a full run, and in a selected run that reaches it, which costs gate time and reports a failure twice.

## Suggested resolution

Add `tests/static` to the packages the unit tier leaves out, in full runs and in selected runs, as decision 16 of change 0172 does for `tests/docs`. The change alters which tier runs a package, so the owner decides it.
