---
id: GATE-I26
status: open
kind: test-gap
severity: low
requirements: []
---

# The PR workflow runs the static tier outside the gate image, where the embedded-manifest sync check skips

## Specification

None: the merge gate and the workflows are defined in `TESTING.md` ("Merge gate"). The issue is filed under `GATE`.

## Evidence

- `.github/workflows/pr.yml` runs `./bin/lenny-test --tier static --output github-annotations` on a GitHub-hosted runner, outside the gate image. The workflow is dispatch-only today, and restoring its pull-request trigger is part of the move to pull requests (change 0158, decision 1).
- The embedded-manifest sync check in `tests/static/build/embedded_manifests_sync_test.go` skips with a `blocked:` reason outside the gate image when the host's helm differs from the `HELM_VERSION` that `tests/gate/Dockerfile` pins (change 0181, decision 3).
- Found by the general review of step 0181.S3 (2026-11-28).

## Gap

When pull requests replace direct merges, a pull request's static-tier run does not compare the embedded manifests with the chart unless the runner's helm is at the pinned release, so the drift that GATE-I17 describes reaches the gate on `main` again.

## Suggested resolution

When the PR workflow's triggers are restored, run its static tier in the gate image, as the gate-main workflow does, or install helm at the pinned release on the runner.
