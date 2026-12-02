---
id: GATE-I46
status: open
kind: build-gap
severity: low
requirements: []
---

# Test skip reasons still accept frozen gap-record findings as their blockers

## Specification

`.claude/rules/test-coverage.md` has a skipped case carry a reason that opens with a category of `cmd/lenny-test/skipreason`, such as `blocked:`, followed by what it waits for. GATE-I43 removed the findings of `BUILD-GAPS.md` and `TEST-GAPS.md` from the domain a register `blocker:` resolves against, because those records are frozen and the `OPEN` marker of a finding never changes when its work closes.

## Evidence

- `tests/docs/build_gaps_suspend_resume_records_currency_test.go` (`blockedOnFinding`, `blockedFindingSkips`) checks that "A skip that names a finding as its blocker names an open finding", reading the `OPEN` marker of `BUILD-GAPS.md`.
- Skip reasons of the form `"blocked: F-…"` remain in five test files, among them `tests/load_local/adapter_grace_budget_test.go` and `tests/load_local/holder_forward_interleaving_test.go` (checked 2026-12-01).
- Found by the merge-gate review of 2026-12-01 of the branch that fixes GATE-I43 (finding 4).

## Gap

A skip whose reason names a finding resolves for as long as the frozen record says `OPEN`, so it can outlive the work it waits for, the defect GATE-I43 fixed for the registers. When the gap records are deleted under v1 decision 14, these skip reasons and the check that reads them lose their source.

## Suggested resolution

The triage of v1 decision 14 files each such finding as an issue with `legacy` naming it, and the skip reasons name the issue or the change step instead; the currency check then resolves skip blockers against open and planned issues, as the register check does.
