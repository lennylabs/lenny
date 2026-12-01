---
id: GATE-I24
status: open
kind: test-gap
severity: low
requirements: []
---

# The static tier's test packages import packages outside the merge-gate review list, and those packages can steer the checks

## Specification

None: the merge gate and its review rule are defined in `TESTING.md` ("Merge gate") and `.claude/rules/git-workflow.md` ("Review changes to the merge gate"). Change 0158 (decision 6) leaves the scripts and the packages `lenny-test` imports outside the review rule, and GATE-I3 records that limit for the packages `lenny-test` imports.

## Evidence

- The packages under `tests/static/` import module packages outside the review list. `tests/static/build` imports `tests/testinfra/schematest`, `tests/testinfra/supervisorbuild`, and `pkg/preflight`, and 53 files under `tests/static/` import `schematest`.
- An `init` function in such a package runs inside the static tier's test binary. It can set `LENNY_HELM_BIN`, which the embedded-manifest sync check in `tests/static/build/embedded_manifests_sync_test.go` honours in the gate image, or change the working directory, from which `schematest.RepoRootCwd` finds the repository root.
- `tests/testinfra/` and `pkg/` are not on the path list of "Review changes to the merge gate".
- Found by the security review of step 0181.S3 (2026-11-28). The gap predates the step.

## Gap

A branch that changes only a package that a static-tier test imports can make a static check pass in the gate image without the condition it checks, and the branch needs no merge-gate review.

## Suggested resolution

State the limit beside GATE-I3 in "Review changes to the merge gate", or add the module packages that `go list -deps -test ./tests/static/...` lists to the paths that rule names. The second option revisits change 0158, decision 6, and is the owner's decision. Hardening one check, such as ignoring `LENNY_HELM_BIN` in the gate image, leaves the working-directory path and the file reads open, so it does not close the gap.

## Decision

The owner deferred this issue on 2026-11-30 until pull requests replace direct merges: "GATE-I24 and GATE-I3: defer until we move to PRs". Change 0158, decision 6 stands through the v1 program. "Review changes to the merge gate" in `.claude/rules/git-workflow.md` now states the limit, and the issue stays open for the review of that rule when pull requests replace direct merges (change 0158, decision 1).
