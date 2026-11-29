---
id: GATE-I22
status: open
kind: build-gap
severity: low
requirements: []
---

# `lenny-test coverage --diff` counts changed Go files under `testdata/` and `vendor/` as uncovered

## Specification

None: the defect is in the merge gate, `cmd/lenny-test`. The issue is filed under `GATE`.

## Evidence

- `unmeasuredStatementLines` in `cmd/lenny-test/coverage_unmeasured.go` gives no line to a test file, a generated file, and a file of a tier's test directory. It does not leave out a file under a `testdata/` directory or under `vendor/`, and `lenny-test coverage --diff` in `cmd/lenny-test/cmd_coverage.go` passes it every changed `.go` file the profile does not hold.
- No unit run and no component or contract run of a gate run with `--cover` measures such a file: `go test ./...` skips `testdata/` and `vendor/`, and `changedCoverPaths` in `cmd/lenny-test/gate_tier_coverage.go` leaves them out of the packages the component and contract runs cover (change 0181, CV-1).
- The merge-gate review of step 0181.S4 on 2026-11-28 found the gap, recorded in `changes/0181-flaky-tests-and-gate-coverage/review-history.md`.

## Gap

A branch that changes a Go fixture under `testdata/`, or a vendored file, has each code line inside a function body of that file counted as a coverable line that no test covered, so the coverage floor of 80% can refuse a branch whose own code is covered.

## Suggested resolution

Leave out a file under a `testdata/` directory and under `vendor/` in `unmeasuredStatementLines`, as `changedCoverPaths` does, with a unit test of both, and state the files the check counts in "Restricted runs and coverage" of `TESTING.md`.
