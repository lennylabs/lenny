---
id: GATE-I22
status: closed
kind: build-gap
severity: low
requirements: []
---

# The pre-release workflow file is invalid, and GitHub records a failed run on every push

## Specification

None: the defect is in the CI workflows under `.github/workflows/`, filed under `GATE`, the issue code `issues/README.md` assigns to the merge gate and the test harness.

## Evidence

- Every push to `main` creates a run of `.github/workflows/pre-release.yml` with event `push`, conclusion `failure`, and no jobs, for example run 46208668598 on `4f41af3fd` (2026-11-29), and the list of the workflow's runs holds more than 200 such runs back to 2026-10-30. The run carries the file's path as its name, which GitHub shows when it cannot read a workflow file, although the workflow's only trigger is `workflow_dispatch`. The owner reported the notifications on 2026-11-28.
- The step "Write partner pen-test bundle" of job `security-pentest` has `if: ${{ secrets.PENTEST_BUNDLE_JSON != '' }}`. GitHub does not make the `secrets` context available to a step's `if:`, so the file fails validation.
- Job `weekly-suite` calls `./.github/workflows/weekly.yml`, which calls `./.github/workflows/nightly.yml`, which calls `./.github/workflows/pr.yml`. None of the three had a `workflow_call` trigger, which a workflow needs before another workflow can call it, so a dispatch of `pre-release.yml`, `weekly.yml`, or `nightly.yml` could not have run either.

## Gap

`pre-release.yml` cannot be run, and every push sends the owner a failure notification for it.

## Resolution

Branch `fix/pre-release-workflow-invalid`: the secret is read into the environment of job `security-pentest` and the step's condition tests `env.PENTEST_BUNDLE_JSON`, and `weekly.yml`, `nightly.yml`, and `pr.yml` gain a `workflow_call` trigger beside `workflow_dispatch`. No workflow gains a trigger that starts it on its own, so the pause of 2026-10-30 holds. The next push confirms the fix when it creates no failed `pre-release.yml` run.
