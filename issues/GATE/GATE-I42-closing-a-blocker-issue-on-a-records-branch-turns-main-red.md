---
id: GATE-I42
status: open
kind: question
severity: low
requirements: []
---

# Closing a register blocker's issue on a records branch turns main red after the merge

## Specification

`.claude/rules/git-workflow.md`, "Merge only on a green gate verdict": "A branch that touches only records and documentation merges when the records checks and the secret scan pass on its head", and records include the paths under `issues/`. `tests/registers/README.md` states that a register `blocker:` names an open or planned issue.

## Evidence

- Branch `records/retire-remediation-plan` moves the blocker domain of `cmd/lenny-test/cmd_validate_yaml.go` (`openItemIDs`) from the step headings of the retired remediation plan to the issues under `issues/<CODE>/` whose status is open or planned. Eight rows of `tests/registers/exceptions-deployment-boundary.yaml` then name ADAPTER-I4, ADAPTER-I5, and CHGWPOD-I1.
- `lenny-test validate`, which checks each blocker, runs only in the static tier. The records checks (`changes.py check`, `board --check`, `status-page --check`, and the secret scan) do not run it.
- Issue triage closes issues as obsolete, duplicate, or declined in records commits (`issues/README.md`, "Lifecycle").
- Found by both merge-gate reviewers of that branch on 2026-12-01 (general finding 1, security finding 2).

## Gap

A records branch that closes or moves an issue a register blocker names merges on the records checks, and the static tier then fails on `main` until a reviewed register edit lands. The failure is fail-closed, so the gate is not weakened, but `main` turns red without a pre-merge check failing.

## Suggested resolution

A question for the owner. Options:

- (a) `changes.py check` refuses an issue record whose status is closed, or a move into `issues/closed/`, while a `blocker:` under `tests/registers/` names its identifier. The records checks then catch it before the merge, and the v1 merge policy is unchanged.
- (b) The records-only merge path also runs `lenny-test validate`. This changes the v1 merge policy in `.claude/rules/git-workflow.md`.
- (c) Leave it: `main`'s gate catches it after the merge.

Recommendation: (a).

## Decision

The owner answered "GATE-I42 and 43: ok" on 2026-12-01, which settles this issue as option (a). `changes.py check` refuses an issue record whose status is closed, or a move into `issues/closed/`, while a `blocker:` under `tests/registers/` names its identifier. The fix is small and lands as its own fix branch under the v1 merge policy, after the branch that deletes the remediation plan, which moves the blocker domain to the issues.
