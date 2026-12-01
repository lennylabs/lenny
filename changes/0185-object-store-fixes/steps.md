# Steps: 0185 Object-store fixes

## Validation owed

- **Provider key-unavailable codes.** Before step 0185.S2 writes its code tables, list the error codes with which MinIO, AWS S3, Google Cloud Storage, and Azure Blob Storage refuse a write because the customer key is disabled, deleted, or unreachable, as each appears on a request through the SDK and on a presigned request. Check each against the provider's current documentation, and record the source and the date in the step's digest ("Findings" in `.claude/rules/working-practices.md`). F-12.5.33 names `KMS.DisabledException`, `KMS.NotFoundException`, and `KMS.KMSInvalidStateException` for AWS S3 as of 2026-10-26; they are rechecked with the others.
- **AWS run.** Step 0185.S1 and step 0185.S2 run against AWS S3 with an SSE-KMS key that is disabled during the run, as part of the owner's AWS validation of the v1 program ("Working practices during the v1 program" in `changes/programs/v1.md`). The GCS and Azure refusals have no live run; the gap is reported in the step's digest.
- **Non-MinIO replication destination.** Step 0185.S4 records the error that the MinIO driver's configure call returns against a destination that is not MinIO, from a run against an S3-compatible container, so the runbook can name it.

## Steps

The steps follow the recommended answers to the open decisions. None of the mechanisms is covered by a model under `tests/formal/`, so "Formal models first" in `.claude/rules/working-practices.md` does not bind them.

### 0185.S1 Endpoint and path style for the `s3` provider
- status: Planned
- aliases: [OS-1]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.5.32]

OS-1 of `change.md`. First the specification: §12.5 **Backend:**, the `objectStorage` block of §17.9.3, and the NET-071 statement of §13.2. Then the code: `s3.Config.Endpoint` and its use by the client and the presign client, `providerflags.Options` and `resolveS3`, the flags of the gateway, `lenny-ops`, and the preflight command, the chart values, the values schema, the templates, and the egress port, with the tests of "Tests" at the unit, component, integration, and `e2e_kind` tiers. Then the configuration and installation pages. Waits on open decision O1.

### 0185.S2 Key-unavailable refusals for each backend
- status: Planned
- aliases: [OS-2]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.5.33]

OS-2 of `change.md`. First §12.5 **T4 per-tenant KMS key lifecycle.** item 2. Then the mapping and `IsKeyUnavailableCode` in `miniostore`, `s3`, `gcs`, and `azureblob`, the check returned by `providerflags.Resolve`, the checkpointer configuration field, and `uploadDriver.onFailed`, with the unit tables of "Tests". Then the security page and the error catalog. Waits on open decisions O2 and O3, and on the list of codes under "Validation owed".

[0131.S3](../0131-incremental-checkpoint/steps.md#steps) rewrites the checkpoint stream and keeps the meaning of `CheckpointFailed`. Whichever of the two steps lands second carries the code check into the driver that the other wrote; the order stays a sentence, because neither step needs the other's result.

### 0185.S3 The backup object-store probe
- status: Planned
- aliases: [OS-3]
- lanes: [specification, code, documentation]
- depends-on: [0185.S1]
- closes: [F-25.6.8]

OS-3 of `change.md`. First §25.6 **Connectivity (`CheckConnectivity`):** and the §25.11 backup prose that names the flags or the probe's credentials. Then the `HeadBucket` function in `pkg/blobstore/s3`, the probe and its key in `pkg/ops/opsservice`, the renamed flags in `cmd/lenny-ops`, the `lenny-ops` environment for the credentials under O4, and the chart tests, with the unit, component, and contract tests of "Tests". Then the agent-operability page and the configuration reference. It depends on 0185.S1 because the probe reaches an S3-compatible backup store through the endpoint and path-style support of the `s3` package. Waits on open decisions O4 and O5.

### 0185.S4 Replication of the artifact bucket
- status: Planned
- aliases: [OS-4]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-25.11.24]

OS-4 of `change.md` under open decision O6, option (a). First §25.11 **Replication mechanism.** and **Required Helm values**, and §12.8 **Backup pipeline residency.**. Then the comments of `minio.artifactBackup` in `charts/lenny/values.yaml`, and the error of the configure call against a destination that is not MinIO, with a component test against an S3-compatible container. Then the disaster-recovery page and the replication runbook. Under option (b), this step instead builds a driver for each cloud backend, and the change is revised before it starts. This step and [0194.S4](../0194-single-region-deployments/steps.md#steps) both edit §25.11's replication text and §12.8 **Backup pipeline residency.**; whichever lands second writes its statements onto the other's text.
