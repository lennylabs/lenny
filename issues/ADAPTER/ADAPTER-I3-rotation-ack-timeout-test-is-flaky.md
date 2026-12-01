---
id: ADAPTER-I3
status: planned
kind: test-gap
severity: low
requirements: []
change: 0133.S2
---

# `TestRotationAckTimeoutFallsThrough_spec_4_7` is flaky

## Specification

`.claude/rules/working-practices.md`, "Flaky tests": "A test that fails and then passes on the same commit ... is filed as an issue under the test's area code that names the test and both runs".

## Evidence

- `pkg/adapter/rotationgate_test.go`: `TestRotationAckTimeoutFallsThrough_spec_4_7` failed 8 times in 60 runs of the verification of proposal 0079 on 2026-10-03, which `gateway-runtime-comms-remediation.md` (the plan the v1 program deletes; read it at commit `912aefbce`) records under §10.4. The individual run identifiers were not kept.
- No issue and no entry of `tests/flake-budget.yaml` named the test, checked on 2026-11-30. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice B, finding W3).
- 0133.S2 removes credential rotation into pods (`credentials_rotated`, `credentials_acknowledged`, and `RotateCredentials`), and with it the rotation gate the test covers.

## Gap

A unit test of the adapter fails about once in eight runs, which costs gate reruns until it is removed.

## Suggested resolution

0133.S2 deletes `pkg/adapter/rotationgate.go` and the test with the rotation path. If the test still exists when it next fails on `main`, quarantine it under rule 4 of `.claude/rules/test-coverage.md` until then.
