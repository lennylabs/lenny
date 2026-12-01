# Steps: 0194 Single-region deployments

## Validation owed

- **Provider location APIs.** Before 0194.S5 builds a provider's location check, confirm against the provider's current documentation how the check reads the region of an object-store bucket (S3 `GetBucketLocation`, the Cloud Storage bucket's location, and the Azure storage account's location), a managed Postgres (RDS and Aurora, Cloud SQL, and Azure Database for PostgreSQL), a managed Redis (ElastiCache, Memorystore, and Azure Cache for Redis), and a KMS key (AWS KMS, Cloud KMS, and Azure Key Vault), the permission each read needs, and whether an endpoint name carries the region in a documented form. Record the source and the date in the step's digest ("Findings" in `.claude/rules/working-practices.md`). 0194.S5 waits on it.
- **AWS run.** 0194.S5 and 0194.S4 run their `e2e_cloud` cases on AWS as part of the owner's AWS validation of the v1 program ("Working practices during the v1 program" in `changes/programs/v1.md`). The Google Cloud and Azure checks have no live run; the gap is reported in the step's digest.

## Steps

### 0194.S1 The deployment region and the residency check
- status: Planned
- aliases: [SR-1, SR-2]
- lanes: [specification, code, documentation]
- depends-on: []

SR-1 and SR-2 of `change.md`. First the specification: §12.8 **Data residency.** items 1 to 3 and **Inheritance:**, the Helm value and flag in §17, the preflight refusal in §17.6, the §15.1 rows of `REGION_CONSTRAINT_VIOLATED`, `REGION_CONSTRAINT_UNRESOLVABLE`, and `REGION_UNAVAILABLE` with the §15.2.1 list, the operations of `lenny_data_residency_violation_total` and the cases of `DataResidencyViolationAttempt` in §12.8, §11.8, §16.1, and §16.5, and the `RESID` summary with its row in `spec/conventions.md`. Then the code: `platform.region` in the chart, `--deployment-region` in the gateway, `lenny-ops`, and `lenny-preflight`, the check in the tenant and environment handlers, the classifier's retired codes, and the preflight refusal, with the unit, `contract`, and `integration` tests of "Tests". Then the multi-tenancy, configuration, error-catalog, admin, REST, MCP, glossary, concepts, and index pages and the data-residency runbook.

### 0194.S2 Retirement of per-region storage routing and the residency webhook
- status: Planned
- aliases: [SR-3 (part)]
- lanes: [specification, code, documentation]
- depends-on: [0194.S1]
- closes: [T-12.8.7, T-12.9.3, T-DOC-OPS.10]

The storage, webhook, and KMS parts of SR-3. First the specification: §12.8 **Data residency admission control.**, **KMS key residency.**, **Multi-region reference architecture.**, **Multi-region consistency model.**, and **Lifecycle fence and drain**, §17.2's webhook item, §17.6's row "StorageRouter region coverage", §16.5's `DataResidencyWebhookUnavailable`, §15.1's `KMS_REGION_UNRESOLVABLE`, and the routing wording of §12.9's residency row. Then the code: the removal of `pkg/admission/data_residency_validator`, `pkg/admission/webhook/data_residency_validator.go`, the webhook's configuration in `cmd/lenny-webhook`, the chart template and its tests, `storage.regions`, `StorageRouterRegion` in `pkg/preflight`, and the alert, with the `e2e_kind` case of "Tests". Then the multi-tenancy, security, observability, and metrics pages and the data-residency runbook. It depends on 0194.S1 because the residency check replaces the webhook as the enforcement point. It closes T-12.8.7, T-12.9.3, and T-DOC-OPS.10, whose routing, webhook, and session checks it removes. [0137](../0137-pod-lifecycle-controller/change.md) lists `data-residency-validator-webhook.yaml` among the webhook rules it edits; when its step lands first, this step removes that edit with the file, and when this step lands first, 0137 has no such file to edit. `storage.regions.<region>.legalHoldEscrow` stays until [0186.S5](../0186-legal-hold-and-escrow/steps.md#steps) replaces it; whichever of the two steps lands second removes the `storage.regions` block from the chart.

### 0194.S3 Platform-tenant audit events without region routing
- status: Planned
- aliases: [SR-3 (part)]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [T-11.7.1, T-16.7.5]

The CMP-058 part of SR-3. First the specification: §11.7 **Platform-tenant audit event residency** and the list of residency gates after it, `PLATFORM_AUDIT_REGION_UNRESOLVABLE` in §15.1 and §25.11, the impersonation routes' error lists, `lenny_platform_audit_region_unresolvable_total`, `PlatformAuditResidencyViolation`, the residency paragraphs of §16.7, the §16.8 list, and the `PlatformPostgres(region)` row and paragraph of §25.11 **Storage Routing**. Then the code: `PlatformPostgresForRegion`, `PlatformRegions`, and `ErrPlatformRegionUnresolvable` in `pkg/storerouter`, `pkg/audit/auditstore/residency.go`, `cmd/lenny-gateway/audit_residency.go`, the gate's wiring in `cmd/lenny-gateway/auditpipeline.go`, the code in `pkg/gateway/api/admin/impersonation.go`, the metric, and the alert, with the `component` test of "Tests". Then the metrics and error-catalog pages. Under decision 1, [0128](../0128-forensics-evidence-preservation/change.md) and [0142](../0142-security-oversight/change.md) write their platform-tenant events to the platform Postgres and name no region routing.

### 0194.S4 Backups and replication in one region
- status: Planned
- aliases: [SR-5]
- lanes: [specification, code, documentation]
- depends-on: [0194.S1]
- closes: [T-12.8.10]

SR-5 of `change.md`, with the rule of decision 5 (O1 (a)). First the specification: §12.8 **Backup pipeline residency.**, the §25.11 Helm values, per-region dispatch, per-region targets, **Runtime residency preflight**, **Cross-region replication audit**, routes, and error codes, the §16 replication metrics, alerts, and event, and the §12.5 tombstone sentence. Then the code: `pkg/ops/backup/region.go` and the per-region path of `orchestrator.go`, `backups.regions` and `backups.shardRegions` in the chart, `cmd/lenny-ops`, and `pkg/ops/opsserver`, `minio.regions` and the per-region `Config` of `pkg/blobstore/replication`, the target check against the deployment region with O1's rule, the routes in `pkg/gateway/api/admin/artifact_replication.go`, `--artifact-replication-config`, and `tests/e2e_cloud/artifact_replication_residency_test.go`, with the unit, `component`, and `e2e_cloud` tests of "Tests". Then the disaster-recovery, configuration, admin, metrics, and CloudEvents pages and the replication and backup runbooks. It depends on 0194.S1 for the deployment region. [0185.S4](../0185-object-store-fixes/steps.md#steps) edits the same §25.11 replication text and §12.8 **Backup pipeline residency.**; whichever lands second writes its statements onto the other's text.

### 0194.S5 Location checks in preflight
- status: Planned
- aliases: [SR-4]
- lanes: [specification, code, documentation]
- depends-on: [0194.S1]

SR-4 of `change.md`. Waits on "Validation owed". First §17.6 **Checks performed**. Then `pkg/preflight/location` with a package per provider and the wiring in `cmd/lenny-preflight` and the chart's preflight Job, including the read permissions the Job needs, with the unit, `e2e_kind`, and `e2e_cloud` tests of "Tests". Then the installation page. The node checks of [0136.S8](../0136-placement/steps.md#steps) read the same deployment region.

### 0194.S6 Zones and tenant moves
- status: Planned
- aliases: [SR-6]
- lanes: [specification, documentation]
- depends-on: [0194.S1]

SR-6 of `change.md`, under decisions 6 and 7. The statements on zones in §17 and on tenant moves in §12.8, and the zone statements of §17.3, §17.1, §10.4, §12.3, §12.5, and §17.9.3 reworded as the deployer's choices, as "Specification changes" lists them. Then the multi-tenancy and disaster-recovery pages and the cross-zone partition runbook.
