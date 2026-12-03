# Deployer operations guide and templates

Status: `Draft`, revision 1, 2026-12-02. Program: [v1](../programs/v1.md), proposed.

## Problem

After [0195](../0195-retire-lenny-ops/change.md) retires `lenny-ops`, a deployer owns operational jobs that `lenny-ops` claimed to do or that no part of Lenny did: backups, restores, upgrades, monitoring, alert routing, certificates, capacity, restore drills, and external agents. The owner asked on 2026-12-01 that 0195 "lay out intructions for deployers on how to operationalize Lenny. [...] if there's anything we can do to facilitate this job ("templates", etc.), we should consider that." 0195's LR-16 designed the guide and its templates, and the owner moved them into this change on 2026-12-02 ([0195 decision 27](../0195-retire-lenny-ops/decisions.md), O28 (a)), so that 0195 covers the retirement and this change covers operating Lenny.

## Scope

The change covers:

- The operator guide page `docs/operator-guide/operations.md` and the job sections of the topic pages it links (OG-1).
- The bundled alert `LennyCronJobFailed` (OG-2).
- The controls a deployer's backup tool applies in place of Lenny's pipeline (OG-3), and the order of a restore across declared and derived objects (OG-4).
- Example templates under `deploy/examples/` and the fix of the AWS reference backups in `deploy/terraform/cloud/aws/managed-services.tf` (OG-5, decision 1).
- A docs-tier gate that validates the templates (OG-6, decision 2).
- The chart option `monitoring.dashboards.enabled` (OG-7, decision 3).

Out of scope: the mechanisms the guide documents, which 0195 and the changes it names design (the restore and its catch-up, the CronJobs, the placement audit, the scope ceiling, and the residency declaration of backup copies).

## Terms

| Term | Meaning |
| :-- | :-- |
| Deployer templates | **[design]** Example files under `deploy/examples/` (decision 1) that a deployer copies and adapts to set up the jobs of OG-1. |
| Operations guide | **[design]** `docs/operator-guide/operations.md`, which lists every job a deployer owns in the order the deployer meets it. |
| LR-*n* | A section of the detailed design of [0195](../0195-retire-lenny-ops/change.md). |

## High-level design

The guide names each job, who does it and with what tool, what Lenny provides, what the deployer configures, how the job fails, and the page that covers it. The templates give a starting file for each job, are examples to adapt rather than an installer, and are checked by a gate of the docs tier. Only the dashboards become a chart option.

## Requirements

The change adds the Helm value `monitoring.dashboards.enabled` and the alert `LennyCronJobFailed`. It adds no other requirement; each job's behavior is specified by the change that owns it.

## Current state

- The operator guide has no page that lists the deployer's jobs; backup and restore pages describe `lenny-ops`.
- `compose/grafana/provisioning/dashboards/lenny.json` holds a dashboard for the compose stack; the chart renders a `ServiceMonitor` and a `PrometheusRule` and no dashboard.
- The bundled rules (`charts/lenny/files/alerting-rules.yaml`) hold no alert for a failed Job other than `ErasureJobFailed`.
- `deploy/terraform/cloud/aws/managed-services.tf` sets `backup_retention_period = 1` and `skip_final_snapshot = true`.

## Detailed design

### OG-1 The jobs a deployer owns

A new operator guide page, `docs/operator-guide/operations.md` **[design]**, walks through these jobs in the order a deployer meets them (before install, at install, daily, at upgrade, and in an incident), and each job's detail lands on the topic page the table names. Each page states the recommended tool first and the alternatives after it (`.claude/rules/doc-content.md`, "State the recommended path and mark alternatives"), and traces each claim about Lenny to the specification rather than citing section numbers.

**Inventory.**

| Job | Who and with what | What Lenny provides | What the deployer configures | How it fails | Page |
| :-- | :-- | :-- | :-- | :-- | :-- |
| Postgres backup and point-in-time recovery | The deployer, with CloudNativePG scheduled backups and WAL archiving when the chart deploys Postgres, pgBackRest for a self-managed server, or the managed service's recovery | The list of databases the `StoreRouter` names; the restore contract (0195 LR-6); the preflight warning before an upgrade (0195 LR-7) | The tool, its object store, its schedule, its retention bounded against the tenants' erasure deadlines, and its alerts | No backup tool, or archiving stalled: the tool's own last-backup alert fires; Lenny's preflight warns before an upgrade | `disaster-recovery.md`, rewritten from "Backup Schedule" |
| Kubernetes objects and configuration | The deployer, with Velero or an export of the release namespace and the chart's values from Git | The chart and its values as the declared state; `lenny-ctl drift` and `lenny-ctl bootstrap` (0195 LR-8) | A Velero `Schedule` for the release and agent namespaces, or a values repository | Objects restored without the matching database point: the reconcile of 0195 LR-6 still replays erasures, and `lenny-ctl drift` shows the difference | `disaster-recovery.md` |
| Redis | The deployer, with Redis persistence or none | Redis holds short-lived and derived state that Lenny rebuilds after a loss | Persistence on or off, and Sentinel or Cluster | A lost Redis is rebuilt as the page's section "Recovery from Redis Loss" describes | `disaster-recovery.md` |
| Object store | The deployer, with the provider's bucket versioning, lifecycle rules, and replication ([0195](../0195-retire-lenny-ops/decisions.md) decision 26, O27 (b)) | The declared region of the deployer's copies, `platform.backupCopies.*` (0195 decision 25, O26 (a)) | Versioning; lifecycle rules that expire noncurrent versions within the shortest tenant erasure deadline; and a replica that an erasure reaches: one that replicates version deletions (MinIO's versioned-delete replication), one encrypted with the tenants' own keys (on AWS, multi-region KMS keys), or one whose noncurrent versions expire within that deadline | Rows that name missing objects after a restore: the restore guide orders the object store before Postgres; an erased object surviving in a replica is the residual that issue ERASE-I39 records | `disaster-recovery.md` |
| Restore | The operator, who stops Lenny's writers, restores Postgres with the backup tool, points the chart at the restored database, and starts Lenny | The decision journal, the startup and running checks, the catch-up, and `lenny-ctl restore status`, `acknowledge`, `fork`, and `adopt` (0195 O25 (c)) | The journal bucket, the target time, and the tool's restore | A catch-up that cannot finish leaves the writers unready with `RestoreCatchupBlocked` firing | `disaster-recovery.md` and the catch-up runbooks of 0195 |
| Upgrades | The operator, with `helm upgrade` or a GitOps tool | The chart's preflight and `lenny-migrate` hooks, `lenny-ctl upgrade check`, the version-drift gauge (0195 LR-7) | The pre-upgrade snapshot, the CRD apply, and the GitOps tool's sync options | A failed migration aborts the hook and leaves the old version running; the rollback is the snapshot | `upgrades.md` and `docs/runbooks/crd-upgrade.md` |
| Monitoring and alerts | The deployer, with Prometheus and the shipped rules | The bundled rules as a PrometheusRule or ConfigMap (§25.13), and the metrics of each component | Prometheus, its scrape of the release namespace, and `monitoring.*` | No Prometheus: the gateway's per-replica health stays, and every alert is silent | `observability.md` |
| Alert routing | The deployer, with Alertmanager | Each alert's severity and runbook link | Routes and receivers | Unrouted alerts reach nobody | `observability.md` and `docs/alerting/routing-recommendations.md` |
| Dashboards | The deployer, with Grafana | The dashboards of `deploy/examples/dashboards/` and the chart option of decision 3 | The data source and folder | None beyond missing panels | `observability.md` |
| Logs | The deployer, with the cluster's log pipeline | Structured JSON logs with the correlation fields of §16.4 | Collection and retention | Lost logs: the audit log in Postgres stays the record of actions | `observability.md` |
| Certificates | The deployer, with cert-manager | The Certificates the chart renders, the gateway's certificate check with its windows (0195 LR-1), and `CertExpiryImminent` | The issuers | An expiring certificate fires the alert; renewal is `cmctl renew` | `security.md` and `docs/runbooks/certificate-expiry.md`, `cert-manager-outage.md`, `ca-rotation.md` |
| Secret and key rotation | The operator | The rotation procedures of the signing keys, the etcd encryption key, and credentials | The rotation schedule | A missed rotation leaves an old key in use | `security.md` and `docs/runbooks/jwt-key-rotation.md`, `etcd-key-rotation.md` |
| Capacity and scaling | The deployer | The capacity recommendations, the gateway HPA, and the tier presets | Replicas, pool sizes, and node pools | Exhausted pools and saturated gateways fire their alerts | `scaling.md` and `docs/runbooks/gateway-capacity.md`, `warm-pool-exhaustion.md` |
| Disaster recovery in one region | The deployer, under "One region per deployment" in `.claude/rules/design-principles.md` | The deployment region and the residency check (0194) | Copies in another region, with the acknowledgement of 0194 decision 5 when a tenant declares residency | A zone or region loss: recovery is a restore into the same or a new deployment of the region | `disaster-recovery.md` |
| Placement audit | The chart, with the `lenny-placement-audit` CronJob (0195 decision 16) | The checks of 0136 PM-6 and 0118 S6, their findings in the status ConfigMap `lenny-placement-audit-status`, which the gateway publishes as metrics and posture (0195 decision 28, O30 (a)), and their alerts | `placement.checkIntervalSeconds` | A failed run fires `LennyCronJobFailed`; stale findings fire `PlacementAuditStale` | `namespace-and-isolation.md` |
| External DevOps agents | The operator, with service accounts of 0143 | The admin API, the event stream, the runbooks, the locks, and an optional scope ceiling on any account (0195 O29) | Each agent's account, a ceiling that allows only the scopes the agent needs (the `agents/` template's allowlist: health, diagnostics, runbooks read, events read, locks, and pools), and the agent's Kubernetes role, which reads no Secret in `lenny-system`, so that upgrades and restores run under an identity a person holds | A leaked Lenny credential is bounded by its ceiling; the agent's Kubernetes rights are bounded by its role; a Postgres outage refuses agents' tokens | `agent-operability.md` |
| Restore drills | The deployer, with a scheduled restore of the backup tool into a scratch database or cluster, started as a scratch deployment and forked with `lenny-ctl restore fork` | The restore and its tests (0195 O25 (c)) | The drill's schedule and its scratch target | A drill that fails shows a backup that cannot be restored before it is needed; it replaces the removed restore-test CronJob | `disaster-recovery.md` |
| KMS key versions | The deployer | The key aliases and their rotation | Keeping every key version that encrypts a backup the tool still retains | A destroyed version makes the archives it encrypted unreadable | `security.md` |
| Egress probes | The chart, with the `lenny-egress-probe` CronJob and its install hook (0195 LR-9) | The probe and its result | The schedule | A failed run fires `LennyCronJobFailed` | `namespace-and-isolation.md` |
| Audit export and retention | The deployer, with the SIEM destination of §11.7 and 0142 SO-3 | The audit pipeline and its OCSF records | The SIEM, its retention, and the erasure scope of §25.9 **Downstream SIEM Scope Boundary** | A stalled export fires the audit pipeline's alerts | `audit-ocsf.md` |
| Billing receivers | The deployer | The billing stream signed with the §14 format (0195 LR-12) | Receivers that verify `t=,v1=` | A receiver that checks the old `sha256=` format refuses every event | `observability.md` |
| Postgres and Redis availability | The deployer, with the high-availability modes of the chart or the provider | The topology requirements of §12.3 and §12.4 | Replication, failover, and Sentinel or Cluster | Failover runbooks `postgres-failover.md` and `redis-sentinel-failover.md` | `disaster-recovery.md` |
| Runbooks | The operator or an agent | The runbooks with the `prometheus` access kind (0195 decision 17) | The Prometheus URL the agent reads | A step that names a missing route fails the docs gate | `docs/runbooks/index.md` |

### OG-2 The bundled alert for Jobs

**Bundled alert for Jobs.** The bundled rules (`charts/lenny/files/alerting-rules.yaml`) hold no alert for a failed CronJob or Job other than `ErasureJobFailed`. The rules gain `LennyCronJobFailed`, which fires when a Job owned by one of Lenny's CronJobs in the release namespace fails, over kube-state-metrics' `kube_job_status_failed` and `kube_job_owner` **[design]**.

### OG-3 Controls that left with Lenny's pipeline

**Controls that left with Lenny's pipeline.** The guide lists each control that Lenny's pipeline applied and that the deployer's tool now applies or does not: the exclusion of the `secrets.*` tables and redacted columns, client-side encryption under a KMS key, the per-tenant wrap keys, the retention check against `retainDays`, and the region check. The templates turn on archive encryption with a KMS key, reference credentials only through Secrets, keep TLS verification on, and exclude Kubernetes Secrets from Velero or require a KMS-encrypted Velero bucket; the object-store templates set noncurrent-version expiry within the shortest tenant erasure deadline. The gate of OG-6 refuses a credential literal and a backup template without encryption.

### OG-4 Declared and derived objects

**Declared and derived objects.** The guide states which Kubernetes objects are declared, and restored from the values repository or Velero (the chart's objects, the `Runtime` and pool resources, and their Secrets), and which are derived and rebuilt by the controller from Postgres and the declared objects (the `PodSet`, `AgentPod`, and `PodClaim` objects and the agent pods). A restore applies the object store first, then Postgres through 0195 LR-6, then the declared objects, and lets the controller rebuild the rest, which keeps §25.11's rule that Postgres rows name artifact objects that exist.

### OG-5 Templates

**Templates.** Under decision 1, Lenny ships example files under `deploy/examples/`, one directory per job, which a deployer copies and adapts **[design]**:

- `backup/cloudnativepg/`: the Barman Cloud Plugin's `ObjectStore` and the `Cluster` plugin stanza, a `ScheduledBackup`, a `pre-upgrade` hook Job that creates a `Backup` and waits for it, a recovery `Cluster` for a target time, and a PrometheusRule on the last-backup age.
- `backup/pgbackrest/`: a `pgbackrest.conf` and a CronJob for a self-managed Postgres.
- `backup/managed/`: a pointer to the managed services that the `deploy/terraform/cloud/` modules create. Those modules are fixed in place rather than copied: `deploy/terraform/cloud/aws/managed-services.tf` sets `backup_retention_period = 1` and `skip_final_snapshot = true`, and the step sets a retention of at least seven days and a final snapshot **[design]**.
- `velero/`: a `Schedule` for the release and agent namespaces.
- `objectstore/`: bucket versioning, lifecycle rules that expire noncurrent versions within the shortest tenant erasure deadline, and replication for MinIO with version deletions replicated and for S3 with the replica's lifecycle rule.
- `gitops/argocd/` and `gitops/flux/`: an Argo CD `Application` with the CRD sync options, and a Flux `HelmRelease` with `install.crds: CreateReplace` and `upgrade.crds: CreateReplace`.
- `alerting/`: an Alertmanager route tree that follows `docs/alerting/routing-recommendations.md`.
- `dashboards/`: the dashboard the repository already maintains for the compose stack, `compose/grafana/provisioning/dashboards/lenny.json`, linked rather than copied.
- `values/`: values examples for a production install with CloudNativePG, cert-manager, and Prometheus.
- `agents/`: a bootstrap values snippet that creates an agent service account with a scope ceiling that allows only the scopes the agent needs, and a Kubernetes Role for the agent that reads no Secret in `lenny-system`.

The placement-audit CronJob is part of the chart (0195 decision 16), so it needs no example.

- **Constraints.** The templates are examples that a deployer adapts. They are no supported installer, and each page says so. Provider-specific content is allowed, because it concerns the platform Lenny runs on ("Keep the core small" in `.claude/rules/design-principles.md`); no Lenny binary gains vendor code from them. A template names the version of the tool it was written for.
- **Versioning and ownership.** The tree is versioned with the repository. Each documentation page links the directory at the release tag, and the release attaches the tree as an archive **[design]**. The maintainers of the operator guide own the templates. Each template names the tool version it was checked against; a change that raises a tool's version updates the template, the vendored schema of OG-6, and that line together, and the release checklist reviews the versions once per release **[design]**.
### OG-6 Correctness of the templates

- **Correctness (decision 2).** A general gate of the docs tier, `TestDeployExamplesValidate` **[design]**, parses and schema-validates every template against the chart's CRDs and the tools' CRD schemas vendored at pinned versions, renders the chart with each values example, validates each Alertmanager configuration against a vendored JSON schema with `github.com/santhosh-tekuri/jsonschema/v5`, which `go.mod` already requires, parses each dashboard as JSON, and refuses a credential literal and a backup template without encryption. A template that drifts from the chart or a tool's schema fails the gate.
### OG-7 The dashboards chart option

- **Chart option (decision 3).** The dashboards become one chart option, `monitoring.dashboards.enabled` (default `false`), which renders `compose/grafana/provisioning/dashboards/lenny.json` and any further dashboards as ConfigMaps for the Grafana sidecar. No backup option joins the chart: CloudNativePG deprecated the in-tree `barmanObjectStore` in 1.26 and plans its removal in 1.32.0 for the Barman Cloud Plugin, and a chart-owned backup would bring back the bucket, credentials, and retention that 0195 decision 15 removed. Every other template stays an example.


## Specification and non-specification changes

### Specification

| Statement | Change | Step |
| :-- | :-- | :-- |
| §17 (Helm values) `monitoring.dashboards.enabled`, under decision 3; §16.5 `LennyCronJobFailed` | The chart option and the bundled Job alert. | 0197.S1 |

### Non-specification changes

- `deploy/examples/` and its gate `TestDeployExamplesValidate` under decisions 1 and 2, with the vendored CRD schemas under `tests/testdata/` (0197.S1).
- The dashboards chart option and `LennyCronJobFailed` in `pkg/alerting/rules`, with their chart and rule tests (0197.S1).
- `deploy/terraform/cloud/aws/managed-services.tf`: a retention of at least seven days and a final snapshot (0197.S1).

### Issues to file

| Finding | Code | Severity | Fix |
| :-- | :-- | :-- | :-- |
| `deploy/terraform/cloud/aws/managed-services.tf` keeps one day of Postgres backups and skips the final snapshot | INSTALL | medium | 0197.S1 |

## Documentation

| Page | Reader | Content |
| :-- | :-- | :-- |
| `docs/operator-guide/operations.md` (new) | Operator | The walkthrough of OG-1: every job a deployer owns, in the order met (before install, at install, daily, at upgrade, in an incident), with who does it, what Lenny provides, what to configure, the failure signal, the page that covers it, and the template under `deploy/examples/`. It states that the templates are examples to adapt. |
| The topic pages OG-1 names (`disaster-recovery.md`, `upgrades.md`, `observability.md`, `security.md`, `scaling.md`, `namespace-and-isolation.md`, `agent-operability.md`, and `audit-ocsf.md`) | Operator | Each job's section, its template, and its failure signal; in `observability.md`, the dashboards chart option and `LennyCronJobFailed`; in `disaster-recovery.md`, the object-store obligations of OG-1 for erasure in a versioned bucket and its replica. |
| `docs/reference/configuration.md` and `docs/alerting/rules.yaml` | Operator | `monitoring.dashboards.enabled` (default `false`) and `LennyCronJobFailed` with its runbook. |

## Tests

| Tier | Test | Covers |
| :-- | :-- | :-- |
| `docs` | `TestDeployExamplesValidate` parses and schema-validates every file under `deploy/examples/` against the chart's CRDs and the vendored CRD schemas of the tools, renders the chart with each values example, and parses each Alertmanager configuration and dashboard; it refuses a credential literal and a backup template without encryption. | OG-6 |
| `unit` (chart) | `monitoring.dashboards.enabled` renders the dashboard ConfigMaps only when true; `LennyCronJobFailed` fires on a failed Job of a Lenny CronJob in a rule test. | OG-2, OG-7 |
