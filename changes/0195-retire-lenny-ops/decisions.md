# Decisions: 0195 Retire lenny-ops

## Open decisions

O22 to O24 were raised on 2026-12-01 in revision 3 by the design of LR-16, and O25 to O31 by the round-2 reviews of revision 3; O24 is restated. O22 to O24 come from LR-16, which the owner asked for in the same answer that settled O1 to O21: "the change should lay out intructions for deployers on how to operationalize Lenny. [...] if there's anything we can do to facilitate this job ("templates", etc.), we should consider that." Each entry lists the recommended option first.

- **O22. Where the deployer templates live.**
  - (a) A tracked tree `deploy/examples/` beside `deploy/terraform/`, one directory per operational job (for example `deploy/examples/backup/cloudnativepg/`), released with each Lenny tag and linked from the documentation page that explains each job. *Recommended*: a deployer copies files rather than prose, one tree is easy to check (O23), and `deploy/` already holds deployer material.
  - (b) Code blocks inside the documentation pages under `docs/operator-guide/`.
  - (c) A separate first-party repository, released on its own version.
  - It blocks 0195.S14.

- **O23. Whether a gate checks the templates.**
  - (a) A general gate of the docs tier, `TestDeployExamplesValidate` **[design]**, listed in `gateDocsFiles` (`cmd/lenny-test/cmd_gate.go`): it parses every file under `deploy/examples/`, validates each Kubernetes manifest against the schema of its kind (the chart's CRDs and the CRD schemas of CloudNativePG, Velero, Argo CD, Flux, and the Prometheus Operator, vendored at pinned versions under `tests/testdata/`), renders the chart with each values example, and loads each Alertmanager configuration and Grafana dashboard with its own parser. It needs no cluster. *Recommended*: it is a general gate of the kind `.claude/rules/test-coverage.md` ("Documentation checks") allows, and it catches a template that drifts from the chart or from a tool's schema.
  - (b) Option (a), and an `e2e_kind` case that installs CloudNativePG and Velero and runs the backup and restore examples end to end.
  - (c) No check; the documentation marks the templates as unverified examples.
  - It blocks 0195.S14.

- **O23 note (revision 4).** The Alertmanager configuration is validated against a vendored JSON schema with `github.com/santhosh-tekuri/jsonschema/v5`, which `go.mod` already requires, so option (a) adds no module; Grafana dashboards are parsed as JSON and checked for the data-source placeholders the templates use.

- **O24. Whether any template becomes a chart option. (restated in revision 4)**
  CloudNativePG deprecated the in-tree `barmanObjectStore` in release 1.26 and plans its removal in 1.32.0 in favor of the Barman Cloud Plugin, a separate install (CloudNativePG's migration guide, cited by the round-2 reviews and checked by the coordinator on 2026-12-01). A chart-owned backup option would also bring back a backup bucket, its credentials, and its retention in Lenny's chart, which decision 15 removed and which the staged 0150 and 0194 edits take out.
  - (b) Only the dashboards become a chart option, `monitoring.dashboards.enabled` (default `false`), rendering `compose/grafana/provisioning/dashboards/lenny.json` and any further dashboards as ConfigMaps with the Grafana sidecar's label. *Recommended*: the dashboards read only Lenny's own metrics and reuse a file the repository already maintains, while a backup option would tie the chart to a CloudNativePG interface that is being removed and to backup state decision 15 dropped.
  - (c) No chart option; every template is an example.
  - (a) Two chart options: `postgres.backup.*` with a `barmanObjectStore` and a `ScheduledBackup` on the chart's CloudNativePG `Cluster`, and the dashboards of (b). This was the recommendation of revision 3.
  - It blocks 0195.S14.

- **O25. The restore redesign. (raised in revision 4 by the round-2 reviews; amends decisions 12 and 14)**
  Decision 14's procedure assumes the deployer's tool restores into the database the chart's Secret names. Every named tool restores into a new database: CloudNativePG recovers only into a new `Cluster` (the chart renders `Cluster lenny-postgres` with `bootstrap.initdb` in `charts/lenny/templates/postgres-cluster.yaml`, and PgBouncer targets `lenny-postgres-rw`), and RDS, Cloud SQL, and Azure Flexible Server restore to a new instance. Every DSN comes from the chart's `lenny-datastore-conn` Secret, and a `helm upgrade` re-renders the replica counts and runs the preflight and migrate hooks, which restarts the writers before the reconcile. `prepare` cannot obtain a gateway token when Postgres is lost (§13.3 **Write-before-issue ordering**, `503 token_store_unavailable`), and a token must outlive a restore of hours. The export runs before the writers stop, is keyed to the declared `--target-time` instead of the point the tool restored to, and `--no-live-export` replays nothing useful. Only completed erasure receipts are replayed: legal holds, in-flight erasure jobs and Article 18 restrictions, tenant deletions in progress, and the token and credential revocations and disablements after the restore point are rewound, and §13.3 makes Postgres the sole authoritative revocation store. A restore without `prepare`, a deleted marker, or a new cluster (where Velero brings back the Deployments) opens the gate, and only the gateway checks the marker. The reconciler's erasure path needs the drain of 0176 while the gateway and controller are stopped, and the object store, Redis, KMS, and SIEM access the Job lacks, with no NetworkPolicy for the Jobs. The `audit.gdprRetentionDays` floor is gone, the restore's own audit events are lost, and revision 3 cited a post-restore chain verification of §11.7 that does not exist.
  - (c) The design of "LR-6 proposed revision (O25 (c)): catch-up at startup" in `change.md` **(added in revision 5)**: the decisions a restore must not undo (erasures, restrictions, legal holds, tenant deletions, user invalidations, and credential rotations and revocations) are written through a transactional outbox to a signed, object-locked journal in the platform object store before the route answers; every gateway replica compares the database's applied sequence with the journal head at startup, a database behind the head is a rewound database, and the gateway leader re-applies the missing entries, sets a deployment-wide `tokens_not_before`, clears Lenny's Redis keys, and only then lets the gateway and the data-deleting components serve. No restore procedure, marker, Lease, Job, repoint command, or signing-key rotation exists. *Recommended*: it keeps the journal and the rewind check of (a), which close the defects above, and removes the operator procedure in which each review round has found another way to skip or break a step; it works the same with every tool, including a restore nobody announced. Sub-choices, each recommendation first:
    - a legal hold whose resource the restore lost is (i) recorded at critical severity while the catch-up continues, *recommended* because blocking cannot bring the data back, or (ii) a block on the catch-up until an operator acknowledges it;
    - tokens after a rewind are withdrawn by (i) `tokens_not_before`, *recommended* because it needs no key rollout, or (ii) replaying each revocation from the journal;
    - Redis after a rewind is (i) cleared of Lenny's keys, *recommended*, (ii) rebuilt from Postgres, or (iii) kept.
    The owner asked on 2026-12-02: "The restore seems to be getting hairier. Can we take a step back and reassess what it's for and whether it's needed or the same can be accomplished in a completely different way?", and answered "Go for it" to drafting this option and reviewing it adversarially. Before (c) is decided, the `auditchain` model is updated and run, as the option's section states.
  - (a) The design of "LR-6 proposed revision (O25 (a))" in `change.md`, with these sub-choices, each recommendation first:
    - the actor of every procedure Job is the Kubernetes user that a SubjectAccessReview names, which works with Postgres lost; no long-lived bearer;
    - the reconciler's inputs are mirrored continuously to (i) an object-locked bucket, as 0186 uses for the escrow, *recommended* because it needs no SIEM in the deployment, or (ii) the SIEM sink;
    - revocations after the restore point are handled by (i) rotating the signing keys and setting a deployment-wide tokens-not-before at `finish`, *recommended* because it invalidates every bearer the restored database does not know without replaying each revocation, or (ii) replaying each revocation from the mirror;
    - Redis after a restore is (i) flushed, *recommended* because every key it holds is derived from Postgres or short-lived and a stale key can contradict the restored rows, (ii) rebuilt from Postgres, or (iii) kept.
    This was the recommendation of revision 4: each defect above is closed by one part of the design, and the procedure works with every named tool.
  - (b) Keep decision 14's procedure and document that it supports only a restore into the database the chart's Secret names.
  - It amends decisions 12 (the marker's semantics) and 14, and blocks 0195.S8, 0195.S7 (which depends on it), and the restore part of 0195.S14.

- **O26. The residency acknowledgement for the deployer's backup copies. (raised in revision 4 by the round-2 reviews)**
  Part 4 of the staged edits turns 0194 decision 5's backup acknowledgement into guide text, which contradicts "One region per deployment" in `.claude/rules/design-principles.md` ("such a copy needs an acknowledgement with a justification, which is audited and shown in the posture of each residency tenant").
  - (a) A declared setting for the deployer's backup copies, `platform.backupCopies.region` and `platform.backupCopies.justification` **[design]**: preflight refuses an install whose declared region differs from the deployment region while a tenant declares a residency requirement and no justification is set, the gateway records the acknowledgement in `platform.cross_region_transfer_acknowledged` at start and shows it in each residency tenant's posture, and preflight compares the declared region with the region of the CloudNativePG archive endpoint when the chart renders one. *Recommended*: it keeps the principle with a value Lenny can read, though Lenny cannot see where the deployer's tool writes.
  - (b) The owner amends the principle, so that the backup copies of the deployer's tools are the deployer's responsibility and the guide states it.
  - It amends nothing settled in 0195, blocks the 0194 part of the staged edits and 0195.S14, and the staged edits for the 0194 lines carry it.

- **O27. Lenny's artifact-store replication. (raised in revision 4 by the round-2 reviews)**
  §25.11 **ArtifactStore Backup** holds the `minio.artifactBackup` replication pipeline, its residency preflight, its recovery point, its restore, its consistency rule with Postgres, and tenant crypto-shredding; the code is `pkg/blobstore/replication`, `cmd/lenny-gateway/replication_wiring.go`, and `pkg/gateway/api/admin/artifact_replication.go`. It runs in the gateway, and 0195.S7 no longer deletes it ("LR-5").
  - (a) Keep Lenny's artifact replication as it is, in the gateway, with 0194 SR-5's single-region form. *Recommended*: it carries the residency check of 0194 and the tenant crypto-shredding that §12.8 relies on for the artifact store, which the deployer's object-store replication cannot enforce, and it needs no `lenny-ops`.
  - (b) Hand it to the deployer's object-store replication, as decision 15 does for Postgres, and keep only the residency acknowledgement of O26.
  - It blocks nothing in 0195; under (b) a step would remove the replication.

- **O28. Whether the operations guide and templates form a change of their own. (raised in revision 4 by the round-2 reviews)**
  LR-16 covers jobs unrelated to `lenny-ops` and carries a standing maintenance burden for the templates. `.claude/rules/working-practices.md` says a change covers one topic, and the owner asked that 0195 lay out deployer operations.
  - (a) Split the guide and the templates into a new change, with 0195 keeping the list of responsibilities it hands to deployers and linking to it. *Recommended*: the guide's subject is operating Lenny, which outlives this change, and a change of its own can carry O22 to O24 and the template maintenance without holding 0195 open.
  - (b) Keep LR-16 in 0195.
  - Under either option, the guide fixes `deploy/terraform/cloud/aws/managed-services.tf` in place (`backup_retention_period = 1` and `skip_final_snapshot = true`), reuses `compose/grafana/provisioning/dashboards/lenny.json`, and names the templates' owner and their version-bump process. It blocks 0195.S14.

- **O29. The defaults of an agent's scope ceiling. (raised in revision 4 by the round-2 reviews; amends decision 18)**
  As decided, an account with no ceiling is unscoped, an agent with `tools:user:write` or `tools:bootstrap:write` can raise its own ceiling or create an uncapped account, the scope gate wraps only the admin mux (`pkg/gateway/api/admin/scope_enforce.go`, where an absent `scope` claim defers to the role ceiling), and a token request with no `scope` receives none.
  - (a) A ceiling is required on every `caller_type: agent` account; a caller sets another account's ceiling only within its own scope and never its own; a token request with no `scope` receives the account's ceiling; the ceiling covers the admin routes and the client routes alike; and the agent template excludes `tools:user:*`, `tools:rbac:*`, and `tools:bootstrap:*`. *Recommended*.
  - (b) Keep decision 18 as settled and document the gaps.
  - It amends decision 18 and blocks 0195.S1.

- **O30. Where the placement audit writes its findings. (raised in revision 4 by the round-2 reviews; amends decision 16)**
  A read-only CronJob has nowhere to put findings, metrics, alerts, and posture, and Prometheus does not scrape a short-lived Job.
  - (a) A status ConfigMap `lenny-placement-audit-status` **[design]** that the CronJob writes, bound by `resourceNames`, which the gateway reads for posture and from which it publishes the findings as metrics, with a staleness alert `PlacementAuditStale` when the ConfigMap is older than three intervals. *Recommended*: the write is narrow, the gateway already serves posture, and the metrics come from a long-lived process.
  - (b) A Pushgateway that the CronJob pushes to, which the deployer runs.
  - (c) A narrow Postgres role that writes a findings table.
  - It amends decision 16 and blocks the staged edits to 0136 and 0118.

- **O31. Whether step 0195.S13 stays. (raised in revision 4 by the round-2 reviews)**
  0195.S13 guards code that 0195.S7 and 0195.S8 delete, for deployments that do not exist, which "No compatibility machinery" in `.claude/rules/design-principles.md` speaks against. It also names `backups.schedule.enabled`, which is not a Helm value (`charts/lenny/values.yaml` has `backups.onDemand` and `backups.restoreTest`).
  - (a) Drop 0195.S13 and keep filing the P1 and P2 issues. *Recommended*.
  - (b) Keep it, with the Helm value corrected.
  - It blocks 0195.S13.

## Decisions

The owner answered every open question on 2026-12-01, in the owner's words: "0195: go with all your recommendations to the open questions." The same answer asked for deployer operations guidance, which revision 3 designs as LR-16 and whose open questions are O22 to O24 above. Decision n settles On, each as its recommended option; the entries under "Settled open decisions O1 to O21" keep each question's options and recommendation as the record.

1. **Retire `lenny-ops` (O1, 2026-12-01).** Option (a): retire it (review 3 option C); the endpoints move to the gateway, the loops to CronJobs and Jobs, upgrades and drift to Helm, GitOps tools, and `lenny-ctl`, and the MCP server to an optional repository. The owner's words: "0195: go with all your recommendations to the open questions."
2. **No requirement to operate without Kubernetes rights (O2, 2026-12-01).** Option (a): with the gateway up, agents use the admin API for what it serves and Kubernetes rights for restores, logs, and upgrades; with the gateway or Postgres down, they use read-only Kubernetes access and Prometheus. No read path is kept during a Postgres outage. The owner's words: "0195: go with all your recommendations to the open questions."
3. **The MCP management server leaves the core (O3, 2026-12-01).** Option (a): an optional first-party repository generated from the OpenAPI document. The owner's words: "0195: go with all your recommendations to the open questions."
4. **Remediation locks in Postgres alone (O4, 2026-12-01).** Option (a): one Postgres tier with the holder check of decision 11; 0184 is cancelled. The owner's words: "0195: go with all your recommendations to the open questions."
5. **Upgrades with Helm or a GitOps tool (O5, 2026-12-01).** Option (a): `lenny-migrate` stays the pre-upgrade hook, the release-channel check and the upgrade preflight move to `lenny-ctl` and the preflight Job, and §25.8's state machine goes. The owner's words: "0195: go with all your recommendations to the open questions."
6. **Backup and restore leave `lenny-ops` (O6, 2026-12-01).** Option (a): restore becomes a `lenny-ctl` procedure whose Jobs run the erasure reconciler before the gateway scales back up. Its backup half, a chart-rendered CronJob, is superseded by decision 15, which the owner accepted in the same answer. The owner's words: "0195: go with all your recommendations to the open questions."
7. **One webhook engine and the gateway's event stream (O7, 2026-12-01).** Option (a): the gateway serves operational events, and the engine of 0138 R6 with the §14 signature delivers session and operational webhooks. The owner's words: "0195: go with all your recommendations to the open questions."
8. **The billing sink signs with the §14 format (O8, 2026-12-01).** Option (a): `t=,v1=` in place of `sha256=`. The owner's words: "0195: go with all your recommendations to the open questions."
9. **The authentication simplifications (O9, 2026-12-01).** Option (a): AZ-3, AZ-4, AZ-5, and AZ-7 go to the changes they name, AZ-2 goes with change 0196, and AZ-8 goes to the deep-dive reviews of 0124 and 0127; this change carries AZ-1 and AZ-5. The owner's words: "0195: go with all your recommendations to the open questions."
10. **Where the retirement lands (O10, 2026-12-01).** Option (a): this change, which joins the v1 program's `members` in the records step that applies "Edits to other changes". The owner's words: "0195: go with all your recommendations to the open questions."
11. **Which locks are enforced (O11, 2026-12-01).** Option (a): only `platform-admin` locks on `pool:{name}` and `credential-pool:{name}` are enforced; tenant locks are advisory; revoke and security routes and `POST /v1/admin/bootstrap` are exempt; `config:global`, `platform:*`, and `upgrade:platform` leave; the tenant-shard race is stated. The owner's words: "0195: go with all your recommendations to the open questions."
12. **The gateway refuses readiness during an unfinished restore (O12, 2026-12-01).** Option (a): readiness and every route answer `503 RESTORE_INCOMPLETE` while the restore marker says `running`, `failed`, or `abandoned`. The owner's words: "0195: go with all your recommendations to the open questions."
13. **No run of `lockrecovery` for the Postgres-only lock (O13, 2026-12-01).** Option (a): the model is kept as the record of 0184's analysis and FV-4 is withdrawn. The owner's words: "0195: go with all your recommendations to the open questions."
14. **The restore design (O14, 2026-12-01).** Option (a): restore state and the reconciler's inputs live outside the restored data, the load and the reconcile run under separate identities, and each recovery action is a Job bound to an authenticated identity. The owner's words: "0195: go with all your recommendations to the open questions."
15. **Lenny drops its own backup pipeline (O15, 2026-12-01).** Option (a): the deployer backs up Postgres with CloudNativePG, pgBackRest, or a managed point-in-time recovery and the Kubernetes objects with Velero or an export; Lenny keeps the restore contract and the erasure reconciler. The owner's words: "0195: go with all your recommendations to the open questions."
16. **Placement checks in a read-only CronJob (O16, 2026-12-01).** Option (a): a CronJob under a read-only ServiceAccount, outside the enforcing controller. The owner's words: "0195: go with all your recommendations to the open questions."
17. **Runbook metrics on Prometheus (O17, 2026-12-01).** Option (a): a `prometheus` access kind in the runbook format, and the metrics steps rewritten as PromQL. The owner's words: "0195: go with all your recommendations to the open questions."
18. **A scope ceiling per agent account (O18, 2026-12-01).** Option (a): a ceiling on the operator-tenant role row, enforced at issuance and at the gateway. The owner's words: "0195: go with all your recommendations to the open questions."
19. **Upgrade safety steps (O19, 2026-12-01).** Option (a): a pre-upgrade snapshot, a version-drift gauge from the controller with `PlatformVersionDrift`, and a stated CRD upgrade path. Under decision 15 the snapshot is taken with the deployer's backup tool (LR-7). The owner's words: "0195: go with all your recommendations to the open questions."
20. **Capacity and isolation of the operational routes (O20, 2026-12-01).** Option (a): the rules of LR-15. The owner's words: "0195: go with all your recommendations to the open questions."
21. **Escalations leave (O21, 2026-12-01).** Option (a): the route and its store are removed; agents escalate through the deployer's paging or ticketing system. The owner's words: "0195: go with all your recommendations to the open questions."

### Settled open decisions O1 to O21

Each entry is the question as it stood in revision 2, with its options and its recommendation. Each was settled on 2026-12-01 as its recommended option by the owner's answer quoted under "Decisions".

- **O1. Does lenny-ops stay as a separate Deployment? (review 3, Q1) Settled 2026-12-01: (a) (decision 1).**
  - (a) Retire it (review 3 option C): the endpoints move to the gateway, the loops to the controller and to Jobs, upgrades and drift to Helm, GitOps tools, and `lenny-ctl`, and the MCP server to an optional repository. *Recommended*: it removes a second authentication path, changes 0183 and 0184, and the issues "Edits to other changes" lists, and keeps the core small (`.claude/rules/design-principles.md`, "Keep the core small").
  - (b) Keep a smaller `lenny-ops` (option B) for diagnostics, the event stream, backup, restore, and Postgres-only locks.
  - (c) Keep it and fix it (option A): P1 to P16, 0184 with its drain design, and 0183.
  - Every step of this change depends on it. Under (b) or (c) the change is cancelled and the issues of "Issues to file" in `change.md` are filed against `lenny-ops`.

- **O2. Must an external agent be able to operate Lenny without Kubernetes rights? (review 3, Q2, reframed in revision 2) Settled 2026-12-01: (a) (decision 2).**
  Review 3 asked about the gateway-down case alone. Under O1 (a) some losses hold with the gateway up as well, so the question is whether an agent must operate Lenny without Kubernetes rights at all. The losses, by scenario:
  - *Gateway up.* An on-demand backup, a backup verification, a restore, pod logs, the component versions, and every upgrade action need Kubernetes rights, write rights for all but logs and versions. The runbooks call `/v1/admin/backups` in 15 steps and `/v1/admin/restore` in 11 steps with `access: api` (`docs/runbooks/`), and those steps become `kubectl` or `lenny-ctl` steps. §25.1 **The Operational Loop** ("every step an operator takes in every runbook (Section 17.7) can be performed by an API call") becomes false, and the rewrite of §25.1 states the narrower promise.
  - *Gateway down.* An agent with read-only Kubernetes rights and Prometheus sees pods, logs, events, nodes, metrics, and alerts, and cannot read Lenny's records in Postgres and Redis or act ("High-level design" in `change.md`).
  - *Postgres down.* Agents become service accounts of 0143, which hold Lenny-issued tokens. A gateway replica refuses every Lenny-issued token once it cannot rehydrate its revocation cache, about 90 seconds after its last rehydration ([§13.3](../../spec/13_security-model.md#133-credential-flow) **Authoritative durability for revocation.**), including on the health routes and the event buffer. `lenny-ops` rule 5 kept such agents served from its revocation set today. The agent reads Prometheus and Kubernetes instead.
  - *Redis down.* The event stream serves each replica's own buffer, and escalations and webhooks stop (LR-2, LR-3, O21).
  - (a) No: with the gateway up, agents use the admin API for what it still serves and Kubernetes rights for backups, restores, logs, and upgrades; with the gateway or Postgres down, they use read-only Kubernetes access and Prometheus, as the total-outage runbook already requires `kubectl`. *Recommended*: the actions that need Kubernetes rights change Lenny's own Deployments or data, which a Kubernetes role states more precisely than an admin role does.
  - (b) No, and the gateway keeps a read path during a Postgres outage: the health routes, the event buffer, and the event stream accept a Lenny-issued token whose signature verifies and whose `jti` is not in the last revocation set the replica loaded, for a bounded time after the last rehydration, as `lenny-ops` rule 5 does today. It keeps agents served on reads at the cost of a revocation window on those routes.
  - (c) Yes, which requires O1 (b) or (c).
  - It blocks 0195.S12, which rewrites §25.1 **The Operational Loop**, **Design Constraints**, and §25.15. Option (b) adds a step for the read path.

- **O3. The MCP management server. (review 3, Q3) Settled 2026-12-01: (a) (decision 3).**
  - (a) Move it to an optional first-party repository generated from the OpenAPI document, as the client MCP adapter moved. *Recommended*: it is a protocol adapter, and §25.12's "canonical agent interface" contradicts the REST-only decision of 2026-11-14.
  - (b) Keep it in `lenny-ops`.
  - It blocks 0195.S11.

- **O4. Remediation locks. (review 3, Q4) Settled 2026-12-01: (a) (decision 4).**
  - (a) One Postgres tier, with the routes that a lock scope names checking the holder (O11); cancel 0184. *Recommended*: the guarded actions need Postgres, so the Redis and memory tiers coordinate actions that cannot run.
  - (b) A Kubernetes Lease per scope, which survives a Postgres outage through etcd; cancel 0184.
  - (c) Drop locks; restore keeps a singleton row of its own state.
  - (d) Keep three tiers and build 0184 with the drain design.
  - It blocks 0195.S4 and 0195.S8. Under (a), (b), or (c), FV-4 leaves "Formal verifications owed before M3" ("Validation owed" in `steps.md`).

- **O5. Upgrades. (review 3, Q5) Settled 2026-12-01: (a) (decision 5).**
  - (a) Helm or a GitOps tool performs upgrades; `lenny-migrate` runs as a pre-upgrade hook, which the chart already renders; the release-channel check and the upgrade preflight move to `lenny-ctl` and the preflight Job; §25.8's state machine goes. *Recommended*: the code already leaves every mutation to the operator (`pkg/ops/upgradeservice/upgradeservice.go`), and an in-cluster patcher of Deployments conflicts with Helm and GitOps ownership.
  - (b) Build the executing orchestrator §25.8 describes.
  - (c) Keep the record-keeping orchestrator and rewrite §25.8 to describe it.
  - It blocks 0195.S9.

- **O6. Backup and restore. (review 3, Q6) Settled 2026-12-01: (a) (decision 6).**
  - (a) A chart-rendered backup CronJob, and a `lenny-ctl restore` procedure whose restore Job runs the erasure reconciler before the gateway scales back up. *Recommended* under O1 (a).
  - (b) Keep them in a smaller `lenny-ops`.
  - Under either option, P1 and P2 are filed as high ("Issues to file" in `change.md`). It blocks 0195.S7 and 0195.S8.

- **O7. Operational events and webhooks. (review 3, Q7) Settled 2026-12-01: (a) (decision 7).**
  - (a) The gateway serves operational events, and one delivery engine (0138 R6) with §14's signature delivers session and operational webhooks. *Recommended*: one engine, one signature, and one set of SSRF rules.
  - (b) Keep two engines.
  - It blocks 0195.S3 and 0195.S5.

- **O8. The billing sink's signature format. (review 3, Q8, AZ-6) Settled 2026-12-01: (a) (decision 8).**
  - (a) Move it to §14's `t=,v1=` format. *Recommended*: receivers need one verifier, and the timestamp gives a replay window.
  - (b) Keep `sha256=` for compatibility with existing receivers. `pkg/billing/billingsink` chose it to match "the de-facto" receivers; Lenny has no deployments to keep compatible (`.claude/rules/design-principles.md`, "No compatibility machinery").
  - It blocks 0195.S6.

- **O9. The authentication simplifications. (review 3, Q9) Settled 2026-12-01: (a) (decision 9).**
  - (a) Accept AZ-3, AZ-4, AZ-5, and AZ-7 into the changes they name, take AZ-2 with review 4 (change 0196), and take AZ-8 into the deep-dive reviews of 0124 and 0127. *Recommended*. This change carries AZ-1 and AZ-5; the others are outside its scope.
  - (b) Accept AZ-5 and AZ-7 only, the edits that remove a contradiction.
  - (c) Defer them all. P12 then stays an open conflict between §25.1 and 0149, recorded as an open decision on 0149.
  - Its AZ-5 part blocks 0195.S1. Under (c), 0195.S1 is dropped and §25.1 keeps its text until the owner decides P12.

- **O10. Where the retirement of lenny-ops lands. (review 3, Q10) Settled 2026-12-01: (a) (decision 10).**
  - (a) This change, for the removal and the moves, with the authentication items in 0138, 0143, and 0149, and the change joins the v1 program's `members`. *Recommended*: the removal touches code no member edits and needs design decisions, which meets the bar of decision 14 of the v1 program for a new change.
  - (b) Spread the moves across the changes that already touch each feature, such as 0138 for webhooks and 0136 for the checks, and cancel this change.
  - It blocks placing any step of this change in a milestone.

- **O11. Which locks are enforced, and on which routes. (raised by this draft; part of O4 (a); reworked in revision 2) Settled 2026-12-01: (a) (decision 11).**
  The §25.4 scope table lets a `tenant-admin` lock `pool:{name}` when the pool is shared with its tenant. Pools are platform-global and reach tenants through `pool_tenant_access` (§4.0), so an enforced tenant lock would block platform writes to a shared pool, could be extended without limit, and could steal a platform admin's lock. Today `pkg/ops/opsserver/schema.go` admits only `platform-admin` to the lock routes. Emergency routes such as `POST /v1/admin/credential-pools/{name}/revoke` and `/credentials/{credId}/revoke` must not wait for a lock. Credential pools are tenant-sharded (§12.6), so a lock row and a guarded write can sit in different databases. `config:global` names no mutating route once LR-7 removes the config apply proxy. `POST /v1/admin/bootstrap`, which the chart's bootstrap Job and `lenny-ctl bootstrap` call, is not placed, and neither are `platform:*` and `upgrade:platform`.
  - (a) Only `platform-admin` locks are enforced. A `tenant-admin` lock stays advisory and never blocks, extends past, or steals a `platform-admin` lock or a call by the chart's bootstrap Job. The guarded routes are the mutating routes of `pool:{name}` and `credential-pool:{name}`, except the revoke and security routes, which are exempt. `config:global`, `platform:*`, and `upgrade:platform` leave the scope list. `POST /v1/admin/bootstrap` is not guarded, because it is the declared-state path that a GitOps reconcile runs. The check and the write share one transaction where both rows are in the platform database; for a credential pool on a tenant shard, the check runs in its own transaction immediately before the write, and the race window is stated as the time between them. *Recommended*: it keeps the guard where agents remediate, cannot be turned against platform operators, and states its one race.
  - (b) Only `restore:platform` is enforced, and every other scope stays a voluntary protocol between agents, as the tree has it (P4).
  - (c) Every scope is enforced on every route of its resource, including session and tenant routes, with the §25.4 scope table as it stands.
  - It blocks 0195.S4. The holder check is not modelled, which raises the value of O13 (b).

- **O12. Whether the gateway refuses readiness after a failed restore. (raised by this draft; part of O6 (a)) Settled 2026-12-01: (a) (decision 12).**
  - (a) The gateway refuses readiness, and its routes answer `503 RESTORE_INCOMPLETE`, while the newest restore marker is `running`, `failed`, or `abandoned`; only a restore that completes, through `lenny-ctl restore resume` or a new restore, clears it. Where the marker lives is O14. *Recommended*: a manual `kubectl scale` cannot then serve restored data that the erasure replay has not cleaned, which makes §12.8 **Readiness gating (fail-closed)** hold whatever the operator does.
  - (b) Only `lenny-ctl restore` controls the scale-up; a gateway started by hand during a failed restore serves.
  - It blocks 0195.S8.

- **O13. Whether the `lockrecovery` model checks the Postgres-only lock before O4 is settled. (raised by this draft; "Formal models first" in `.claude/rules/working-practices.md`) Settled 2026-12-01: (a) (decision 13).**
  - (a) No run. O4 (a) removes every rule the model describes (the Redis and in-memory tiers, the epochs, the reconciliation pass, and split-brain detection), so no configuration checks a rule that survives. The model's README records that change 0195 retires the design it models and that it stays as the record of 0184's analysis, and FV-4 leaves "Formal verifications owed before M3". *Recommended*: with one store, mutual exclusion is the uniqueness of the scope row and the expiry check on the Postgres clock, which the `component` test of concurrent acquires covers.
  - (b) Add a design `"pgonly"` to `tests/formal/lockrecovery/` with one row per scope, its TTL, steal, and `503` during a Postgres outage, and the holder check of O11 followed by the guarded write, and run `Mutex` and `NoLostRelease` before O4 is recorded as decided. It is worth more if O11 (a) is chosen, because the holder check and a write on a tenant shard sit in separate transactions.
  - It blocks 0195.S4 under (b).

- **O14. The restore design. (raised in revision 2 by the reviews of 2026-12-01; part of O6 (a) and O12) Settled 2026-12-01: (a) (decision 14).**
  LR-6 as drafted reloads the live database, and the review found these defects in it. (i) `ops_restore_state`, `ops_remediation_locks`, `ops_backups`, and `audit_log` live in `PlatformPostgres()` and are in every dump, so loading the backup replaces the `running` restore record, the `restore:platform` lock, the recorded replica counts, the pre-restore backup's row (which `docs/runbooks/pre-restore-backup-retention.md` relies on), and the rows of later backups, whose archives then never expire and keep erased data past `retainDays`; a Job that dies after the load leaves a backup-era record, and O12's gate passes. (ii) [§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) **Post-restore reconciler** phase 1 scans the restored `audit_log` for `gdpr.%` receipts newer than `backupTakenAt`, which the restored data cannot contain, and phase 2's ledger watermark is always at or before `backupTakenAt`, so the gate always blocks and, after `confirm-legal-hold-ledger`, nothing is replayed; `pkg/ops/backup/postrestore.go` has the same defect. (iii) `abandon` sets `abandoned`, which O12 does not gate, so the gateway becomes ready over unreconciled data, and the old lock row blocks the next restore unless stolen. (iv) `resume`, `confirm-legal-hold-ledger`, `abandon`, and `restore status` run while the gateway is down, verify no Lenny identity, and record a self-asserted actor, while §12.8 requires `platform-admin`. (v) One Job holding `pg_restore` owner rights and the erasure grant with receipt signing is an adversary that the `auditchain` model excludes: its `dba` role has "No KMS grant" (`tests/formal/auditchain/README.md`; FV-3). Today no live restore exists: `pkg/ops/backup/runner/restoreexec.go` restores into the scratch database of the test restore, and `cmd/lenny-backup` has no `restore` mode, although `pkg/ops/backup/k8slauncher` passes `--mode=restore`.
  - (a) Restore state and the reconciler's inputs live outside the restored data. Before the load, the procedure exports from the live database every `gdpr.*` receipt and every `legal_hold.set` and `legal_hold.cleared` event newer than `backupTakenAt`, and the current legal-hold columns, or reads them from the pre-restore backup of step 3. The restore marker is a Kubernetes object that the gateway's readiness reads, failing closed when it cannot read it. The load Job first re-asserts the `running` record and re-inserts the pre-restore and later `ops_backups` rows. `abandoned` keeps the gateway unready until a later restore completes. The reconciler runs as a separate Job, under an identity separate from the load's. Each recovery action (`resume`, `confirm-legal-hold-ledger`, `abandon`) is a Job bound to an authenticated identity: a short-lived signed `platform-admin` token that `lenny-ctl` obtains and the Job verifies offline, or the Kubernetes user that a SubjectAccessReview names, documented as the attested identity. An `e2e_kind` case kills the Job between the load and the reconcile. *Recommended*: each defect above is closed by one of these parts, and no Job holds both the owner rights and the signing grant.
  - (b) Keep §12.8 as it stands and fix only the reconciler's inputs (ii).
  - (c) Keep one Job for the load and the reconcile, and first run `auditchain` with a `dba` that holds a KMS grant ("Formal models first" in `.claude/rules/working-practices.md`).
  - Whatever the answer, the §12.8 phase 1 and phase 2 defect is filed ("Issues to file" in `change.md`). It blocks 0195.S8 and depends on O15.

- **O15. Whether Lenny keeps its own backup pipeline. (raised in revision 2 by the reviews of 2026-12-01) Settled 2026-12-01: (a) (decision 15).**
  The runner holds each `pg_dump` in a `bytes.Buffer` and builds the tar in memory (`pkg/ops/backup/runner/exec.go`), the restore works from `[][]byte`, and the recovery point equals the schedule. [§12.3](../../spec/12_storage-architecture.md) already states "Daily base backups + continuous WAL archival", and the chart deploys CloudNativePG when `postgres.deploy` is true. Review 7b (other dependencies), section 7, names the backup pipeline as the largest overlap with existing tools.
  - (a) Lenny drops its own backup pipeline. The deployer backs up Postgres with CloudNativePG, pgBackRest, or a managed point-in-time recovery, and the Kubernetes objects with Velero or an export. Lenny keeps the restore contract and the erasure reconciler, which runs as a Job after any restore while the gateway is held unready (O12, O14), and documents the procedure. *Recommended*: the tools named give a recovery point measured in seconds, stream rather than buffer, and are maintained by others; Lenny's own obligation is the erasure replay.
  - (b) Keep Lenny's pipeline (0195.S7 and 0195.S8) with the fixes of revision 2.
  - It blocked 0195.S7 and 0195.S8. Revision 2 of `change.md` wrote LR-5 and LR-6 for (b); revision 3 rewrote them for (a).

- **O16. Where the continuous placement checks run. (raised in revision 2 by the reviews of 2026-12-01; amends 0136 D23) Settled 2026-12-01: (a) (decision 16).**
  `proposals/0001_new_runtime-isolation-placement-auditor.md` keeps the checks outside the enforcing controller on purpose ("a fault in the WarmPoolController cannot blind detection"), and one check audits the controller's own pods.
  - (a) A CronJob under a read-only ServiceAccount, as LR-9 does for the egress probes. *Recommended*: the auditor stays independent of what it audits.
  - (b) The controller, as revision 1 drafted.
  - It blocks the staged edits to 0136 and 0118.

- **O17. Metrics queries in the runbooks. (raised in revision 2 by the reviews of 2026-12-01) Settled 2026-12-01: (a) (decision 17).**
  40 runbooks hold 98 steps that call `GET /v1/admin/metrics?q=...`, which no code under `pkg/` or `cmd/` and no section of `spec/` defines.
  - (a) Add a `prometheus` access kind to the runbook format of §25.7 and rewrite those steps as PromQL against Prometheus. *Recommended*: LR-9 makes Prometheus own aggregation, and the route never existed.
  - (b) Define a metrics query route on the gateway.
  - An issue is filed under either option ("Issues to file"). It blocks the documentation part of 0195.S2.

- **O18. The scope ceiling of an agent's account. (raised in revision 2 by the reviews of 2026-12-01; LR-11) Settled 2026-12-01: (a) (decision 18).**
  Under AZ-5 an agent is a service account of the operator tenant, so a leaked credential yields an unscoped `platform-admin` token, and narrowing becomes something the agent does to itself. Today an IdP-issued agent token can carry a scope ceiling the deployer sets, and 0149 still honors an IdP `scope` claim filtered to `tools:` values.
  - (a) A per-account scope ceiling on the operator-tenant role row, enforced when the token is issued and at the gateway. *Recommended*: the ceiling is set by an administrator rather than by the agent.
  - (b) Keep the IdP-asserted scope as the documented ceiling, for agents whose account the IdP issues.
  - It blocks 0195.S1.

- **O19. What replaces the upgrade safety steps. (raised in revision 2 by the reviews of 2026-12-01; LR-7) Settled 2026-12-01: (a) (decision 19).**
  §25.8 Phase 1 took a backup before the migrations, and §25.15 Path E restores from `pre_upgrade_backup_id`; LR-7 adds no pre-upgrade backup. CRDs under `charts/lenny/crds/` are never upgraded by `helm upgrade` (`docs/runbooks/crd-upgrade.md`), and revision 1 removed `PlatformVersionDrift`.
  - (a) A pre-upgrade backup hook Job with a weight below `-5` when backups are enabled, or, under O15 (a), a documented pre-upgrade snapshot step; a version-drift gauge published by the controller with `PlatformVersionDrift` kept; and a stated CRD upgrade path for Helm and for GitOps tools. *Recommended*.
  - (b) No pre-upgrade backup; the documentation tells the operator to take one.
  - It blocks 0195.S9.

- **O20. Capacity and isolation of the gateway's operational routes. (raised in revision 2 by the reviews of 2026-12-01) Settled 2026-12-01: (a) (decision 20).**
  §25.15 "Gateway overloaded" relied on `lenny-ops` having its own resources. The §25.4 per-account rate limit (20 per second, burst 50) is deleted with nothing in its place. SSE connections, webhook delivery, Prometheus and Kubernetes queries, and diagnostic joins share the gateway's memory and connection pools, the gateway needs egress to Prometheus on 9090 (no §13.2 row), and the admin routes share the client Ingress.
  - (a) A capacity and isolation section (LR-15 in `change.md`): an optional admin Ingress split by path, explicit rate limits on the operational routes, one stream reader per replica fanning out in process with per-principal and per-replica SSE caps that answer `429`, the Prometheus egress rule, and a replacement for the boundary test that `tests/e2e_cloud/agent_objectstore_egress_test.go` makes of `lenny-ops`. *Recommended*.
  - (b) No limits beyond the gateway's existing rate limits; the documentation states the shared budget.
  - It blocks 0195.S2, 0195.S3, and 0195.S5.

- **O21. Escalations. (raised in revision 2 by the reviews of 2026-12-01; LR-4) Settled 2026-12-01: (a) (decision 21).**
  As drafted, an escalation is only a stream event, trimmed by `MAXLEN`, lost when no subscriber reads it, refused with `503` during a Redis outage, and not audited.
  - (a) Drop the route; an agent escalates through the deployer's paging or ticketing system, as the worked example already does. *Recommended*: the drafted route stores nothing and loses events without a subscriber, while the deployer's system keeps and acknowledges each escalation.
  - (b) Keep the route and write an `escalation.created` audit event beside the stream event.
  - It blocks 0195.S4.
