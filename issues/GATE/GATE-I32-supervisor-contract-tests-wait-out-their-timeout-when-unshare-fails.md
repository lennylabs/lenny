---
id: GATE-I32
status: open
kind: build-gap
severity: low
requirements: []
---

# The runtime supervisor contract tests wait out their timeout when `unshare` fails

## Specification

`.claude/rules/working-practices.md`, "Flaky tests": a test that waits a fixed time for another process is a defect, and it waits for the event instead. `.claude/rules/test-coverage.md`, "Environment preflight": a failure for an environmental reason is reported as one, with a reason that names the precondition.

## Evidence

- Found by the merge-gate review of branch `fix/gate-main-userns` on 2026-11-30.
- `tests/contract/adapter_supervise/supervise_contract_test.go`, `startSupervisorBuild`, starts the supervisor under `unshare` and then waits in `AwaitSupervisor` for the supervisor to connect.
- In gate-main workflow run 46369379177, each test logged `unshare: write failed /proc/self/uid_map: Operation not permitted`, then waited 10 s and failed with `await supervisor: no connection ... context deadline exceeded` (GATE-I31). The failure names the timeout rather than the exit of `unshare`.

## Gap

When `unshare` exits before the supervisor connects, each test spends its full wait and reports a connection timeout. A developer on a Linux host that restricts unprivileged user namespaces gets the same failure with no hint of the cause.

## Suggested resolution

Watch the `unshare` process alongside the connection wait, and fail at once when it exits first, naming its exit status and its standard error. Optionally, have the harness read `kernel.apparmor_restrict_unprivileged_userns` on a Linux host and name it in the failure.
