---
id: GATE-I41
status: open
kind: test-gap
severity: medium
requirements: []
---

# No check finds a test that asserts a known gap as intended behavior

## Specification

`.claude/rules/spec-driven-development.md`, "Test-driven": "Tests encode the spec's required behavior". A test that asserts the behavior a gap record describes passes while the gap is open and fails, or keeps passing wrongly, once the gap closes.

## Evidence

- `gateway-runtime-comms-remediation.md` (the plan the v1 program deletes; read it at commit `912aefbce`), §7.4 "Structural changes to how the suite certifies wiring": "Two existing tests codify gaps as intended behavior and will assert the gap is correct after the gap closes ... the suite-wide sweep for the pattern belongs to R25."
- One instance is carried: 0145.S1 retires `TestControlEventDroppedWhenNoStream_spec_4_7` in `pkg/adapter/adapterevents_test.go`. The other instance the plan names, `TestEvictingFlag_spec_4_6_1`, no longer exists.
- The M3 exit in `changes/programs/v1.md` names only the documentation-tier reconciliation tests and the gap-record tests (0155). No rule, change, or issue states the sweep, checked on 2026-11-30.
- Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slices A and B, finding D2).

## Gap

A unit, integration, or end-to-end test that pins a defect as correct behavior has no check and no owner, so the tests that would detect the defect's fix report it as a regression.

## Suggested resolution

A question for the owner at the GATE area's M3 triage: whether `.claude/rules/test-coverage.md` gains a rule that a test never asserts the behavior an open issue names as a defect, and whether each area's M3 exit sweeps its tests for the pattern.
