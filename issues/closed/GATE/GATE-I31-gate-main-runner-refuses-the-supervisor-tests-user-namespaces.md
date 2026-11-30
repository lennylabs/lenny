---
id: GATE-I31
status: closed
kind: build-gap
severity: high
requirements: []
closed: fixed
closed-by: fix/gate-main-userns
---

# The gate-main runner refuses the user namespaces the runtime supervisor tests create

## Specification

`.claude/rules/git-workflow.md`, "The gate on `main`": the workflow `.github/workflows/gate-main.yml` runs `lenny-test gate` on `main` in the gate container on a GitHub-hosted runner, and a red run blocks every merge but the fix. `cmd/lenny-test`, `gateDockerRunArgs`: the gate container gets `CAP_SYS_ADMIN`, unmasked `/proc` paths, and no AppArmor profile, "so the runtime supervisor tests can create user, PID, mount, and IPC namespaces with unshare".

## Evidence

- gate-main workflow run 46369379177, a selected run on `1df5c5bcc` (the merge of step 0180.S3) with base `8ee1fd354`, failed in the contract tier on eight tests of `tests/contract/adapter_supervise`, each with `unshare: write failed /proc/self/uid_map: Operation not permitted` and then `AwaitSupervisor: await supervisor: no connection ... context deadline exceeded`: `TestStalledSweepWorkerAnswersSweepFailedAndTheScrubRunsCleanup_spec_4_7_10`, `TestSupervisorAndAdapterClientAgreeOnEveryMessage_spec_28_5_3`, `TestSupervisorDialAndConnectionLifetime_spec_28_5_3` and its three subtests, `TestSupervisorReportsTheRuntimeExit_spec_4_7_10`, and `TestSupervisorStartsFromTheArgvThePodBuilderRenders_spec_4_7_10`. Every other tier passed, the integration tier included.
- Step 0180.S3 changed `pkg/observability/metrics`, which the package imports, and nothing on the failing path (the `unshare` invocation and the supervisor build). The change brought the package into the selection; no earlier gate-main run had selected it.
- The same tests pass in the local gate on the owner's workstation, whose Docker Desktop VM sets no AppArmor restriction on user namespaces.
- The runner is `ubuntu-latest`, which runs the `ubuntu-26.04` image (the run's "Set up job" log). Ubuntu sets `kernel.apparmor_restrict_unprivileged_userns=1` by default since 24.04; the run log does not print the value, so it is inferred, and the fix logs it before changing it. Under that setting an unprivileged process without an AppArmor profile can create a user namespace but holds no capability in it, so writing `uid_map` fails with `EPERM`. The tests run `unshare` as the worktree's owner, a non-root user, in a container that runs without an AppArmor profile.

## Gap

Every gate-main run that selects `tests/contract/adapter_supervise` fails deterministically on the runner, independent of the change under test, so `main` reads red and every merge is blocked.

## Suggested resolution

The workflow sets `kernel.apparmor_restrict_unprivileged_userns=0` on the runner before it runs the gate, when the setting exists. Branch `fix/gate-main-userns` adds that step. The issue closes when a gate-main run that selects the package passes on a commit with the step.

## Resolution

Branch `fix/gate-main-userns` merged as `185658c9f`. Gate-main workflow run 46407161145, a selected run on `185658c9f` with base `8ee1fd354`, logged `kernel.apparmor_restrict_unprivileged_userns = 1` before the step and `= 0` after it, and passed: its contract tier ran the same 43 packages as the failed run 46369647978 on the same base, with 850 tests passed and none failed, where that run had 842 passed and the 8 tests of `tests/contract/adapter_supervise` failed.
