# Decisions: 0195 Retire lenny-ops

## Open decisions

Raised on 2026-12-01 when the change was drafted. O1 to O10 are the questions Q1 to Q10 of review 3 (`scratchpad/pre-sequencing/3-lenny-ops.md`, section 8), each with the review's options and the recommended option first. O11 to O13 are questions the draft raised in revision 1, and O14 to O21 came from the reviews of revision 2. The owner's direction of 2026-12-01 accepts no option yet ("I'm generally inclined to accept your recommendations. However, I want to proceed cautiously"), so `change.md` is written on the recommended options and names the decision each part depends on.

- **O1. Does lenny-ops stay as a separate Deployment? (review 3, Q1)**
  - (a) Retire it (review 3 option C): the endpoints move to the gateway, the loops to the controller and to Jobs, upgrades and drift to Helm, GitOps tools, and `lenny-ctl`, and the MCP server to an optional repository. *Recommended*: it removes a second authentication path, changes 0183 and 0184, and the issues "Edits to other changes" lists, and keeps the core small (`.claude/rules/design-principles.md`, "Keep the core small").
  - (b) Keep a smaller `lenny-ops` (option B) for diagnostics, the event stream, backup, restore, and Postgres-only locks.
  - (c) Keep it and fix it (option A): P1 to P16, 0184 with its drain design, and 0183.
  - Every step of this change depends on it. Under (b) or (c) the change is cancelled and the issues of "Issues to file" in `change.md` are filed against `lenny-ops`.

- **O2. Must an external agent be able to operate Lenny without Kubernetes rights? (review 3, Q2, reframed in revision 2)**
  Review 3 asked about the gateway-down case alone. Under O1 (a) some losses hold with the gateway up as well, so the question is whether an agent must operate Lenny without Kubernetes rights at all. The losses, by scenario:
  - *Gateway up.* An on-demand backup, a backup verification, a restore, pod logs, the component versions, and every upgrade action need Kubernetes rights, write rights for all but logs and versions. The runbooks call `/v1/admin/backups` in 15 steps and `/v1/admin/restore` in 11 steps with `access: api` (`docs/runbooks/`), and those steps become `kubectl` or `lenny-ctl` steps. §25.1 **The Operational Loop** ("every step an operator takes in every runbook (Section 17.7) can be performed by an API call") becomes false, and the rewrite of §25.1 states the narrower promise.
  - *Gateway down.* An agent with read-only Kubernetes rights and Prometheus sees pods, logs, events, nodes, metrics, and alerts, and cannot read Lenny's records in Postgres and Redis or act ("High-level design" in `change.md`).
  - *Postgres down.* Agents become service accounts of 0143, which hold Lenny-issued tokens. A gateway replica refuses every Lenny-issued token once it cannot rehydrate its revocation cache, about 90 seconds after its last rehydration ([§13.3](../../spec/13_security-model.md#133-credential-flow) **Authoritative durability for revocation.**), including on the health routes and the event buffer. `lenny-ops` rule 5 kept such agents served from its revocation set today. The agent reads Prometheus and Kubernetes instead.
  - *Redis down.* The event stream serves each replica's own buffer, and escalations and webhooks stop (LR-2, LR-3, O21).
  - (a) No: with the gateway up, agents use the admin API for what it still serves and Kubernetes rights for backups, restores, logs, and upgrades; with the gateway or Postgres down, they use read-only Kubernetes access and Prometheus, as the total-outage runbook already requires `kubectl`. *Recommended*: the actions that need Kubernetes rights change Lenny's own Deployments or data, which a Kubernetes role states more precisely than an admin role does.
  - (b) No, and the gateway keeps a read path during a Postgres outage: the health routes, the event buffer, and the event stream accept a Lenny-issued token whose signature verifies and whose `jti` is not in the last revocation set the replica loaded, for a bounded time after the last rehydration, as `lenny-ops` rule 5 does today. It keeps agents served on reads at the cost of a revocation window on those routes.
  - (c) Yes, which requires O1 (b) or (c).
  - It blocks 0195.S12, which rewrites §25.1 **The Operational Loop**, **Design Constraints**, and §25.15. Option (b) adds a step for the read path.

- **O3. The MCP management server. (review 3, Q3)**
  - (a) Move it to an optional first-party repository generated from the OpenAPI document, as the client MCP adapter moved. *Recommended*: it is a protocol adapter, and §25.12's "canonical agent interface" contradicts the REST-only decision of 2026-11-14.
  - (b) Keep it in `lenny-ops`.
  - It blocks 0195.S11.

- **O4. Remediation locks. (review 3, Q4)**
  - (a) One Postgres tier, with the routes that a lock scope names checking the holder (O11); cancel 0184. *Recommended*: the guarded actions need Postgres, so the Redis and memory tiers coordinate actions that cannot run.
  - (b) A Kubernetes Lease per scope, which survives a Postgres outage through etcd; cancel 0184.
  - (c) Drop locks; restore keeps a singleton row of its own state.
  - (d) Keep three tiers and build 0184 with the drain design.
  - It blocks 0195.S4 and 0195.S8. Under (a), (b), or (c), FV-4 leaves "Formal verifications owed before M3" ("Validation owed" in `steps.md`).

- **O5. Upgrades. (review 3, Q5)**
  - (a) Helm or a GitOps tool performs upgrades; `lenny-migrate` runs as a pre-upgrade hook, which the chart already renders; the release-channel check and the upgrade preflight move to `lenny-ctl` and the preflight Job; §25.8's state machine goes. *Recommended*: the code already leaves every mutation to the operator (`pkg/ops/upgradeservice/upgradeservice.go`), and an in-cluster patcher of Deployments conflicts with Helm and GitOps ownership.
  - (b) Build the executing orchestrator §25.8 describes.
  - (c) Keep the record-keeping orchestrator and rewrite §25.8 to describe it.
  - It blocks 0195.S9.

- **O6. Backup and restore. (review 3, Q6)**
  - (a) A chart-rendered backup CronJob, and a `lenny-ctl restore` procedure whose restore Job runs the erasure reconciler before the gateway scales back up. *Recommended* under O1 (a).
  - (b) Keep them in a smaller `lenny-ops`.
  - Under either option, P1 and P2 are filed as high ("Issues to file" in `change.md`). It blocks 0195.S7 and 0195.S8.

- **O7. Operational events and webhooks. (review 3, Q7)**
  - (a) The gateway serves operational events, and one delivery engine (0138 R6) with §14's signature delivers session and operational webhooks. *Recommended*: one engine, one signature, and one set of SSRF rules.
  - (b) Keep two engines.
  - It blocks 0195.S3 and 0195.S5.

- **O8. The billing sink's signature format. (review 3, Q8, AZ-6)**
  - (a) Move it to §14's `t=,v1=` format. *Recommended*: receivers need one verifier, and the timestamp gives a replay window.
  - (b) Keep `sha256=` for compatibility with existing receivers. `pkg/billing/billingsink` chose it to match "the de-facto" receivers; Lenny has no deployments to keep compatible (`.claude/rules/design-principles.md`, "No compatibility machinery").
  - It blocks 0195.S6.

- **O9. The authentication simplifications. (review 3, Q9)**
  - (a) Accept AZ-3, AZ-4, AZ-5, and AZ-7 into the changes they name, take AZ-2 with review 4 (change 0196), and take AZ-8 into the deep-dive reviews of 0124 and 0127. *Recommended*. This change carries AZ-1 and AZ-5; the others are outside its scope.
  - (b) Accept AZ-5 and AZ-7 only, the edits that remove a contradiction.
  - (c) Defer them all. P12 then stays an open conflict between §25.1 and 0149, recorded as an open decision on 0149.
  - Its AZ-5 part blocks 0195.S1. Under (c), 0195.S1 is dropped and §25.1 keeps its text until the owner decides P12.

- **O10. Where the retirement of lenny-ops lands. (review 3, Q10)**
  - (a) This change, for the removal and the moves, with the authentication items in 0138, 0143, and 0149, and the change joins the v1 program's `members`. *Recommended*: the removal touches code no member edits and needs design decisions, which meets the bar of decision 14 of the v1 program for a new change.
  - (b) Spread the moves across the changes that already touch each feature, such as 0138 for webhooks and 0136 for the checks, and cancel this change.
  - It blocks placing any step of this change in a milestone.

- **O11. Which locks are enforced, and on which routes. (raised by this draft; part of O4 (a); reworked in revision 2)**
  The §25.4 scope table lets a `tenant-admin` lock `pool:{name}` when the pool is shared with its tenant. Pools are platform-global and reach tenants through `pool_tenant_access` (§4.0), so an enforced tenant lock would block platform writes to a shared pool, could be extended without limit, and could steal a platform admin's lock. Today `pkg/ops/opsserver/schema.go` admits only `platform-admin` to the lock routes. Emergency routes such as `POST /v1/admin/credential-pools/{name}/revoke` and `/credentials/{credId}/revoke` must not wait for a lock. Credential pools are tenant-sharded (§12.6), so a lock row and a guarded write can sit in different databases. `config:global` names no mutating route once LR-7 removes the config apply proxy. `POST /v1/admin/bootstrap`, which the chart's bootstrap Job and `lenny-ctl bootstrap` call, is not placed, and neither are `platform:*` and `upgrade:platform`.
  - (a) Only `platform-admin` locks are enforced. A `tenant-admin` lock stays advisory and never blocks, extends past, or steals a `platform-admin` lock or a call by the chart's bootstrap Job. The guarded routes are the mutating routes of `pool:{name}` and `credential-pool:{name}`, except the revoke and security routes, which are exempt. `config:global`, `platform:*`, and `upgrade:platform` leave the scope list. `POST /v1/admin/bootstrap` is not guarded, because it is the declared-state path that a GitOps reconcile runs. The check and the write share one transaction where both rows are in the platform database; for a credential pool on a tenant shard, the check runs in its own transaction immediately before the write, and the race window is stated as the time between them. *Recommended*: it keeps the guard where agents remediate, cannot be turned against platform operators, and states its one race.
  - (b) Only `restore:platform` is enforced, and every other scope stays a voluntary protocol between agents, as the tree has it (P4).
  - (c) Every scope is enforced on every route of its resource, including session and tenant routes, with the §25.4 scope table as it stands.
  - It blocks 0195.S4. The holder check is not modelled, which raises the value of O13 (b).

- **O12. Whether the gateway refuses readiness after a failed restore. (raised by this draft; part of O6 (a))**
  - (a) The gateway refuses readiness, and its routes answer `503 RESTORE_INCOMPLETE`, while the newest restore marker is `running`, `failed`, or `abandoned`; only a restore that completes, through `lenny-ctl restore resume` or a new restore, clears it. Where the marker lives is O14. *Recommended*: a manual `kubectl scale` cannot then serve restored data that the erasure replay has not cleaned, which makes §12.8 **Readiness gating (fail-closed)** hold whatever the operator does.
  - (b) Only `lenny-ctl restore` controls the scale-up; a gateway started by hand during a failed restore serves.
  - It blocks 0195.S8.

- **O13. Whether the `lockrecovery` model checks the Postgres-only lock before O4 is settled. (raised by this draft; "Formal models first" in `.claude/rules/working-practices.md`)**
  - (a) No run. O4 (a) removes every rule the model describes (the Redis and in-memory tiers, the epochs, the reconciliation pass, and split-brain detection), so no configuration checks a rule that survives. The model's README records that change 0195 retires the design it models and that it stays as the record of 0184's analysis, and FV-4 leaves "Formal verifications owed before M3". *Recommended*: with one store, mutual exclusion is the uniqueness of the scope row and the expiry check on the Postgres clock, which the `component` test of concurrent acquires covers.
  - (b) Add a design `"pgonly"` to `tests/formal/lockrecovery/` with one row per scope, its TTL, steal, and `503` during a Postgres outage, and the holder check of O11 followed by the guarded write, and run `Mutex` and `NoLostRelease` before O4 is recorded as decided. It is worth more if O11 (a) is chosen, because the holder check and a write on a tenant shard sit in separate transactions.
  - It blocks 0195.S4 under (b).

- **O14. The restore design. (raised in revision 2 by the reviews of 2026-12-01; part of O6 (a) and O12)**
  LR-6 as drafted reloads the live database, and the review found these defects in it. (i) `ops_restore_state`, `ops_remediation_locks`, `ops_backups`, and `audit_log` live in `PlatformPostgres()` and are in every dump, so loading the backup replaces the `running` restore record, the `restore:platform` lock, the recorded replica counts, the pre-restore backup's row (which `docs/runbooks/pre-restore-backup-retention.md` relies on), and the rows of later backups, whose archives then never expire and keep erased data past `retainDays`; a Job that dies after the load leaves a backup-era record, and O12's gate passes. (ii) [§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) **Post-restore reconciler** phase 1 scans the restored `audit_log` for `gdpr.%` receipts newer than `backupTakenAt`, which the restored data cannot contain, and phase 2's ledger watermark is always at or before `backupTakenAt`, so the gate always blocks and, after `confirm-legal-hold-ledger`, nothing is replayed; `pkg/ops/backup/postrestore.go` has the same defect. (iii) `abandon` sets `abandoned`, which O12 does not gate, so the gateway becomes ready over unreconciled data, and the old lock row blocks the next restore unless stolen. (iv) `resume`, `confirm-legal-hold-ledger`, `abandon`, and `restore status` run while the gateway is down, verify no Lenny identity, and record a self-asserted actor, while §12.8 requires `platform-admin`. (v) One Job holding `pg_restore` owner rights and the erasure grant with receipt signing is an adversary that the `auditchain` model excludes: its `dba` role has "No KMS grant" (`tests/formal/auditchain/README.md`; FV-3). Today no live restore exists: `pkg/ops/backup/runner/restoreexec.go` restores into the scratch database of the test restore, and `cmd/lenny-backup` has no `restore` mode, although `pkg/ops/backup/k8slauncher` passes `--mode=restore`.
  - (a) Restore state and the reconciler's inputs live outside the restored data. Before the load, the procedure exports from the live database every `gdpr.*` receipt and every `legal_hold.set` and `legal_hold.cleared` event newer than `backupTakenAt`, and the current legal-hold columns, or reads them from the pre-restore backup of step 3. The restore marker is a Kubernetes object that the gateway's readiness reads, failing closed when it cannot read it. The load Job first re-asserts the `running` record and re-inserts the pre-restore and later `ops_backups` rows. `abandoned` keeps the gateway unready until a later restore completes. The reconciler runs as a separate Job, under an identity separate from the load's. Each recovery action (`resume`, `confirm-legal-hold-ledger`, `abandon`) is a Job bound to an authenticated identity: a short-lived signed `platform-admin` token that `lenny-ctl` obtains and the Job verifies offline, or the Kubernetes user that a SubjectAccessReview names, documented as the attested identity. An `e2e_kind` case kills the Job between the load and the reconcile. *Recommended*: each defect above is closed by one of these parts, and no Job holds both the owner rights and the signing grant.
  - (b) Keep §12.8 as it stands and fix only the reconciler's inputs (ii).
  - (c) Keep one Job for the load and the reconcile, and first run `auditchain` with a `dba` that holds a KMS grant ("Formal models first" in `.claude/rules/working-practices.md`).
  - Whatever the answer, the §12.8 phase 1 and phase 2 defect is filed ("Issues to file" in `change.md`). It blocks 0195.S8 and depends on O15.

- **O15. Whether Lenny keeps its own backup pipeline. (raised in revision 2 by the reviews of 2026-12-01)**
  The runner holds each `pg_dump` in a `bytes.Buffer` and builds the tar in memory (`pkg/ops/backup/runner/exec.go`), the restore works from `[][]byte`, and the recovery point equals the schedule. [§12.3](../../spec/12_storage-architecture.md) already states "Daily base backups + continuous WAL archival", and the chart deploys CloudNativePG when `postgres.deploy` is true. Review 7b (other dependencies), section 7, names the backup pipeline as the largest overlap with existing tools.
  - (a) Lenny drops its own backup pipeline. The deployer backs up Postgres with CloudNativePG, pgBackRest, or a managed point-in-time recovery, and the Kubernetes objects with Velero or an export. Lenny keeps the restore contract and the erasure reconciler, which runs as a Job after any restore while the gateway is held unready (O12, O14), and documents the procedure. *Recommended*: the tools named give a recovery point measured in seconds, stream rather than buffer, and are maintained by others; Lenny's own obligation is the erasure replay.
  - (b) Keep Lenny's pipeline (0195.S7 and 0195.S8) with the fixes of revision 2.
  - It blocks 0195.S7 and 0195.S8. `change.md` writes LR-5 and LR-6 for (b) and states what (a) changes.

- **O16. Where the continuous placement checks run. (raised in revision 2 by the reviews of 2026-12-01; amends 0136 D23)**
  `proposals/0001_new_runtime-isolation-placement-auditor.md` keeps the checks outside the enforcing controller on purpose ("a fault in the WarmPoolController cannot blind detection"), and one check audits the controller's own pods.
  - (a) A CronJob under a read-only ServiceAccount, as LR-9 does for the egress probes. *Recommended*: the auditor stays independent of what it audits.
  - (b) The controller, as revision 1 drafted.
  - It blocks the staged edits to 0136 and 0118.

- **O17. Metrics queries in the runbooks. (raised in revision 2 by the reviews of 2026-12-01)**
  40 runbooks hold 98 steps that call `GET /v1/admin/metrics?q=...`, which no code under `pkg/` or `cmd/` and no section of `spec/` defines.
  - (a) Add a `prometheus` access kind to the runbook format of §25.7 and rewrite those steps as PromQL against Prometheus. *Recommended*: LR-9 makes Prometheus own aggregation, and the route never existed.
  - (b) Define a metrics query route on the gateway.
  - An issue is filed under either option ("Issues to file"). It blocks the documentation part of 0195.S2.

- **O18. The scope ceiling of an agent's account. (raised in revision 2 by the reviews of 2026-12-01; LR-11)**
  Under AZ-5 an agent is a service account of the operator tenant, so a leaked credential yields an unscoped `platform-admin` token, and narrowing becomes something the agent does to itself. Today an IdP-issued agent token can carry a scope ceiling the deployer sets, and 0149 still honors an IdP `scope` claim filtered to `tools:` values.
  - (a) A per-account scope ceiling on the operator-tenant role row, enforced when the token is issued and at the gateway. *Recommended*: the ceiling is set by an administrator rather than by the agent.
  - (b) Keep the IdP-asserted scope as the documented ceiling, for agents whose account the IdP issues.
  - It blocks 0195.S1.

- **O19. What replaces the upgrade safety steps. (raised in revision 2 by the reviews of 2026-12-01; LR-7)**
  §25.8 Phase 1 took a backup before the migrations, and §25.15 Path E restores from `pre_upgrade_backup_id`; LR-7 adds no pre-upgrade backup. CRDs under `charts/lenny/crds/` are never upgraded by `helm upgrade` (`docs/runbooks/crd-upgrade.md`), and revision 1 removed `PlatformVersionDrift`.
  - (a) A pre-upgrade backup hook Job with a weight below `-5` when backups are enabled, or, under O15 (a), a documented pre-upgrade snapshot step; a version-drift gauge published by the controller with `PlatformVersionDrift` kept; and a stated CRD upgrade path for Helm and for GitOps tools. *Recommended*.
  - (b) No pre-upgrade backup; the documentation tells the operator to take one.
  - It blocks 0195.S9.

- **O20. Capacity and isolation of the gateway's operational routes. (raised in revision 2 by the reviews of 2026-12-01)**
  §25.15 "Gateway overloaded" relied on `lenny-ops` having its own resources. The §25.4 per-account rate limit (20 per second, burst 50) is deleted with nothing in its place. SSE connections, webhook delivery, Prometheus and Kubernetes queries, and diagnostic joins share the gateway's memory and connection pools, the gateway needs egress to Prometheus on 9090 (no §13.2 row), and the admin routes share the client Ingress.
  - (a) A capacity and isolation section (LR-15 in `change.md`): an optional admin Ingress split by path, explicit rate limits on the operational routes, one stream reader per replica fanning out in process with per-principal and per-replica SSE caps that answer `429`, the Prometheus egress rule, and a replacement for the boundary test that `tests/e2e_cloud/agent_objectstore_egress_test.go` makes of `lenny-ops`. *Recommended*.
  - (b) No limits beyond the gateway's existing rate limits; the documentation states the shared budget.
  - It blocks 0195.S2, 0195.S3, and 0195.S5.

- **O21. Escalations. (raised in revision 2 by the reviews of 2026-12-01; LR-4)**
  As drafted, an escalation is only a stream event, trimmed by `MAXLEN`, lost when no subscriber reads it, refused with `503` during a Redis outage, and not audited.
  - (a) Drop the route; an agent escalates through the deployer's paging or ticketing system, as the worked example already does. *Recommended*: the drafted route stores nothing and loses events without a subscriber, while the deployer's system keeps and acknowledges each escalation.
  - (b) Keep the route and write an `escalation.created` audit event beside the stream event.
  - It blocks 0195.S4.

## Decisions

None.
