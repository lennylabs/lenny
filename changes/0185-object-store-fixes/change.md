# Object-store fixes

Status: `Draft`, revision 3, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

Four open findings in `BUILD-GAPS.md` record defects of Lenny's object-store backends and of the specification text that describes them:

- **F-12.5.32 (medium).** The `s3` provider takes no endpoint and no path-style setting, so `objectStorage.provider: s3` cannot target an S3-compatible store other than AWS S3. [§12.5](../../spec/12_storage-architecture.md#125-artifact-store) **Backend:** states "Any S3-compatible object store", and [§17.9.3](../../spec/17_deployment-topology.md#1793-cloud-managed-backends) gives the `s3` provider `bucket` and `region` only.
- **F-12.5.33 (medium).** The T4 classification of a write refused because the tenant's KMS key is unavailable matches MinIO's `kms:` error-code prefix only. On the `s3` provider, and on a checkpoint grant signed against AWS S3, a write that AWS refuses because the tenant key is disabled or deleted is reported as a generic storage failure: it is not answered with `CLASSIFICATION_CONTROL_VIOLATION`, it does not increment `lenny_checkpoint_storage_failure_total{reason="kms_unavailable"}`, and the checkpoint path counts it as a retry-exhausted storage failure. The write is still refused, so no data is written under the wrong key.
- **F-25.6.8 (low).** The `lenny-ops` object-store probe GETs MinIO's `/minio/health/live` path and counts any status below 500 as reachable. Against another S3-compatible backend it reports healthy without checking the bucket, and it sends no credentials, so it detects neither a missing bucket nor rejected credentials on MinIO. [§25.3](../../spec/25_agent-operability.md#253-gateway-side-ops-endpoints) **Data Sources** item 3 already names `HeadBucket` as the object-store probe.
- **F-25.11.24 (medium).** [§25.11](../../spec/25_agent-operability.md#2511-backup-and-restore-api) **Replication mechanism.** says that self-managed MinIO replicates to "a second MinIO cluster, AWS S3, GCS, or Azure Blob — any S3-compatible endpoint". MinIO's server-side bucket replication requires MinIO at both ends, and the only replication driver in the tree is MinIO-specific.

The owner approved this change on 2026-11-30, in the words "D1-D9: ok if you think these don't belong in other existing changes", after the placement analysis of the M3 sequencing work proposed it as item D1. The owner also relaxed the rule on provider-specific code for the platform Lenny stores its data in on 2026-11-30, and limited its reach: "I don't want to needlessly re-write code … let's not make changes with a large blast radius just because of that right now" (`.claude/rules/design-principles.md`, "Keep the core small").

## Scope

The change fixes these defects. Provider code it adds stays in the provider's package under `pkg/blobstore/`, and no provider name enters an API field, a metric, or an error code that the change adds or edits, as the infrastructure exception of `.claude/rules/design-principles.md` states.

It leaves out:

- A refactor of the backend interface: the optional `Copier`, `Presigner`, `Tombstoner`, `TenantPrefixDeleter`, and `Eraser` type assertions stay, and no registry table or capability declaration is added. The owner's answer of 2026-11-30 above rules out a change of that reach.
- KMS backends (`pkg/kms/{aws,gcp,azure}`).
- A replication driver for each cloud backend, which decision 2 (O6 (a)) leaves out.
- A Go job that replaces `charts/lenny/templates/minio-bucket-lifecycle-job.yaml`.
- The object lock of the legal-hold escrow bucket (F-12.8.63), which [0186](../0186-legal-hold-and-escrow/change.md) carries in each backend's package.
- The per-session delete on the S3, GCS, and Azure backends (ERASE-I36), which is a direct fix, and the upload unwind that misses `cataloging.Store` (F-12.5.34), which [0121.S4](../0121-billing-resource-attribution/steps.md#steps) carries.
- Per-region escrow clients (F-12.8.52), obsolete under decision 1, and the per-region backup and replication settings, which [`0194-single-region-deployments`](../0194-single-region-deployments/change.md) removes.

## Terms

| Term | Meaning |
| :-- | :-- |
| Backend | One implementation of `blobstore.Store` under `pkg/blobstore/`: `s3` (the AWS SDK client), `miniostore` (the MinIO client), `gcs`, `azureblob`, and the in-memory and filesystem stores. `providerflags.Resolve` selects one from `objectStorage.provider`. |
| S3-compatible store | An object store that serves the S3 API at an endpoint other than AWS S3, such as Ceph RGW, SeaweedFS, or Garage. |
| Path-style addressing | Requests that name the bucket in the URL path (`https://host/bucket/key`) rather than in the host name (`https://bucket.host/key`). Many S3-compatible stores serve only this form. |
| Key-unavailable refusal | A write that the object store refuses because the tenant's KMS key is disabled, deleted, or unreachable. §12.5 **T4 per-tenant KMS key lifecycle.** item 2 requires the gateway to answer it with `CLASSIFICATION_CONTROL_VIOLATION`. |
| Key-unavailable sentinel | The Go error that every backend wraps on a key-unavailable refusal. It is `blobstore.ErrClassificationControlViolation`, today and under decision 2 (O2 (a)). |
| Key-unavailable code check | **[design]** A function that each backend package exports, which reports whether an error code that the object store returned is one of that provider's key-unavailable codes. The checkpoint upload driver uses it for codes that the adapter reports from a signed grant. |
| Backup object store | The bucket that the `lenny-ops` backup Jobs write to under §25.11, configured today by `--backup-minio-endpoint` and `--backup-minio-bucket`. |

## High-level design

The `s3` provider gains two settings, an endpoint and a path-style switch, which the chart passes to the gateway, the preflight Job, and every other process that builds the store, so a deployer can point the `s3` provider at any S3-compatible store.

Each backend package maps its provider's key-unavailable error codes onto the key-unavailable sentinel, which the store already returns when the gateway's own key resolver fails. The same package exports a key-unavailable code check, and the gateway hands the check of the configured backend to the checkpoint upload driver, which applies it to the error code that the adapter reports from a signed upload. The provider codes stay in the provider's package.

The `lenny-ops` probe of the backup object store sends an authenticated `HeadBucket` request for the backup bucket, as §25.3 already states for the gateway's probe, so it fails on a wrong bucket, rejected credentials, or an unreachable endpoint. The `--backup-minio-*` flags and the probe's key in the connectivity report lose the provider's name.

§25.11 is restated: a self-managed MinIO replicates only to another MinIO cluster, through the existing MinIO driver, and a deployment on a cloud object store uses the provider's native replication, which the deployer configures on the provider.

## Requirements

None by identifier. §12.5, §17.9, §25.3, §25.6, and §25.11 are numbered sections, and the pages that will hold their requirements (OBJ, BACKUP, LOPSSVC, OPSHEALTH, and DIAG) are placeholders.

## Current state

On `main` at `e13b6d6d3`:

- **Endpoint and path style.** `providerflags.resolveS3` (`pkg/blobstore/providerflags/providerflags.go`) loads the AWS SDK default configuration with an optional region and builds `s3.Config` with `AWSConfig`, `Bucket`, and `SSEKeyResolver` only. `s3.Config.UsePathStyle` exists, and `s3.New` (`pkg/blobstore/s3/s3.go`) applies it to the client options, but nothing outside the tests sets it. `providerflags.Options` carries an endpoint only for MinIO (`MinIOEndpoint`). The gateway's object-storage flags are `--object-storage-provider`, `--object-storage-bucket`, `--object-storage-region`, `--object-storage-account-url`, and `--object-storage-filesystem-root` (`cmd/lenny-gateway/flags.go`), and the chart's `objectStorage` block in `charts/lenny/values.yaml` holds `provider`, `bucket`, `region`, `accountUrl`, and `egressCIDRs`, with no endpoint. The preflight Job passes `--object-storage-bucket` and `--object-storage-region` (`charts/lenny/templates/preflight-job.yaml`). The only way to point the `s3` provider at another endpoint is the AWS SDK's `AWS_ENDPOINT_URL_S3` environment variable, which the chart does not render, and that path still signs virtual-hosted URLs.
- **Key-unavailable refusals.** `miniostore.isKMSError` (`pkg/blobstore/miniostore/miniostore.go`) reports a key-unavailable refusal when the S3 error code starts with `kms:`, and the store's `Put` and copy paths wrap `ErrClassificationControlViolation` and fire the `onKMSUnavailable` hook for a T4 write on that check. The `s3`, `gcs`, and `azureblob` stores fire the hook and wrap the sentinel only when the gateway's key resolver fails (`applySSE` in `s3.go`, the CPK and CMEK resolvers in `azureblob.go` and `gcs.go`); a refusal from the provider itself is returned as a plain error. `uploadDriver.onFailed` (`pkg/gateway/core/checkpoint/checkpointer/uploaddriver.go`) applies the same `kms:` prefix to the error code that the adapter reports in `CheckpointFailed`. `ErrClassificationControlViolation` (`pkg/blobstore/blobstore.go`) is already provider-neutral: its doc comment states that every backend returns it.
- **Backup probe.** `opsservice.MinIOProbe` (`pkg/ops/opsservice/probes.go`) GETs `<endpoint>/minio/health/live`, and `httpHealthGet` treats any status below 500 as reachable. `cmd/lenny-ops/deps_setup.go` registers it under the key `ProbeMinIO` (`"minio"`) on `--backup-minio-endpoint`. `cmd/lenny-ops/flags.go` defines `--backup-minio-endpoint` and `--backup-minio-bucket`, read from `LENNY_BACKUP_MINIO_ENDPOINT` and `LENNY_BACKUP_MINIO_BUCKET`, and `cmd/lenny-ops/services_wiring.go` passes both to the backup service as `MinIOEndpoint` and `MinIOBucket`. The backup Job (`charts/lenny/templates/backup-job.yaml`) reads its access key from the Secret `lenny-backup-minio`; `lenny-ops` itself holds no backup credential. The gateway's own object-store probe is a `HeadBucket` equivalent (`pkg/gateway/operability/health/backends/backends.go`).
- **Replication.** `replication.MinIODriver` (`pkg/blobstore/replication/driver.go`) is the only `replication.Driver`. It holds MinIO source and destination clients, configures the rule with `SetBucketReplication`, and measures lag with `GetBucketReplicationMetricsV2`. `cmd/lenny-gateway/replication_wiring.go` builds no other driver. The §25.11 **Required Helm values** block gives `https://s3.us-east-2.amazonaws.com` as an example `minio.artifactBackup.target.endpoint`.

## Detailed design

### OS-1 Endpoint and path style for the `s3` provider

- The chart gains `objectStorage.s3.endpoint` (default empty) and `objectStorage.s3.usePathStyle` (default `false`) **[design]**, under decision 2 (O1 (a)). An empty endpoint keeps the AWS SDK's endpoint resolution; a set endpoint is an absolute `https://` or `http://` URL.
- The gateway, `lenny-ops`, and the preflight Job gain `--object-storage-s3-endpoint` and `--object-storage-s3-use-path-style`, read from `LENNY_OBJECT_STORAGE_S3_ENDPOINT` and `LENNY_OBJECT_STORAGE_S3_USE_PATH_STYLE` **[design]**. Every template that renders the object-storage flags renders these two.
- `providerflags.Options` gains `S3Endpoint` and `S3UsePathStyle`, and `resolveS3` passes them to `s3.Config`. `s3.New` sets the client's base endpoint when `Endpoint` is set, and applies `UsePathStyle` to both the client and the presign client, so a checkpoint grant is signed for the same host and path form as the gateway's own requests.
- The settings apply only when `objectStorage.provider` is `s3`. Chart validation refuses a non-empty `objectStorage.s3.endpoint` with another provider **[design]**.
- The agent-pod egress policy `allow-pod-egress-objectstore` admits `objectStorage.egressCIDRs` on TCP 443 for a cloud-managed provider. When `objectStorage.s3.endpoint` names another port, the policy admits that port instead **[design]**, because a pod uploads checkpoint packs to the endpoint the grant names.

### OS-2 Key-unavailable refusals for each backend

- Each backend package that talks to a provider (`miniostore`, `s3`, `gcs`, and `azureblob`) maps its provider's key-unavailable refusals onto the key-unavailable sentinel on every write path of a T4 tenant, `Put`, the copy paths, and the multipart paths, and fires `onKMSUnavailable`, as `miniostore` does today. The codes are read from the provider's error type inside the package; the step that builds this lists each provider's codes after checking them against the provider's documentation, and records the source and the date ("Validation owed").
- Each of those packages exports a key-unavailable code check, `IsKeyUnavailableCode(code string) bool` **[design]**, over the same codes, as they appear in the error code of a failed request on a signed grant.
- `providerflags.Resolve` returns the configured backend's check with the store, and the gateway wiring passes it to the checkpointer configuration. `uploadDriver.onFailed` calls the check in place of the `kms:` prefix match. A backend that signs no grants, such as the in-memory store, passes a check that answers false (decision 2, O3 (a)).
- §12.5 item 2 states the classification without naming a provider's code: the gateway maps a rejection whose code the backend classifies as key-unavailable onto `CLASSIFICATION_CONTROL_VIOLATION`.

### OS-3 The backup object-store probe

- The probe sends an authenticated `HeadBucket` for the backup bucket at the backup endpoint, with the backup credentials (decision 2, O4 (a)), through a function of the `s3` package **[design]**, so the probe works against MinIO and any S3-compatible store and keeps the S3 client inside that package. It honours the endpoint and path-style settings of OS-1 that apply to the backup store.
- A 200 answer is reachable. A 403, a 404, a TLS or connection error, or a timeout is unreachable, and the connectivity report carries the HTTP status or the error class. The 2-second timeout of §25.6 **Connectivity (`CheckConnectivity`):** applies.
- The probe's key in the connectivity report and the readiness signal becomes `objectStore` **[design]**, and the flags become `--backup-object-store-endpoint` and `--backup-object-store-bucket`, read from `LENNY_BACKUP_OBJECT_STORE_ENDPOINT` and `LENNY_BACKUP_OBJECT_STORE_BUCKET` **[design]**, under decision 2 (O5 (a)). The old names are removed with no alias, as "No compatibility machinery" in `.claude/rules/design-principles.md` states.
- An empty endpoint reports the dependency as not configured, as today.

### OS-4 Replication of the artifact bucket

Under decision 2 (O6 (a)):

- §25.11 **Replication mechanism.** states that a self-managed MinIO replicates to another MinIO cluster that runs a compatible version, through MinIO's bucket replication, which the gateway's replication driver configures, suspends, and measures. A deployment whose `objectStorage.provider` is a cloud provider uses that provider's native replication, which the deployer configures on the provider; Lenny configures, suspends, and measures nothing for it.
- The §25.11 **Required Helm values** example of `minio.artifactBackup.target.endpoint` names a MinIO endpoint only.
- The runtime residency preflight, the cross-region replication audit, the lag gauge `lenny_minio_replication_lag_seconds`, and its alerts keep their current statements, which concern the MinIO driver, apart from the per-region form and the source region, which 0194.S4 of [`0194-single-region-deployments`](../0194-single-region-deployments/change.md) replaces with one target compared with the deployment region under decision 1. §25.11 and §12.8 **Backup pipeline residency.** state that the deployer verifies the residency of a cloud provider's replication destination, because Lenny does not read that configuration. A target of the MinIO driver in another region than the deployment's is subject to the acknowledgement `minio.artifactBackup.target.acknowledgeCrossRegionTransfer` of [`0194-single-region-deployments`](../0194-single-region-deployments/decisions.md) decision 5 while a tenant or environment declares a `dataResidencyRegion`, and the documentation states that a cloud provider's replication into another region moves those tenants' data out of the deployment region.
- When the configured destination does not accept MinIO's replication configuration, the driver's configure call fails and the gateway reports it through the existing replication status (`GET /v1/admin/artifact-replication/{region}/status`, which 0194.S4 shortens to `GET /v1/admin/artifact-replication/status`) and log; the step confirms the error that a non-MinIO destination returns and states it in the runbook.

## Worked example

A deployer runs Ceph RGW at `https://rgw.acme.internal:7480` and sets `objectStorage.provider: s3`, `objectStorage.bucket: lenny-artifacts`, `objectStorage.s3.endpoint: https://rgw.acme.internal:7480`, and `objectStorage.s3.usePathStyle: true`. The gateway's store and its presign client address `https://rgw.acme.internal:7480/lenny-artifacts/<key>`, and the agent-pod egress policy admits TCP 7480 to `objectStorage.egressCIDRs`. A T4 tenant's key is disabled in the KMS behind RGW, and a checkpoint chunk upload on a signed grant fails with the provider's key-unavailable code. The adapter reports the code in `CheckpointFailed`, the `s3` package's code check classifies it, and the driver aborts the attempt with `CLASSIFICATION_CONTROL_VIOLATION` and increments `lenny_checkpoint_storage_failure_total{reason="kms_unavailable"}`.

## Limits, and alternatives rejected

- **Provider codes are a list.** A provider that adds a key-unavailable code is classified as a generic storage failure until the package's list gains it. The write is still refused.
- **S3-compatible stores differ.** The change makes the endpoint and the addressing configurable. It does not test every S3-compatible store; the tests run against MinIO in path-style mode, and AWS S3 runs in the owner's AWS validation.
- **No cloud replication driver.** Under O6 (a), Lenny does not measure the replication lag of a cloud provider's replication, and its residency preflight does not cover it.
- **Rejected: a backend interface with capabilities and a registry.** It would remove the optional type assertions that cause ERASE-I36 and part of F-12.5.34, and it would touch every caller of the store. The owner ruled out a change of that reach on 2026-11-30.
- **Rejected: one shared table of every provider's codes in `pkg/blobstore`.** It would put provider codes outside the provider's package (O3, option (b), which decision 2 did not take).

## Specification and non-specification changes

### Specification

The build steps edit these statements; this records step edits no `spec/` file.

| Section | Statement | Step |
| :-- | :-- | :-- |
| [§12.5 Artifact Store](../../spec/12_storage-architecture.md#125-artifact-store) | **Backend:** states that the `s3` provider reaches any S3-compatible store through `objectStorage.s3.endpoint` and `objectStorage.s3.usePathStyle`. | 0185.S1 |
| [§17.9.3 Cloud-Managed Backends](../../spec/17_deployment-topology.md#1793-cloud-managed-backends) | The `objectStorage` block gains the two keys, with their defaults and the validation of OS-1. | 0185.S1 |
| [§13.2 Network Isolation](../../spec/13_security-model.md#132-network-isolation) (NET-071) | `allow-pod-egress-objectstore` admits the endpoint's port when `objectStorage.s3.endpoint` is set. | 0185.S1 |
| §12.5 **T4 per-tenant KMS key lifecycle.** item 2 | The SigV4 checkpoint sentence maps "a rejection whose code the backend classifies as key-unavailable" rather than "a `kms:`-coded rejection", and the store-side sentence states that each backend classifies its provider's refusals. | 0185.S2 |
| [§25.6 Diagnostic Endpoints](../../spec/25_agent-operability.md#256-diagnostic-endpoints) | **Connectivity (`CheckConnectivity`):** names the object-store probe as an authenticated `HeadBucket` on the backup bucket and its report key `objectStore`. | 0185.S3 |
| [§25.11 Backup and Restore API](../../spec/25_agent-operability.md#2511-backup-and-restore-api) | The `lenny-ops` flag names in the backup prose, if any, and the probe's credentials under decision 2 (O4 (a)). | 0185.S3 |
| §25.11 **Replication mechanism.** and **Required Helm values** | The destination list and the cloud case under OS-4. | 0185.S4 |
| [§12.8 Compliance Interfaces](../../spec/12_storage-architecture.md#128-compliance-interfaces) | **Backup pipeline residency.** states who verifies a cloud replication destination's residency. | 0185.S4 |

The build step searches `spec/` for `kms:`, `backup-minio`, `minio/health`, `any S3-compatible`, and the destination list of §25.11, and edits every statement that the decided design contradicts.

### Non-specification changes

- `pkg/blobstore/s3`: `Endpoint` on `Config`, applied to the client and the presign client; the key-unavailable mapping and `IsKeyUnavailableCode`; the `HeadBucket` probe function of OS-3.
- `pkg/blobstore/miniostore`, `pkg/blobstore/gcs`, `pkg/blobstore/azureblob`: the key-unavailable mapping on provider refusals and `IsKeyUnavailableCode`.
- `pkg/blobstore/providerflags`: `S3Endpoint`, `S3UsePathStyle`, and the returned code check.
- `pkg/gateway/core/checkpoint/checkpointer`: the code check in `uploadDriver.onFailed` and its configuration field.
- `pkg/ops/opsservice/probes.go`: the probe of OS-3 in place of `MinIOProbe`, and the key `objectStore`.
- `cmd/lenny-gateway`, `cmd/lenny-ops`, and the preflight command: the flags of OS-1 and OS-3, and the flag-surface golden files.
- `charts/lenny`: `objectStorage.s3.*` in `values.yaml`, the values schema in `pkg/chart/values`, the gateway, `lenny-ops`, and preflight templates, `agent-network-policies.yaml`, the `lenny-ops` environment for the backup credentials under decision 2 (O4 (a)), and the chart tests.

## Documentation

| Page | Reader | What changes |
| :-- | :-- | :-- |
| `docs/operator-guide/configuration.md` and `docs/reference/configuration.md` | Operator | `objectStorage.s3.endpoint` and `objectStorage.s3.usePathStyle`, their defaults, the validation, and the egress port; the renamed `lenny-ops` backup flags and environment variables. |
| `docs/operator-guide/installation.md` and `docs/operator-guide/install-wizard.md` | Operator | Installing on an S3-compatible store other than MinIO, with the path-style requirement. |
| `docs/operator-guide/security.md` | Operator | The T4 key-unavailable classification for each backend, its failure mode, the metric, and the codes it does not yet classify. |
| `docs/operator-guide/agent-operability.md` | Operator | The connectivity report's `objectStore` entry, what a failure means, and the credentials the probe uses. |
| `docs/operator-guide/disaster-recovery.md` and `docs/runbooks/minio-replication-lag.md` | Operator | MinIO replicates to MinIO only; a cloud deployment configures its provider's replication, measures its lag with the provider's tools, and verifies the destination's residency itself; that a MinIO target in another region needs the acknowledgement of 0194 decision 5 while a tenant declares a `dataResidencyRegion`, and that a cloud replication into another region moves those tenants' data out of the deployment region; the error a non-MinIO destination returns. |
| `docs/reference/error-catalog.md` | Client and operator | `CLASSIFICATION_CONTROL_VIOLATION` names no provider's code. |

## Tests

| Tier | Test | Verifies |
| :-- | :-- | :-- |
| `unit` | `resolveS3` passes the endpoint and path style; `s3.New` signs presigned URLs in path style at the endpoint; chart-value validation refuses an endpoint with another provider. | OS-1, §12.5, §17.9.3 |
| `unit` | A table per backend package: each key-unavailable code maps to the sentinel and fires the hook on a T4 write and does not on a non-T4 write; other codes stay plain errors; `IsKeyUnavailableCode` over the same table. | OS-2, §12.5 item 2 |
| `unit` | `uploadDriver.onFailed` with the configured check: a classified code aborts with `CLASSIFICATION_CONTROL_VIOLATION` and the `kms_unavailable` count, another code counts a storage failure. | OS-2 |
| `unit` | The probe against a fake server: 200, 403, 404, a TLS failure, a refused connection, and a timeout at 2 seconds; an empty endpoint. | OS-3, §25.6 |
| `component` | The `s3` backend in path-style mode against a MinIO container at a custom endpoint: put, get, copy, presigned put and get. | OS-1 |
| `component` | The probe against a MinIO container with a missing bucket, wrong credentials, and a present bucket. | OS-3 |
| `contract` | The connectivity report's `objectStore` entry and its fields. | OS-3, §25.6 |
| `integration` | A checkpoint on the compose stack with the `s3` provider pointed at MinIO in path-style mode. | OS-1 |
| `e2e_kind` | The chart with `objectStorage.s3.endpoint` on a non-443 port renders the egress policy for that port, and a pod's checkpoint upload reaches the endpoint. | OS-1, §13.2 |
| `docs` | The renamed flags and the new values resolve in the configuration reference; the replication runbook names no cloud destination for MinIO. | Documentation |

The AWS run of OS-1 and OS-2 against AWS S3 with a disabled SSE-KMS key is part of the owner's AWS validation ("Validation owed").
