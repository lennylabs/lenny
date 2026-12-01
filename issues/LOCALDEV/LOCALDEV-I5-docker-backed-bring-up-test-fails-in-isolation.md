---
id: LOCALDEV-I5
status: open
kind: test-gap
severity: low
requirements: []
legacy: T-17.4.18
---

# The Docker-backed bring-up test fails in isolation with "apiserver not ready"

## Specification

[§17.4](../../spec/17_deployment-topology.md#174-local-development-mode-lenny-dev) (Local Development Mode), Embedded Mode: the Docker-backed launcher installs the platform's custom resource definitions through the host-rewritten kubeconfig.

## Evidence

- `tests/component/embedded/bringup_test.go`: `TestDockerBackedBringUpInstallsCRDs`, run alone with `go test -tags component -run TestDockerBackedBringUpInstallsCRDs ./tests/component/embedded/...`, failed with "CRD install against the host-rewritten kubeconfig failed: embedded crd: get runtimes.lenny.dev: apiserver not ready".
- TEST-GAPS T-17.4.18 is OPEN, and no change or issue named it until this filing, checked on 2026-11-30.
- Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice D, finding W4), from the plan's routing of T-17.4.18 to an owner question that no record in the tree held.

## Gap

Whether the failure is a readiness race in the bring-up before the CRD install or a property of the host that ran it is not established, so a real readiness defect of the Docker-backed launcher may be hidden.

## Suggested resolution

Run the test alone on a clean host. If the failure reproduces, wait for the API server to report ready before the CRD install and add a case for it; if it does not, record the host condition and quarantine or close the issue under "Flaky tests" in `.claude/rules/working-practices.md`.
