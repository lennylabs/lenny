# Single-region deployments

Status: `Draft`, revision 2, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

The specification describes a deployment that serves several regions at once. [§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) **Data residency** routes each residency tenant's Postgres, object-store, and Redis writes to per-region endpoints through a `StorageRouter` and a `storage.regions` map, restricts pod allocation to pools whose `region` label matches, and refuses a session when its region has no pool or store. **KMS key residency** adds a KMS endpoint per region, **Backup pipeline residency** adds a backup pipeline per region, [§11.7](../../spec/11_policy-and-controls.md#117-audit-logging) **Platform-tenant audit event residency** (CMP-058) writes platform-tenant audit events to a platform Postgres per region, and [§25.11](../../spec/25_agent-operability.md#2511-backup-and-restore-api) replicates the artifact store per region. A residency webhook, error codes, metrics, alerts, and preflight checks serve each of these paths.

The owner decided on 2026-11-30 that a Lenny deployment lives in one region, in the words recorded as decision 1 in `decisions.md`: "I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows." The research behind it is recorded in [`0136-placement`](../0136-placement/change.md#pm-7-deployment-region-on-nodes-and-pods) under **Residency across regions (D24).**: a Kubernetes control plane and its etcd sit in one region, and everything stored through the Kubernetes API stays there.

The per-region machinery therefore has no deployment to serve, and nothing in the tree or the specification states the region a deployment runs in or checks that its tenants, nodes, and stores are there. The principle is stated in `.claude/rules/design-principles.md` ("One region per deployment").

## Scope

The change covers what no other change of the v1 program owns:

- The deployment region setting and the check of a tenant's and an environment's `dataResidencyRegion` against it.
- The retirement of per-region storage routing (`storage.regions` with its Postgres, object-store, Redis, and KMS endpoints, and the `StorageRouter` region path), the residency admission webhook, the session-time region checks, the multi-region reference architecture, and the multi-region consistency model.
- The retirement of the per-region platform Postgres for platform-tenant audit events (CMP-058).
- The retirement of the per-region backup pipeline and the per-region artifact-store replication, and the region check of their targets.
- The preflight checks that confirm the region of the object store, Postgres, Redis, and KMS where the provider's API reports it.
- The statements on availability zones and on moving a tenant to another region.

It leaves out:

- Pool regions, the region node affinity, and the node region checks, which [`0136-placement`](../0136-placement/change.md#pm-7-deployment-region-on-nodes-and-pods) PM-7 carries.
- The legal-hold escrow's region resolution, its error code, metric, alert, audit event, and record column, which [`0186-legal-hold-and-escrow`](../0186-legal-hold-and-escrow/change.md) LH-6 carries.
- The security-hold escrow copy and its region error, which [`0128-forensics-evidence-preservation`](../0128-forensics-evidence-preservation/change.md) FE-3 carries.
- The tenant key's endpoint and the universal region match of inventory row I34, which [`0150-tenant-security-settings`](../0150-tenant-security-settings/change.md) carries.
- The region field on the git mirror's stores, which [`0127-egress-and-git`](../0127-egress-and-git/change.md) carries.
- The region of a provider that a runtime or a tenant reaches through Lenny, such as an LLM provider's region in a credential pool or a tenant's AWS STS region in [`0143-service-account-credentials`](../0143-service-account-credentials/change.md). These name the provider's region and route nothing inside Lenny.
- Sharding inside a region through the §12.6 `StoreRouter`, which concerns shards rather than regions.

## Terms

| Term | Meaning |
| :-- | :-- |
| Deployment | One installation of Lenny's chart: one Kubernetes cluster with its control plane, nodes, Postgres, Redis, object store, and KMS keys. |
| Deployment region | **[design]** The region the deployment runs in, named by the Helm value `platform.region` and passed to the gateway, `lenny-ops`, and the preflight Job as `--deployment-region` (`LENNY_DEPLOYMENT_REGION`). The value is the provider's region identifier, such as `eu-west-1`, and Lenny compares it as an exact string. |
| `dataResidencyRegion` | The optional tenant and environment field of §12.8 that names the region a tenant's data must stay in. Under this change it is a requirement that the deployment region equals it. |
| Residency check | **[design]** The refusal of a tenant or environment write whose `dataResidencyRegion` differs from the deployment region ("SR-2"). |
| Location check | **[design]** A preflight check that reads the region of a store or a key from the provider's API and compares it with the deployment region ("SR-4"). |
| Availability zone | An isolated location inside a region, such as `eu-west-1a`. How a deployment uses the zones of its region, one or several, is the deployer's choice (decision 6). |
| Disaster-recovery copy | A copy of a deployment's data that the operator configures to leave the deployment's own store: the backup archives of §25.11 and the artifact-store replication target. |
| CMP-058 | The §11.7 rule **Platform-tenant audit event residency**, which writes a platform-tenant audit event that names a target tenant to that tenant's regional platform Postgres. |

## High-level design

A deployment names its region in one Helm value. Lenny routes nothing by region: every tenant's data goes to the deployment's one Postgres, Redis, object store, and KMS, and platform-tenant audit events go to the one platform Postgres. A tenant or an environment may still declare a `dataResidencyRegion`, and the admin API refuses the write when it differs from the deployment region, so a tenant that needs another region is created on the deployment of that region. Preflight confirms that the stores and keys the deployment uses are in its region wherever the provider's API reports a location, and [0136](../0136-placement/change.md#pm-7-deployment-region-on-nodes-and-pods) confirms the same of the nodes. Backups and the artifact-store replication write to targets the operator configures, and Lenny checks the region of those targets against the deployment region when a tenant has declared a residency requirement. How a deployment uses the availability zones of its region, one zone or several, is the deployer's choice, and Lenny adds no zone setting and no per-tenant zone routing. Moving a tenant to another region means exporting its data from one deployment and importing it into another, which Lenny does not do.

## Requirements

None by identifier. §11.7, §12.8, §17, and §25.11 are numbered sections, and the page that will hold these requirements, `RESID` (`spec/capabilities/security-and-compliance/data-residency.md`), is a placeholder.

## Current state

On `main` at `d6fd1294d`:

**Specification.**

- §12.8 **Data residency** states pod pool routing by a pool `region` label (item 1), storage routing through the `StorageRouter` and `storage.regions.<region>.{postgresEndpoint, minioEndpoint, redisEndpoint}` with `REGION_CONSTRAINT_UNRESOLVABLE` (item 2), and a session-creation check with `REGION_UNAVAILABLE` (item 3). **Data residency admission control** states the `lenny-data-residency-validator` webhook, which rejects a region not declared in `storage.regions`, and the alert `DataResidencyWebhookUnavailable`. **Data residency audit events** lists the `DataResidencyViolationAttempt` cases. **KMS key residency** states `storage.regions.<region>.kmsEndpoint` and `KMS_REGION_UNRESOLVABLE`. **Backup pipeline residency** states `backups.regions.<region>.*`, one `pg_dump` per region, `BackupRegionUnresolvable`, restore region symmetry, and the artifact-store runtime residency preflight. **Multi-region reference architecture** and **Multi-region consistency model** describe one control plane per region behind a global load balancer with a global tenant catalog, and per-region billing sequences and quotas. **Lifecycle fence and drain** names a `StorageRouter` that places a residency tenant's rows on a region-local instance.
- §11.7 **Platform-tenant audit event residency** (CMP-058) routes platform-tenant events that carry `target_tenant_id` to `StoreRouter.PlatformPostgres(region)` and fails closed with `PLATFORM_AUDIT_REGION_UNRESOLVABLE`.
- §15.1 **Error code catalog** defines `REGION_CONSTRAINT_VIOLATED`, `REGION_CONSTRAINT_UNRESOLVABLE`, `REGION_UNAVAILABLE`, `KMS_REGION_UNRESOLVABLE`, and `PLATFORM_AUDIT_REGION_UNRESOLVABLE`, and §15.2.1 lists `REGION_CONSTRAINT_UNRESOLVABLE` in the session-creation rejection family.
- §16.1, §16.5, §16.7, and §16.8 define `lenny_data_residency_violation_total` with the operations `write`, `backup`, `artifact_replication`, `legal_hold_escrow`, and `platform_audit_write`, `lenny_platform_audit_region_unresolvable_total`, the replication metrics labelled by `region`, the alerts `DataResidencyViolationAttempt`, `DataResidencyWebhookUnavailable`, `ArtifactReplicationResidencyViolation`, and `PlatformAuditResidencyViolation`, the residency routing of the impersonation and forgery events, and `artifact.cross_region_replication_verified` with `source_region`.
- §17.2 lists the `lenny-data-residency-validator` webhook. §17.6 **Checks performed** has the rows "StorageRouter region coverage" and "Legal-hold escrow per-region coverage".
- §25.11 states `backups.regions`, the per-region `pg_dump` dispatch, `minio.regions.<region>.artifactBackup.target`, the routes `POST /v1/admin/artifact-replication/{region}/resume` and `GET /v1/admin/artifact-replication/{region}/status`, `BACKUP_REGION_UNRESOLVABLE`, `ARTIFACT_REPLICATION_REGION_UNRESOLVABLE`, and, under **Storage Routing**, `PlatformPostgres(region)`.
- §12.9's control table gives T4 "cross-region transfer prohibited", which [0150](../0150-tenant-security-settings/change.md) folds into `dataResidencyRegion` (its I34).
- No statement names the region a deployment runs in.

**Tree.**

- No setting names the deployment region. `tenantstore.Tenant.DataResidencyRegion` (`pkg/tenancy/tenantstore/tenantstore.go`) is stored as written, and the tenant handlers in `pkg/gateway/api/admin/tenants.go` accept any value. Environments carry no region in the tree.
- The session paths carry no region check: `REGION_CONSTRAINT_VIOLATED`, `REGION_CONSTRAINT_UNRESOLVABLE`, `REGION_UNAVAILABLE`, and `KMS_REGION_UNRESOLVABLE` appear in `pkg/api/errorclassify/errorclassify.go`, and only the residency validator raises the first two (F-12.8.47).
- `pkg/admission/data_residency_validator/validator.go` and `pkg/admission/webhook/data_residency_validator.go` implement the webhook, `cmd/lenny-webhook/main.go` loads `storageRegions`, and the chart renders `charts/lenny/templates/admission-policies/data-residency-validator-webhook.yaml` with its tests.
- `storerouter.SingleShardRouter.PlatformPostgresForRegion`, `Config.PlatformRegions`, and `ErrPlatformRegionUnresolvable` (`pkg/storerouter/storerouter.go`) resolve a platform Postgres per region. `pkg/audit/auditstore/residency.go` (`PlatformRegionRouter`, `ResidencyLookup`) gates platform-tenant writes on them, and `cmd/lenny-gateway/audit_residency.go` (`tenantResidencyLookup`) and `cmd/lenny-gateway/auditpipeline.go` wire the gate. `pkg/gateway/api/admin/impersonation.go` returns `PLATFORM_AUDIT_REGION_UNRESOLVABLE`.
- `pkg/ops/backup/region.go` (`RegionBackupConfig`, `regionsInOrder`, `shardsInRegion`) and `pkg/ops/backup/orchestrator.go` run one dump per region from `backups.regions` and `backups.shardRegions` (`charts/lenny/values.yaml`, `cmd/lenny-ops/flags.go`, `cmd/lenny-ops/deps.go`), and abort with `BACKUP_REGION_UNRESOLVABLE`.
- `pkg/blobstore/replication/replication.go` validates per-region entries (`Config.Validate`, `minio.regions.<region>.artifactBackup`) and probes the destination's `lenny.dev/jurisdiction-region` tag (`jurisdictionTagKey`). `pkg/blobstore/replication/controller.go` suspends a region on a mismatch, `pkg/gateway/api/admin/artifact_replication.go` serves the `{region}` routes, and `cmd/lenny-gateway/flags.go` (`--artifact-replication-config`) and `cmd/lenny-gateway/replication_wiring.go` take the per-region list. `tests/e2e_cloud/artifact_replication_residency_test.go` covers it on a cloud bucket.
- `pkg/preflight/install_prereqs.go` (`StorageRouterRegion`) audits the declared regions.
- The open findings F-12.8.47 and F-12.8.62 record that the session, tenant, user, and issued-token stores are not routed by region, and F-12.8.52 that the escrow has no client per region. Under decision 1 each is obsolete and is filed in `issues/closed/RESID/`.

## Detailed design

### SR-1 The deployment region

- The Helm value `platform.region`, a string with the default `""` **[design]**, names the deployment region. The chart passes it to the gateway, `lenny-ops`, and the preflight Job as `--deployment-region` and `LENNY_DEPLOYMENT_REGION`.
- An empty value states that the deployment declares no region: the residency check refuses every non-empty `dataResidencyRegion`, and the location checks and the node checks of 0136 PM-7 report that no region is set.
- `GET /v1/admin/platform/version` and the posture of [`0142-security-oversight`](../0142-security-oversight/change.md) SO-2 report the deployment region **[design]**, so a tenant's security team can read where it is served.
- A change of `platform.region` on an upgrade is refused by preflight while any tenant or environment declares a `dataResidencyRegion` that differs from the new value ("SR-2").

### SR-2 The residency check

- `POST /v1/admin/tenants`, `PUT /v1/admin/tenants/{id}`, and the environment writes refuse a `dataResidencyRegion` that differs from the deployment region with `403 REGION_CONSTRAINT_VIOLATED`, `details.requiredRegion` (the requested value) and `details.deploymentRegion` **[design]**, and emit `DataResidencyViolationAttempt` with `operation: "tenant_write"`. An empty `dataResidencyRegion` declares no requirement.
- **Inheritance** of §12.8 stays: a session inherits the environment's value, which inherits the tenant's, and an environment may only repeat or inherit its tenant's value.
- No session, delegation, derive, or store write checks a region, because every pool, store, and key of the deployment is in the deployment region. `REGION_CONSTRAINT_UNRESOLVABLE`, `REGION_UNAVAILABLE`, and the audit event `DataResidencyRegionUnavailable` are retired.
- The tenant tombstone keeps `dataResidencyRegion`, as §12.8 and 0150 state.

### SR-3 Retirement of per-region routing

- §12.8 **Data residency** items 1 to 3 are replaced by SR-1 and SR-2. The pool `region` label leaves (0136 PM-7). `storage.regions` and its Postgres, object-store, Redis, and KMS endpoints leave, with the `StorageRouter` region routing; the §12.6 `StoreRouter` keeps its shard routing within the deployment.
- **Data residency admission control** is removed with the `lenny-data-residency-validator` webhook, its chart template and tests, its `cmd/lenny-webhook` configuration, and the alert `DataResidencyWebhookUnavailable` **[design]**. The admin API's residency check is the one enforcement point; no custom resource carries `dataResidencyRegion`.
- **KMS key residency** becomes: the deployment's KMS keys are in the deployment region, which the location check confirms ("SR-4"). `storage.regions.<region>.kmsEndpoint` and `KMS_REGION_UNRESOLVABLE` leave; 0150 states the tenant key's endpoint.
- **Multi-region reference architecture** and **Multi-region consistency model** are replaced by one paragraph: an operator who serves tenants in several regions runs one deployment per region, each with its own admin API, stores, billing sequences, and quotas; Lenny provides no entry point, catalog, or aggregation across deployments.
- CMP-058 is retired: a platform-tenant audit event that names a target tenant is written to the platform Postgres as every other platform-tenant event is. `PlatformPostgres(region)`, `PLATFORM_AUDIT_REGION_UNRESOLVABLE`, `lenny_platform_audit_region_unresolvable_total`, `PlatformAuditResidencyViolation`, and the `platform_audit_write` operation leave, with the residency paragraphs of the impersonation and forgery events in §16.7 and the **Storage Routing** rows of §25.11.
- `DataResidencyViolationAttempt` and `lenny_data_residency_violation_total` stay for the cases that remain: `tenant_write` ("SR-2") and `artifact_replication` and `backup` ("SR-5") **[design]**.

### SR-4 Location checks

- The preflight Job compares the deployment region with the region of each store and key that the deployment is configured to use: the object-store buckets (artifact store, backups, legal-hold escrow, and evidence), the Postgres endpoint, the Redis endpoints, and the KMS keys. Each provider's check reads the location from the provider's API, or from the endpoint name where the provider documents its format, in a package of its own under `pkg/preflight/location` **[design]**, as the provider-code rule of `.claude/rules/design-principles.md` allows.
- A check that reads a different region fails the install or upgrade with `CONFIG_INVALID` naming the resource, its region, and the deployment region. A store the provider cannot place, such as a self-hosted MinIO, Postgres, or Redis outside the cluster, is reported as a warning that names it as unverified. A store that runs inside the cluster is covered by the node checks of 0136 PM-7.
- The checks run when `platform.region` is set. With an empty value preflight reports one warning that no region is declared.
- The checks run at install and upgrade only; a store moved between upgrades is found at the next upgrade (see "Limits").

### SR-5 Backups and replication in one region

- **Backups.** The backup pipeline is the single-region form §25.11 states today: one `pg_dump` over `AllSessionShards()` and `PlatformPostgres()`, one bucket, and one KMS key. `backups.regions`, `backups.shardRegions`, the per-region dispatch, the `components` entry per region, `BACKUP_REGION_UNRESOLVABLE`, and the restore error `RESTORE_INCOMPATIBLE: region mismatch` leave. `backups.strategy: "aggregated"` loses its residency rejection.
- **Artifact-store replication.** `minio.regions.<region>.artifactBackup.target` leaves, and `minio.artifactBackup.target` is the one target. The routes become `POST /v1/admin/artifact-replication/resume` and `GET /v1/admin/artifact-replication/status` **[design]**, and the replication metrics lose their `region` label. `--artifact-replication-config` drops its `regions[]` list.
- **Target region.** The runtime residency preflight stays and compares the destination's `lenny.dev/jurisdiction-region` tag with the deployment region instead of a source region. Under decision 5 (O1 (a)), when any tenant or environment declares a `dataResidencyRegion`, a backup bucket or replication target in another region is refused unless the operator sets `backups.acknowledgeCrossRegionTransfer` or `minio.artifactBackup.target.acknowledgeCrossRegionTransfer` with a justification, which the startup of `lenny-ops` and the gateway records in the audit event `platform.cross_region_transfer_acknowledged` **[design]**, and the posture of [`0142-security-oversight`](../0142-security-oversight/change.md) SO-2 reports to each tenant with a residency requirement. Without such a tenant no check applies. `ARTIFACT_REPLICATION_REGION_UNRESOLVABLE`, `ArtifactReplicationResidencyViolation`, and `artifact.cross_region_replication_verified` stay, with `source_region` replaced by `deployment_region`. The check runs where Lenny's replication driver configures the replication; under decision 2 of [`0185-object-store-fixes`](../0185-object-store-fixes/decisions.md), which settled its O6 as (a) on 2026-11-30, a cloud provider's native replication is configured by the deployer, who verifies its destination's region, and the location check of "SR-4" covers the backup bucket.

### SR-6 Zones and tenant moves

- **Zones (decision 6).** The specification prescribes no zone topology. A deployment runs in one zone or in several, and the deployer chooses how its nodes, Postgres, Redis, and object store use the region's zones, for example one deployment per zone to reduce cross-zone traffic, or Kubernetes in one zone with Postgres and Redis replicated across zones. §17 states that a zone is not a region, that `dataResidencyRegion` names a region and never a zone, and that Lenny adds no per-tenant zone routing and no zone setting. Several deployments in one region, one per zone, are separate deployments as "SR-3" states for regions: each has its own admin API, stores, and tenants.
- **Zone statements in the specification (decision 6).** The statements that require a zone layout become descriptions of a layout the deployer may choose: §17.3 **Cross-zone requirements:** (the Postgres primary and sync replica in different zones, Sentinel nodes across zones) states what a multi-zone layout gives and costs beside a single-zone layout, and **Zone failure blast radius:** applies to a deployment that spans zones. The "multi-zone" of the §17.1 gateway row, the "across zones/nodes" of §10.4, the MinIO zone recommendation of §12.5, and the "multi-AZ HA" of §12.3 and §17.9.3 read as choices of the deployer, keeping the synchronous replication and automatic failover that §12.3 requires. The topology spread of §5.2 and of the component table of [`0136-placement`](../0136-placement/change.md) PM-8 spreads over the zones the nodes carry and is met by nodes in one zone, so it needs no edit.
- **Moving a tenant (decision 7).** §12.8 states that moving a tenant to another region is an export from one deployment and an import into the deployment of that region, which the operator performs outside Lenny, and Lenny adds no tool for it.

## Worked example

`alice@acme.com`, a `platform-admin`, runs two deployments, one with `platform.region: eu-west-1` and one with `platform.region: us-east-1`. Preflight on the first reads the artifact bucket's location as `eu-west-1`, the RDS endpoint's region as `eu-west-1`, and the KMS key's region as `eu-west-1`, and passes. She creates tenant `globex` with `dataResidencyRegion: eu-west-1` on the first deployment, which accepts it. A mistaken attempt to create `initech` with `dataResidencyRegion: eu-west-1` on the second deployment answers `403 REGION_CONSTRAINT_VIOLATED` with `details.deploymentRegion: us-east-1`. The first deployment's replication target carries the tag `lenny.dev/jurisdiction-region: eu-central-1`; under decision 5 replication stays suspended until she sets the acknowledgement with a justification or moves the target into `eu-west-1`.

## Limits, and alternatives rejected

- **Location checks run at install and upgrade.** A store re-pointed to another region between upgrades is found at the next preflight run. The region of a self-hosted store outside the cluster is not verified.
- **Labels and provider metadata are trusted.** The checks compare the region the provider or the node label reports; they do not measure where the bytes are.
- **One region per deployment.** A tenant that needs two regions has two tenants on two deployments, with no shared identity, quota, or billing sequence across them.
- **A cross-region disaster-recovery copy** of a deployment with a residency tenant needs the acknowledgement of decision 5, which every residency tenant sees in its posture.
- **Zones.** Lenny neither checks nor enforces a zone layout. A deployment in one zone loses service when that zone fails, and a deployment across zones pays for cross-zone traffic; the documentation states both (decision 6).
- **Rejected: per-region storage routing in one deployment** (0136 O10 (a)). The Kubernetes control plane and everything stored through its API stay in one region, so a second region's stores do not make a residency claim for the session.
- **Rejected: a cluster that spans regions.** It gives compute locality only and loses changes to a partitioned region's nodes, as 0136 PM-7 **Residency across regions (D24).** records.

## Specification and non-specification changes

### Specification

The build steps edit these statements; this records step edits no `spec/` file.

| Section | Statement | Step |
| :-- | :-- | :-- |
| §12.8 **Data residency.**, **Inheritance:** | Items 1 to 3 replaced by the deployment region and the residency check; the inheritance kept. | 0194.S1 |
| §17 (deployment topology, Helm values) and §17.6 | `platform.region` with its default, its flag, and the preflight refusal of a change while tenants declare another region. | 0194.S1 |
| §15.1 **Error code catalog** | `REGION_CONSTRAINT_VIOLATED` describes the tenant and environment write with `details.deploymentRegion`; `REGION_CONSTRAINT_UNRESOLVABLE` and `REGION_UNAVAILABLE` removed. §15.2.1 drops `REGION_CONSTRAINT_UNRESOLVABLE` from the session-creation family. | 0194.S1 |
| §12.8 **Data residency audit events.**, §11.8 incident table, §16.1, §16.5 | `DataResidencyViolationAttempt` and `lenny_data_residency_violation_total` with the operations `tenant_write`, `backup`, and `artifact_replication`; `DataResidencyRegionUnavailable` removed. | 0194.S1 |
| §12.8 **Data residency admission control.**, **KMS key residency.**, **Multi-region reference architecture.**, **Multi-region consistency model.**, **Lifecycle fence and drain** | Removed or replaced as "SR-3" states; the fence paragraph drops the region-local `StorageRouter`. | 0194.S2 |
| §17.2 item `lenny-data-residency-validator`; §17.6 row "StorageRouter region coverage"; §16.5 `DataResidencyWebhookUnavailable` | Removed. | 0194.S2 |
| §15.1 `KMS_REGION_UNRESOLVABLE` | Removed. | 0194.S2 |
| §12.9 control table, "Data residency" row and **Interaction with existing controls.** | T4's "cross-region transfer prohibited" reads as the residency check of every tenant, which 0150 writes with its class renames; this step removes the routing wording. | 0194.S2 |
| §11.7 **Platform-tenant audit event residency** and the list of fail-closed residency gates that follows it | Removed with a successor pointer to the platform Postgres rule. | 0194.S3 |
| §15.1 and §25.11 **Error Codes** `PLATFORM_AUDIT_REGION_UNRESOLVABLE`; §15.1 impersonation routes' error lists | Removed. | 0194.S3 |
| §16.1 `lenny_platform_audit_region_unresolvable_total`, §16.5 `PlatformAuditResidencyViolation`, §16.7 residency paragraphs of the forgery and impersonation events, §16.8 list | Removed. | 0194.S3 |
| §25.11 **Storage Routing** | The `PlatformPostgres(region)` row and paragraph removed; the backup row names `PlatformPostgres()` only. | 0194.S3 |
| §12.8 **Backup pipeline residency.** items 1 to 5 | Replaced by "SR-5": one pipeline, the target region check, and the rule of decision 5. | 0194.S4 |
| §25.11 `lenny-ops` Helm values, **Backup Job NetworkPolicy** (its per-region endpoints), **Job Pod Specification** per-region dispatch, **ArtifactStore Backup** per-region targets, **Runtime residency preflight**, **Cross-region replication audit**, **Endpoints**, and **Error Codes** `BACKUP_REGION_UNRESOLVABLE` and `ARTIFACT_REPLICATION_REGION_UNRESOLVABLE`, and **Audit Events** (the `backup` and `artifact_replication` cases of `DataResidencyViolationAttempt`) | As "SR-5" states, with the routes without `{region}` and the acknowledgement settings of decision 5. | 0194.S4 |
| §16.1, §16.5, §16.7, §16.8 replication metrics, alerts, and `artifact.cross_region_replication_verified` | The `region` label removed and `source_region` replaced by `deployment_region`. | 0194.S4 |
| §17.6 **Checks performed** | The location checks of "SR-4". | 0194.S5 |
| §17 (deployment topology) and §12.8 **Data residency.** | That a zone is not a region, that `dataResidencyRegion` names a region and never a zone, and that Lenny adds no zone setting and no per-tenant zone routing (decision 6); that moving a tenant to another region is an export and an import outside Lenny (decision 7). | 0194.S6 |
| §17.3 **Cross-zone requirements:** and **Zone failure blast radius:** | The requirements become a description of a multi-zone layout, with its availability and its cross-zone traffic cost, beside a single-zone layout and one deployment per zone; the blast radius applies to a deployment that spans zones (decision 6). | 0194.S6 |
| §17.1 gateway row ("multi-zone"), §10.4 ("Multiple replicas across zones/nodes"), §12.5 **HA topology requirements:** (MinIO "across availability zones", "For multi-zone deployments"), §12.3 **Minimum topology:** and its table ("multi-AZ HA"), and §17.9.3's Postgres row ("multi-AZ HA") | Each zone statement reads as the deployer's choice; the synchronous replication and automatic failover of §12.3 stay. Where [0136.S2](../0136-placement/steps.md#steps) has replaced the §17.1 row by its successor pointer, the edit goes to the component table instead. | 0194.S6 |
| §12.5 `gc.tombstoneRetentionSeconds` sentence | "multi-region DR drills" reads "disaster-recovery drills". | 0194.S4 |
| `spec/capabilities/security-and-compliance/data-residency.md` (`RESID`) summary, its row in `spec/capabilities/security-and-compliance/index.md`, and the code registry row in `spec/conventions.md` | "the multi-region consistency model" becomes "the deployment region and its checks". | 0194.S1 |

Each step searches `spec/` for `storage.regions`, `backups.regions`, `minio.regions`, `StorageRouter`, `PlatformPostgres(region)`, `REGION_`, `per-region`, `region-scoped`, `regional platform`, and `multi-region`, and edits every statement its part of the design contradicts. The statements that other changes own are listed in their "Specification changes" sections: 0136 for the pool region, 0186 for the legal-hold escrow (§12.8 sub-steps 2 to 4, §15.1, §16, §17.6, §24.10, and §25 `LEGAL_HOLD_ESCROW_REGION_UNRESOLVABLE`), 0128 for the security-hold escrow, and 0150 for the tenant key.

### Non-specification changes

- `charts/lenny`: `platform.region` and its rendering (0194.S1); the residency webhook template, its tests, and `storage.regions` (0194.S2); `backups.regions`, `backups.shardRegions`, `minio.regions`, and the acknowledgement values (0194.S4); the location checks in the preflight Job (0194.S5).
- `cmd/lenny-gateway`, `cmd/lenny-ops`, and `cmd/lenny-preflight`: `--deployment-region` (0194.S1).
- `pkg/gateway/api/admin/tenants.go` and the environment handlers: the residency check (0194.S1). `pkg/tenancy/tenantstore`: the field's comment.
- `pkg/api/errorclassify`: the retired codes (0194.S1 to 0194.S4).
- `pkg/admission/data_residency_validator`, `pkg/admission/webhook/data_residency_validator.go`, and `cmd/lenny-webhook`: removed (0194.S2). `pkg/preflight/install_prereqs.go`: `StorageRouterRegion` removed (0194.S2).
- `pkg/storerouter`: `PlatformPostgresForRegion`, `PlatformRegions`, and `ErrPlatformRegionUnresolvable` removed; `pkg/audit/auditstore/residency.go`, `cmd/lenny-gateway/audit_residency.go`, and the gate's wiring in `cmd/lenny-gateway/auditpipeline.go` removed; `pkg/gateway/api/admin/impersonation.go` loses the code (0194.S3).
- `pkg/ops/backup` (`region.go` removed, `orchestrator.go`), `cmd/lenny-ops` flags and dependencies, `pkg/blobstore/replication`, `pkg/gateway/api/admin/artifact_replication.go`, and `cmd/lenny-gateway/replication_wiring.go` (0194.S4).
- `pkg/preflight/location` with a package per provider (0194.S5).
- `pkg/alerting/rules`, `charts/lenny/files/alerting-rules.yaml`, `pkg/gateway/replica/gatewaymetrics`, `pkg/observability/audit/catalog.go`, `pkg/api/openapi/openapi.json`, `pkg/ops/mcp/generated_tools.go`, and `pkg/embedded/manifests/manifests.yaml`, regenerated or edited by the step that retires each item.
- `tests/`: the residency webhook's `e2e_kind` case and the runbook map entries in `tests/chaos` that name removed alerts; `tests/e2e_cloud/artifact_replication_residency_test.go` follows SR-5.

## Documentation

| Page | Reader | What changes |
| :-- | :-- | :-- |
| `docs/operator-guide/multi-tenancy.md` | Operator | Data residency: the deployment region, the residency check with its error, one deployment per region, and the removal of per-region routing. That a zone is not a region, that `dataResidencyRegion` names a region, and that Lenny has no zone setting (decision 6); that moving a tenant to another region is an export and an import the operator performs outside Lenny (decision 7). |
| `docs/operator-guide/configuration.md` and `docs/reference/configuration.md` | Operator | `platform.region` with its default and its flag; the removal of `storage.regions`, `backups.regions`, `backups.shardRegions`, and `minio.regions`; the acknowledgement settings of decision 5 with their defaults. |
| `docs/operator-guide/installation.md` | Operator | The location checks: what each provider's check reads, the failure and the warning, and the credentials the preflight Job needs to read locations. |
| `docs/operator-guide/disaster-recovery.md` | Operator | Backup and replication targets, the target region check, and the acknowledgement of decision 5 with its audit event and its posture entry, in place of "Cross-region recommended". The sections "Cross-Zone Requirements" and "Zone Failure Analysis" describe zone layouts as the deployer's choices with their trade-offs: a single zone, several zones, one deployment per zone, and Kubernetes in one zone with Postgres and Redis replicated across zones, with the cost of cross-zone traffic and what a zone failure leaves running in each (decision 6). |
| `docs/operator-guide/security-principles.md` and `docs/operator-guide/security.md` | Operator | The residency claim a deployment supports, and that it covers the deployment's region. |
| `docs/operator-guide/observability.md`, `docs/reference/metrics.md`, and `docs/alerting/rules.yaml` | Operator | The remaining operations of `lenny_data_residency_violation_total`, the removed metrics and alerts, and the replication metrics without `region`. |
| `docs/reference/error-catalog.md` | Client and operator | `REGION_CONSTRAINT_VIOLATED` on the tenant and environment writes; the removed codes. |
| `docs/api/admin.md` | Operator | The artifact-replication routes without `{region}`, and the tenant and environment `dataResidencyRegion` refusal. |
| `docs/api/rest.md` and `docs/api/mcp.md` | Client | `dataResidencyRegion` leaves the session-creation tables, which the specification does not define for a session. |
| `docs/runbooks/data-residency-violation.md` | Operator | The remaining causes: a tenant write naming another region, a backup or replication target in another region; the webhook outage leaves. |
| `docs/runbooks/artifact-replication-residency-violation.md` and `docs/runbooks/backup-failed.md` | Operator | The routes without `{region}`, the deployment region as the comparison, and the acknowledgement of decision 5. |
| `docs/runbooks/cross-zone-partition.md` | Operator | That the alert applies to a deployment that spans zones (decision 6). |
| `docs/reference/glossary.md`, `docs/getting-started/concepts.md`, and `docs/index.md` | All | `dataResidencyRegion` as a requirement on the deployment region rather than a routing constraint. |
| `docs/reference/cloudevents-catalog.md` | Operator | The removed `DataResidencyRegionUnavailable` and the changed payload of `artifact.cross_region_replication_verified`. |

## Tests

| Tier | Test | Verifies |
| :-- | :-- | :-- |
| `unit` | The residency check table: empty and set deployment region, empty, equal, and different `dataResidencyRegion` on tenant create, tenant update, environment create, and environment update, with the error details and the audit event. | SR-2 |
| `unit` | Preflight refuses a change of `platform.region` while a tenant declares the old one, and accepts it when none does. | SR-1 |
| `unit` | Each provider's location check against a recorded API answer: same region, other region, missing permission, and an endpoint the provider cannot place. | SR-4 |
| `unit` | The replication and backup target check under decision 5: same region, other region with and without the acknowledgement, no tenant with residency, and a missing tag. | SR-5 |
| `component` | A platform-tenant impersonation event naming a tenant with `dataResidencyRegion` is written to the platform Postgres. | SR-3 |
| `component` | `lenny-ops` runs one dump over every shard to one bucket, and restore loads it. | SR-5 |
| `contract` | `REGION_CONSTRAINT_VIOLATED` on the admin tenant and environment routes, and the removed codes absent from the catalog and the classifier. | SR-2, SR-3 |
| `integration` | On the compose stack: create a tenant with the deployment region, refuse one with another region, and run a session for the first with no region check on the session path. | SR-1, SR-2 |
| `e2e_kind` | The chart renders no residency webhook, and preflight warns that no region is declared on a kind cluster with `platform.region: ""`. | SR-3, SR-4 |
| `e2e_cloud` | On AWS: the location checks pass for an in-region bucket, RDS instance, ElastiCache cluster, and KMS key, and fail for a bucket in another region; the replication target check with a tagged bucket in another region. | SR-4, SR-5 |
| `docs` | The runbooks and the configuration reference name only the settings, codes, metrics, and alerts the code defines. | Documentation |

"SR-6" changes statements and adds no behaviour, so its tests are the `docs` checks above.

No model under `tests/formal/` describes region routing; `auditchain` covers the per-tenant audit chain and its redaction, which SR-3 does not change, so "Formal models first" in `.claude/rules/working-practices.md` does not bind this change.
