# Decisions: 0185 Object-store fixes

## Open decisions

None. O1 to O6 were raised on 2026-11-30 when the change was created, and the owner settled each as its recommended option the same day (decision 2); they sit in "Settled open decisions O1 to O6".

## Decisions

1. **One region per deployment (2026-11-30).** The owner's words in chat: "I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows." F-12.8.52, which this change left to 0128's open decision O5, is obsolete and filed as the closed issue `RESID-I2`. [`0194-single-region-deployments`](../0194-single-region-deployments/change.md) removes `backups.regions` and the per-region replication targets and routes, which OS-4 and O5 name.
2. **The open decisions as recommended (2026-11-30).** The owner's words in chat: "0185: all recommendations". O1 to O6 are settled as their options (a): O1, `objectStorage.s3.endpoint` and `objectStorage.s3.usePathStyle` in a block for the provider, with the existing flat keys unmoved; O2, `ErrClassificationControlViolation` stays the one sentinel; O3, each backend package exports `IsKeyUnavailableCode`, which `providerflags` hands to the driver; O4, `lenny-ops` reads the backup access key from `lenny-backup-minio` for the probe's `HeadBucket`; O5, the flags, their environment variables, and the connectivity key are renamed to `objectStore` with no alias, and the Secret and the Helm values keep their names; O6, §25.11 is restated: MinIO replicates to MinIO through the existing driver, and a cloud deployment uses native replication that the deployer configures and whose destination's region the deployer verifies. The acknowledgement of [0194](../0194-single-region-deployments/decisions.md) decision 5 applies to a replication target in another region. The design text of `change.md` already followed the recommendations.

### Settled open decisions O1 to O6

The owner settled O1 to O6 in chat on 2026-11-30 (decision 2). Each entry keeps its options and its recommendation as a record and states the answer.

- **O1. Where the `s3` provider's new settings sit in the chart. Settled 2026-11-30: (a) (decision 2).** The `objectStorage` block keeps its settings flat today: `bucket`, `region`, and `accountUrl` (the Azure account URL).
  - (a) `objectStorage.s3.endpoint` and `objectStorage.s3.usePathStyle`, in a block for the provider, with the gateway flags `--object-storage-s3-endpoint` and `--object-storage-s3-use-path-style`. The existing flat keys stay where they are. *Recommended*: the settings mean nothing for another provider, a provider block keeps them with their provider as the infrastructure exception asks, and the existing keys are not moved, under the owner's answer of 2026-11-30 on blast radius.
  - (b) `objectStorage.endpoint` and `objectStorage.usePathStyle`, flat like the existing keys, as F-12.5.32 suggests. Chart validation still refuses them with another provider.
  - (c) Option (a), and the existing provider-only keys (`region` and `accountUrl`) move into their provider blocks in the same step, with no alias.
  - **Settled 2026-11-30: (a)** (decision 2), in the owner's words "0185: all recommendations".

- **O2. The key-unavailable sentinel. Settled 2026-11-30: (a) (decision 2).** Every backend already wraps `blobstore.ErrClassificationControlViolation` when the gateway's own key resolver fails, and its doc comment calls it the error that every backend returns.
  - (a) Keep `ErrClassificationControlViolation` as the one sentinel, and have each backend wrap it for its provider's refusals too. *Recommended*: the sentinel is already provider-neutral and already mapped to `CLASSIFICATION_CONTROL_VIOLATION`, so no call site changes.
  - (b) Add `blobstore.ErrKeyUnavailable` for the storage-level condition, wrap it in every backend, and map it to `ErrClassificationControlViolation` where the gateway answers the API. It separates the storage fault from the API's classification code, and it changes every call site that tests for the current sentinel.
  - **Settled 2026-11-30: (a)** (decision 2), in the owner's words "0185: all recommendations".

- **O3. How the checkpoint upload driver learns the configured backend's codes. Settled 2026-11-30: (a) (decision 2).** The adapter reports the object store's error code from a signed upload, and the driver runs in the gateway, which knows the configured provider.
  - (a) Each backend package exports `IsKeyUnavailableCode`, `providerflags.Resolve` returns the configured backend's function with the store, and the gateway passes it to the checkpointer. *Recommended*: the codes stay in the provider's package, and the switch on the provider stays in `providerflags`, where it is today.
  - (b) One table of every provider's codes in `pkg/blobstore`, which the driver and every backend read. It is one list to maintain, and it puts provider codes outside the provider packages.
  - **Settled 2026-11-30: (a)** (decision 2), in the owner's words "0185: all recommendations".

- **O4. Which credentials the backup probe uses. Settled 2026-11-30: (a) (decision 2).** `lenny-ops` holds no backup credential today; the backup Job reads its access key from the Secret `lenny-backup-minio`. An authenticated `HeadBucket` needs a credential with list rights on the backup bucket.
  - (a) `lenny-ops` reads the access key from the same Secret through a `secretKeyRef` in its environment, and the probe uses it for `HeadBucket` only. *Recommended*: `lenny-ops` already creates the backup Jobs that mount that Secret, so a principal that controls `lenny-ops` can already read it, and the probe tests the credential the backup uses.
  - (b) A separate credential for the probe, `ops.backup.probeCredentialSecret` **[design]**, with list rights only. `lenny-ops` holds no write right, and the deployer provisions a second credential, which the probe then tests in place of the backup's own.
  - (c) No probe credential: the connectivity entry reports the result of the latest backup Job's verification. It sends no request at diagnosis time, so it reports a stale state between backups.
  - **Settled 2026-11-30: (a)** (decision 2), in the owner's words "0185: all recommendations".

- **O5. The names that lose the provider. Settled 2026-11-30: (a) (decision 2).** The change touches the probe and the flags that configure it. `.claude/rules/design-principles.md` keeps a provider's name out of API fields, metrics, and error codes, and does not require a rewrite of existing code that a change does not touch.
  - (a) Rename the flags to `--backup-object-store-endpoint` and `--backup-object-store-bucket`, their environment variables to `LENNY_BACKUP_OBJECT_STORE_*`, and the connectivity key to `objectStore`, with no alias. The Secret `lenny-backup-minio` and the `backup` Helm values keep their names. *Recommended*: the connectivity key is an API field that the change edits, and the flags are read only by the code the change edits, while the Secret and the values reach the chart, §17, and the restore tooling.
  - (b) Option (a), and the Secret and the backup Helm values are renamed too.
  - Under decision 1, 0194.S4 removes `backups.regions` with its per-region `minioEndpoint` field, so neither option names that field. The records merge of 2026-11-30 removed it from (a) and (b).
  - (c) Rename nothing; fix the probe only.
  - **Settled 2026-11-30: (a)** (decision 2), in the owner's words "0185: all recommendations".

- **O6. Replication of the artifact bucket (F-25.11.24). Settled 2026-11-30: (a) (decision 2).** MinIO's bucket replication needs MinIO at both ends, and the only driver is MinIO's.
  - (a) Restate §25.11: a self-managed MinIO replicates only to MinIO through the existing driver, and a cloud deployment uses its provider's native replication, configured by the deployer on the provider, with no Lenny driver; the deployer verifies the residency of that destination. *Recommended*: it states what the tree does, adds no provider code, and keeps the residency preflight and the lag alerts where a driver can measure them.
  - (b) A replication driver for each cloud backend (S3 replication configuration, the GCS transfer service, and Azure object replication), each in its provider's package, with the residency preflight and the lag gauge for each. The infrastructure exception allows it, and it needs a test against each cloud and three validations on live accounts.
  - **Settled 2026-11-30: (a)** (decision 2), in the owner's words "0185: all recommendations". A replication target of the MinIO driver in another region than the deployment's needs the acknowledgement `minio.artifactBackup.target.acknowledgeCrossRegionTransfer` of [0194](../0194-single-region-deployments/decisions.md) decision 5 while a tenant or environment declares a `dataResidencyRegion`, and the deployer who configures a cloud provider's native replication verifies its destination's region, because Lenny does not read that configuration.
