---
id: GATE-I27
status: open
kind: test-gap
severity: medium
requirements: []
---

# The gate-main workflow pulls test images from Docker Hub anonymously and hits its rate limit

## Specification

None: the merge gate and the gate-main workflow are defined in `TESTING.md` ("Merge gate") and `.claude/rules/git-workflow.md` ("The gate on `main`"). The issue is filed under `GATE`.

## Evidence

- Gate-main workflow run 46234451669 (d52191346) failed `TestBundledPrometheusOnlyAlertsFireUnderTriggeringConditions` in `tests/integration/alerting_rules_prometheus_firing_test.go` with `failed to resolve reference "docker.io/prom/prometheus:v3.2.1": unexpected status from HEAD request to https://registry-1.docker.io/v2/prom/prometheus/manifests/v3.2.1: 429 Too Many Requests`.
- The same test passed in run 46230251204 (a20cf2e73), so the failure depends on the runner's share of Docker Hub's anonymous pull limit rather than on the commit.

## Gap

A GitHub-hosted runner shares Docker Hub's anonymous pull limit with other users of its address, so any integration test that starts a container from a Docker Hub image can fail a run on `main` for a reason unrelated to the commit, and each such failure costs a rerun.

## Suggested resolution

Options for the owner: authenticate the workflow's pulls to Docker Hub with a repository secret; pull the integration images from a mirror such as `mirror.gcr.io` or GitHub Container Registry; or pre-pull the images the integration tier names, with retries, before the gate starts.
