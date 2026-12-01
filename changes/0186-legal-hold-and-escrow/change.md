# Legal hold and escrow

Status: `Draft`, revision 5, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

Five open findings in `BUILD-GAPS.md` record defects of the tenant-visible legal hold of [§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) and of its escrow on a forced tenant deletion:

- **F-12.8.48 (low).** The tenant-scope override of a legal hold answers a missing justification with `400 INVALID_REQUEST`, a code that the §15.1 error catalog does not define. §12.8 **`--acknowledge-hold-override` admin action (tenant scope).** names the same code; proposal 0094 moved only the user-scope paragraph to `VALIDATION_ERROR`.
- **F-12.8.50 (medium).** Nothing reads the tenant's legal holds again between Phase 3.5 and Phase 4 of tenant deletion. A hold set after Phase 3.5 completes is neither escrowed nor honoured, and Phase 4 deletes the held data. Sub-step 1 of the override states that the enumeration runs "under the same per-tenant advisory lock used by Phase 4 so that no new sessions or artifacts can acquire a hold mid-migration", and no code takes such a lock.
- **F-12.8.51 (medium).** On the override path, Phase 3.5 escrows the catalog artifacts of each held session, and Phase 4 then deletes the held session's transcript and checkpoint rows in Postgres, which nothing escrows. The held session's artifacts survive in escrow and its transcript is lost.
- **F-12.8.63 (medium).** The escrow object is written with a plain `Put` and no object lock, so any holder of the escrow store's credentials can delete it while its hold is active. §12.8 sub-step 3 states a MinIO object lock in `COMPLIANCE` mode, which no user can shorten or remove before it expires, so an object locked that way could not become "eligible for deletion" when the hold clears.
- **F-12.8.65 (medium).** Clearing a session's hold deletes every escrow object recorded for that session, with no check that a hold covered it. A `hold: false` that names a session that was never held deletes the escrow of an artifact whose own hold nobody cleared, which loses evidence under an active preservation order.

The owner approved this change on 2026-11-30, in the words "D1-D9: ok if you think these don't belong in other existing changes", after the placement analysis of the M3 sequencing work proposed it as item D2. That analysis moved these findings out of [0128.S4](../0128-forensics-evidence-preservation/steps.md#steps), because 0128's topic is platform-only security holds and it states that "the tenant-visible legal hold keeps its current behaviour".

## Scope

The change covers the tenant-visible legal hold during tenant deletion and its escrow: the error code of the override, the serialization of a hold set with Phase 3.5 and Phase 4, what the escrow of a held session contains, which hold an escrow object belongs to and when its release runs, the object lock that keeps an escrow object while its hold lasts, and, under decision 1, the one escrow store that replaces the per-region escrow entries. The lock is provided by each backend in its own package, as the infrastructure exception of `.claude/rules/design-principles.md` states.

It leaves out:

- The region routing of the other stores and of platform-tenant audit events, which [`0194-single-region-deployments`](../0194-single-region-deployments/change.md) retires under the same decision. F-12.8.52, F-12.8.47, and F-12.8.62 are obsolete under it and are filed as the closed issues `RESID-I2`, `RESID-I1`, and `RESID-I3`.
- Security holds, their escrow prefix, and their retention class, which 0128.S4 builds. Under decision 31 of 0128 its copies are written through this change's locking escrow writer (LH-5).
- The escrow of checkpoint snapshots as pack sets, which [IC-6](../0131-incremental-checkpoint/change.md#ic-6-retention-garbage-collection-erasure-and-legal-hold) of 0131 ("Legal-hold escrow.") defines for the storage format that 0131 introduces. Under decision 3, [0131.S6](../0131-incremental-checkpoint/steps.md#steps) closes the checkpoint half of F-12.8.51.
- The billing of escrowed bytes, which [0121.S6](../0121-billing-resource-attribution/steps.md#steps) adds on the same escrow records.
- The user-scope legal-hold preflight of erasure, which proposal 0094 corrected.

## Terms

| Term | Meaning |
| :-- | :-- |
| Legal hold | The tenant-visible `legal_hold` flag of §12.8 on a session or an artifact, set and cleared through `POST /v1/admin/legal-hold`, and the ledger types `audit_range` and `workspace_snapshot`. |
| Override | `POST /v1/admin/tenants/{id}/force-delete` with `acknowledgeHoldOverride: true` and a justification, which authorizes Phase 3.5 to escrow the held resources rather than block the deletion. |
| Escrow object | The sealed copy of a held resource in the escrow bucket, at `legal-hold-escrow/{original_tenant_id}/{resourceType}/{resourceId}`, written by `legalholdescrow.Migrator` in Phase 3.5. |
| Escrow record | The durable row in `legal_hold_escrow_records` (`legalholdescrow.Record`) that names an escrow object, its key, and its release state. Before LH-6 it also names a region. |
| Escrow cause | **[design]** The hold that made a resource held: the hold of its session, or its own artifact-level hold. An escrow record lists its causes. |
| Escrow release | The deletion of an escrow object and the marking of its record as released, by `legalholdescrow.Releaser` when a hold is cleared, with the audit event `legal_hold.escrow_released`. |
| Object lock | A provider's per-object protection that refuses the deletion or overwrite of an object while it is set. This change uses the form that can be set and cleared, called a legal hold on S3 and MinIO (decisions 5 and 6). |
| Tenant hold lock | **[design]** The per-tenant lock of §12.8 sub-step 1, which a hold set, the Phase 3.5 enumeration, and the start of Phase 4 take. |

## Resource owners

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| Escrow object | `legalholdescrow.Migrator.Migrate` in Phase 3.5 of the tenant deletion controller (`pkg/controller/tenantdeletion`) | `legalholdescrow.Releaser`, called by the legal-hold clear handler (`pkg/gateway/api/admin/legalhold.go`), when the record's last cause is cleared |
| Object lock on an escrow object | The escrow writer (`blobescrow.Writer.Write`), in the same write | The releaser, immediately before it deletes the object |
| Escrow record | The migrator's ledger write in Phase 3.5 sub-step 4 | Never deleted; the releaser marks it released, which is terminal |
| Escrow cause on a record | The migrator, for each hold it enumerated | The clear of that hold, through the releaser |
| Tenant hold lock | The hold-set handler, the Phase 3.5 enumeration, and the Phase 4 entry, each in its own transaction | The commit or rollback of that transaction |

## High-level design

A hold set on a tenant's resource and the deletion controller serialize on one per-tenant lock, as §12.8 sub-step 1 already intends. Phase 4 starts by taking that lock and reading the holds again. When a hold appeared since Phase 3.5, the job returns to Phase 3.5, which blocks or escrows it. Once Phase 4 has started, a hold set on the tenant is refused with an error that names the deletion, so the person setting it learns that the data may already be gone.

The escrow of a held session takes the session's transcript as well as its artifacts, as a sealed record of the rows. Each escrow record names the holds that caused it, and clearing a hold removes only that cause; the escrow object is released when no cause remains. A clear that names a session that was never held therefore releases nothing.

Each escrow object carries an object lock from the moment it is written until the releaser clears the lock and deletes the object. Each backend provides the lock in its own package. The gateway refuses to start with an escrow bucket whose backend cannot lock objects or whose bucket does not have locking enabled.

The override's missing-justification refusal answers `400 VALIDATION_ERROR`, as the user-scope override does.

Under decision 1, the escrow is one store in the deployment's region, configured once, and Phase 3.5 resolves no region.

## Requirements

None by identifier. §12.8 is a numbered section, and the pages that will hold its requirements (HOLD and ERASE) are placeholders.

## Current state

On `main` at `e13b6d6d3`:

- **Refusal code.** `handleForceDeleteTenant` (`pkg/gateway/api/admin/forcedelete.go`) answers an override with an empty `justification` with `400 INVALID_REQUEST`, and `TestForceDeleteOverrideRequiresJustification_spec_12_8_880` asserts it, as F-12.8.48 records. The file moved from `pkg/gateway/externalapi/admin/`, which the finding names.
- **No re-check before Phase 4.** `Reconciler.runPhase` (`pkg/controller/tenantdeletion/controller.go`) enumerates the holds through `LegalHolds.ActiveTenantHolds` in `PhaseLegalHoldSegregation` and, on the override, escrows them through `Escrow`. `PhaseDeleteData` calls `Eraser.DeleteByTenant` without reading the holds. The hold handlers `setSessionLegalHold` and `setArtifactLegalHold` (`pkg/gateway/api/admin/legalhold.go`) take no lock and read no deletion phase. No code takes the per-tenant advisory lock that §12.8 sub-step 1 names.
- **Escrow contents.** `legalholdescrow.HeldArtifact` carries a `BlobURI`, and a resource "with no blob body" is skipped. The gateway builds the escrow input from catalog records (`heldArtifactFromRecord`, `cmd/lenny-gateway/legalholdescrow.go`), so the escrow holds object-store artifacts only. Phase 4's entries `transcripts`, `checkpoint_manifests`, `checkpoint_retention`, and `checkpoint_meta` (`cmd/lenny-gateway/tenant_erasers.go`) then delete the held session's rows. §12.8 sub-step 3 already escrows audit-log rows as a signed JSON envelope.
- **Escrow causes.** `legalholdescrow.Record` (`pkg/legalholdescrow/records.go`) carries `SessionID` and `ArtifactURI` and no cause. `heldArtifactFromRecord` records the owning session on every escrowed artifact, including one escrowed from its artifact-level hold, and its comment states that "clearing either the session hold or the artifact's own hold releases it". `setSessionLegalHold` calls `releaseSessionEscrow`, which calls `Releaser.ReleaseForSession`, on any `hold: false`, with no read of a prior hold; `ReleaseForSession` lists `Records.ActiveForSession` and deletes each object.
- **No object lock.** `blobescrow.Writer.Write` (`pkg/legalholdescrow/blobescrow/blobescrow.go`) stores the sealed payload with `blobstore.Store.Put`; the only retention it expresses is the 100-year URI TTL `RetainUntilRelease`. The release deletes the object through `Tombstoner.HardDeleteObject`. No production code calls an object-lock API, and the phrase `retain-until-hold-release` appears only in comments, including the `EscrowWriter` comment in `pkg/legalholdescrow/migrator.go`, which claims a `COMPLIANCE` lock. The escrow store is built by `blobescrow.NewStore` from the same provider options as the artifact store (`objectStorageOptions(f)`, `cmd/lenny-gateway/adminrouter.go`) over `--legal-hold-escrow-bucket`. The chart provisions no escrow bucket: `storage.regions.<region>.legalHoldEscrow` is a commented example in `charts/lenny/values.yaml`, and the bucket Job runs `mc mb --ignore-existing` without `--with-lock` (`charts/lenny/templates/minio-bucket-lifecycle-job.yaml`).
- **Region resolution.** `legalholdescrow.Config.Resolve` (`pkg/legalholdescrow/escrow.go`) maps a tenant's `dataResidencyRegion` to a `Regions` entry and fails with `ErrRegionUnresolvable` for a residency tenant, because no region entry is built (F-12.8.52), and resolves an unscoped tenant to `Default`. `cmd/lenny-gateway/legalholdescrow.go` emits `legal_hold.escrow_region_resolved` through `escrowLedger.RegionResolved`, increments `lenny_legal_hold_escrow_region_unresolvable_total`, and returns `tenantdeletion.ErrEscrowRegionUnresolvable`, on which the controller pauses Phase 3.5. `legalholdescrow.Record` carries `EscrowRegion`, stored in the `escrow_region` column of migration `0166`. `pkg/preflight/install_prereqs.go` audits the per-region escrow entries, and `LegalHoldEscrowResidencyViolation` is in `pkg/alerting/rules`.

## Detailed design

### LH-1 The override's refusal code

§12.8 **`--acknowledge-hold-override` admin action (tenant scope).** answers a missing or empty `justification` with `400 VALIDATION_ERROR`, with `details.fields[].field` naming `justification`, as §15.1 defines for every validation error. `handleForceDeleteTenant` and its test move with it.

### LH-2 A hold set during tenant deletion

Under decision 2, which settled open decision O1 as option (b):

- **The lock.** The tenant hold lock is a transaction-scoped Postgres advisory lock keyed by the tenant **[design]**. The hold-set handlers take it in shared mode in the transaction that sets the flag; the Phase 3.5 enumeration and the Phase 4 entry take it in exclusive mode.
- **Phase 4 entry.** Phase 4 starts with a transaction that takes the lock, reads the active holds with the Phase 3.5 query, and compares them with the holds that Phase 3.5 recorded on the job (`BlockedHolds` and `OverriddenHolds`). When a hold is new, the job returns to `PhaseLegalHoldSegregation` in state `deleting`, and the next pass blocks it or, under an override, escrows it. Otherwise the transaction records on the job that Phase 4 has started **[design]**, and commits.
- **A hold set after Phase 4 starts.** The hold-set handler reads that mark under the lock and refuses the set with `403 TENANT_NOT_ACTIVE`, with `details.state` `deleting` and `details.phase` `delete_data` **[design]**. A clear is still accepted, because §12.8 accepts a clear on a tombstoned tenant to release escrow.
- **Retries.** A Phase 4 pass that re-runs after an action error does not re-read the holds, because the mark refuses every set since the first entry.

### LH-3 Escrow causes and release

Under decision 4, which settled open decision O3 as option (a):

- An escrow record carries its causes: `cause_session` and `cause_artifact` **[design]**, booleans written by the migrator for each hold that it enumerated for the resource. An artifact held by its own hold and by its session's hold carries both.
- `Releaser.ReleaseForSession` removes `cause_session` from the records of the session, and `ReleaseForArtifact` removes `cause_artifact` from the artifact's record. When a record has no cause left, the releaser releases it: it clears the object lock (LH-5), deletes the object, marks the record released, and emits `legal_hold.escrow_released`. A clear of a hold that caused no record changes nothing and reports `escrowReleased: 0`.
- The records of the audit-range and workspace-snapshot ledger types carry their own cause **[design]**, which their own clear removes.
- A migration adds the columns, and the records written before it get the cause their `SessionID` and `ArtifactURI` imply **[design]**: `cause_artifact` when `ArtifactURI` names an artifact that the job's `OverriddenHolds` lists as an artifact hold, and `cause_session` when `SessionID` names a session that it lists as a session hold. This is a data migration of Lenny's own rows rather than a compatibility mode.
- The release runs in the transaction that commits the clear, and the object deletion runs after the commit with a retry from the escrow-GC job for a record that is causeless and not yet released **[design]**, so a crash between the two leaves an object that the next pass deletes rather than a record that names a deleted object.

### LH-4 What the escrow of a held session contains

Under decision 3, which settled open decision O2 as option (b):

- The escrow of a held session includes the session's transcript: Phase 3.5 reads the session's transcript rows, seals them as one JSON envelope under the escrow KEK, as sub-step 3 does for audit-log rows, and writes them as the escrow object `legal-hold-escrow/{original_tenant_id}/session_transcript/{sessionId}` **[design]**, with its own escrow record and cause.
- The checkpoint rows of a held session are escrowed by [0131.S6](../0131-incremental-checkpoint/steps.md#steps) under IC-6 **Legal-hold escrow.**, which records the snapshot's row with the packs it references; 0131.S6 lists `F-12.8.51 (part)` in its `closes` for that half. Until 0131.S6 lands, the override escrows a held session's catalog artifacts and transcript, and §12.8 states that its checkpoint metadata is not escrowed. 0131.S6 removes that statement when it lands.
- The transcript is read before Phase 4 deletes it, so its escrow sits in Phase 3.5 with the artifacts, under the tenant hold lock.

### LH-5 The object lock on escrow objects

Under decisions 5 and 6, which settled open decisions O4 and O5 as options (a):

- §12.8 sub-step 3 states that the escrow bucket has object locking enabled, that the escrow writer sets a legal-hold lock on each escrow object as it writes it, and that the releaser clears the lock before it deletes the object. The `COMPLIANCE` retention and the `retain-until-hold-release` tag are removed from the text.
- Each backend that can serve the escrow store provides the lock in its own package: `miniostore` and `s3` through the S3 object-lock legal hold, `gcs` and `azureblob` through their providers' equivalent per-object holds, each confirmed against the provider's documentation before it is built ("Validation owed"). Each exposes `SetLegalHold(uri, on bool) error` and `CheckLockEnabled(ctx) error` **[design]** through an interface in `pkg/blobstore` that only the escrow store asserts.
- `blobescrow.NewStore` asserts that interface once and calls `CheckLockEnabled`; when either fails, the gateway refuses to start with an error naming the escrow bucket. The in-memory and filesystem stores do not provide it, so a deployment that configures an escrow bucket on them does not start. With no escrow bucket, the override fails closed as today.
- On a lock-enabled bucket an object is versioned, so the releaser deletes the object's version rather than writing a delete marker **[design]**; the step confirms the call that removes the data on each provider.
- The chart's MinIO bucket Job creates the escrow bucket with locking enabled. A cloud deployment provisions its escrow bucket with locking enabled itself, which preflight checks.
- The security-hold copies of [`0128-forensics-evidence-preservation`](../0128-forensics-evidence-preservation/change.md) FE-3 under `security-hold/{tenant}/{case}/` are written through the same writer and carry the same lock, under decision 31 of 0128 (the owner's answer of 2026-11-30, "0128 O14: (a)"). FE-3 keeps its own records, and its release paths clear the lock through the same interface before they delete a copy, so `Releaser` still has no path to a security-hold copy. The evidence batches that the escrow operation of `EvidenceStore` in [`0127-egress-and-git`](../0127-egress-and-git/change.md) ("Evidence streams", **Erasure and holds.**) moves into escrow at tenant teardown are written through the same writer and carry the same lock, and `EvidenceStore` clears it through the same interface before it deletes an escrowed batch (HOLD-I1, built by 0127.S10). The interface that only the escrow store asserts is the one every writer uses.

### LH-6 One escrow store

Under decision 1, the owner's decision of 2026-11-30 that a deployment runs in one region, the escrow is one store in the deployment's region **[design]**:

- §12.8 sub-step 2 resolves no region. Phase 3.5 re-encrypts held material under the deployment's escrow KEK `platform:legal_hold_escrow` and writes to the escrow store configured by `storage.legalHoldEscrow.{endpoint, bucket, kmsKeyId, escrowKekId}`, which replaces `storage.legalHoldEscrowDefault` and every `storage.regions.<region>.legalHoldEscrow` entry. The gateway's `--legal-hold-escrow-bucket` and `--legal-hold-escrow-endpoint` take their values from it.
- When the escrow store is not configured, its endpoint cannot be reached, or its KEK cannot be resolved, Phase 3.5 aborts fail-closed with `422 LEGAL_HOLD_ESCROW_UNRESOLVABLE` (`PERMANENT`), which replaces `LEGAL_HOLD_ESCROW_REGION_UNRESOLVABLE`, with `details.failure_mode` (`not_configured`, `endpoint_unreachable`, or `kek_unreachable`). The tenant stays in Phase 3.5 as today. The counter `lenny_legal_hold_escrow_unresolvable_total{failure_mode}` and the alert `LegalHoldEscrowUnresolvable` replace `lenny_legal_hold_escrow_region_unresolvable_total` and `LegalHoldEscrowResidencyViolation`, and the abort emits no `DataResidencyViolationAttempt`.
- The audit event `legal_hold.escrow_region_resolved` is removed, and `legal_hold.escrowed` and the escrow record lose their region: a migration drops `escrow_region` from `legal_hold_escrow_records`, and `escrow_kek_id` carries `platform:legal_hold_escrow`. The escrow ledger rows and the `legal_hold.*` events are written to the platform Postgres, because the region routing of CMP-058 is retired by 0194.S3 of [`0194-single-region-deployments`](../0194-single-region-deployments/change.md).
- The preflight row "Legal-hold escrow per-region coverage" of §17.6 becomes "Legal-hold escrow coverage", which checks the one store when `features.compliance` is true. The location check of the escrow bucket against the deployment region is SR-4 of [`0194-single-region-deployments`](../0194-single-region-deployments/change.md).
- The chart replaces the commented `storage.regions` example with `storage.legalHoldEscrow`, and the MinIO bucket Job of LH-5 creates that one bucket.

## Worked example

A tenant `acme` has session `s1` under a session hold and artifact `a7` of session `s2` under its own hold. A platform admin force-deletes `acme` with an override. Phase 3.5 escrows `s1`'s artifacts and transcript with `cause_session`, and `a7` with `cause_artifact`, each object locked. Before Phase 4, an e-discovery request sets a hold on session `s3`; it takes the tenant hold lock in shared mode and commits. Phase 4's entry finds `s3` new, and the job returns to Phase 3.5, which escrows `s3`. Phase 4 then marks its start, and a later hold on `s4` is refused with `403 TENANT_NOT_ACTIVE`. Months later, a `hold: false` on `s2` releases nothing, because no record of `s2` has `cause_session`; a `hold: false` on artifact `a7` clears its lock and deletes it.

## Limits, and alternatives rejected

- **A credential with lock rights can still delete.** The releaser needs the right to clear a lock, so the escrow store's own credential can clear it and delete. The lock refuses deletion by a principal without that right and by a release that has no cause left to clear. A deployer who needs more separates the clear right into a role that only the releaser path uses.
- **Checkpoint metadata before 0131.S6.** Under decision 3, the override does not escrow a held session's checkpoint metadata until 0131.S6 lands.
- **A hold refused during Phase 4.** Under decision 2, a hold requested after Phase 4 starts is refused rather than honoured, because some of the tenant's data may already be deleted. The refusal tells the requester.
- **Rejected: a `COMPLIANCE` retention period.** It cannot be released when the hold clears, so the escrow would outlive the hold by up to the retention period (O4 (c), not taken under decision 5).
- **Rejected: an escrow on a backend with no lock.** It would leave the immutability of §12.8 unmet with no signal (O5 (b), not taken under decision 6).

## Specification and non-specification changes

### Specification

The build steps edit these statements; this records step edits no `spec/` file.

| Section | Statement | Step |
| :-- | :-- | :-- |
| §12.8 **`--acknowledge-hold-override` admin action (tenant scope).** | `400 VALIDATION_ERROR` in place of `400 INVALID_REQUEST`. | 0186.S1 |
| §12.8 **Legal hold interaction during deletion** and the Phase 3.5 and Phase 4 rows of **Tenant deletion lifecycle.** | The tenant hold lock, the Phase 4 entry check and the return to Phase 3.5, and the refusal of a hold set after Phase 4 starts. | 0186.S1 |
| [§15.1 REST API](../../spec/15_external-api-surface.md#151-rest-api) **Error code catalog** | `TENANT_NOT_ACTIVE` names the refused hold set, with `details.phase`. | 0186.S1 |
| §12.8 sub-steps 3 and 4 and **Legal hold.** | Escrow causes, the release of a record whose last cause is cleared, and the `escrowReleased` count of a clear. | 0186.S2 |
| §12.8 sub-step 3 | The transcript of a held session in the escrow, and the statement that the override does not escrow a held session's checkpoint metadata until 0131.S6 lands, which 0131.S6 removes (decision 3). | 0186.S3 |
| §12.8 sub-step 3, [§17.9.4](../../spec/17_deployment-topology.md#1794-cloud-object-storage-lifecycle-requirements), and [§17.6](../../spec/17_deployment-topology.md#176-packaging-and-installation) preflight | The object lock, the lock-enabled escrow bucket, the startup refusal, and the preflight check. | 0186.S4 |
| §12.8 **`--acknowledge-hold-override` admin action (tenant scope).** and sub-steps 2 to 4; §11.7's list of residency gates (its escrow entry); §15.1 `LEGAL_HOLD_ESCROW_REGION_UNRESOLVABLE` and the force-delete route's text; §16.1, §16.5, §16.7, and §16.8 (`lenny_legal_hold_escrow_region_unresolvable_total`, `LegalHoldEscrowResidencyViolation`, `legal_hold.escrow_region_resolved`, and the `legal_hold.escrowed` fields); §17.6 "Legal-hold escrow per-region coverage"; §24.10 `lenny-ctl admin tenants force-delete`; §25.11 **Error Codes** and **Audit Events**, and §25's force-delete action tool | One escrow store, `storage.legalHoldEscrow`, the KEK `platform:legal_hold_escrow`, `LEGAL_HOLD_ESCROW_UNRESOLVABLE`, the counter and alert that replace the region ones, the removed event and column, and the preflight row for one store (LH-6). | 0186.S5 |

The build steps search `spec/` for `INVALID_REQUEST`, `COMPLIANCE`, `retain-until-hold-release`, `object-lock`, `escrow_released`, `advisory lock`, `legalHoldEscrow`, `legal_hold_escrow`, and `escrow_region`, and edits every statement that the decided design contradicts.

### Non-specification changes

- `pkg/gateway/api/admin`: `forcedelete.go` and its test (LH-1); `legalhold.go`, the shared lock and the Phase 4 refusal in the hold-set handlers, and the release by cause (LH-2 and LH-3).
- `pkg/controller/tenantdeletion`: the exclusive lock in Phase 3.5 and the Phase 4 entry check (LH-2).
- `pkg/legalholdescrow` and `pkg/legalholdescrow/pgstore`: the causes on `Record`, the release by cause, the transcript escrow input (LH-3 and LH-4); `blobescrow`: the lock on write and its clear on release (LH-5).
- `migrations/`: the cause columns and their data migration, and the Phase 4 start mark on the tenant-delete job row.
- `cmd/lenny-gateway`: `heldArtifactFromRecord` and the escrow input for transcripts, and the startup check of the escrow store.
- `pkg/blobstore` and `pkg/blobstore/{miniostore,s3,gcs,azureblob}`: the lock interface and each backend's implementation (LH-5).
- `charts/lenny`: the escrow bucket in `minio-bucket-lifecycle-job.yaml` with locking enabled, and the preflight check (LH-5); `storage.legalHoldEscrow` in place of the `storage.regions` example, and the alert (LH-6).
- LH-6: `pkg/legalholdescrow` (`Config` with one store, `Resolve`, `ErrRegionUnresolvable`, `RegionResolved`, and `Record.EscrowRegion` removed), `pkg/legalholdescrow/pgstore`, `cmd/lenny-gateway/legalholdescrow.go` and its flags, `pkg/controller/tenantdeletion` (`ErrEscrowRegionUnresolvable` replaced by an error for `LEGAL_HOLD_ESCROW_UNRESOLVABLE`), `pkg/api/errorclassify`, `pkg/audit/ocsf`, `pkg/alerting/rules`, `pkg/gateway/replica/gatewaymetrics`, `pkg/preflight/install_prereqs.go`, and a migration that drops `escrow_region`.

## Documentation

| Page | Reader | What changes |
| :-- | :-- | :-- |
| `docs/runbooks/legal-hold-override.md` | Operator | The `VALIDATION_ERROR` answer, the return to Phase 3.5 when a hold appears, the refusal of a hold after Phase 4 starts, what the escrow holds (transcripts, and checkpoint metadata only after 0131.S6), and the release by cause. |
| `docs/operator-guide/security.md` and `docs/operator-guide/multi-tenancy.md` | Operator | The escrow bucket's lock requirement for each backend, the startup refusal, the credential that can clear a lock, and the preflight check. |
| `docs/operator-guide/configuration.md` | Operator | `storage.legalHoldEscrow` with its fields, in place of `storage.regions.<region>.legalHoldEscrow`, and the lock-enabled bucket that the chart creates for MinIO. |
| `docs/reference/error-catalog.md` and `docs/api/rest.md` | Client and operator | `TENANT_NOT_ACTIVE` on a hold set, and `VALIDATION_ERROR` on the override. |
| `docs/runbooks/legal-hold-escrow-residency-violation.md` | Operator | Renamed `docs/runbooks/legal-hold-escrow-unresolvable.md` for `LegalHoldEscrowUnresolvable` (LH-6): the unconfigured or unreachable store and KEK with their `failure_mode`, and the startup refusal for an escrow bucket without locking (LH-5). |
| `docs/reference/metrics.md`, `docs/reference/error-catalog.md`, `docs/reference/cloudevents-catalog.md`, and `docs/runbooks/legal-hold-override.md` | Operator | The counter, the code, and the alert that replace the region ones, and the removed `legal_hold.escrow_region_resolved` (LH-6). |

## Tests

The change writes a terminal state (an escrow record's release) and moves the tenant deletion job between phases, so its tests follow "Releases and terminal transitions" in `.claude/rules/test-coverage.md`: a table of every path that reaches a release or a phase change, a fault injected at each step, randomized interleavings under `-race`, cases with two gateway replicas, and a check after each case that no escrow object is left without a record that names it and no record names a deleted object while it has a cause.

| Tier | Test | Verifies |
| :-- | :-- | :-- |
| `unit` | The override without a justification answers `400 VALIDATION_ERROR` naming the field. | LH-1 |
| `unit` | The Phase 4 entry table: no new hold, a new session hold, a new artifact hold, a hold cleared since Phase 3.5, and each with and without an override; the return to Phase 3.5 and the start mark. | LH-2 |
| `unit` | A session hold set and an artifact hold set after the Phase 4 start mark answer `403 TENANT_NOT_ACTIVE` with `details.state` `deleting` and `details.phase` `delete_data`, and set no flag; a clear after the mark is accepted. | LH-2 |
| `unit` | The release table: a session clear, an artifact clear, a clear of a hold that caused nothing, a record with both causes cleared in each order, a repeated clear, and a fault after the commit and before the deletion. | LH-3 |
| `unit` | The transcript envelope seals and opens under the escrow KEK, and an empty transcript writes an empty envelope. | LH-4 |
| `unit` | `blobescrow.NewStore` refuses an escrow store whose backend does not provide the lock interface (the in-memory and filesystem stores) and one whose `CheckLockEnabled` fails, with an error naming the escrow bucket; with no escrow bucket configured, the gateway starts and the override fails closed. The preflight check of the escrow bucket reports the same two failures. | LH-5 |
| `component` | Each backend's lock against its container (MinIO, and the GCS and Azure emulators where they implement the hold): a delete is refused while the lock is set and succeeds after it is cleared; `CheckLockEnabled` fails on a bucket without locking. | LH-5 |
| `integration` | A forced deletion on the compose stack with held sessions and artifacts: the escrow holds the transcripts and the artifacts, each object locked, and Phase 4 leaves them. | LH-3, LH-4, LH-5 |
| `load_local` | A hold set racing the Phase 4 entry across two gateway replicas and the controller, under `-race`: every hold set before the mark is escrowed or blocks the job, and every set after it is refused. | LH-2 |
| `chaos` | The controller killed between the Phase 4 entry and the first eraser, and the gateway killed between a clear's commit and the object deletion. | LH-2, LH-3 |
| `security` | A `tenant-admin` cannot override; a clear on a session that was never held releases nothing; the escrow store's credential without lock rights cannot delete a locked object. | LH-3, LH-5 |
| `e2e_kind` | The chart creates a lock-enabled escrow bucket on MinIO, and the gateway refuses to start against an escrow bucket without locking. | LH-5 |
| `unit` | Phase 3.5 with the escrow store unconfigured, its endpoint unreachable, and its KEK unreachable: `LEGAL_HOLD_ESCROW_UNRESOLVABLE` with each `failure_mode`, the counter, and the job paused in Phase 3.5; a tenant with `dataResidencyRegion` escrows to the one store. | LH-6 |
| `component` | The migration drops `escrow_region` and keeps every record readable. | LH-6 |
| `docs` | The runbooks name the codes and the startup error that the code emits. | Documentation |

No model under `tests/formal/` covers the legal hold or the escrow, so "Formal models first" in `.claude/rules/working-practices.md` does not bind this change. The `auditchain` model covers the redaction receipts of §12.8, which this change does not edit.
