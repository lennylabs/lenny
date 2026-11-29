---
id: LOCALDEV-I3
status: open
kind: test-gap
severity: medium
requirements: []
---

# `lenny up` applies every YAML file in the embedded manifests directory, and the checks read only `manifests.yaml`

## Specification

None: §17.4 (Local Development Mode) has not migrated to a page with requirements, and the defect is in what the embedding package embeds and what its checks read. The issue is filed under `LOCALDEV`, the code of the local development stack.

## Evidence

- `pkg/embedded/manifests/manifests.go` embeds `//go:embed *.yaml`, so any YAML file added to the directory enters `FS`.
- `decodeManifests` in `pkg/embedded/stack/apply.go` reads every `*.yaml` file of that file system with `fs.ReadDir(fsys, ".")` and applies the documents it decodes.
- The sync check, the hook check, and the cert-manager check in `tests/static/build/embedded_manifests_sync_test.go`, and the tests in `pkg/embedded/manifests/manifests_test.go`, read only `manifests.yaml`.
- Found by the security review of step 0181.S3 (2026-11-28). The gap predates the step.

## Gap

A branch can add a file such as `pkg/embedded/manifests/extra.yaml`, for example one carrying a cluster-wide RoleBinding, that `lenny up` applies to the embedded cluster while no check compares it with the chart. The package comment's statement that the embedded copy cannot drift holds only for `manifests.yaml`.

## Suggested resolution

Embed `manifests.yaml` alone (`//go:embed manifests.yaml`), or have the sync check assert that `manifests.yaml` is the only YAML file in the directory.
