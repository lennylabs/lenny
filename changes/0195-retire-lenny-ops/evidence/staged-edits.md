# Staged edits of change 0195

This file holds the detail of "Edits to other changes" in [`change.md`](../change.md#edits-to-other-changes): for each change, program record, and rule file that the retirement of `lenny-ops` makes wrong, the location by heading and quoted anchor, the current text quoted exactly, the replacement or the removal, and the reason, named by the mechanism of `change.md` (LR-n). Each change also lists the hits that need no edit, one line each with the reason.

The edits were drafted on 2026-12-01 against `main` at `47afad196`, by two read-only sweeps of `change.md`, `decisions.md`, and `steps.md` of every change outside `archive/`, with the terms that "Edits to other changes" lists. A records step applies them after the owner settles the open decisions of [`decisions.md`](../decisions.md); before applying an edit it checks that the quoted text still stands, because other records steps may have changed it. An edit whose wording depends on the order of 0195's steps against another change's steps says so. Links inside replacement text are relative to the change that receives the text.

The file is in two parts. Part 1 covers 0136, 0118, 0127, 0142, 0149, 0143, 0189, 0138, 0185, 0194, and `changes/programs/v1.md`, with the steps of other changes that build what 0195 moves and the decisions it makes moot. Part 2 covers 0183 and 0184, which 0195 cancels, the route registration of 0117, and the other unfinished changes.

# Part 1

### Steps that build what 0195 moves or removes

| Change | Step | Heading as in `steps.md` | Status | What it builds that 0195 touches |
| :-- | :-- | :-- | :-- | :-- |
| 0136 | 0136.S8 | `### 0136.S8 Preflight and the continuous check` (aliases `[PM-6 (part)]`) | Planned | The continuous placement check in `lenny-ops`, its alerts, the drift drain, and `lenny-ops`' cluster-wide pod reads (LR-9). |
| 0136 | 0136.S2 | `### 0136.S2 Components, priority classes, and namespaces` | Planned | "the `lenny-ops` settlement" (1 replica, PDB at 2 or more) in the component table (LR-14). |
| 0118 | 0118.S6 | `### 0118.S6 Project quotas` (aliases `[PL-F, PL-10]`) | Planned | Disk-quota posture (`diskQuota`), the `lenny_quota_agent_*` series, and `QuotaAgentUnavailable`, added to the pass of 0136.S8 in `lenny-ops` (LR-9). |
| 0127 | 0127.S7 | `### 0127.S7 Level 1 replacement` (aliases `[EG-7, proposal 7]`) | Planned | "the install order with its preflight and post-install probe": the full level 1 probe that `change.md` places in `lenny-ops` with a level 1 client certificate (LR-9). |
| 0127 | 0127.S11 | `### 0127.S11 Egress PKI` (aliases `[EG-11, proposal 11]`) | Planned | The egress Certificates "with their `lenny.dev/doctor-optout` annotation" (LR-1). |
| 0142 | 0142.S8 | `### 0142.S8 Certificate windows and the remedy` (aliases `[SO-6]`) | Planned | The relative windows (stay), the `certManagerExpiring` remedy with its `certificates/status` rule (goes, LR-1), the CA finding (stays). |
| 0142 | 0142.S9 | `### 0142.S9 lenny-ops rights` (aliases `[SO-7]`) | Planned | The `lenny-ops` RBAC narrowing, the version source, the §25.4 reconciliation (goes entirely, LR-14). |
| 0142 | 0142.S1 | `### 0142.S1 Security roles` (aliases `[SO-1]`) | Planned | "the resolver rules in the gateway and `lenny-ops`" and "the `lenny-ops` ceiling" (LR-11). |
| 0189 | 0189.S4 | `### 0189.S4 Gateway admin-API TLS listener` (TI-5) | Planned | The gateway admin-API TLS listener that `lenny-ops` dials (loses its only client, LR-14). |
| 0143 | 0143.S1 | `### 0143.S1 Subject namespaces and principal-owned credentials` (aliases `[SA-A, SA-6, SA-1]`) | Planned | SA-6 and SA-1, the service accounts; open decision O8 blocks it. |
| 0143 | 0143.S2 | `### 0143.S2 Client credentials source` (aliases `[SA-B, SA-2, SA-4]`) | Planned | The client credentials grant that LR-11 names as the external DevOps agents' credential. |
| 0149 | 0149.S2 | `### 0149.S2 Identity model and platform boundary` (aliases `[TS-2]`) | Planned | TS-2 and TP5: the IdP role boundary and the operator tenant. |
| 0149 | 0149.S4 | `### 0149.S4 User lifecycle path` (aliases `[TS-4]`) | Planned | "refusal at authentication", which `change.md` applies "on the gateway, on `lenny-ops`, and for a caller credential" (LR-11). |
| 0149 | 0149.S6 | `### 0149.S6 Identity sources and the verifier registry` (aliases `[TS-6]`) | Planned | The one resolver ("Caller-type namespaces", which names `lenny-ops`) and the audience check that names "the gateway and `lenny-ops`" (F-10.2.27) (LR-11). The "Service identity" term is existing code (`pkg/gateway/api/serviceidentity`); no 0149 step builds it. |
| 0138 | 0138.S3 | `### 0138.S3 Webhook subscriptions` (aliases `[RO-C, R6]`) | Planned | R6, the delivery engine that LR-3 reuses for operational subscriptions. |
| 0138 | 0138.S2 | `### 0138.S2 Authorization of adapter requests` (aliases `[RO-B, RO-4, R9]`) | Planned | "minting refusals", which include "`lenny-ops` refuses an `adapter-only` token on every route" (LR-11, LR-14). |
| 0138 | 0138.S6 | `### 0138.S6 Removal of the surfaces that leave Lenny` (aliases `[RO-F, RO-11]`) | Planned | Removes "the `lenny-ops` tool `admin.regenerate_runtime_cards` in `pkg/ops/mcp/generated_tools.go`" (LR-10 removes the whole package). |
| 0185 | 0185.S3 | `### 0185.S3 The backup object-store probe` (OS-3) | Planned | The `lenny-ops` backup probe, its flags, and the `lenny-ops` environment for the backup credential (LR-1, LR-5). |
| 0185 | 0185.S1 | `### 0185.S1 Endpoint and path style for the \`s3\` provider` (OS-1) | Planned | Adds `--object-storage-s3-*` to "the gateway, `lenny-ops`, and the preflight command" (LR-14). |
| 0194 | 0194.S4 | `### 0194.S4 Backups and replication in one region` (aliases `[SR-5]`) | Planned | Removes the per-region backup dispatch in `pkg/ops/backup` and `cmd/lenny-ops` (LR-5 builds on the result). |
| 0194 | 0194.S1 | `### 0194.S1 The deployment region and the residency check` (aliases `[SR-1, SR-2]`) | Planned | Adds `--deployment-region` to "the gateway, `lenny-ops`, and `lenny-preflight`" (LR-14). |

### Open decisions the retirement makes moot or reopens

| Change | Decision, title as written | Effect of 0195 |
| :-- | :-- | :-- |
| 0143 | **O8. The Kubernetes service account path under SA-6.** | Moot. LR-11 removes `ServiceIdentity.ResolveService`, `--platform-admin-service-accounts`, and `lenny-ops-sa`, so no principal takes the TokenReview path at the admin API. O8 blocks 0143.S1, which it no longer blocks. |
| 0189 | **O9. Whether `mtls.enabled: false` remains available outside dev mode. Open.** | Partly moot. Its `gateway.internalTLSSecretName` half (which blocks 0189.S4) has no object once TI-5 is withdrawn. The rest of O9 (slot containers driving `LNK-POD-GRPC`, the token audience) stands. |
| 0189 | Settled decisions 5 (**The admin-API TLS listener serves `lenny-gateway-tls`**) and 8 (**The default of `gateway.internalTLSPort`**) | Lose their subject with TI-5. They need a one-line amendment, not a reversal. |
| 0185 | **O4. Which credentials the backup probe uses. Settled 2026-11-30: (a) (decision 2).** | Reopened. Option (a)'s premise, "`lenny-ops` already creates the backup Jobs that mount that Secret", no longer holds: under LR-1 the connectivity diagnostic runs in the gateway, and under LR-5 no component creates backup Jobs. Applying (a) unchanged gives the gateway the backup bucket credential. A new open decision is drafted below. |
| 0185 | **O5. ... Settled 2026-11-30: (a) (decision 2).** (renaming `--backup-minio-*`, their environment variables, and the connectivity key) | Partly moot. The `lenny-ops` flags and their environment variables are removed with `cmd/lenny-ops` (LR-14). The connectivity key rename to `objectStore` stands on the gateway's report. |
| 0142 | Settled decisions 18 (**Restrict `lenny-ops`'s Job and Deployment rights by admission policy?**), 20 (**SO-6's remedy mechanism.**), 21 (**SO-7's extent.**), and 22 (**Stale pointers in the findings.**) | Lose their subject. Each needs a one-line amendment in the form decision 17 already uses ("Amended on ..."). No open decision of 0142 becomes moot. |
| 0136 | Settled D23 (**Quota agent status**) | Its "`lenny-ops` exports them as metrics" part moves to the controller; one-line amendment. No open decision of 0136 becomes moot (O16, the 1 KiB bound, stands). |
| 0118 | Settled D29 (**How the quota agent's figures reach monitoring**) | Same as 0136 D23; one-line amendment. O17 stands. |
| 0194 | Settled decision 5 (**Disaster-recovery copies in another region**) | Its "at each start of `lenny-ops` and the gateway" part becomes "at each start of the gateway"; one-line amendment. |
| 0138 | **O26. Who may target a URL under `webhooks.internalTargets`.** | Not moot, but widened: under LR-3 the operational subscriptions deliver on R6's engine, so O26's answer reaches them too. 0195 states whether `webhooks.internalTargets` and `webhooks.enabled` apply to operational subscriptions. |
| v1 program | FV-4 (owed formal verification) | Withdrawn with 0184 (LR-4). |

---

### 0136 Placement

#### Edits

1. **change.md**, "Terms", row `| Node check |`.
   - Current: `| Node check | The placement checks over nodes and pods that preflight runs at install and upgrade and \`lenny-ops\` runs continuously ("PM-6"). |`
   - Replacement: `| Node check | The placement checks over nodes and pods that preflight runs at install and upgrade and the WarmPoolController runs continuously ("PM-6"). |`
   - Reason: LR-9 moves the continuous check to the controller.

2. **change.md**, "Terms from other designs and the platform", row `| \`lenny-ops\` |`.
   - Current: `| \`lenny-ops\` | The mandatory operability service ([§25.4](../../spec/25_agent-operability.md#254-the-lenny-ops-service)). |`
   - Replacement: remove the row (no remaining reference after the edits below; edit 3 keeps the current-state bullet, which needs no gloss beyond its link).
   - Reason: LR-14 removes `lenny-ops`.

3. **change.md**, "Gaps from the inventory and their resolution", row 9 (`| 9 | System components lack namespaces`).
   - Current: `| 9 | System components lack namespaces, replicas, PDBs, spread, priorities, and two-sided anti-affinity. \`lenny-ops\` replica and PDB statements conflict. | One table and a PriorityClass scheme, with \`lenny-ops\` settled at 1 replica and a PDB at 2 or more (PM-8). |`
   - Replacement: `| 9 | System components lack namespaces, replicas, PDBs, spread, priorities, and two-sided anti-affinity. \`lenny-ops\` replica and PDB statements conflict. | One table and a PriorityClass scheme (PM-8). The \`lenny-ops\` conflict ends with its removal by [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-14). |`
   - Reason: LR-14; the gap column describes today and stays.

4. **change.md**, "PM-5 Rendering", "System components", first bullet (`- the gateway, the Token Service`).
   - Current: `- the gateway, the Token Service, the WarmPoolController, the PoolScalingController, and \`lenny-ops\` with the \`lenny-backup\` Jobs it creates;`
   - Replacement: `- the gateway, the Token Service, the WarmPoolController, and the PoolScalingController;`
   - And the bullet `- the chart's Jobs and CronJobs: preflight, bootstrap, migrate, CRD validation, deployment config sync, MinIO bucket lifecycle, the Redis cluster setup Job, and the restore test.` becomes `- the chart's Jobs and CronJobs: preflight, bootstrap, migrate, CRD validation, deployment config sync, MinIO bucket lifecycle, the Redis cluster setup Job, the backup, backup verification, and restore test CronJobs with the \`lenny-backup\` Jobs they create (0195 LR-5), and the level 1 egress probe CronJob \`lenny-level1-probe\` of [\`0127-egress-and-git\`](../0127-egress-and-git/change.md) (0195 LR-9).`
   - Reason: LR-5 (backup CronJobs replace the Jobs `lenny-ops` created), LR-9 (probe CronJob), LR-14.

5. **change.md**, "PM-6 Enforcement", heading `#### Continuous check in \`lenny-ops\``.
   - Current: `#### Continuous check in \`lenny-ops\``
   - Replacement: `#### Continuous check in the controller`
   - Reason: LR-9. The anchor changes from `#continuous-check-in-lenny-ops` to `#continuous-check-in-the-controller`; 0118 links it twice (0118 edits 4 and 5 carry the new anchor). No other change links it.

6. **change.md**, same section, first sentence.
   - Current: `` `lenny-ops` runs the node checks above every `ops.placement.checkIntervalSeconds` (default 300) and adds checks over running pods **[design]**: ``
   - Replacement: `` The WarmPoolController's leader runs the node checks above every `placement.checkIntervalSeconds` (default 300) and adds checks over running pods **[design]**: ``
   - Reason: LR-9 moves the pass to the controller; LR-14 removes the `ops.*` values, so the interval needs a key outside `ops.`.

7. **change.md**, same section, the RBAC paragraph.
   - Current: `The pod checks read pods in every namespace, so \`lenny-ops\` gains \`get\` and \`list\` on \`pods\` through its ClusterRole, beside the \`get\` and \`list\` on \`nodes\` it holds today (\`charts/lenny/templates/ops-rbac.yaml\`), and no write right.`
   - Replacement: `The pod checks read pods in every namespace through the \`get\`, \`list\`, and \`watch\` on \`pods\` and \`nodes\` that the \`lenny-controller\` ClusterRole already grants (\`charts/lenny/templates/controller-rbac.yaml\`), so the check adds no right.`
   - Reason: LR-9. Verified in the tree: `controller-rbac.yaml` binds a ClusterRole `lenny-controller` with `pods: get, list, watch, create, patch, delete` and `nodes: get, list, watch` through a ClusterRoleBinding. The design summary's "the cluster-wide pod read moving to the controller's RBAC" needs no new rule.

8. **change.md**, "PM-7 Deployment region on nodes and pods", **Node checks.**
   - Current: `**Node checks.** Preflight's "Region" check and the continuous check in \`lenny-ops\` ("PM-6") report a Ready node whose \`placement.regionLabel\` is absent or differs from the deployment region, the latter with \`PlacementNodeRegionMismatch\`.`
   - Replacement: `**Node checks.** Preflight's "Region" check and the controller's continuous check ("PM-6") report a Ready node whose \`placement.regionLabel\` is absent or differs from the deployment region, the latter with \`PlacementNodeRegionMismatch\`.`
   - Reason: LR-9.

9. **change.md**, "PM-8 System components", "Component table", row `| \`lenny-ops\` |`.
   - Current: `| \`lenny-ops\` | \`lenny-system\` | Deployment, leader-elected | 1 | \`minAvailable: 1\`, rendered only when replicas is 2 or more | Preferred, hostname, at 2 or more | Hostname, at 2 or more | system |`
   - Replacement: remove the row. Also add a row for the probe CronJob only if 0195 prefers it listed separately; the existing row `| Chart Jobs and CronJobs, \`lenny-backup\` Jobs | ...` already covers it.
   - Reason: LR-14.

10. **change.md**, "PM-8 System components", subsection `#### \`lenny-ops\` replicas and PDB` with its paragraph (`` `lenny-ops` defaults to 1 replica, with leader election for its singleton work, ... §17.1, §25.4, and §25.16 change to this one statement ("Specification changes"). ``).
    - Replacement: remove the heading and the paragraph.
    - Reason: LR-14. The paragraph's finding (a `minAvailable: 1` PDB over one replica blocks `kubectl drain`) is general; if 0195 wants it kept, it belongs to the component table's PDB rule, which already renders PDBs only "at 2 or more" where it matters.

11. **change.md**, "Specification changes", the **§17.1 Kubernetes Resources.** bullet.
    - Current (sentence): `The \`lenny-ops\` row states 1 replica and a PDB at 2 or more.`
    - Replacement: remove the sentence. Add: `The \`lenny-ops\` row is removed by [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md); whichever of 0136.S2 and 0195's removal step lands second removes it.`
    - Reason: LR-14.

12. **change.md**, "Specification changes", bullet `- **§25.4 and §25.16.** The \`lenny-ops\` PDB statement of "PM-8".`
    - Replacement: remove the bullet.
    - Reason: LR-14 removes §25.4 and the `lenny-ops` rows of §25.16. Order: if 0136.S2 lands before 0195's removal, the edit is still made there and then removed; the recommendation is to drop it now.

13. **change.md**, "Non-specification changes", bullet `- **\`lenny-ops\`.**`.
    - Current: `- **\`lenny-ops\`.** The continuous check with its cluster-wide \`get\` and \`list\` on \`pods\`, its alerts, the warning logged when user namespaces are disabled, and the PDB rule. Each pool's \`diskQuota\` for posture and the quota agent's status annotation read into the \`lenny_quota_agent_*\` series with \`QuotaAgentUnavailable\` (D23) are [0118.S6](../0118-agent-pod-layout/steps.md#steps)'s, built into this change's pass.`
    - Replacement: `- **Controller, continuous check.** The continuous check in the WarmPoolController, under the controller's existing cluster-wide reads of \`pods\` and \`nodes\`, its alerts, and \`placement.checkIntervalSeconds\` . Each pool's \`diskQuota\` for posture and the quota agent's status annotation read into the \`lenny_quota_agent_*\` series with \`QuotaAgentUnavailable\` (D23) are [0118.S6](../0118-agent-pod-layout/steps.md#steps)'s, built into this change's pass.`
    - Reason: LR-9, LR-14. "The warning logged when user namespaces are disabled" is already logged by "the controllers and the gateway" (PM-1 **Disabling.**), so it needs no separate home. "The PDB rule" goes with edit 10.

14. **change.md**, "Documentation", topic row `| System components |`.
    - Current (end of row): `..., the class quotas, and the \`lenny-ops\` PDB rule. |`
    - Replacement: `..., and the class quotas. |`
    - Reason: LR-14.

15. **change.md**, "Documentation", page row for `docs/operator-guide/configuration.md` and `docs/reference/configuration.md`.
    - Current: `| \`docs/operator-guide/configuration.md\` and \`docs/reference/configuration.md\` | Operator | The \`placement\` values, \`ops.placement.checkIntervalSeconds\`, and the removal of \`allowCrossTenantReuse\`. |`
    - Replacement: `| \`docs/operator-guide/configuration.md\` and \`docs/reference/configuration.md\` | Operator | The \`placement\` values, \`placement.checkIntervalSeconds\` , and the removal of \`allowCrossTenantReuse\`. |`
    - Reason: LR-9, LR-14.

16. **change.md**, "Documentation", row `| Failures and limits |`.
    - Current (fragment inside the row): `..., every preflight check with its severity, \`ops.placement.checkIntervalSeconds\` (300), every alert with its runbook, ...`
    - Replacement: `..., every preflight check with its severity, \`placement.checkIntervalSeconds\`  (300), every alert with its runbook, ...`
    - Reason: LR-9, LR-14.

17. **decisions.md**, "Decisions", row D23 (`| D23 | **Quota agent status (2026-11-15).**`).
    - Current (sentence inside the row): `..., and \`lenny-ops\` exports them as metrics and raises \`QuotaAgentUnavailable\`.`
    - Replacement: keep the settled text and append to the row: `Amended by [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-9): the WarmPoolController's continuous check exports the figures and raises \`QuotaAgentUnavailable\` in place of \`lenny-ops\`.`
    - Reason: LR-9. The owner's answer ("3: ok") is about the annotation, which stands.

18. **steps.md**, `### 0136.S2 Components, priority classes, and namespaces`, body.
    - Current (fragment): `..., which [0147.S9](../0147-tenant-derived-runtimes/steps.md#steps) reads, the \`lenny-ops\` settlement, and the namespace table ...`
    - Replacement: `..., which [0147.S9](../0147-tenant-derived-runtimes/steps.md#steps) reads, and the namespace table ...`
    - Reason: LR-14.

19. **steps.md**, `### 0136.S8 Preflight and the continuous check`, body.
    - Current: `The preflight checks of "PM-6", among them the node region check of PM-7, the continuous check in \`lenny-ops\` with its alerts, \`PlacementNodeRegionMismatch\` among them, and the drift drain, and the cluster-wide pod reads of \`lenny-ops\` that the check needs. The pass computes no quota figure itself: ...`
    - Replacement: `The preflight checks of "PM-6", among them the node region check of PM-7, the continuous check in the WarmPoolController with its alerts, \`PlacementNodeRegionMismatch\` among them, and the drift drain. The check uses the controller's existing cluster-wide reads of \`pods\` and \`nodes\` (0195 LR-9). The pass computes no quota figure itself: ...`
    - Reason: LR-9.

#### No edit

- change.md, "Current state", "Specification": `[§17.1](...) gives \`lenny-ops\` "1–2 replicas" and a PDB ...` records today's specification.
- change.md, "High-level design" ASCII diagram, `controllers, ops,`: a diagram label (escape hatch); 0195 may drop "ops," when it next edits the diagram.
- change.md, P6 `the continuous node check alerts on the drift`, PMR-10, gap 6, "Limits" (`Label drift leaves a pod in place`), `chaos` (`label drift`), "Controller" non-specification bullet (`the drift drain`), "Billing" (`reported by the continuous check`): name the check without its host; correct after the move.
- decisions.md, O15 options (`The continuous check reports ...`) and O16: name the check without its host.
- decisions.md, the "drift" in O1's recommendation (`two statements of one fact drift`): unrelated.
- steps.md, 0136.S1 `the generated ops MCP tools (\`pkg/ops/mcp/generated_tools.go\`)`: Order. If 0136.S1 lands before 0195 removes `pkg/ops/mcp` (LR-10), the field leaves that file; if after, the file is gone. Recommended wording if 0195 lands first: append "when that package still exists".

---

### 0118 Agent pod layout

#### Edits

1. **change.md**, "Labels from other designs" table, row `| PM-1, PM-4, PM-5, PM-6, PM-9 |`.
   - Current (fragment): `...; admission and the continuous check in \`lenny-ops\`; the namespaces, \`lenny-node-agents\` among them. |`
   - Replacement: `...; admission and the continuous check in the WarmPoolController; the namespaces, \`lenny-node-agents\` among them. |`
   - Reason: LR-9.

2. **change.md**, "PL-10 Project quotas", bullet `- **No port (D29).**`.
   - Current (sentence): `It reports its figures through its own node's status annotation, which \`lenny-ops\` reads (**Status annotation** below).`
   - Replacement: `It reports its figures through its own node's status annotation, which the WarmPoolController's continuous check reads (**Status annotation** below).`
   - Reason: LR-9.

3. **change.md**, "PL-10", **Status annotation (D29).**, last sentence of the paragraph `The agent writes the annotation in the same patch as the label`.
   - Current: `` `lenny-ops` reads them, exports them as metrics, and raises `QuotaAgentUnavailable` (**Monitoring** below). ``
   - Replacement: `` The WarmPoolController reads them, exports them as metrics, and raises `QuotaAgentUnavailable` (**Monitoring** below). ``
   - Reason: LR-9.

4. **change.md**, "PL-10", **Monitoring (D29).**
   - Current (first sentence): `` **Monitoring (D29).** `lenny-ops` reads the status annotation of every node of an agent class in its continuous check ([PM-6](../0136-placement/change.md#continuous-check-in-lenny-ops)), every `ops.placement.checkIntervalSeconds`, and exports these series, each with a `node` label: ``
   - Replacement: `` **Monitoring (D29).** The WarmPoolController reads the status annotation of every node of an agent class in its continuous check ([PM-6](../0136-placement/change.md#continuous-check-in-the-controller)), every `placement.checkIntervalSeconds`, and exports these series, each with a `node` label: ``
   - Current (later sentence): `` `lenny-ops` raises the alert `QuotaAgentUnavailable`, at warning, while `quotaAgent.mode` is `auto` and ... ``
   - Replacement: `` The controller raises the alert `QuotaAgentUnavailable`, at warning, while `quotaAgent.mode` is `auto` and ... ``
   - Reason: LR-9, LR-14 (`ops.*` values); the anchor follows 0136 edit 5.

5. **change.md**, "PL-10", **Posture.**
   - Current (first sentence): `` **Posture.** `lenny-ops` computes each pool's `diskQuota` in its continuous placement check ([PM-6](../0136-placement/change.md#continuous-check-in-lenny-ops)): ``
   - Replacement: `` **Posture.** The WarmPoolController computes each pool's `diskQuota` in its continuous placement check ([PM-6](../0136-placement/change.md#continuous-check-in-the-controller)): ``
   - Reason: LR-9. Neither 0118 nor 0136 nor 0142 states where the computed `diskQuota` is stored for the gateway's posture read; "Issues to file" in `change.md` lists the gap.

6. **change.md**, "Specification changes", row `| [§16.1 Metrics](...) and [§16.5 Alerting Rules and SLOs](...) |`.
   - Current (fragment): `...; the series \`lenny-ops\` exports from each node's \`lenny.dev/quota-agent-status\` annotation, ...; and the warning alert \`QuotaAgentUnavailable\`, which \`lenny-ops\` raises from a missing or stale annotation ("PL-10", D29). |`
   - Replacement: `...; the series the WarmPoolController exports from each node's \`lenny.dev/quota-agent-status\` annotation, ...; and the warning alert \`QuotaAgentUnavailable\`, which the controller raises from a missing or stale annotation ("PL-10", D29). |`
   - Reason: LR-9.

7. **change.md**, "Non-specification changes", bullet starting `` - `pkg/controller/runtime`, `pkg/controller/warmpool`, ``.
   - Current (fragment): `` ..., `pkg/runtime/runtimestore`, and `pkg/ops/backup/runner/export.go`: the `deploymentModel` field and its readers leave; ``
   - Replacement: `` ..., `pkg/runtime/runtimestore`, and the backup runner's export (`pkg/ops/backup/runner/export.go`, or the package 0195 moves it to): the `deploymentModel` field and its readers leave; ``
   - Reason: LR-14 ("packages still used elsewhere move first"): `pkg/ops/backup/runner` is imported by `cmd/lenny-backup` (`deps.go`, `main.go`, `reporter.go`, `restoretest.go`), so 0195 moves it. Order: correct as written if 0118.S1 lands first.

8. **change.md**, "Non-specification changes", bullet `` - `pkg/ops`: the continuous placement check reads ... ``.
   - Current: `` - `pkg/ops`: the continuous placement check reads each agent-class node's `lenny.dev/quota-agent-status` annotation, exports its figures as the `lenny_quota_agent_*` series by node, and raises `QuotaAgentUnavailable` for a missing or stale annotation (D29). ``
   - Replacement: `` - `pkg/controller` (the continuous placement check of [0136.S8](../0136-placement/steps.md#steps)): the check reads each agent-class node's `lenny.dev/quota-agent-status` annotation, exports its figures as the `lenny_quota_agent_*` series by node, and raises `QuotaAgentUnavailable` for a missing or stale annotation (D29). ``
   - Reason: LR-9.

9. **change.md**, "Documentation", bullet `- **Monitoring.**`.
   - Current (fragments): `..., and that \`lenny-ops\` exports those figures; and the alerts page lists \`QuotaAgentUnavailable\`, which \`lenny-ops\` raises for a missing annotation ...`
   - Replacement: `..., and that the WarmPoolController exports those figures; and the alerts page lists \`QuotaAgentUnavailable\`, which the controller raises for a missing annotation ...`
   - Reason: LR-9.

10. **change.md**, "Tests", `unit` row.
    - Current (sentence): `` `lenny-ops` exports each member as its series by node, and raises `QuotaAgentUnavailable` for a Ready agent-class node with no annotation and for one whose `writtenAt` is older than three times `quotaAgent.recheckSeconds`, and not under `quotaAgent.mode: off` (D29). ``
    - Replacement: `` The WarmPoolController's continuous check exports each member as its series by node, and raises `QuotaAgentUnavailable` for a Ready agent-class node with no annotation and for one whose `writtenAt` is older than three times `quotaAgent.recheckSeconds`, and not under `quotaAgent.mode: off` (D29). ``
    - Reason: LR-9.

11. **change.md**, "Tests", `e2e_kind` row.
    - Current (sentence): `` The node carries the agent's status annotation within one detection interval of the agent's start, `lenny-ops` exports its figures, the container has no listening socket, and stopping the agent raises `QuotaAgentUnavailable` (D29). ``
    - Replacement: `` The node carries the agent's status annotation within one detection interval of the agent's start, the WarmPoolController exports its figures, the container has no listening socket, and stopping the agent raises `QuotaAgentUnavailable` (D29). ``
    - Reason: LR-9.

12. **change.md**, "Instructions for reviewers of other designs", the [`0136-placement`] bullet.
    - Current (fragment): `...; and the continuous check in \`lenny-ops\` computes each pool's \`diskQuota\` for posture, exports the annotation's figures by node, and raises \`QuotaAgentUnavailable\` ("PL-10", D29).`
    - Replacement: `...; and the continuous check in the WarmPoolController computes each pool's \`diskQuota\` for posture, exports the annotation's figures by node, and raises \`QuotaAgentUnavailable\` ("PL-10", D29).`
    - Reason: LR-9.

13. **decisions.md**, "Decisions", row D29 (`| D29 | How the quota agent's figures reach monitoring (2026-11-15). |`).
    - Current (fragment inside the row): `...; \`lenny-ops\` exports them as metrics and raises \`QuotaAgentUnavailable\`. ...`
    - Replacement: keep the settled text and append: `Amended by [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-9): the WarmPoolController exports the figures and raises the alert in place of \`lenny-ops\`.`
    - Reason: LR-9.

14. **steps.md**, `### 0118.S6 Project quotas`, body.
    - Current (fragments): `..., the status annotation with the metrics and the alert that \`lenny-ops\` derives from it (D29), ...` and `..., and [0136.S8](../0136-placement/steps.md#steps) for the continuous-check pass in \`lenny-ops\` to which it adds \`diskQuota\`, ...`
    - Replacement: `..., the status annotation with the metrics and the alert that the WarmPoolController derives from it (D29), ...` and `..., and [0136.S8](../0136-placement/steps.md#steps) for the continuous-check pass in the WarmPoolController to which it adds \`diskQuota\`, ...`
    - Reason: LR-9.

#### No edit

- change.md, "Pod-wide settings" (`` `fsGroup` ``): matched `ops\.` only inside a word; unrelated.
- steps.md, "Validation owed" (`its drift between recalibration walks`): unrelated.

---

### 0127 Egress and git

#### Edits

1. **change.md**, "Labels from other designs" table, row `| SO-1, SO-2, SO-3, SO-5a, SO-5b, SO-6, and SO-7 |`.
   - Current: `| SO-1, SO-2, SO-3, SO-5a, SO-5b, SO-6, and SO-7 | [\`0142-security-oversight\`](../0142-security-oversight/change.md) | SO-1 security roles, including \`security-auditor\`; SO-2 the tenant security record, which holds a tenant's guardrails, and posture; SO-3 a per-tenant SIEM destination; SO-5a tool-use approvals; SO-5b repository write approvals; SO-6 the fix for F-25.6.9, the \`lenny-ctl doctor\` certificate remedy; and SO-7 the fix for F-25.4.40, the rights of \`lenny-ops\`. |`
   - Replacement: `| SO-1, SO-2, SO-3, SO-5a, and SO-5b | [\`0142-security-oversight\`](../0142-security-oversight/change.md) | SO-1 security roles, including \`security-auditor\`; SO-2 the tenant security record, which holds a tenant's guardrails, and posture; SO-3 a per-tenant SIEM destination; SO-5a tool-use approvals; and SO-5b repository write approvals. |`
   - Reason: after edits 3 to 9, this design no longer cites SO-6 or SO-7 (LR-1, LR-14).

2. **change.md**, "Transport security", **The CA bundle for pods.** paragraph, the trust boundary sentences.
   - Current: `` `lenny-ops` and the controller are inside this PKI's trust boundary, as they are for the existing one: `lenny-ops` can read Secrets in `lenny-system`, create Jobs that mount them, and patch Certificates, and the controller can create pods. Either, if compromised, can obtain the CA's key or a leaf with another component's SAN, and through it a tenant's upstream credential from the full check on the egress decision API. This is a stated residual, and [`0142-security-oversight`](../0142-security-oversight/change.md) ([SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights)) owns narrowing those rights. ``
   - Replacement: `` The controller is inside this PKI's trust boundary, as it is for the existing one, because it can create pods. If compromised, it can obtain the CA's key or a leaf with another component's SAN, and through it a tenant's upstream credential from the full check on the egress decision API. This is a stated residual. `lenny-ops`, which held the same position through its Secret, Job, and Certificate rights, is removed by [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) (LR-14). ``
   - Reason: LR-14.

3. **change.md**, "Transport security", bullet `- **Expiry is an outage.**`, last two sentences.
   - Current: `` `lenny-ctl doctor`'s `certManagerExpiring` remedy deletes the Secret of any Certificate it matches, which includes every 24-hour leaf, and a CA's Secret holds its key. The egress Certificates therefore carry `lenny.dev/doctor-optout`, a hard skip, until [SO-6](../0142-security-oversight/change.md#so-6-f-2569-certificate-windows-and-the-remedy) in [`0142-security-oversight`](../0142-security-oversight/change.md) fixes the remedy. ``
   - Replacement: `` No Lenny component deletes or re-issues a Certificate's Secret: [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes the `fix=true` remedies of `lenny-ctl doctor`, `certManagerExpiring` among them (LR-1), so the egress Certificates carry no opt-out annotation. ``
   - Reason: LR-1. Order: if 0127.S11 lands before 0195 removes the remedy, the annotation is still needed in the interval; see "Edits to other changes" in `change.md` and step 0195.S2, which carries the order note.

4. **change.md**, "Reserved for other designs" table, row `` | `lenny.dev/doctor-optout` on the egress CA and leaf Certificates | EG-11 | ... ``.
   - Current: `` | `lenny.dev/doctor-optout` on the egress CA and leaf Certificates | EG-11 | Today's `doctor --fix` remedy deletes a matched Certificate's Secret, and the annotation is a hard skip. It protects these certificates until the remedy is fixed, so this design does not wait for that fix. | [`0142-security-oversight`](../0142-security-oversight/change.md) ([SO-6](../0142-security-oversight/change.md#so-6-f-2569-certificate-windows-and-the-remedy)) | ``
   - Replacement: remove the row.
   - Reason: LR-1 removes the remedy the annotation guarded.

5. **change.md**, "Residual risks and limits", bullet `- **Platform trust boundary.**`.
   - Current: `` - **Platform trust boundary.** `lenny-ops` and the controller can reach the egress PKI through their existing rights (see "Transport security"). ``
   - Replacement: `` - **Platform trust boundary.** The controller can reach the egress PKI through its existing rights (see "Transport security"). ``
   - Reason: LR-14.

6. **change.md**, "Relationship to proposal 0111 and open findings", the BUILD-GAPS table (`| Finding | Severity | Defect | Closed by |`), rows F-25.6.9 and F-25.4.40.
   - Current (last cells): F-25.6.9 `| [SO-6](../0142-security-oversight/change.md#so-6-f-2569-certificate-windows-and-the-remedy) in [\`0142-security-oversight\`](../0142-security-oversight/change.md) |`; F-25.4.40 `| [SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights) in [\`0142-security-oversight\`](../0142-security-oversight/change.md) |`
   - Replacement: F-25.6.9 `| [SO-6](../0142-security-oversight/change.md#so-6-f-2569-certificate-windows-and-the-remedy) in [\`0142-security-oversight\`](../0142-security-oversight/change.md) for the windows, and [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-1) for the Secret delete, by removal of the remedy |`; F-25.4.40 `| [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-14), by removal of \`lenny-ops\` and its RBAC |`
   - Reason: LR-1, LR-14.

7. **change.md**, "Interfaces" table, row `| I8. Pod credential API    |`.
   - Current (second cell): `` | `netagent` and the Token Service; also the mirror on its mTLS identity, and at level 1 `lenny-ops` on its client certificate for probe identities alone | ``
   - Replacement: `` | `netagent` and the Token Service; also the mirror on its mTLS identity, and at level 1 the pods of the `lenny-level1-probe` CronJob on their client certificate for probe identities alone | ``
   - Reason: LR-9.

8. **change.md**, "Level 1 replacement", identities list, bullet `- The probe identities that \`lenny-ops\` uses for the full probe below:`.
   - Current (opening): `- The probe identities that \`lenny-ops\` uses for the full probe below: ...`
   - Replacement: `- The probe identities that the \`lenny-level1-probe\` CronJob uses for the full probe below: ...`
   - Reason: LR-9.

9. **change.md**, "Level 1 replacement", the paragraph after the identities list.
   - Current (sentence): `` `lenny-ops` obtains probe identities alone on the pod credential API with its level 1 client certificate, and the Token Service refuses it every other identity and every git token or binding secret. ``
   - Replacement: `` The `lenny-level1-probe` CronJob obtains probe identities alone on the pod credential API with its level 1 client certificate, and the Token Service refuses it every other identity and every git token or binding secret. ``
   - Reason: LR-9.

10. **change.md**, "Level 1 replacement", install-order paragraph (`Preflight runs as a pre-install hook`).
    - Current (sentences after the first): `` After install, `lenny-ops` runs the full probe through probe identities, once at start and then periodically. `lenny-ops` accepts no cluster-internal traffic (§25.4), so it writes the result to a `lenny-level1-probe` ConfigMap, with new RBAC rows for its write and the controller's read. The controller does not fill warm pods on any pool whose pods use `netagent` until the ConfigMap shows a pass, and a later failure raises an alert without draining pools. `lenny-ops` gains a client certificate at level 1, where it has none by default, and obtains its probe credentials from the Token Service on the pod credential API with it, so its egress row gains the proxy address and the pod credential API port, and the Token Service's ingress row for that API gains `lenny-ops`, on both sides as NET-051 requires. The full probe checks: ``
    - Replacement: `` After install, a chart-rendered CronJob, `lenny-level1-probe`, runs the full probe through probe identities on its schedule, and a post-install and post-upgrade hook Job rendered from the same template runs it once after each release, so warm pods do not wait for the first scheduled run (0195 LR-9). Its pods run under their own ServiceAccount, `lenny-level1-probe`, and write the result to the `lenny-level1-probe` ConfigMap, with new RBAC rows for that write and the controller's read. The controller does not fill warm pods on any pool whose pods use `netagent` until the ConfigMap shows a pass, and a later failure raises an alert without draining pools. At level 1 the chart issues the probe a client certificate, with which it obtains its probe credentials from the Token Service on the pod credential API, so the probe's egress row names the proxy address and the pod credential API port, and the Token Service's ingress row for that API admits the probe's pods, on both sides as NET-051 requires. The schedule's Helm value and default are . The full probe checks: ``
    - Reason: LR-9. The hook Job is a default the draft applies so that the warm-pool gate does not wait a full schedule after install; 0195 or 0127.S7 confirms it.

11. **change.md**, "Specification sections affected" list, bullet `- §24 and §25: \`lenny-ctl\` commands and operability tools, as the documentation section lists.`
    - Replacement: `- §24 and §25: \`lenny-ctl\` commands and the admin API operations an operability agent calls, as the documentation section lists.`
    - Reason: LR-10 removes the MCP tools; LR-11 removes the `lenny-ops` scope gate, so "tools" has no surface.

12. **change.md**, "Documentation" page table, row `` | `operator-guide/observability.md`, `troubleshooting.md`, `lenny-ctl.md`, and `agent-operability.md` | ``.
    - Current (second cell): `| Add the new metrics, alerts, troubleshooting entries, CLI commands, and operability tools and scopes. The \`--template coding\` description drops platform defaults. |`
    - Replacement: `| Add the new metrics, alerts, troubleshooting entries, CLI commands, and admin API operations. The \`--template coding\` description drops platform defaults. |`
    - Reason: LR-10, LR-11.

13. **change.md**, "Documentation" page table, row `` | `api/rest.md`, and the MCP adapter's documentation in place of `api/mcp.md` ... | ``.
    - Current (sentence): `` `/mcp/management` is unaffected. ``
    - Replacement: remove the sentence.
    - Reason: LR-10 removes `/mcp/management` from Lenny.

14. **change.md**, "Tests", the pod credential API bullet (`- The pod credential API (I8):`).
    - Current (fragment): `... A request relayed through any identity other than the pod's, the mirror's client certificate, or at level 1 \`lenny-ops\`'s client certificate is refused, the mirror identity obtains read tokens only, never \`stored\` credentials, and \`lenny-ops\` obtains probe identities only.`
    - Replacement: `... A request relayed through any identity other than the pod's, the mirror's client certificate, or at level 1 the \`lenny-level1-probe\` client certificate is refused, the mirror identity obtains read tokens only, never \`stored\` credentials, and the probe obtains probe identities only.`
    - Reason: LR-9.

15. **change.md**, "Tests", bullet `- **Certificates.**`.
    - Current (sentence): `` `doctor --fix` re-issues only a leaf inside its relative window, the component reloads it, and a CA Certificate is reported and left alone. ``
    - Replacement: `` The certificate diagnostic reports a leaf past its relative window and a CA nearing expiry, and changes neither. ``
    - Reason: LR-1 removes `doctor --fix`.

16. **change.md**, "Tests", bullet `- **Cause assertion type.**`.
    - Current (sentence): `Every other Lenny verifier, on the gateway, the Token Service, and \`lenny-ops\`, refuses a gateway cause assertion.`
    - Replacement: `Every other Lenny verifier, on the gateway and the Token Service, refuses a gateway cause assertion.`
    - Reason: LR-11 removes the `lenny-ops` verifier.

17. **change.md**, "Tests", bullet `- **Token misuse.**`.
    - Current (fragment): `... from any identity other than the pod's, the mirror's, or at level 1 \`lenny-ops\`'s is refused, including one relayed by the decision service, \`lenny-ops\` is refused every credential other than a probe identity, ...`
    - Replacement: `... from any identity other than the pod's, the mirror's, or at level 1 the \`lenny-level1-probe\` Job's is refused, including one relayed by the decision service, the probe is refused every credential other than a probe identity, ...`
    - Reason: LR-9.

18. **change.md**, "Tests", bullet `- **Level 1 limits.**`.
    - Current (sentence): `` `lenny-ops` obtains probe credentials with its rendered rows. ``
    - Replacement: `` The `lenny-level1-probe` CronJob and its hook Job obtain probe credentials with their rendered rows. ``
    - Reason: LR-9.

19. **steps.md**, `### 0127.S11 Egress PKI`, body.
    - Current (fragment): `The egress CA, its Issuer and leaves with their \`lenny.dev/doctor-optout\` annotation, the \`lenny-egress-ca\` ConfigMap, ...`
    - Replacement: `The egress CA, its Issuer and leaves, the \`lenny-egress-ca\` ConfigMap, ...`
    - Reason: LR-1. Order: if 0127.S11 lands before 0195 removes the remedy, keep the annotation and let 0195's removal step delete it.

20. **steps.md**, `### 0127.S7 Level 1 replacement`, body.
    - Current (fragment): `..., the acknowledgement, the install order with its preflight and post-install probe, the canary, ...`
    - Replacement: `..., the acknowledgement, the install order with its preflight and the post-install probe, which runs as the \`lenny-level1-probe\` CronJob and its hook Job (0195 LR-9), the canary, ...`
    - Reason: LR-9; names where the probe runs so the build does not put it in `lenny-ops`.

#### No edit

- change.md, "service identity" (git mirror and ref resolver, line beginning `The mirror's and the gateway's upstream traffic`; `under the \`lenny-egress\` service identity`; `One service identity per tenant`): these are level 1 proxy identities, unrelated to the `lenny-ops` service identity.
- change.md, `libgit2 ... was not diagnosed`, `recheckIntervalSeconds`, `flag drift`, `Export is its own path`: unrelated matches.
- change.md, "Documentation" intro (`restated, with drift`) and `runbooks/` row (`The runbook index gains the new entries`): the runbook index stays, served by the gateway (LR-1).
- steps.md, 0127.S7 note `depends on 0127.S5 only for the mirror's service identity`: level 1 identity; unrelated.

---

### 0142 Security oversight

#### Edits

1. **change.md**, "Problem", last bullet.
   - Current: `` - `lenny-ops` holds rights over Secrets that exceed its stated need (F-25.4.40), and `lenny-ctl doctor --fix` deletes the Secret of every healthy short-lived leaf and of any CA inside its window (F-25.6.9). ``
   - Replacement: `` - `lenny-ops` holds rights over Secrets that exceed its stated need (F-25.4.40), and `lenny-ctl doctor --fix` deletes the Secret of every healthy short-lived leaf and of any CA inside its window (F-25.6.9). [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes `lenny-ops` and the `fix=true` remedies, which closes F-25.4.40 and the Secret delete of F-25.6.9 by removal (LR-1, LR-14). The certificate windows of F-25.6.9 stay with this design (SO-6). ``
   - Reason: LR-1, LR-14; the Problem keeps the finding as found.

2. **change.md**, "Terms", row `| Role resolver |`.
   - Current: `| Role resolver | The step in the gateway and in \`lenny-ops\` (\`PlatformRoles\`) that computes a request's roles from the bearer's claims and the user's row. SO-1 has it add the subject's active security rows and remove any \`security-*\` value it finds elsewhere. |`
   - Replacement: `| Role resolver | The step in the gateway (\`PlatformRoles\`) that computes a request's roles from the bearer's claims and the user's row. SO-1 has it add the subject's active security rows and remove any \`security-*\` value it finds elsewhere. |`
   - Reason: LR-11 removes the `lenny-ops` role resolver.

3. **change.md**, "Terms from other designs and the platform", row `| Event subscriptions |`.
   - Current: `| Event subscriptions | The webhooks of [§25.5](../../spec/25_agent-operability.md#255-operational-event-stream), stored in \`ops_event_subscriptions\`, which notify a tenant of operational events. A delivery is retried three times and is not replayed, so a subscription is a notification path. |`
   - Replacement: `| Event subscriptions | The webhooks of [§25.5](../../spec/25_agent-operability.md#255-operational-event-stream), stored in \`ops_event_subscriptions\` and served by the gateway at \`/v1/admin/event-subscriptions\`, which notify a tenant of operational events. They deliver on the webhook engine of [R6](../0138-rest-only-client-api/change.md#ro-2-rest-additions) in \`0138-rest-only-client-api\`, retried on its schedule with no replay, so a subscription is a notification path ([\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md), LR-3). |`
   - Reason: LR-3. Whether the table keeps the name `ops_event_subscriptions` is 0195's to state.

4. **change.md**, "Terms from other designs and the platform", row `` | `lenny-ops` and `doctor --fix` | ``.
   - Current: `` | `lenny-ops` and `doctor --fix` | `lenny-ops` is Lenny's operations service, which runs diagnostics and their remedies. `lenny-ctl doctor --fix` applies the remedies, among them `certManagerExpiring`, which renews an expiring certificate. | ``
   - Replacement: `` | Certificate diagnostic | The `certManager` findings of §25.6 Diagnostic Endpoints, which the gateway serves under [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) (LR-1) and `lenny-ctl doctor` reads: `certManagerExpiring` for a leaf past its renewal window and `certManagerCaExpiring` for a CA. The diagnostic applies no remedy. | ``
   - Reason: LR-1.

5. **change.md**, "High-level design", first paragraph, last sentence.
   - Current: `The design also fixes two defects in the operator's tooling that its review found.`
   - Replacement: `The design also fixes the certificate windows of the operator's diagnostics, a defect its review found.`
   - Reason: LR-1, LR-14 take the other defect and the remedy.

6. **change.md**, "High-level design", paragraph `**Operator tooling (SO-6 and SO-7).**`.
   - Current: `` **Operator tooling (SO-6 and SO-7).** `doctor --fix` judges each certificate against its own renewal window, re-issues through cert-manager's `Issuing` status condition, and never changes a CA (SO-6). `lenny-ops` loses its rights over Secrets and its `patch` on Certificates, and §25.4 states why it remains inside the PKI trust boundary (SO-7). ``
   - Replacement: `` **Certificate windows (SO-6).** The certificate diagnostic judges each certificate against its own renewal window and reports a CA nearing expiry as a finding for the operator. [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes the remedy and `lenny-ops` with its rights (LR-1, LR-14), so SO-7 is withdrawn. ``
   - Reason: LR-1, LR-14.

7. **change.md**, "Requirements", SOR-8 and SOR-9.
   - Current: `- SOR-8. \`doctor --fix\` never rotates a CA, and the health API reports a healthy install with short-lived certificates as healthy.` and `- SOR-9. \`lenny-ops\` has no standing read of Secrets through the API, and §25.4 states which of its remaining rights keep it inside the PKI's trust boundary.`
   - Replacement: SOR-8 `- SOR-8. No Lenny component deletes a certificate's Secret or rotates a CA, and the health API reports a healthy install with short-lived certificates as healthy.`; SOR-9 `- SOR-9. Withdrawn: [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes \`lenny-ops\` (LR-14).` (keeps the number).
   - Reason: LR-1, LR-14.

8. **change.md**, "Security properties", SP1, second sentence.
   - Current: `The role resolver in the gateway and in \`lenny-ops\` removes \`security-*\` from token claims and from user-row roles before it adds these rows, and the user routes and custom-role routes refuse those names.`
   - Replacement: `The role resolver in the gateway removes \`security-*\` from token claims and from user-row roles before it adds these rows, and the user routes and custom-role routes refuse those names.`
   - Reason: LR-11.

9. **change.md**, "SO-1", "Enforcement points", bullet `- **\`lenny-ops\`.**`.
   - Current: `` - **`lenny-ops`.** §25.4 Authentication requires `platform-admin` or `tenant-admin` on every endpoint. The role ceiling admits the security roles on the read endpoints named in the matrix, under the same tenant scoping as `tenant-admin`. ``
   - Replacement: `` - **Operability routes.** The routes that [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) moves to the gateway's admin API (LR-1 to LR-4) admit the security roles on the read routes named in the matrix, under the same tenant scoping as `tenant-admin`. ``
   - Reason: LR-1 to LR-4, LR-11.

10. **change.md**, "SO-1", "Enforcement points", bullet `- **Subscriptions.**`.
    - Current: `` - **Subscriptions.** `ops_event_subscriptions` gains `owner_class`, `tenant` by default or `security`. A tenant admin can read and cannot change or delete a `security` subscription. ``
    - Replacement: `` - **Subscriptions.** The operational event subscriptions that the gateway serves (0195 LR-3) gain `owner_class`, `tenant` by default or `security`. A tenant admin can read and cannot change or delete a `security` subscription. ``
    - Reason: LR-3.

11. **change.md**, "SO-3", "Existing limits", fourth bullet.
    - Current: `- §25.5 webhook delivery retries three times and then marks the delivery failed with no replay, so a subscription is a notification path and cannot serve as an independent record.`
    - Replacement: `- §25.5 webhook delivery retries on a fixed schedule and then marks the delivery failed with no replay, today in \`lenny-ops\` and on the engine of 0138 R6 under 0195 LR-3, so a subscription is a notification path and cannot serve as an independent record.`
    - Reason: LR-3; the conclusion holds on either engine.

12. **change.md**, "SO-3", "Component", NetworkPolicy bullet.
    - Current: `- Its NetworkPolicy is the \`lenny-ops\` webhook egress rule of §25.4, which excludes private, cluster, and metadata ranges, plus Postgres, \`lenny-evidence\`, and the Token Service. It holds no PKI rights and no Kubernetes rights, so it has no path to the API server.`
    - Replacement: `- Its NetworkPolicy admits TCP 443 to \`0.0.0.0/0\` and \`::/0\` with the excepts that the gateway's \`allow-gateway-egress-external\` of 0138 R6 uses (the cluster pod and service CIDRs, \`egressCIDRs.excludePrivate\`, the link-local ranges, and the IMDS addresses), plus Postgres, \`lenny-evidence\`, and the Token Service. It holds no PKI rights and no Kubernetes rights, so it has no path to the API server.`
    - Reason: LR-14 removes the `lenny-ops` webhook egress rule this bullet borrowed.

13. **change.md**, "SO-3", "Component", last line.
    - Current: `Decision 8 compares this with running delivery in \`lenny-ops\` or the gateway.`
    - Replacement: `Decision 8 compares this with running delivery in \`lenny-ops\`, which [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes, or the gateway.`
    - Reason: LR-14; the decision record stays as written.

14. **change.md**, "SO-6", "Defect" paragraph.
    - No edit to the text (it records the defect). Add after it: `` [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes `applyCertExpiring` with every `fix=true` remedy (LR-1), and the classification moves with the diagnostic endpoints to the gateway. SO-6 keeps the windows and the CA finding. ``
    - Reason: LR-1. LR-1 of `change.md` moves `classifyCert` into the gateway's health checks.

15. **change.md**, "SO-6", heading `#### Remedy` and its paragraphs.
    - Current, paragraph 1: `` `certManagerExpiring` matches a Certificate in `degraded` by time with Ready true, `isCA` false, no `lenny.dev/doctor-optout`, and no current `Issuing=True` condition. The fix sets `Issuing=True` with reason `ManuallyTriggered` through the `certificates/status` subresource, which is what `cmctl renew` does (see "Evidence"). cert-manager then re-issues into the same Secret, and the existing certificate stays in place until the new one arrives. The fix deletes no Secret and sets no `cert-manager.io/issue-temporary-certificate` annotation. ``
    - Replacement: heading `#### Finding`; paragraph `` `certManagerExpiring` reports a Certificate in `degraded` by time with Ready true and `isCA` false, with `remediation: "manual"` and a pointer to the `cert-manager-outage` runbook, which renews it with `cmctl renew` (see "Evidence"). The diagnostic changes nothing: [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes `fix=true` (LR-1), so no Lenny component deletes a certificate's Secret or writes a Certificate's status. ``
    - Current, paragraph 2: `SO-6 adds \`update\` on \`certificates/status\` to the \`lenny-ops\` Role, to §25.4, and to the preflight list, so the remedy works when SO-6 lands with SO-7 still ahead.`
    - Replacement: remove.
    - Current, paragraph 3: `An \`isCA\` Certificate in \`degraded\` or \`unhealthy\` produces \`certManagerCaExpiring\` with \`remediation: "manual"\` and a pointer to the \`ca-rotation\` runbook, and \`diagnostics.fix_skipped\` records \`reason: is_ca\`. Failure of the status write records \`diagnostics.fix_failed\` and changes nothing.`
    - Replacement: `An \`isCA\` Certificate in \`degraded\` or \`unhealthy\` produces \`certManagerCaExpiring\` with \`remediation: "manual"\` and a pointer to the \`ca-rotation\` runbook.`
    - Current, paragraph 4: `The removal of the annotation has a second reason. cert-manager documents that annotation as placing a temporary certificate on the Secret until the final one returns. A temporary certificate in an mTLS leaf's Secret is a risk this design has not measured, and the new remedy does not need the annotation. [The egress design](../0127-egress-and-git/change.md)'s \`lenny.dev/doctor-optout\` annotations remain valid as a hard skip.`
    - Replacement: `` The `lenny.dev/doctor-optout` annotation has no reader once the remedy is removed, and the egress Certificates of [the egress design](../0127-egress-and-git/change.md) carry none. ``
    - Reason: LR-1. Keep the section heading `### SO-6: F-25.6.9, certificate windows and the remedy` unchanged, because 0127 (until edited), 0128, and 0148 link its anchor.

16. **change.md**, `### SO-7: F-25.4.40, \`lenny-ops\` rights` and all of its subsections ("Current use", "Change", "Statement for §25.4").
    - Replacement: keep the heading (0128 and 0148 link `#so-7-f-25440-lenny-ops-rights`) and replace the body with: `` Withdrawn. [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes `lenny-ops` with its ServiceAccount, Role, and ClusterRole (LR-14), which closes F-25.4.40 and the unused Deployment writes of F-25.6.10 by removal. The `coreDnsStuckEndpoint` remedy goes with `fix=true` (LR-1), and the version source of `versionsource.HelmChart` goes with `lenny-ops`. `TestOpsRBACMatchesSpecCanonicalBlock` and its entry in `tests/registers/skip-reasons.yaml` are deleted by 0195's removal step, which edits `tests/registers/` under "Review changes to the merge gate". The analysis that this section held is in the history of this file at the commit before 0195's records merge. ``
    - Reason: LR-1, LR-14. Note for 0195: 0128 and 0148 cite SO-7 as the narrowing of `lenny-ops` rights; Part 2 edits them.

17. **change.md**, "Configuration by scope", row `` | `admin.doctor.allowedFixes` | ``.
    - Current: `` | `admin.doctor.allowedFixes` | Fixes `doctor --fix` may apply. | Deployment | Platform admin (Helm) | Existing list | Existing value. | ``
    - Replacement: remove the row.
    - Reason: LR-1 removes `doctor --fix`.

18. **change.md**, "Worked scenarios", paragraph `` **`doctor --fix`.** ``.
    - Current: `` **`doctor --fix`.** Carol runs `lenny-ctl doctor --fix`. Every 24-hour leaf is inside its window with no fault, so nothing matches, and the `certManager` component reports `healthy`. Later a leaf passes its renewal time by 3 hours with Ready true, and the fix sets `Issuing=True`. A CA nearing expiry is reported as `certManagerCaExpiring` with a pointer to the rotation runbook, and nothing changes it. ``
    - Replacement: `` **`lenny-ctl doctor`.** Carol runs `lenny-ctl doctor`. Every 24-hour leaf is inside its window with no fault, so nothing is reported, and the `certManager` component reports `healthy`. Later a leaf passes its renewal time by 3 hours with Ready true, and `certManagerExpiring` reports it with the `cert-manager-outage` runbook, which renews it with `cmctl renew`. A CA nearing expiry is reported as `certManagerCaExpiring` with a pointer to the rotation runbook. The diagnostic changes neither. ``
    - Reason: LR-1, LR-13.

19. **change.md**, "Interactions with `0127-egress-and-git`", rows for the annotation and the PKI residual.
    - Current: `` | `lenny.dev/doctor-optout`, [EG-11](../0127-egress-and-git/steps.md#steps) | That design does not wait for SO-6. After SO-6, the annotation is optional for those Certificates. | `` and `` | PKI residual under "Transport security" | SO-7 narrows it as stated, and `lenny-ops` stays inside the boundary. | ``
    - Replacement: `` | `lenny.dev/doctor-optout`, [EG-11](../0127-egress-and-git/steps.md#steps) | No longer rendered: 0195 removes the remedy it guarded (LR-1). | `` and `` | PKI residual under "Transport security" | The controller stays inside the boundary. `lenny-ops` leaves with 0195 (LR-14). | ``
    - Reason: LR-1, LR-14.

20. **change.md**, "Residual risks", bullet `` - **`lenny-ops`.** It remains inside the PKI trust boundary after SO-7. ``
    - Replacement: remove.
    - Reason: LR-14.

21. **change.md**, "Defects found while verifying", intro and row F-25.6.10.
    - Current intro sentence: `F-25.6.9 and F-25.4.40 are under SO-6 and SO-7.`
    - Replacement: `F-25.6.9 is under SO-6 for its windows; [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) closes its Secret delete and F-25.4.40 by removal (LR-1, LR-14).`
    - Current row: `` | F-25.6.10 | Low | The `coreDnsStuckEndpoint` remedy patches `kube-system/coredns` with no right there, and `lenny-ops` holds Deployment writes in its own namespace that no code uses. | SO-7, under decision 18 | ``
    - Replacement: `` | F-25.6.10 | Low | The `coreDnsStuckEndpoint` remedy patches `kube-system/coredns` with no right there, and `lenny-ops` holds Deployment writes in its own namespace that no code uses. | [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md), by removal of the remedy (LR-1) and of `lenny-ops` (LR-14) | ``
    - Reason: LR-1, LR-14.

22. **change.md**, "Specification sections affected", last four bullets.
    - Current: `- §25.1 and §25.4 Authentication: the role ceiling. §25.4 "ServiceAccount and RBAC": the reconciled block and **PKI trust boundary**.`
    - Replacement: `- §10.2 Authentication, the permission matrix: the security roles on the operability read routes that [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) moves to the gateway (LR-1 to LR-4).`
    - Current: `- §25.5 Operational Event Stream: \`owner_class\` and **Tenant Isolation**.`
    - Replacement: `- §25.5 Operational Event Stream, as 0195 restates it for the gateway (LR-2, LR-3): \`owner_class\` and **Tenant Isolation**.`
    - Current: `- §25.6 Diagnostic Endpoints: the \`certManagerExpiring\` row, the new CA finding. §25.8 "Cert-Manager Integration" and "Version Aggregation": thresholds, the alert sentence, and the version source.`
    - Replacement: `- §25.6 Diagnostic Endpoints: the \`certManagerExpiring\` finding without a remedy, and the new CA finding. The relative thresholds and the corrected \`CertExpiryImminent\` sentence go where 0195 places the cert-manager health text of §25.8 "Cert-Manager Integration".`
    - Current: `- §25.9 Audit Log Query API: permission statement, which it lacks today, and §25.12 tools for the new roles.`
    - Replacement: `- §25.9 Audit Log Query API: permission statement, which it lacks today.`
    - Reason: LR-1, LR-2, LR-3, LR-7 (version aggregation and most of §25.8 go), LR-10 (§25.12 leaves), LR-11.

23. **change.md**, "Documentation", "Changes to existing pages", three rows.
    - Current (end of the `operator-guide/security.md` row): `..., and the trust statement adds the \`lenny-ops\` boundary paragraph. |`
    - Replacement: `... . |` (drop the clause).
    - Current: `` | `operator-guide/agent-operability.md` and `lenny-ctl.md` | `doctor --fix` behaviour, the new CA finding, the removed Secret delete, and the new commands. | ``
    - Replacement: `` | `operator-guide/agent-operability.md` and `lenny-ctl.md` | The certificate findings' relative windows, the new CA finding, and the new commands. | ``
    - Current (in the `runbooks/` row): `` `cert-manager-outage.md` adopts the relative thresholds and the status-based fix, ``
    - Replacement: `` `cert-manager-outage.md` adopts the relative thresholds and renews a certificate with `cmctl renew`, ``
    - Reason: LR-1, LR-14.

24. **change.md**, "Tests", `static`, second and third bullets.
    - Current: `` - `TestOpsRBACMatchesSpecCanonicalBlock` and its entry in `tests/registers/skip-reasons.yaml` are deleted, and no test reads the §25.4 block. `` and `` - After SO-6, a rendered `lenny-ops` Role has `update` on `certificates/status`. After SO-7, the rendered Role carries exactly the rule set of SO-7's table: ... ``
    - Replacement: remove both; 0195's removal step deletes the test and its register entry (edit 16).
    - Reason: LR-14.

25. **change.md**, "Tests", the remedy cases.
    - Current: `- The doctor remedy against a kube-apiserver with a cert-manager CRD: it updates only the status subresource, deletes no Secret, and repeats safely.`
    - Replacement: `- The certificate diagnostic against a kube-apiserver with a cert-manager CRD: it reports each Certificate's state from its own window and writes nothing.`
    - Current: `` - `lenny-ctl doctor --fix` on a healthy chart with 24-hour leaves changes nothing, and `certManager` reports `healthy`. The existing `diagnostics_fix_test.go` changes to expect the status-based re-issue with the Secret UID unchanged and no annotation. ``
    - Replacement: `` - `lenny-ctl doctor` on a healthy chart with 24-hour leaves reports nothing, and `certManager` reports `healthy`. ``
    - Current: `- cert-manager down during \`doctor --fix\`: a leaf with Ready false is not matched, and the state goes to \`degraded\` and then \`unhealthy\` on schedule.`
    - Replacement: `- cert-manager down while the certificate diagnostic runs: a leaf with Ready false is reported \`degraded\` and then \`unhealthy\` on schedule.`
    - Current (security): `` - **`lenny-ops` rights.** Its ServiceAccount cannot read, list, or delete a Secret or patch a Certificate's spec, and it cannot patch, update, or scale a Deployment. The residual Job path is asserted, so the §25.4 statement cannot drift from behaviour. ``
    - Replacement: remove.
    - Reason: LR-1, LR-14. `diagnostics_fix_test.go` is deleted with `fix=true` by 0195.

26. **decisions.md**, "Decisions", decisions 18, 20, 21, and 22.
    - Replacement: keep each settled text and append one line, in the form decision 17 uses: `Amended on <date of 0195's records merge>: [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes \`lenny-ops\` and the \`fix=true\` remedies (LR-1, LR-14), so this decision has no remaining subject.` For decision 20, append instead: `... removes the remedy (LR-1), so the \`Issuing\` condition is no longer written; the windows of SO-6 stand.`
    - Reason: LR-1, LR-14.

27. **steps.md**, `### 0142.S1 Security roles`, body.
    - Current (fragments): `The security roles, \`tenant_security_principals\`, the resolver rules in the gateway and \`lenny-ops\`, reserved role names, protected subjects, the introspection exemption, \`audit.read\` and \`audit.recover\`, the \`lenny-ops\` ceiling, security-owned subscriptions, ...`
    - Replacement: `The security roles, \`tenant_security_principals\`, the resolver rules in the gateway, reserved role names, protected subjects, the introspection exemption, \`audit.read\` and \`audit.recover\`, the security roles on the operability routes that 0195 moves to the gateway, security-owned subscriptions, ...`
    - Reason: LR-11. Order: if 0142.S1 lands before 0195, the `lenny-ops` half is built and then deleted; recommend the replacement.

28. **steps.md**, `### 0142.S8 Certificate windows and the remedy`.
    - Current heading: `### 0142.S8 Certificate windows and the remedy`; body `The windows, the remedy with its \`certificates/status\` rule, and the CA finding. It depends on no step and can land at any point.`
    - Replacement: heading `### 0142.S8 Certificate windows and the CA finding`; body `The windows and the CA finding. The remedy and its \`certificates/status\` rule leave with \`fix=true\` under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-1). It depends on no step and can land at any point.` Keep `closes: [F-25.6.9]` if 0195 lists F-25.6.9 as closed jointly; otherwise `closes: [F-25.6.9 (part)]`.
    - Reason: LR-1.

29. **steps.md**, `### 0142.S9 lenny-ops rights`.
    - Current: `- status: Planned`, `- closes: [F-25.4.40, F-25.6.10]`, and the body.
    - Replacement: `- status: Cancelled`; `closes` removed; body `Cancelled by [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md), which removes \`lenny-ops\` and the remedies (LR-1, LR-14) and closes F-25.4.40 and F-25.6.10 by removal.`
    - Reason: LR-14.

30. **steps.md**, "Notes on the steps", second paragraph.
    - Current: `The outline stated that SO-4, SO-5, and SO-7 depend on nothing. The approval parts of SO-4 and SO-5 need the approver role, and SO-7 needs the new remedy, so the dependencies above correct it.`
    - Replacement: `The outline stated that SO-4 and SO-5 depend on nothing. The approval parts of SO-4 and SO-5 need the approver role, so the dependencies above correct it.`
    - Reason: LR-14.

#### No edit

- change.md, "Scope" (`the operator tooling defects that this review filed`): still true for SO-6.
- change.md, SO-3 `rotate-secret` row (`following §25.5`), URL validation (`§25.5's **SSRF and DNS Rebinding Protections**`), secret storage (`§25.5's **Webhook Secret Lifecycle**`), "Configuration by scope" `Security-owned subscriptions | §25.5 webhooks`, `security` test `**Destination SSRF.** Each §25.5 case`: §25.5's rules survive on the gateway (LR-3).
- change.md, SO-4b **Coverage.** (`a routine diagnostic`), decision 15 (`operators lose a routine diagnostic`): unrelated sense of "diagnostic".
- change.md, "Tests" intro (`// diagnosis:` comments): unrelated.
- decisions.md, decision 8 (`The \`lenny-ops\` alternative reuses its webhook egress rule ...`): settled reasoning, kept as a record; edit 13 points to 0195.

---

### 0149 Tenant scoping and identity

Quoted as asked:

- TS-2 in "High-level design": `**Identity model and platform boundary (TS-2).** The deployment issuer, which can be an operator's identity broker, stays the default identity source. TS-2 states the broker contract, builds a token's claims from an allowlist, removes \`platform-admin\` from every IdP token, and confines \`platform-admin\` rows to one operator tenant.`
- TS-2, "Role boundary": `- The IdP boundary, beside \`normalizeUserBearer\`, removes every platform role from an IdP-verified token's roles on the gateway and on the Token Service.` and `` - **Operators' staff.** `auth.platformAdminTenant` names one operator tenant, and rows of a platform role exist only there, on every write path: ... ``
- TP5: `- TP5. A role claim from an IdP cannot confer \`platform-admin\`. A \`platform-admin\` row can exist only in one configured operator tenant, so a subject in any other tenant cannot hold the role. Whichever issuer authenticates the operator tenant can assert a staff subject, so that issuer holds platform authority: with the deployment issuer in that position, a broker compromise reaches every tenant.`
- §25.1 among 0149's edits: yes. "Specification sections affected" lists `- §25.1: an IdP token's \`scope\` is filtered to \`tools:\` values at the boundary, and \`caller_type: "agent"\` comes from the source's mapping.` It also lists `- §25.4: \`lenny-ops\` keeps one issuer.` 0149 does not rewrite §25.1 "Authentication for Agent Callers"; its §25.1 edit concerns the scope filter and `caller_type`. LR-11's rewrite (AZ-1, AZ-5) and 0149's §25.1 bullet touch the same section, and whichever lands second writes onto the other's text.

#### Edits

1. **change.md**, "Terms from other designs and the platform", row `| Service identity |`.
   - Current: `| Service identity | A Kubernetes service account token, such as that of \`lenny-ops-sa\` under [§25.4](../../spec/25_agent-operability.md#254-the-lenny-ops-service), which the gateway's \`serveServiceIdentity\` verifies through a Kubernetes \`TokenReview\` (\`pkg/gateway/api/serviceidentity\`). It carries the roles the deployment grants that account, which can include \`platform-admin\`, and it stays exempt from this design's identity source checks as a recovery path. |`
   - Replacement: remove the row.
   - Reason: LR-11 removes the Kubernetes service-account principal at the admin API (`serviceidentity`, `--platform-admin-service-accounts`, `lenny-ops-sa`).

2. **change.md**, same table, row `` | `lenny-ops` | ``.
   - Current: `| \`lenny-ops\` | Lenny's operations service, for operators and their automation ([§25](../../spec/25_agent-operability.md)). |`
   - Replacement: `| \`lenny-ops\` | Lenny's operations service, for operators and their automation ([§25](../../spec/25_agent-operability.md)), which [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes. |`
   - Reason: LR-14; the term stays because the defect list (F-13.3.27) still names it.

3. **change.md**, "Verifier registry" steps, step 3.
   - Current (last sentence): `The gateway's \`serveServiceIdentity\`, which admits §25.4's service accounts, still submits a \`TokenReview\` for a token claiming its audience, which is an existing path and is not an issuer fetch.`
   - Replacement: remove the sentence.
   - Reason: LR-11.

4. **change.md**, "Caller-type namespaces." paragraph.
   - Current (fragment): `... with \`401 SUBJECT_RESERVED\` and an \`auth_failure\` event naming the reason, on the gateway, on \`lenny-ops\`, and on the Token Service.`
   - Replacement: `... with \`401 SUBJECT_RESERVED\` and an \`auth_failure\` event naming the reason, on the gateway and on the Token Service.`
   - Reason: LR-11.

5. **change.md**, "Role boundary", third bullet.
   - Current: `` - `platform-admin` comes from a platform-managed role row, a Lenny-issued token, or a §25.4 service identity. `/v1/admin/users` already allows a `platform-admin` to grant that role, and §15.1 must list that surface, which it omits today. ``
   - Replacement: `` - `platform-admin` comes from a platform-managed role row or a Lenny-issued token. An operability agent that needs it is a service account of [`0143-service-account-credentials`](../0143-service-account-credentials/change.md) in the operator tenant, under [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) (LR-11). `/v1/admin/users` already allows a `platform-admin` to grant that role, and §15.1 must list that surface, which it omits today. ``
   - Reason: LR-11.

6. **change.md**, "User lifecycle (TS-4)", bullet `- **Refusal at authentication.**`.
   - Current (fragment): `A \`full_revoke\` row refuses every bearer with \`403 USER_INVALIDATED\`, ..., on the gateway, on \`lenny-ops\`, and for a caller credential at \`/v1/oauth/token\`, so the code has one status ...`
   - Replacement: `A \`full_revoke\` row refuses every bearer with \`403 USER_INVALIDATED\`, ..., on the gateway and for a caller credential at \`/v1/oauth/token\`, so the code has one status ...`
   - Reason: LR-11.

7. **change.md**, same list, bullet `- **Deleted rows and store errors.**`.
   - Current (sentences): `` `lenny-ops` deliberately authorizes on the token's roles when the lookup fails (`claimOnLookupError`, §25.4), and this design leaves that as written, so a Postgres outage suspends the refusal on `lenny-ops` alone. A §25.4 service identity is unaffected, which keeps a recovery path. ``
   - Replacement: remove both sentences.
   - Reason: LR-11 removes the `lenny-ops` verifier path and the service identity.

8. **change.md**, "Findings carried from the remediation plan" (bullet `- **0149.S6, F-10.2.27.**`).
   - Current (fragment): `The verifier registry states the audience of each Lenny-issued token class and the audiences each verifier, the gateway and \`lenny-ops\`, accepts, with the check on by default ...`
   - Replacement: `The verifier registry states the audience of each Lenny-issued token class and the audiences the gateway's verifier accepts, with the check on by default ...`
   - Reason: LR-11 removes the `lenny-ops` audience.

9. **change.md**, "Residual risks", bullet `` - **Invalidation during a Postgres outage.** `lenny-ops` falls back to token roles, as above. ``
   - Replacement: remove.
   - Reason: LR-11.

10. **change.md**, "Specification sections affected", bullet `- §25.4: \`lenny-ops\` keeps one issuer.`
    - Replacement: remove.
    - Reason: LR-14 removes §25.4.

11. **change.md**, "Specification sections affected", §15.1 bullet.
    - Current (fragment): `` `USER_INVALIDATED` (403) also returned at authentication on the gateway, `lenny-ops`, and `/v1/oauth/token` for a `full_revoke` row, ``
    - Replacement: `` `USER_INVALIDATED` (403) also returned at authentication on the gateway and `/v1/oauth/token` for a `full_revoke` row, ``
    - Reason: LR-11.

12. **change.md**, "Tests", the TS-4 case.
    - Current: `- A full-revoked user's bearer gets \`403 USER_INVALIDATED\` on the gateway, \`lenny-ops\`, and \`/v1/oauth/token\`.`
    - Replacement: `- A full-revoked user's bearer gets \`403 USER_INVALIDATED\` on the gateway and \`/v1/oauth/token\`.`
    - Reason: LR-11.

13. **change.md**, "Tests", the Postgres loss case.
    - Current: `- Postgres loss during a decision or a mint fails closed. During the loss, the gateway refuses every bearer on the role lookup, and \`lenny-ops\` authorizes on token roles as §25.4 states.`
    - Replacement: `- Postgres loss during a decision or a mint fails closed. During the loss, the gateway refuses every bearer on the role lookup.`
    - Reason: LR-11.

#### No edit

- change.md, `service_claim` row (`as §25.1's agent callers need`) and the `scope` filter paragraph (`as §25.1's deployer policies at the IdP need`): still accurate; LR-11 keeps agent callers as service accounts and AZ-3 (scope model) is out of 0195's scope.
- change.md, "Specification sections affected" `- §25.1: an IdP token's \`scope\` ...`: see above.
- change.md, defect `- F-13.3.27 (Medium, TS-2): a playground-origin \`subject_token\` loses \`origin\` on exchange, and \`lenny-ops\` accepts the result.`: records today's tree.
- change.md, step 7 of the verifier registry (`strips one \`~svc~\` or \`~agt~\``), the snapshot paragraph, a proof login test: matched only `[Ss]ervice identity`-adjacent words or `ops\.`; unrelated.
- steps.md and decisions.md: no hit names `lenny-ops`; decision 42 (resolver part of SA-6) is unaffected.

---

### 0143 Service account credentials

#### Edits

1. **change.md**, "Terms", row `` | `agent` caller | ``.
   - Current: `` | `agent` caller | A caller whose token carries `caller_type: agent`, which [§25.1](../../spec/25_agent-operability.md#251-design-philosophy-and-agent-model) assigns to the service accounts of AI agents that operate Lenny with the `platform-admin` or `tenant-admin` role. | ``
   - Replacement: `` | `agent` caller | A caller whose token carries `caller_type: agent`, which [§25.1](../../spec/25_agent-operability.md#251-design-philosophy-and-agent-model) assigns to the service accounts of AI agents that operate Lenny with the `platform-admin` or `tenant-admin` role. Under [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) (LR-11), such an agent is a service account of this design using client credentials, held in the operator tenant when it needs `platform-admin`. | ``
   - Reason: LR-11.

2. **change.md**, "SA-6 Subject namespaces", **Where it is enforced.**, item 1.
   - Current (sentence): `The gateway, \`lenny-ops\`, and the Token Service share the resolver, so all three hold the rule.`
   - Replacement: `The gateway and the Token Service share the resolver, so both hold the rule.`
   - Reason: LR-11.

3. **change.md**, "Specification changes", row for §25.1 and §25.4.
   - Current: `` | [§25.1 Design Philosophy and Agent Model](../../spec/25_agent-operability.md#251-design-philosophy-and-agent-model) and [§25.4 The `lenny-ops` Service](../../spec/25_agent-operability.md#254-the-lenny-ops-service), **Calling the Gateway** | An `agent` caller's Lenny subject carries `~agt~`, and the platform service account's principal follows the answer to O8. | ``
   - Replacement: `` | [§25.1 Design Philosophy and Agent Model](../../spec/25_agent-operability.md#251-design-philosophy-and-agent-model) | An `agent` caller's Lenny subject carries `~agt~`. [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) rewrites "Authentication for Agent Callers" (LR-11) and removes §25.4 with its Kubernetes service account principal; whichever lands second writes onto the other's text. | ``
   - Reason: LR-11, LR-14; O8 is withdrawn.

4. **change.md**, "Non-specification changes", row `` | `pkg/auth/jwt` and the verifier registry | ``.
   - Current (sentence): `` `cmd/lenny-ops` shares the resolver. ``
   - Replacement: remove the sentence.
   - Reason: LR-14.

5. **change.md**, "Non-specification changes", row `` | `pkg/gateway/api/serviceidentity` and `pkg/auth/authmw` | The Kubernetes service account path, as O8 settles it. | ``
   - Replacement: remove the row.
   - Reason: LR-11; 0195 removes the path.

6. **decisions.md**, "Open decisions", **O8. The Kubernetes service account path under SA-6.**
   - Replacement: move O8 to a new section `## Withdrawn open decisions` after "Decisions", in the form 0142 uses, with the line: `[\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) withdraws O8: it removes \`ServiceIdentity.ResolveService\`, \`--platform-admin-service-accounts\`, and \`lenny-ops-sa\` (LR-11), so no principal takes the TokenReview path at the admin API and SA-6 has no second path to cover. O8 no longer blocks 0143.S1. Its text is kept as it was raised.`
   - Reason: LR-11.

#### No edit

- decisions.md, settled O4 row (`§25.1's \`agent\` callers are operability service accounts holding \`platform-admin\` or \`tenant-admin\``): consistent with LR-11.
- change.md, "Tests" intro (`// diagnosis:`): unrelated.

---

### 0189 In-cluster TLS identities

Recommendation behind these edits: withdraw TI-5 and cancel 0189.S4. The admin-API TLS listener exists for `lenny-ops`; the remaining in-cluster callers (the admission webhook, the bootstrap Job, and the deployment config sync) use the plaintext `gateway.internalPort` listener, which TI-5 keeps. This is the owner's choice, since review 3 says 0189 "keeps or drops it on its own merits"; the edits are written for the drop. If the owner keeps the listener for those callers, TI-5 needs a rewrite naming them instead of `lenny-ops`.

#### Edits

1. **change.md**, "Problem", fifth bullet.
   - Current: `` - `lenny-ops` reaches the gateway's admin API at `gateway.internalTLSPort`, which the chart sets to the port of the LLM proxy listener, and the gateway binds no admin-API TLS listener, so every handshake fails (T-25.4.18 in `TEST-GAPS.md`). The security test of that hop asserts only that no plaintext handshake occurred, so it passes while every handshake fails (T-25.4.20). ``
   - Replacement: append `` [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes `lenny-ops` and this hop (LR-14), which closes by removal T-25.4.18 (the `lenny-ops` admin-API hop fails every TLS handshake, because no admin TLS listener binds `internalTLSPort`) and T-25.4.20 (the NET-070 handshake test asserts only that plaintext handshakes stay at zero), so this change no longer carries TI-5. ``
   - Reason: LR-14.

2. **change.md**, "Scope", first paragraph.
   - Current (fragments): `The change covers the TLS identities of the in-cluster hops between the gateway, the agent pods, and \`lenny-ops\`: ...; the binding of a forwarded call to the calling pod's session; the gateway's admin-API TLS listener that \`lenny-ops\` dials; and the test overlay and suites that exercise them.`
   - Replacement: `The change covers the TLS identities of the in-cluster hops between the gateway and the agent pods: ...; the binding of a forwarded call to the calling pod's session; and the test overlay and suites that exercise them.`
   - Reason: LR-14.

3. **change.md**, "Terms", row `| Gateway trust bundle |`.
   - Current: `| Gateway trust bundle | **[design]** The ConfigMap \`lenny-mtls-gateway-ca\` that the controller writes to each agent namespace and to the release namespace, holding the current \`lenny-mtls-ca\` certificate and, while \`mtls.previousCA\` is set, the previous one. The adapter and \`lenny-ops\` verify the gateway against it. |`
   - Replacement: `| Gateway trust bundle | **[design]** The ConfigMap \`lenny-mtls-gateway-ca\` that the controller writes to each agent namespace, holding the current \`lenny-mtls-ca\` certificate and, while \`mtls.previousCA\` is set, the previous one. The adapter verifies the gateway against it. |`
   - Reason: LR-14. The release-namespace copy had `lenny-ops` as its only reader; the same change applies to TI-1 **The gateway trust bundle.** (`to each agent namespace and to the release namespace`) and to 0189.S2's step text (`which 0189.S4 builds for the release namespace when it lands first`). If the owner wants the copy kept for future in-cluster readers, keep "and to the release namespace" and drop only `lenny-ops`.

4. **change.md**, "Resource owners", row `| Gateway admin-API TLS listener |`.
   - Current: `| Gateway admin-API TLS listener | The gateway at start, when \`ops.tls.internalEnabled\` is true (TI-5) | The gateway's shutdown sequence, with its other listeners |`
   - Replacement: remove the row.
   - Reason: LR-14.

5. **change.md**, "High-level design", second-to-last paragraph.
   - Current: `The gateway serves its admin API over TLS on \`gateway.internalTLSPort\`, which \`lenny-ops\` already dials, once the LLM proxy no longer holds that port, and \`lenny-ops\` trusts the gateway's CA by default.`
   - Replacement: remove.
   - Reason: LR-14.

6. **change.md**, "TI-1 The agent-pod certificate", bullet `- Only the gateway's agent verifiers trust the agent CA bundle.`
   - Current (sentence): `The Token Service, the \`CH-HOLDERFORWARD\` listener and its dialling replica, the adapter's check of the gateway, and \`lenny-ops\` never accept a chain that passes through the agent-pod signer's CA.`
   - Replacement: `The Token Service, the \`CH-HOLDERFORWARD\` listener and its dialling replica, and the adapter's check of the gateway never accept a chain that passes through the agent-pod signer's CA.`
   - Reason: LR-14.

7. **change.md**, `### TI-5 The gateway's admin-API TLS listener` and its paragraphs (the listener, **Trust in `lenny-ops`.**, **The plaintext listener.**, and the dependency on 0133.S2).
   - Replacement: keep the heading and replace the body with: `Withdrawn. The listener's only client was \`lenny-ops\`, which [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes (LR-14). The plaintext \`gateway.internalPort\` listener stays for the admission webhook, the bootstrap Job, and the deployment config sync. T-25.4.18 and T-25.4.20 close by removal in 0195.`
   - Reason: LR-14.

8. **change.md**, `### TI-6 The test overlay and suites`.
   - Current (fragments): `` `tests/testinfra/kind/e2e-values.yaml` sets `mtls.enabled: true`, ..., sets `ops.tls.internalEnabled: true` and a `global.saTokenAudience`, ... `` and the last sentence `` `TestOpsAdminAPITLSHandshakeCompletes_spec_25_4` runs in place of its skip, and `TestOpsAdminAPINoPlaintextHandshake_spec_25_4` also asserts that `lenny_ops_admin_api_tls_handshake_total{result="tls"}` increases after a driven request and that `result="tls_error"` does not (T-25.4.20). ``
   - Replacement: `` ..., sets a `global.saTokenAudience`, ... ``; remove the last sentence. 0195's removal step deletes both tests and the skip entry.
   - Reason: LR-14.

9. **change.md**, "Specification", bullet `- §10.3 **CA rotation procedure** and **Certificate revocation:**`.
   - Current (fragment): `the gateway trust bundle that carries \`mtls.previousCA\` to adapters and \`lenny-ops\`,`
   - Replacement: `the gateway trust bundle that carries \`mtls.previousCA\` to adapters,`
   - Reason: LR-14.

10. **change.md**, "Specification", bullet `- [§25.4 The \`lenny-ops\` Service](...) and [§13.2 Network Isolation](...)`.
    - Replacement: remove the bullet.
    - Reason: LR-14.

11. **change.md**, "Non-specification changes".
    - Current (`cmd/lenny-gateway` bullet, end): `..., the start refusals outside dev mode, and \`--internal-tls-addr\` with its listener;`
    - Replacement: `..., and the start refusals outside dev mode;`
    - Current (`charts/lenny` bullet, fragment): `..., the admin-API TLS port on the gateway container, \`gateway.internalTLSSecretName\` of decision 5 under O9, the \`lenny-ops\` mount of \`lenny-mtls-gateway-ca\`, the \`lenny-ops\` rule on \`gateway.internalPort\` rendered only without internal TLS, and the corrected comment of \`ops.tls.caBundleConfigMap\`.`
    - Replacement: drop all five items; the bullet ends after `the refusal of \`mtls.enabled: true\` with \`certmanager.enabled: false\``.
    - Current (`tests/testinfra/kind/e2e-values.yaml` bullet): `` `mtls.enabled: true`, `ops.tls.internalEnabled: true`, and a `global.saTokenAudience`. ``
    - Replacement: `` `mtls.enabled: true` and a `global.saTokenAudience`. ``
    - Current (`tests/registers/` bullet, sentence): `` `tests/registers/skip-reasons.yaml`: the skip of `TestOpsAdminAPITLSHandshakeCompletes_spec_25_4` is deleted by 0189.S4. ``
    - Replacement: remove the sentence (0195 deletes it).
    - Reason: LR-14.

12. **change.md**, "Documentation".
    - Current: `` - `docs/operator-guide/ingress-and-tls.md` (operator): the admin-API TLS listener on `gateway.internalTLSPort`, the certificate it serves under each `mtls.enabled` value, the default trust of `lenny-ops` through `lenny-mtls-gateway-ca`, and the plaintext listener's refusal of `lenny-ops` with internal TLS on. ``
    - Replacement: remove the bullet.
    - Current (`ca-rotation.md` bullet, fragment): `and how \`mtls.previousCA\` now reaches adapters and \`lenny-ops\` through \`lenny-mtls-gateway-ca\`.`
    - Replacement: `and how \`mtls.previousCA\` now reaches adapters through \`lenny-mtls-gateway-ca\`.`
    - Current (`docs/reference/configuration.md` bullet, fragments): `the gateway flags \`--gateway-dns-name\` and \`--internal-tls-addr\`;` and `` `gateway.internalTLSSecretName` with its refusal to render (decision 5, under O9), ``
    - Replacement: `the gateway flag \`--gateway-dns-name\`;` and drop the `gateway.internalTLSSecretName` item.
    - Reason: LR-14.

13. **change.md**, "Tests".
    - Current (intro): `Each test carries a \`// spec:\` annotation for the §10.3, §10.2, §28.5.1, §25.4, or §4.6.1 heading it verifies, ...`
    - Replacement: `Each test carries a \`// spec:\` annotation for the §10.3, §10.2, §28.5.1, or §4.6.1 heading it verifies, ...`
    - Current (**Unit**, fragments): `the chart's refusals to render with \`mtls.enabled: false\`, \`ops.tls.internalEnabled: true\`, and no \`gateway.internalTLSSecretName\` (decision 5), and with \`mtls.enabled: true\` and \`certmanager.enabled: false\`;` and `of \`--require-cert-issuance\`, of the \`lenny-ops\` mount, and of no \`lenny-ops\` rule on \`gateway.internalPort\` with internal TLS on;`
    - Replacement: `the chart's refusal to render with \`mtls.enabled: true\` and \`certmanager.enabled: false\`;` and `of \`--require-cert-issuance\`;`
    - Current (**e2e_kind**, fragment): `the overlay with \`mtls.enabled: true\`, \`ops.tls.internalEnabled: true\`, and a token audience;`
    - Replacement: `the overlay with \`mtls.enabled: true\` and a token audience;`
    - Current (**Security**, fragments): `is refused by the Token Service, the \`CH-HOLDERFORWARD\` listener, the adapter, and \`lenny-ops\`;` and `the admin-API handshake tests of TI-6; \`lenny-ops\` is refused on the plaintext admin listener with internal TLS on.`
    - Replacement: `is refused by the Token Service, the \`CH-HOLDERFORWARD\` listener, and the adapter;` and drop the last two items (the list ends at `repeated refused tokens close the connection.`).
    - Reason: LR-14.

14. **decisions.md**, "Decisions", decisions 5 and 8.
    - Replacement: keep each and append `Amended on <date of 0195's records merge>: TI-5 is withdrawn because [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes its only client (LR-14), so this decision has no remaining subject.`
    - Reason: LR-14.

15. **decisions.md**, "Open decisions", O9, last paragraph.
    - Current (sentence): `The answer blocks 0189.S2, 0189.S4 (the \`gateway.internalTLSSecretName\` half of TI-5), and the §10.3 **Certificate authority:** edit.`
    - Replacement: `The answer blocks 0189.S2 and the §10.3 **Certificate authority:** edit. Its \`gateway.internalTLSSecretName\` half is moot since TI-5 is withdrawn under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md).`
    - Also, in option (a): `` `gateway.internalTLSSecretName` then serves dev mode only and is dropped from decision 5, `` becomes `` `gateway.internalTLSSecretName` is not needed, ``.
    - Reason: LR-14.

16. **steps.md**, `### 0189.S4 Gateway admin-API TLS listener`.
    - Replacement: `- status: Cancelled`; remove `depends-on` and `closes`; body `Cancelled: TI-5 is withdrawn because [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes \`lenny-ops\`, the listener's only client (LR-14). T-25.4.18 (its listener half) and T-25.4.20 close by removal in 0195; the port collision half of T-25.4.18 closes with 0133.S2.`
    - Reason: LR-14.

#### No edit

- change.md, "Current state" **Admin-API TLS.** bullet: records today's tree.
- decisions.md, O8 (the signer) lists `lenny-ops` among verifiers anchoring on `lenny-mtls-ca`: the review's findings as raised; the answer's application drops it. O4 and O7 settled records name `lenny-ops`: kept as records.

---

### 0138 REST-only client API

Quoted as asked:

- RO-4's `lenny-ops` refusal ("RO-4 Authorization of adapter requests", **Minting refusals [design].**): `` `lenny-ops` refuses an `adapter-only` token on every route with `401 TOKEN_INVALID`. ``
- The sentence leaving the management MCP server for a later design ("Scope", **Out of scope:**): `- The management MCP server of \`lenny-ops\`. It is operator-facing and generated from the admin OpenAPI document. The owner's decision names client protocols only, and a later design can apply the same reasoning to it.`

#### Edits

1. **change.md**, "Scope", **What stays: MCP toward runtimes.** table.
   - Current (header): `| MCP toward runtimes and operators (stays) | MCP toward clients (leaves) |`
   - Replacement: `| MCP toward runtimes (stays) | MCP toward clients (leaves) |`
   - Current (third row): `| The management MCP server of \`lenny-ops\` at \`/mcp/management\` ([§25.12 MCP Management Server](../../spec/25_agent-operability.md#2512-mcp-management-server)). | The REST/MCP consistency contract and \`RegisterAdapterUnderTest\` ([§15.2.1](../../spec/15_external-api-surface.md#1521-restmcp-consistency-contract)). |`
   - Replacement: `| | The REST/MCP consistency contract and \`RegisterAdapterUnderTest\` ([§15.2.1](../../spec/15_external-api-surface.md#1521-restmcp-consistency-contract)). |` and add after the table: `The management MCP server of \`lenny-ops\` at \`/mcp/management\` ([§25.12 MCP Management Server](../../spec/25_agent-operability.md#2512-mcp-management-server)) leaves Lenny's core for an optional first-party repository under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-10), on the reasoning this design applies to the client adapters.`
   - Reason: LR-10.

2. **change.md**, "Scope", **Out of scope:**, first bullet.
   - Current: `- The management MCP server of \`lenny-ops\`. It is operator-facing and generated from the admin OpenAPI document. The owner's decision names client protocols only, and a later design can apply the same reasoning to it.`
   - Replacement: `- The management MCP server of \`lenny-ops\`. [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) moves it out of the core under the same reasoning (LR-10).`
   - Reason: LR-10.

3. **change.md**, "Current state: inventory", "Designs" table, row for `0134-mcp-protocol-upgrade`.
   - Current (third cell, fragment): `| MP-5 (bridge), MP-7's management server and runtime SDK parts, MP-8's rule for the bridge, ...`
   - Replacement: move "MP-7's management server" to the second cell ("Parts that leave Lenny"), naming 0195 LR-10; the third cell reads `| MP-5 (bridge), MP-7's runtime SDK parts, MP-8's rule for the bridge, ...`
   - Reason: LR-10.

4. **change.md**, "RO-2 REST additions", **R6. Webhook subscriptions [design].**, bullet `- Delivery state:`.
   - Replacement: append one sentence: `The same engine, with its lease per subscription, its cursor in Postgres, its target rules, and its retry schedule, delivers the operational event subscriptions of \`/v1/admin/event-subscriptions\`, which [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) states (LR-3).`
   - Reason: LR-3 (one engine, one signature). 0195 owns the rule; this is the pointer so R6's builder knows a second caller exists.

5. **change.md**, **Gateway egress [design].**, purpose list.
   - Current (first item): `- webhook and \`callbackUrl\` delivery (R6);`
   - Replacement: `- webhook and \`callbackUrl\` delivery (R6), and operational event subscription delivery ([\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md), LR-3);`
   - Reason: LR-3 moves that egress from `lenny-ops`' own rule to the gateway. Whether `webhooks.enabled: false` also refuses operational subscriptions is 0195's to state.

6. **change.md**, "RO-4", **Minting refusals [design].**
   - Current (sentence): `` `lenny-ops` refuses an `adapter-only` token on every route with `401 TOKEN_INVALID`. ``
   - Replacement: `` The operability routes that [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) moves to the gateway sit under `/v1/admin/`, so the prefix gate of **Enforcement** refuses an `adapter-only` token and a narrowed request on them. ``
   - Reason: LR-11, LR-14. Verified: **Enforcement [design].** already refuses `/v1/admin/` for narrowed requests and `adapter-only` tokens.

7. **change.md**, "Limits", bullet `- **Narrowed authority.**`.
   - Current (sentence): `An administrator works through REST, the CLI, or \`lenny-ops\`.`
   - Replacement: `An administrator works through REST or the CLI.`
   - Reason: LR-14.

8. **change.md**, "Specification changes", row for §25.
   - Current: `| [§25](../../spec/25_agent-operability.md), [Authentication for Agent Callers](../../spec/25_agent-operability.md#authentication-for-agent-callers) | \`lenny-ops\` refuses an \`adapter-only\` token on every route. |`
   - Replacement: remove the row.
   - Reason: LR-11 (0195 rewrites that section).

9. **change.md**, "Tests", `security` row.
   - Current (fragment): `... at both playground mints, at the impersonation mint, and at \`lenny-ops\`;`
   - Replacement: `... at both playground mints, at the impersonation mint, and on the operability routes under \`/v1/admin/\`;`
   - Reason: LR-11, LR-14.

10. **change.md**, "Instructions for reviewers of other designs", the `0134-mcp-protocol-upgrade` bullet.
    - Current (sentence): `Keep MP-5, MP-6, MP-7's management server and runtime SDK bridge, MP-8's rule for the versions the bridge and the connector client name, MPR-5, MPR-6, and proposals 3 and 4.`
    - Replacement: `Keep MP-5, MP-6, MP-7's runtime SDK bridge, MP-8's rule for the versions the bridge and the connector client name, MPR-5, MPR-6, and proposals 3 and 4. MP-7's management server leaves the core under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-10).`
    - Reason: LR-10.

11. **change.md**, "Instructions for reviewers of other designs", the `0127-egress-and-git` and `0150-tenant-security-settings` bullet.
    - Current (fragment): `...; \`/mcp/management\` is unaffected.`
    - Replacement: `...; \`/mcp/management\` leaves the core under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-10).`
    - Reason: LR-10.

12. **steps.md**, `### 0138.S6 Removal of the surfaces that leave Lenny`, body.
    - Current (fragment): `..., the \`POST /v1/admin/runtimes/regenerate-cards\` route, the \`lenny-ops\` tool \`admin.regenerate_runtime_cards\` in \`pkg/ops/mcp/generated_tools.go\`, and ...`
    - Replacement: `..., the \`POST /v1/admin/runtimes/regenerate-cards\` route, the \`lenny-ops\` tool \`admin.regenerate_runtime_cards\` in \`pkg/ops/mcp/generated_tools.go\` while that package exists (0195 LR-10 removes it), and ...`
    - Reason: LR-10; Order.

#### No edit

- change.md, the A2A push channel `signs with \`X-Lenny-Signature\`` (Problem, RO-11): A2A, unrelated.
- change.md, R6 **Delivery:** (`signed with the \`X-Lenny-Signature\` scheme of [§14]`): already the LR-3 scheme.
- change.md, every "event stream" match (`GET /v1/sessions/{id}/events`): the session event stream, unrelated to LR-2.
- change.md, `Protocol drift is the adapter's.`: unrelated.
- decisions.md (D6, D8, O14, O15, O24, O26) and steps.md (S1, S3): name the session event stream or R6 without `lenny-ops`. O26 is widened by LR-3 (see the decisions table above).

---

### 0185 Object store fixes

OS-3 rests on decision 2's O4 (a), whose premise 0195 removes. These edits draft a reopened decision and write the rest of the text so that it holds under any answer.

#### Edits

1. **change.md**, "Terms", row `| Backup object store |`.
   - Current: `| Backup object store | The bucket that the \`lenny-ops\` backup Jobs write to under §25.11, configured today by \`--backup-minio-endpoint\` and \`--backup-minio-bucket\`. |`
   - Replacement: `| Backup object store | The bucket that the backup Jobs write to under §25.11, configured today by \`lenny-ops\`' \`--backup-minio-endpoint\` and \`--backup-minio-bucket\`, which the chart passes to the backup CronJobs once [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes \`lenny-ops\` (LR-5). |`
   - Reason: LR-5, LR-14.

2. **change.md**, "High-level design", third paragraph.
   - Current: `The \`lenny-ops\` probe of the backup object store sends an authenticated \`HeadBucket\` request for the backup bucket, as §25.3 already states for the gateway's probe, so it fails on a wrong bucket, rejected credentials, or an unreachable endpoint. The \`--backup-minio-*\` flags and the probe's key in the connectivity report lose the provider's name.`
   - Replacement (under the recommended answer to new O8): `The backup object store is checked with an authenticated \`HeadBucket\` request for the backup bucket, as §25.3 already states for the gateway's probe, so a wrong bucket, rejected credentials, or an unreachable endpoint is found. The connectivity diagnostic, which the gateway serves under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-1), reports the result under the key \`objectStore\`, which loses the provider's name. Which component sends the request, and with which credential, is open decision O8.`
   - Reason: LR-1, LR-5.

3. **change.md**, "OS-1", second bullet.
   - Current: `` - The gateway, `lenny-ops`, and the preflight Job gain `--object-storage-s3-endpoint` and `--object-storage-s3-use-path-style`, read from `LENNY_OBJECT_STORAGE_S3_ENDPOINT` and `LENNY_OBJECT_STORAGE_S3_USE_PATH_STYLE` **[design]**. Every template that renders the object-storage flags renders these two. ``
   - Replacement: `` - The gateway and the preflight Job gain `--object-storage-s3-endpoint` and `--object-storage-s3-use-path-style`, read from `LENNY_OBJECT_STORAGE_S3_ENDPOINT` and `LENNY_OBJECT_STORAGE_S3_USE_PATH_STYLE` **[design]**. Every template that renders the object-storage flags renders these two. ``
   - Reason: LR-14. `lenny-backup` builds its own MinIO client (`cmd/lenny-backup/deps.go`) and reads neither flag; LR-5 of `change.md` gives the backup Job the OS-1 settings.

4. **change.md**, "OS-3 The backup object-store probe".
   - Current, first bullet: `- The probe sends an authenticated \`HeadBucket\` for the backup bucket at the backup endpoint, with the backup credentials (decision 2, O4 (a)), through a function of the \`s3\` package **[design]**, ...`
   - Replacement: `- The probe sends an authenticated \`HeadBucket\` for the backup bucket at the backup endpoint, from the component and with the credential that open decision O8 settles, through a function of the \`s3\` package **[design]**, ...`
   - Current, third bullet: `- The probe's key in the connectivity report and the readiness signal becomes \`objectStore\` **[design]**, and the flags become \`--backup-object-store-endpoint\` and \`--backup-object-store-bucket\`, read from \`LENNY_BACKUP_OBJECT_STORE_ENDPOINT\` and \`LENNY_BACKUP_OBJECT_STORE_BUCKET\` **[design]**, under decision 2 (O5 (a)). The old names are removed with no alias, as "No compatibility machinery" in \`.claude/rules/design-principles.md\` states.`
   - Replacement: `- The probe's key in the connectivity report and the readiness signal becomes \`objectStore\` **[design]**, under decision 2 (O5 (a)). The \`--backup-minio-*\` flags and their environment variables leave with \`cmd/lenny-ops\` under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-14); a backup setting the chart passes to the backup CronJobs carries no provider name. The old names are removed with no alias, as "No compatibility machinery" in \`.claude/rules/design-principles.md\` states.`
   - Reason: LR-1, LR-5, LR-14.

5. **change.md**, "Specification changes", row `| [§25.11 Backup and Restore API](...) |`.
   - Current: `| [§25.11 Backup and Restore API](../../spec/25_agent-operability.md#2511-backup-and-restore-api) | The \`lenny-ops\` flag names in the backup prose, if any, and the probe's credentials under decision 2 (O4 (a)). | 0185.S3 |`
   - Replacement: `| [§25.11 Backup and Restore API](../../spec/25_agent-operability.md#2511-backup-and-restore-api) | The probe's component and credentials under open decision O8. | 0185.S3 |`
   - Reason: LR-5, LR-14.

6. **change.md**, "Non-specification changes".
   - Current: `` - `cmd/lenny-gateway`, `cmd/lenny-ops`, and the preflight command: the flags of OS-1 and OS-3, and the flag-surface golden files. ``
   - Replacement: `` - `cmd/lenny-gateway` and the preflight command: the flags of OS-1, and the flag-surface golden files. The component that O8 names: the probe of OS-3. ``
   - Current (fragment): `` - `charts/lenny`: ..., the gateway, `lenny-ops`, and preflight templates, `agent-network-policies.yaml`, the `lenny-ops` environment for the backup credentials under decision 2 (O4 (a)), and the chart tests. ``
   - Replacement: `` - `charts/lenny`: ..., the gateway and preflight templates, `agent-network-policies.yaml`, the credential wiring that O8 settles, and the chart tests. ``
   - Reason: LR-14.

7. **change.md**, "Documentation" table.
   - Current (configuration row, fragment): `...; the renamed \`lenny-ops\` backup flags and environment variables. |`
   - Replacement: `... . |` (drop the clause).
   - Current: `| \`docs/operator-guide/agent-operability.md\` | Operator | The connectivity report's \`objectStore\` entry, what a failure means, and the credentials the probe uses. |`
   - Replacement: `| \`docs/operator-guide/agent-operability.md\` | Operator | The connectivity report's \`objectStore\` entry, what a failure means, and which component and credential the check uses (O8). |`
   - Reason: LR-1, LR-14.

8. **decisions.md**, "Decisions", decision 2.
   - Replacement: keep and append `Amended on <date of 0195's records merge>: [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes \`lenny-ops\`, so O4 (a)'s premise no longer holds and O4 is reopened as O8; O5's flag and environment variable half is moot, and its connectivity key half stands.`
   - Reason: LR-1, LR-5, LR-14.

9. **decisions.md**, "Open decisions", new entry (draft for the owner).
   - Text: `**O8. Which component checks the backup bucket, and with which credential, once \`lenny-ops\` is retired. Open.** O4 (a) gave the probe to \`lenny-ops\` with the backup access key from \`lenny-backup-minio\`, because \`lenny-ops\` already created the backup Jobs that mount that Secret. Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md), the connectivity diagnostic runs in the gateway (LR-1), and a chart-rendered CronJob runs the backup Jobs (LR-5). (a) The gateway reads the backup access key and sends the \`HeadBucket\`. The gateway then holds a credential to a bucket that holds every tenant's database dump. (b) The backup Job sends the \`HeadBucket\` with its own credential before it writes, records the result on its \`ops_backups\` row, and the connectivity diagnostic reports the latest result with its age. The report is as old as the latest backup run. (c) A separate CronJob with a list-only credential checks the bucket on its own schedule and records the result for the diagnostic. **Recommendation: (b).** No component gains the backup credential, the check tests the credential the backup uses, and the diagnostic states the result's age. It blocks 0185.S3.`
   - Reason: LR-1, LR-5.

10. **steps.md**, `### 0185.S1 Endpoint and path style for the \`s3\` provider`, body.
    - Current (fragment): `the flags of the gateway, \`lenny-ops\`, and the preflight command,`
    - Replacement: `the flags of the gateway and the preflight command,`
    - Reason: LR-14.

11. **steps.md**, `### 0185.S3 The backup object-store probe`, body.
    - Current: `OS-3 of \`change.md\`. First §25.6 **Connectivity (\`CheckConnectivity\`):** and the §25.11 backup prose that names the flags or the probe's credentials. Then the \`HeadBucket\` function in \`pkg/blobstore/s3\`, the probe and its key in \`pkg/ops/opsservice\`, the renamed flags in \`cmd/lenny-ops\`, the \`lenny-ops\` environment for the credentials under O4, and the chart tests, with the unit, component, and contract tests of "Tests". ...`
    - Replacement: `OS-3 of \`change.md\`, under open decision O8, whose answer it waits on. First §25.6 **Connectivity (\`CheckConnectivity\`):** and the §25.11 backup prose that names the probe's component and credentials. Then the \`HeadBucket\` function in \`pkg/blobstore/s3\`, the check in the component O8 names, the \`objectStore\` key in the gateway's connectivity diagnostic (0195 LR-1), the credential wiring, and the chart tests, with the unit, component, and contract tests of "Tests". ...`
    - Reason: LR-1, LR-5, LR-14. Order: if 0185.S3 lands before 0195, the step as written builds into `lenny-ops`, which 0195 then moves.

#### No edit

- change.md, **F-25.6.8** and "Current state" **Backup probe.**: record today's tree.
- change.md, F-25.11.24, OS-4, and the replication text: the gateway's replication driver, unrelated to `lenny-ops`.
- change.md, "Requirements" (`LOPSSVC, OPSHEALTH, and DIAG` placeholders): a statement about placeholder pages today; 0195 removes LOPSSVC (LR-14). Optional edit: drop "LOPSSVC," when 0195's records merge lands.
- change.md, "Tests" `unit` and `contract` rows (`The probe against a fake server ...`, `The connectivity report's \`objectStore\` entry`): hold under any O8 answer.
- decisions.md, O4 to O6 settled records: kept as records; edit 8 amends decision 2.

---

### 0194 Single-region deployments

#### Edits

1. **change.md**, "Terms", row `| Deployment region |`.
   - Current (fragment): `named by the Helm value \`platform.region\` and passed to the gateway, \`lenny-ops\`, and the preflight Job as \`--deployment-region\` (\`LENNY_DEPLOYMENT_REGION\`).`
   - Replacement: `named by the Helm value \`platform.region\` and passed to the gateway and the preflight Job as \`--deployment-region\` (\`LENNY_DEPLOYMENT_REGION\`).`
   - Reason: LR-14. `lenny-ops` used the value only to record the acknowledgement at start (SR-5), which the gateway records (edit 4).

2. **change.md**, "Current state", "Specification", the §25.11 bullet.
   - Current (fragment): `..., \`BACKUP_REGION_UNRESOLVABLE\`, \`ARTIFACT_REPLICATION_REGION_UNRESOLVABLE\`, and, under **Storage Routing**, \`PlatformPostgres(region)\`.`
   - Replacement: `..., \`BACKUP_REGION_UNRESOLVABLE\`, and \`ARTIFACT_REPLICATION_REGION_UNRESOLVABLE\`. §25.4, under **Storage Routing**, states \`PlatformPostgres(region)\`.`
   - Reason: label correction review 3 asks for; verified that `### Storage Routing` sits under `## 25.4 The \`lenny-ops\` Service` in `spec/25_agent-operability.md`, not under §25.11. Not a 0195 mechanism; carried with 0195 because it touches the same section.

3. **change.md**, "SR-1 The deployment region", first bullet.
   - Current (sentence): `The chart passes it to the gateway, \`lenny-ops\`, and the preflight Job as \`--deployment-region\` and \`LENNY_DEPLOYMENT_REGION\`.`
   - Replacement: `The chart passes it to the gateway and the preflight Job as \`--deployment-region\` and \`LENNY_DEPLOYMENT_REGION\`.`
   - Reason: LR-14.

4. **change.md**, "SR-5 Backups and replication in one region", bullet `- **Target region.**`.
   - Current (fragment): `..., which the startup of \`lenny-ops\` and the gateway records in the audit event \`platform.cross_region_transfer_acknowledged\` **[design]**, ...`
   - Replacement: `..., which the gateway records at each start in the audit event \`platform.cross_region_transfer_acknowledged\` **[design]**, ...`
   - Reason: LR-5, LR-14. The refusal of a backup bucket in another region without the acknowledgement is preflight's location check (SR-4), which already covers the backup bucket.

5. **change.md**, "SR-3 Retirement of per-region routing", CMP-058 bullet.
   - Current (fragment): `..., with the residency paragraphs of the impersonation and forgery events in §16.7 and the **Storage Routing** rows of §25.11.`
   - Replacement: `..., with the residency paragraphs of the impersonation and forgery events in §16.7 and the **Storage Routing** rows of §25.4.`
   - Reason: label correction (see edit 2).

6. **change.md**, "Specification changes" table, row `| §25.11 **Storage Routing** |`.
   - Current: `| §25.11 **Storage Routing** | The \`PlatformPostgres(region)\` row and paragraph removed; the backup row names \`PlatformPostgres()\` only. | 0194.S3 |`
   - Replacement: `| §25.4 **Storage Routing** | The \`PlatformPostgres(region)\` row and paragraph removed; the backup row names \`PlatformPostgres()\` only. | 0194.S3 |`
   - Reason: label correction. Order: 0195 removes §25.4 (LR-14); if 0195 lands first, the row has no target.

7. **change.md**, "Non-specification changes".
   - Current: `` - `cmd/lenny-gateway`, `cmd/lenny-ops`, and `cmd/lenny-preflight`: `--deployment-region` (0194.S1). ``
   - Replacement: `` - `cmd/lenny-gateway` and `cmd/lenny-preflight`: `--deployment-region` (0194.S1). ``
   - Reason: LR-14.

8. **change.md**, "Tests", `component` row for SR-5.
   - Current: `` | `component` | `lenny-ops` runs one dump over every shard to one bucket, and restore loads it. | SR-5 | ``
   - Replacement: `` | `component` | The backup pipeline runs one dump over every shard to one bucket, and restore loads it. | SR-5 | ``
   - Reason: LR-5; true whether 0194.S4 lands before or after 0195.

9. **decisions.md**, "Decisions", decision 5.
   - Replacement: keep and append `Amended on <date of 0195's records merge>: under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md), the gateway alone records the acknowledgement at each start (LR-14).`
   - Reason: LR-14.

10. **steps.md**, `### 0194.S1 The deployment region and the residency check`, body.
    - Current (fragment): `` `--deployment-region` in the gateway, `lenny-ops`, and `lenny-preflight`, ``
    - Replacement: `` `--deployment-region` in the gateway and `lenny-preflight`, ``
    - Reason: LR-14.

11. **steps.md**, `### 0194.S3 Platform-tenant audit events without region routing`, body.
    - Current (fragment): `and the \`PlatformPostgres(region)\` row and paragraph of §25.11 **Storage Routing**.`
    - Replacement: `and the \`PlatformPostgres(region)\` row and paragraph of §25.4 **Storage Routing**.`
    - Reason: label correction.

#### No edit

- change.md, "Problem" (`[§25.11] replicates the artifact store per region`), "Disaster-recovery copy" term (`the backup archives of §25.11`), "Requirements" (§25.11 numbered), "Current state" tree bullet (`pkg/ops/backup/region.go ... cmd/lenny-ops/flags.go`): record today's tree or name §25.11 for backups correctly.
- change.md, "Specification changes" row `| §25.11 \`lenny-ops\` Helm values, **Backup Job NetworkPolicy** ... |` and "Non-specification changes" `` - `pkg/ops/backup` (`region.go` removed, `orchestrator.go`), `cmd/lenny-ops` flags and dependencies, ... (0194.S4). ``, and steps.md 0194.S4 body (`` `cmd/lenny-ops`, and `pkg/ops/opsserver` ``): correct under the design summary's order ("The per-region parts are already removed by 0194"), so 0194.S4 lands before 0195's backup move. If 0195 lands first, these name code that no longer exists, and 0194.S4 shrinks to the chart values and the replication routes.
- decisions.md, O1 option text (`at each start of \`lenny-ops\` and the gateway`): settled record; edit 9 amends decision 5.

---

### changes/programs/v1.md

#### Edits

1. Front matter, `members:`.
   - Current: `members: [0113, 0114, 0115, 0116, 0117, 0118-0153, 0154, 0155, 0156, 0157, 0158, 0166, 0170, 0184, 0185, 0186, 0187, 0188, 0189, 0190, 0191, 0192, 0193, 0194]`
   - Replacement: `members: [0113, 0114, 0115, 0116, 0117, 0118-0153, 0154, 0155, 0156, 0157, 0158, 0166, 0170, 0185, 0186, 0187, 0188, 0189, 0190, 0191, 0192, 0193, 0194, 0195]`
   - Reason: LR-4 cancels 0184 (it moves to `archive/` as `Cancelled`); 0195 joins if the owner accepts it. Check with the `change` skill whether a cancelled member stays listed; `changes/README.md` archives a cancelled change.

2. "Formal verifications owed before M3", row FV-4.
   - Current (last cell): `| Model built under \`tests/formal/lockrecovery/\` (0184 decision 3, 2026-12-01). It finds defects in the design of revision 1 and holds for the drain design of the change's analysis, which open decision O9 of 0184 puts to the owner with O10 to O13. |`
   - Replacement: `| Withdrawn on <date>: [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) replaces the lock tiers with one Postgres table (LR-4) and cancels 0184, so the mechanism this entry checks no longer exists. The model under \`tests/formal/lockrecovery/\` stays as a record and is not run. |`
   - Reason: LR-4. The row keeps its number, as decisions do.

3. "Revisions", new entry at the end.
   - Text: `- <date>: [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) joins the program and 0184 leaves it as \`Cancelled\`, under the owner's answer to review 3 ("Reviews before sequencing", item 3); FV-4 is withdrawn, and the model of \`tests/formal/lockrecovery/\` stays as a record.`
   - Reason: LR-4, LR-14.

#### No edit

- "Reviews before sequencing", item 3 (`**lenny-ops.** Whether lenny-ops is needed, ...`): the review list stays as set.
- "Revisions" entries of 2026-11-30 (0184 joins) and 2026-12-01 (FV-4 lists the model): history.

---

# Part 2

### 0183 and 0184 (cancelled as a whole under 0195)

#### 0183 Redesign of the lenny-ops idempotency records

- Status line: "Status: `Draft`, revision 2, 2026-11-28." No program line.
- v1 program `members`: not a member. Decision 1 (O1, owner 2026-11-28) defers the change: "The change stays `Draft`, outside the v1 program and outside M3, and is not scheduled. The owner wants a much larger review of `lenny-ops` before tackling its idempotency records".
- Open decisions (deferred with the change):
  - O2. One implementation, or a fix of `opsidem` in place.
  - O3. `403 IDEMPOTENCY_KEY_OWNED_BY_OTHER_CALLER`.
  - O4. The backup exposure until the change lands.
  - O5. The cleanup schedule.
  - O6. The headers `X-Lenny-Idempotent-Replay` and `X-Lenny-Idempotency-Degraded`.
  - O7. The inventory kind `idempotency_in_progress`.
  - O8. The in-flight answer.
- Steps, all `Planned`:
  - 0183.S1 One idempotency implementation for the gateway and lenny-ops. depends-on [0178.S4]. closes [].
  - 0183.S2 lenny-ops records under design C. depends-on [0183.S1]. closes [APICONV-I16 (part), APICONV-I17, APICONV-I18, APICONV-I19, APICONV-I21, APICONV-I22, APICONV-I23, APICONV-I25, APICONV-I26, APICONV-I15 (part)].
  - 0183.S3 Idempotency through the MCP bridge. depends-on [0183.S2]. closes [OPSMCP-I1, APICONV-I16 (part)].
  - 0183.S4 The paths of the ops Ingress. depends-on []. closes [LOPSKRES-I1].
  - 0183.S5 Erasure, cleanup, and the inventory of the lenny-ops records. depends-on [0183.S2]. closes [ERASE-I10, APICONV-I24, OPSREM-I1 (part)].
- Issues whose front matter says `change: 0183.Sn`: APICONV-I16 (0183.S3), APICONV-I17, I18, I19, I21, I22, I23, I25, I26 (0183.S2), APICONV-I24 (0183.S5), ERASE-I10 (0183.S5), LOPSKRES-I1 (0183.S4), OPSMCP-I1. APICONV-I15 is shared with the gateway ("The size half applies to `lenny-ops` too"), so it closes only in part. OPSREM-I1 is `open` and names both idempotency and webhook-delivery kinds, so it closes only in part.

#### 0184 lenny-ops lock-tier recovery

- Status line: "Status: `Draft`, revision 1, 2026-11-30. Program: [v1](../programs/v1.md)."
- v1 program `members`: a member (`members: [..., 0170, 0184, 0185, ...]`). `programs/v1.md` also names it in FV-4 ("The lock tiers of §25.4 across a Postgres or Redis outage and its recovery, under change 0184.") and in two history entries (2026-11-30 joining, 2026-12-01 FV-4). Part 1 edits that file.
- Open decisions: O1 How a replica learns that a pass is owed. O2 What a lock request receives while a pass is owed and cannot run. O3 Which replica's observation sets the observed Postgres recovery. O4 A margin for clock skew on the recovery bound. O5 A dual outage in which Postgres recovers first. O6 "Stamped with the outage start time". O8 Where the step sits in the v1 program. O9 Replace LT-1 to LT-5 with the drain design (E1 of the analysis). O10 The wording of decision 2 under the drain design (E2). O11 Close the drain window early (E3). O12 Remove Tier 2 (E4). O13 The mark wait and the restart mark (E5). O7 is settled as decision 3 (a formal model before the build).
- Settled decisions: 1 the change is created; 2 Postgres recovers while Redis stays unreachable (LOPSSVC-I2), option 2; 3 a formal model before the build (O7), option (a).
- Steps, both `Planned`:
  - 0184.S1 Model of the lock-tier recovery. depends-on []. closes []. The model `tests/formal/lockrecovery/` already exists and its runs are recorded in `evidence/model-analysis.md` (2026-12-01), while the step is still `Planned`.
  - 0184.S2 Lock-tier recovery. depends-on [0184.S1]. closes [LOPSSVC-I3, LOPSSVC-I4, LOPSSVC-I5, LOPSSVC-I7, F-25.4.36 (part)].
- Issues whose front matter says `change: 0184.S2`: LOPSSVC-I3, I4, I5, I7. Related open issues found while writing 0184 that no step lists: LOPSSVC-I6 (lock TTL bounds differ, reads `ops.locks.maxTTLSeconds`), ALERTSLO-I2 (the lock split-brain alert never clears), LOPSSVC-I8 (Tier 2 guarantee overstates Redis Cluster durability), and LOPSSVC-I9 (lenny-ops panics without a kube config). Under LR-4 and LR-14 all of these close as obsolete; LOPSSVC-I2 (decision 2) also loses its subject.

#### Other records that name 0183, 0184, FV-4, or `lockrecovery`

- `changes/0178-idempotency-keys-by-principal/` (`Implemented`): change.md "Out of scope" bullet at "The `lenny-ops` idempotency records of [§25.4]", IP-10 "Withdrawn by decision 20", "Relations" bullet "**0183.**", "Limits" bullet "Until change [0183] lands", "Documentation" bullet for `docs/operator-guide/security.md` ("that the `lenny-ops` records are outside these rules until change 0183 lands"); decisions 19 and 20; steps 0178.S6 (`Cancelled`); review-history and digests 0178.S3 and 0178.S4. No edit (finished record). See "0178" below for what it says.
- `changes/0192-postgres-through-the-transaction-pooler/decisions.md`, decision 1 "The change is created": "0184 adds only a note on remediation locks to `docs/runbooks/postgres-failover.md`." No edit: a settled decision's placement check, which records what 0184 said when 0192 was created.
- `changes/BOARD.md` rows for 0183.S1 to S5, 0184.S1, S2, and the change table. Generated; the `change` skill regenerates it when 0183 and 0184 are cancelled.
- `changes/programs/v1.md` (Part 1): `members`, FV-4 row, history 2026-11-30 and 2026-12-01.
- Outside `changes/`: `.claude/rules/working-practices.md`, "Formal models first", bullet "`lockrecovery`: the lock tiers of §25.4 across a Postgres or Redis outage and its recovery, with the design of change 0184 and the drain design that its open decision O9 proposes." 0195 keeps `tests/formal/lockrecovery/` as a record, so this bullet needs a rewording in 0195's records step (for example, "a record of the lock tiers of the retired lenny-ops service; no rule of Lenny is checked by it since change 0195"). The issues listed above name 0183 and 0184 in their `change:` fields.

### Route registration in 0117

- The interface: `pkg/gateway/seam` holds "the route registration interface the API front implements" (change.md, "SP-1"/"High-level design", and "The route registration interface: each part registers its routes with the API front through one interface that `pkg/gateway/api` implements, so the API front imports no part (decision 3)"). Decision 3: "**REST handlers.** Each part registers its own routes with the API front through the registration interface in `pkg/gateway/seam`."
- Steps that build it:
  - 0117.S2 "The seam interface package, the layout gate, and the move driver", status `Landed`: "`pkg/gateway/seam` with the interfaces of "SP-2", including the route registration interface, which the later steps implement".
  - 0117.S5 "Upload handler split", status `Landed`: the session server serves the interface as an interim registrar ("Until 0117.S8, the session server serves the route registration interface on the mux the client and forward listeners serve").
  - 0117.S8 "API front and the shared API conventions (497 import sites)", status `Landed`: "`sessionserver`'s pipeline files to a new package there with the route registration interface of decision 3", and as built "The API front implements the route registration interface as `pkg/gateway/api/routetable`, with the client, internal, and forward listeners". Decisions 24 and 64 cover the internal listener and how routes with a session or tenant check are mounted.
  - 0117.S13 "Move what removals left", status `Planned`, depends-on [0117.S12]: moves leftovers of removed packages "into the layout as decision 2 places it". `pkg/ops` is not in the layout register (`tests/registers/gateway-layout.yaml` has no `pkg/ops`, `serviceidentity`, or `cmd/lenny-ops` row), so S13 does not cover the routes 0195 moves into the gateway; those register through `pkg/gateway/api/routetable` directly.
- What 0117 says about `pkg/ops` and lenny-ops (all describe the tree when 0117 was written or landed steps):
  - change.md, "Problem": "Domain stores and their logic sit inside the gateway, and 15 packages and binaries of other components import them, among them `lenny-ops`, the Token Service, the controller, and the adapter binary."
  - change.md, "Current state", **Other components that import the gateway.**: "Non-test imports come from 15 packages and binaries: `pkg/ops`, `pkg/controller`, ... `cmd/lenny-ops`, ... `cmd/lenny-backup`, ... and `cmd/openapi-to-mcp`."
  - change.md, "Non-specification changes", **Code.**: "the importers in `pkg/ops`, `pkg/controller`, `pkg/tokenservice`, ..."
  - steps.md, 0117.S9 (`Landed`): "`pkg/ops`, `pkg/ctlcli`, `cmd/lenny-ops`, `cmd/lenny-token-service`, and `cmd/lenny-backup` take the new paths."
  - steps.md, 0117.S12 (`Landed`): "`pkg/controller`, `pkg/embedded`, `pkg/delegation`, `cmd/lenny-ops`, and `cmd/lenny-controller` take the new paths."
  - change.md, "SP-1 The package tree", `pkg/gateway/api` row: lists `serviceidentity`, which LR-11 removes. decisions.md, decision 19, confines `pkg/gateway/serviceidentity` under GW-R2.
  - change.md, "SP-1", the paragraph on concern directories: "`cmd/openapi-to-mcp` reads the OpenAPI document." LR-10 removes `cmd/openapi-to-mcp`.

### 0178 and 0182

- 0178 Idempotency keys scoped by principal: `Implemented`, revision 15, 2026-11-28. Not archived (still under `changes/`). On lenny-ops idempotency it says: the lenny-ops records of §25.4 (`ops_idempotency_keys`, `pkg/ops/opsidem`) are out of scope and redesigned by 0183 "to align with this change's design C" (APICONV-I16, decision 20); IP-10 is withdrawn; decision 19 (step 0178.S6 would fix the records: match on endpoint and a SHA-256 of the body, `422 IDEMPOTENCY_KEY_REUSED`, no stored credential) was superseded by decision 20, which cancels 0178.S6 and creates 0183; "Until change 0183 lands, the `lenny-ops` records of §25.4 still store and replay credentials"; `docs/operator-guide/security.md` states "that the `lenny-ops` records are outside these rules until change 0183 lands"; and its spec edit removed "§25.4 "Calling the Gateway", the chain of a service account's call". Decision 10 (the `svc:` chain of the service identity) was withdrawn by decision 15. Under LR-11 the gateway idempotency of 0178 applies to the routes 0195 moves into the gateway.
- 0182 Client-chosen upload secret: `Implemented`, revision 4, 2026-11-29. Not archived. It names the lenny-ops tool `admin.rotate_upload_token_keys` it removed, lists `pkg/ops/mcp` among the packages it edited, and lists "The `lenny-ops` idempotency records (APICONV-I16)" as out of scope.
- 0177 (`Implemented`), 0179 (`Implemented`), and 0181 (`Implemented`) are also finished.

### Edits, by change

Each edit gives the location by heading and anchor, the current text, the replacement, and the reason.

#### 0119 Agent runtimes only (4 edits)

1. change.md, "Scope", table under **What stays: MCP as a protocol.**, row anchored "The management MCP server of `lenny-ops`".
   - Current: `| The management MCP server of `lenny-ops` at `/mcp/management` ([§25.12 MCP Management Server](../../spec/25_agent-operability.md#2512-mcp-management-server)). | |`
   - Replacement: `| The management MCP server, which leaves Lenny's core for an optional first-party repository that generates its tools from the OpenAPI document and calls the REST admin API with the caller's token ([`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md), LR-10). | |`
   - Reason: LR-10 moves `/mcp/management` out of the core, so Lenny no longer serves it.

2. change.md, "Current state", "Tree", table row "Pod state and backup".
   - Current: `| Pod state and backup | | `pkg/podregistry`, `pkg/agentpodstate` (`PodRecord.ExecutionMode`), `pkg/ops/backup/runner/export.go`, `pkg/ops/mcp/generated_tools.go`, `pkg/embedded/stack` |`
   - Replacement: `| Pod state and backup | | `pkg/podregistry`, `pkg/agentpodstate` (`PodRecord.ExecutionMode`), the backup export (`pkg/ops/backup/runner/export.go`, or the path change 0195 moves it to under LR-14), `pkg/ops/mcp/generated_tools.go` while it exists (change 0195 removes it under LR-10), `pkg/embedded/stack` |`
   - Reason: LR-10 removes `pkg/ops/mcp`; LR-14 moves the backup runner.

3. change.md, "Detailed design", "AR-1 The runtime type", **What leaves.** list, bullet anchored "the dedicated endpoint `/mcp/runtimes/{name}`".
   - Current: `- the dedicated endpoint `/mcp/runtimes/{name}`, its MCP capability negotiation, and the implicit session it creates per connection, in §4.1, §9.1, §15, §12.8, and §25.12;`
   - Replacement: `- the dedicated endpoint `/mcp/runtimes/{name}`, its MCP capability negotiation, and the implicit session it creates per connection, in §4.1, §9.1, §15, §12.8, and, while change 0195 has not removed it (LR-10), §25.12;`
   - Reason: LR-10 removes §25.12 from the specification; 0119.S1 edits it only if it still exists.

4. change.md, "Specification changes", row "[§25.12 MCP Management Server] ..., **Architecture**".
   - Current: `| [§25.12 MCP Management Server](../../spec/25_agent-operability.md#2512-mcp-management-server), **Architecture** | The sentence contrasting `/mcp/runtimes/{name}` leaves. |`
   - Replacement: `| [§25.12 MCP Management Server](../../spec/25_agent-operability.md#2512-mcp-management-server), **Architecture** | The sentence contrasting `/mcp/runtimes/{name}` leaves. When change 0195 has removed §25.12 (LR-10) before 0119.S1 lands, the row has no target. |`
   - Reason: LR-10.

#### 0124 Connector removal (2 edits)

1. change.md, "Detailed design", "CR-2 Identity assertion", sub-bullet **A switch back.**
   - Current: `  - **A switch back.** A change of `keySet` from `perTenant` to `deployment` while any host is listed by more than one tenant is refused at the Token Service's start, and by the configuration validation of `lenny-ops`, with `CONFIG_INVALID` naming the setting and the shared hosts, so a deployment never runs one key set over a host that several tenants share. ...`
   - Replacement: `  - **A switch back.** A change of `keySet` from `perTenant` to `deployment` while any host is listed by more than one tenant is refused at the Token Service's start with `CONFIG_INVALID` naming the setting and the shared hosts, so a deployment never runs one key set over a host that several tenants share. ...` (rest of the bullet unchanged)
   - Reason: LR-14 removes lenny-ops and its configuration validation; the Token Service refusal and the minting refusal in the same bullet remain.

2. change.md, "Non-specification changes", row anchored "The other code and test identifiers in the tree that CR-1 **In the tree and in other changes.** lists".
   - Current (start of the second cell): `| Delete: the admin OAuth routes and their `lenny-ops` MCP tools, the `lenny-ctl admin connectors` commands, ...`
   - Replacement: `| Delete: the admin OAuth routes and, while `pkg/ops/mcp` exists (change 0195 removes it, LR-10), their `lenny-ops` MCP tools, the `lenny-ctl admin connectors` commands, ...`
   - Reason: LR-10.

#### 0128 Forensics and evidence preservation (3 edits)

1. change.md, "Labels from other designs", row "SO-1, SO-3, SO-4, and SO-7".
   - Current: `| SO-1, SO-3, SO-4, and SO-7 | [`0142-security-oversight`](...) | [SO-1](...) security roles, [SO-3](...) the per-tenant SIEM destination, [SO-4](...) operator access transparency, which mirrors operator events to the target tenant, and [SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights) the narrowing of `lenny-ops` rights. "SO decision 19" is [decision 19](...) of that design. |`
   - Replacement: `| SO-1, SO-3, and SO-4 | [`0142-security-oversight`](...) | [SO-1](...) security roles, [SO-3](...) the per-tenant SIEM destination, and [SO-4](...) operator access transparency, which mirrors operator events to the target tenant. "SO decision 19" is [decision 19](...) of that design. |`
   - Reason: SO-7 narrows the RBAC of a service that LR-14 removes, so SO-7 leaves 0142 (Part 1), and 0128 then cites it only from the steps.md sentence removed below.

2. change.md, "Architecture", paragraph anchored "`platform-forensics` is a new built-in role", last sentence.
   - Current: `None of these operations appears as a Model Context Protocol (MCP) management tool (§25.12), the MCP tool server through which an agent manages Lenny, in the first version, because a release or an export driven by an operations agent would need its own approval model.`
   - Replacement: `In the first version, none of these operations is a tool of the optional management MCP server, the MCP server through which an agent manages Lenny, which change 0195 moves out of Lenny's core and which generates its tools from the OpenAPI document (LR-10). A release or an export driven by an operations agent would need its own approval model.`
   - Reason: LR-10 removes §25.12 and `/mcp/management` from the core; the exclusion then has to be carried by the OpenAPI document that the optional server reads (how, for example a null `x-lenny-mcp-tool`, depends on whether 0195 keeps the §15.1 **Admin API MCP extension contract.**).

3. steps.md, "0128.S6 Capture runbook and abuse workflow", last paragraph.
   - Current: `This step adds no right to `lenny-ops`, so it does not conflict with the narrowing of [SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights) (0142.S9).`
   - Replacement: remove.
   - Reason: LR-14 removes lenny-ops and its RBAC, and with it SO-7 (0142.S9).

#### 0134 MCP protocol upgrade (14 edits)

The change already uses a banner to flag the parts that move to the MCP adapter project, under the owner's O8 answer to 0138 ("Don't delete anything though, just flag it appropriately"). The edits below extend that banner to the management server under LR-10 and fix the Lenny-owned statements that still name it. Text that the banner covers (Scope, Terms, MPR-7, MP-7's management-server bullet, Current state, and the mixed rows about the management server in "Specification changes", "Non-specification changes", "Documentation", and "Tests") stays as the record.

1. change.md, top banner **Adapter project banner.**, bullet **Lenny's:**.
   - Current: `> - **Lenny's:** "MP-5", **Inside the pod.** of "MP-3", the bullets of "MP-7" other than the client SDK bullet, the part of "MP-8" that names the versions of the reference bridge, decisions D3, D6, and O1, requirements MPR-5 to MPR-8, proposals 3 and 4, and step 0134.S5. D1, D2, and O2 govern Lenny for the bridge and the management server. "MP-6" and O3, which governed the connector client, are withdrawn since revision 9 under [`0124-connector-removal`](../0124-connector-removal/change.md).`
   - Replacement: `> - **Lenny's:** "MP-5", **Inside the pod.** of "MP-3", the bullets of "MP-7" other than the client SDK bullet and the management server bullet, the part of "MP-8" that names the versions of the reference bridge, decisions D3, D6, and O1, requirements MPR-5, MPR-6, and MPR-8, proposal 3, and step 0134.S5. D1, D2, and O2 govern Lenny for the bridge. "MP-6" and O3, which governed the connector client, are withdrawn since revision 9 under [`0124-connector-removal`](../0124-connector-removal/change.md).`
   - Reason: LR-10.

2. change.md, top banner, new bullet after **Moving to the MCP adapter project:**.
   - Current: none.
   - Replacement: `> - **Moving to the management MCP server's repository:** under LR-10 of [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md), the management MCP server leaves Lenny's core for an optional first-party repository that generates its tools from the OpenAPI document and calls the REST admin API with the caller's token. The management server bullet of "MP-7", requirement MPR-7, proposal 4 and step 0134.S4, open decision O9, and the management server's part of O10 and O11 move with it. They stay in this file as the record and stage no edit to Lenny's specification.`
   - Reason: LR-10.

3. change.md, top banner, bullet **Mixed:**.
   - Current: `> - **Mixed:** a section without a mark, such as "High-level design", "Limits", "Specification changes", "Documentation", or "Tests", keeps its rows about the reference bridge and the management server in Lenny, and its rows about the gateway's `/mcp` endpoint, the attach stream, Tasks, and the playground move.`
   - Replacement: `> - **Mixed:** a section without a mark, such as "High-level design", "Limits", "Specification changes", "Documentation", or "Tests", keeps its rows about the reference bridge in Lenny. Its rows about the gateway's `/mcp` endpoint, the attach stream, Tasks, and the playground move to the MCP adapter project, and its rows about the management server move to the management MCP server's repository.`
   - Reason: LR-10.

4. change.md, "Requirements", MPR-8.
   - Current: `- MPR-8. The specification names each MCP version the reference bridge serves with the URL of its specification page and the date it was last checked against the MCP versioning page. Whether the rule also covers the management server, and the page that states it, are open decision O10.`
   - Replacement: `- MPR-8. The specification names each MCP version the reference bridge serves with the URL of its specification page and the date it was last checked against the MCP versioning page. The page that states the rule is open decision O10.`
   - Reason: LR-10 leaves the bridge as Lenny's only MCP server.

5. change.md, "Current state", paragraph anchored "Tests pin the gateway's current versions", last sentence.
   - Current: `Step 0134.S5 vendors the new schemas for the tests of the reference bridge and the management server.`
   - Replacement: `Step 0134.S5 vendors the new schemas for the tests of the reference bridge.`
   - Reason: LR-10 removes `pkg/ops/mcp` and its tests from Lenny.

6. change.md, "MP-7 Management server, SDKs, schemas, and tests", section banner.
   - Current: `> **Lenny's, apart from one bullet.** The management server, runtime SDK, reference runtime and tool, and schema bullets still govern Lenny under [`0138-rest-only-client-api`](../0138-rest-only-client-api/change.md). The client SDK bullet governs neither Lenny nor the adapter: under "RO-7" of that design, Lenny's client SDKs speak REST and name no MCP version.`
   - Replacement: `> **Lenny's, apart from two bullets.** The runtime SDK, reference runtime and tool, and schema bullets still govern Lenny under [`0138-rest-only-client-api`](../0138-rest-only-client-api/change.md). The client SDK bullet governs neither Lenny nor the adapter: under "RO-7" of that design, Lenny's client SDKs speak REST and name no MCP version. The management MCP server bullet moves to the management MCP server's repository under LR-10 of [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) and is kept as the record.`
   - Reason: LR-10.

7. change.md, "MP-7", bullet **Reference runtimes and tools.**, first sentence.
   - Current: `- **Reference runtimes and tools.** The test stubs that act as MCP clients or servers of the bridge or the management server move to the new versions.`
   - Replacement: `- **Reference runtimes and tools.** The test stubs that act as MCP clients or servers of the bridge move to the new versions.`
   - Reason: LR-10.

8. change.md, "MP-7", bullet **Schemas.**
   - Current: `- **Schemas.** The `2025-11-25` and `2026-07-28` schemas replace the vendored `2024-11-05` and `2025-03-26` schemas under `tests/testdata/mcp/schema/`. Step 0134.S5 vendors them, with a schema-validation helper that the tests of the reference bridge and the management server use.`
   - Replacement: `- **Schemas.** The `2025-11-25` and `2026-07-28` schemas replace the vendored `2024-11-05` and `2025-03-26` schemas under `tests/testdata/mcp/schema/`. Step 0134.S5 vendors them, with a schema-validation helper that the tests of the reference bridge use.`
   - Reason: LR-10.

9. change.md, "MP-8 Version rule in the specification", note **Mixed.**
   - Current: `> **Mixed.** The rule that names each supported version with its URL and check date is Lenny's for the versions the reference bridge serves. MPR-8 states it, and step 0134.S5 lands it. Whether it also covers the management server, whether the window of O6 applies to Lenny's surfaces, and the page that states the rule are open decision O10. ...`
   - Replacement: `> **Mixed.** The rule that names each supported version with its URL and check date is Lenny's for the versions the reference bridge serves. MPR-8 states it, and step 0134.S5 lands it. Whether the window of O6 applies to the bridge, and the page that states the rule, are open decision O10. ...` (rest unchanged)
   - Reason: LR-10.

10. change.md, "Non-specification changes", bullet `TEST-GAPS.md`, the T-25.12.6 sentence.
    - Current: `T-25.12.6, the MCP-native event subscription of §25.12, closes with 0134.S4.`
    - Replacement: `T-25.12.6, the MCP-native event subscription of §25.12, closes as obsolete under change 0195, which moves the management MCP server out of Lenny's core (LR-10).`
    - Reason: LR-10.

11. steps.md, "Validation owed", the two items that name 0134.S4.
    - Current (item 3): `- The part of the `2026-07-28` `schema.ts` that was not read: `CacheableResult`, `ServerCapabilities`, and the Tasks types. Waits: 0134.S5, 0134.S3, and 0134.S4 for `CacheableResult` and `ServerCapabilities`, and 0134.S2 (the MCP adapter project) for the Tasks types.`
    - Replacement: `- The part of the `2026-07-28` `schema.ts` that was not read: `CacheableResult`, `ServerCapabilities`, and the Tasks types. Waits: 0134.S5 and 0134.S3 for `CacheableResult` and `ServerCapabilities`, and 0134.S2 (the MCP adapter project) for the Tasks types.`
    - Current (item 5, last sentence): `Whether and how the spike applies to the bridge and the management server is open decision O11, which 0134.S3 and 0134.S4 wait on.`
    - Replacement: `Whether and how the spike applies to the bridge is open decision O11, which 0134.S3 waits on.`
    - Reason: LR-10.

12. steps.md, "Steps", introductory paragraph, and step 0134.S4.
    - Current: `Under O8 of [`0138-rest-only-client-api`](../0138-rest-only-client-api/change.md), 0134.S1 and 0134.S2 move to the MCP adapter project, and 0134.S3, 0134.S4, and 0134.S5 are Lenny's. The status of 0134.S1 and 0134.S2 in Lenny's records is open decision O8.`
    - Replacement: `Under O8 of [`0138-rest-only-client-api`](../0138-rest-only-client-api/change.md), 0134.S1 and 0134.S2 move to the MCP adapter project. Under LR-10 of [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md), 0134.S4 moves to the management MCP server's repository. 0134.S3 and 0134.S5 are Lenny's. The status of 0134.S1, 0134.S2, and 0134.S4 in Lenny's records is open decision O8.`
    - Step 0134.S4, current `closes: [T-25.12.6]` and body `The rest of "MP-7", with MPR-7: the management server's versions, ...`: keep the body as the record, set `closes: []`, and prepend: `Moves to the management MCP server's repository under LR-10 of change 0195, which closes T-25.12.6 as obsolete. Its status in Lenny's records follows O8.`
    - Step 0134.S5, current: `... with a schema-validation helper that the tests of 0134.S3 and 0134.S4 use ("MP-7" **Schemas.**), ...`; replacement: `... with a schema-validation helper that the tests of 0134.S3 use ("MP-7" **Schemas.**), ...`
    - Reason: LR-10.

13. decisions.md, "Open decisions", O8, O9, O10, O11.
    - O8 title, current: `- **O8. The status of 0134.S1 and 0134.S2 in Lenny's records.**`; replacement: `- **O8. The status of 0134.S1, 0134.S2, and 0134.S4 in Lenny's records.**` and append to the entry: `0134.S4 joins the question under LR-10 of change 0195, which moves the management MCP server to an optional first-party repository; option (a) records its reason as "moves to the management MCP server's repository under LR-10 of 0195".`
    - O9, current first words: `- **O9. The handshake-era session, the `Origin` rule, and event subscription of the management server.**`; replacement: keep the entry and append `Moves with the management MCP server to its repository under LR-10 of change 0195, and no longer blocks a step of Lenny.`
    - O10, current: `Open: whether the naming rule also covers the management server, whether O6's window applies to the bridge and the management server when MCP publishes a new version, and which page states them. Options: (a) both apply to the bridge and the management server, stated once on `COMPAT` (`spec/cross-cutting/upgrade-and-compatibility.md`) and cited from `RTPSDK` and `OPSMCP`; (b) both apply, stated on `RTPSDK` for the bridge and on `OPSMCP` for the management server; (c) the naming rule applies with no window, so the release that adopts a new MCP version drops the oldest on Lenny's surfaces. Recommendation: (a), with the two-version rule of D1 and O6's window counted in releases. ... Blocks: 0134.S5, 0134.S3, and 0134.S4.`
      Replacement: `Open: whether O6's window applies to the bridge when MCP publishes a new version, and which page states the naming rule and the window. Under LR-10 of change 0195 the management server leaves Lenny's core and its page `OPSMCP` is removed, so the bridge is Lenny's only MCP surface. Options: (a) both apply to the bridge, stated once on `COMPAT` (`spec/cross-cutting/upgrade-and-compatibility.md`) and cited from `RTPSDK`; (b) both apply, stated on `RTPSDK`; (c) the naming rule applies with no window, so the release that adopts a new MCP version drops the oldest on the bridge. Recommendation: (a), with the two-version rule of D1 and O6's window counted in releases. ... Blocks: 0134.S5 and 0134.S3.`
    - O11, current: `the spike's criteria for the bridge and for `lenny-ops` are unstated. Options: (a) keep the spike, re-scoped for Lenny: the Go SDK hosting `lenny-mcp-bridge` over stdio and in process at both eras, and `pkg/ops/mcp` behind the `lenny-ops` auth middleware, with the Python and TypeScript bridges ... Blocks: 0134.S3 and 0134.S4.`
      Replacement: `the spike's criteria for the bridge are unstated. Options: (a) keep the spike, re-scoped for Lenny: the Go SDK hosting `lenny-mcp-bridge` over stdio and in process at both eras, with the Python and TypeScript bridges ... Blocks: 0134.S3.` (the management server's part moves to its repository under LR-10 of change 0195)
    - Reason: LR-10; LR-14 removes `spec/interfaces/ops-api/mcp-management.md` (OPSMCP).

14. decisions.md, "Decisions", preamble, second sentence.
    - Current: `D1, D2, and O2 apply to both: the adapter takes the half that governs its client-facing endpoint, and Lenny keeps the half that governs the reference bridge and the management server.`
    - Replacement: `D1, D2, and O2 apply to both: the adapter takes the half that governs its client-facing endpoint, and Lenny keeps the half that governs the reference bridge. The management server's half moves to its repository under LR-10 of change 0195.`
    - Reason: LR-10.

#### 0139 Runtime protocol (1 edit)

1. change.md, "Non-specification changes", bullet anchored "`pkg/runtime/runtimestore` and its `pgstore`".
   - Current: `- `pkg/runtime/runtimestore` and its `pgstore`: the capability keys without `integrationLevel`. `pkg/controller/runtime/controller.go`, `pkg/embedded/manifests/manifests.yaml`, and `pkg/ops/mcp/generated_tools.go`: the level references replaced.`
   - Replacement: `- `pkg/runtime/runtimestore` and its `pgstore`: the capability keys without `integrationLevel`. `pkg/controller/runtime/controller.go`, `pkg/embedded/manifests/manifests.yaml`, and, while it exists, `pkg/ops/mcp/generated_tools.go` (change 0195 removes it, LR-10): the level references replaced.`
   - Reason: LR-10.

#### 0140 Runtime revisions (3 edits)

1. change.md, "Non-specification changes", row "`pkg/ops/mcp/generated_tools.go` and `pkg/ops/opsserver/me.go`".
   - Current: `| `pkg/ops/mcp/generated_tools.go` and `pkg/ops/opsserver/me.go` | Regenerate the `lenny-ops` tools, so the pool upgrade tools such as `admin.get_pool_upgrade_status` and `admin.pause_pool_upgrade` give way to the rollout routes, and replace the `upgrade-start` entry in `me.go`. |`
   - Replacement: `| `pkg/ops/mcp/generated_tools.go`, and the confirm guards of `GET /v1/admin/me` (`pkg/ops/opsserver/me.go`, or the gateway handler that change 0195 moves them to under LR-1) | While `pkg/ops/mcp` exists (change 0195 removes it, LR-10), regenerate its tools, so the pool upgrade tools such as `admin.get_pool_upgrade_status` and `admin.pause_pool_upgrade` give way to the rollout routes. Replace the `upgrade-start` entry of the confirm guards. |`
   - Reason: LR-10 removes the generated tools; LR-1 moves `/v1/admin/me` to the gateway.

2. change.md, "Non-specification changes", row "`pkg/gateway/runtime/agentcard`, `pkg/gateway/api/admin`, and `pkg/ops/mcp`".
   - Current (anchor): `... and the `POST /v1/admin/runtimes/regenerate-cards` route and the `lenny-ops` tool for it leave with that package.`
   - Replacement: `... and the `POST /v1/admin/runtimes/regenerate-cards` route leaves with that package, with its `lenny-ops` tool when change 0195 has not already removed `pkg/ops/mcp` (LR-10).`
   - Reason: LR-10.

3. steps.md, step 0140.S1, task 5.
   - Current: `5. Move the rollout procedure to the runtime and retire the pool-level endpoints, the `lenny-ops` tools, and the CLI commands.`
   - Replacement: `5. Move the rollout procedure to the runtime and retire the pool-level endpoints, their `lenny-ops` tools while `pkg/ops/mcp` exists (change 0195 removes it, LR-10), and the CLI commands.`
   - Reason: LR-10.

#### 0145 Session isolation (1 edit)

1. change.md, "Non-specification changes", bullet anchored "`pkg/admission/pool_config_validator`".
   - Current: `- `pkg/admission/pool_config_validator`, `pkg/apis/lenny/v1alpha1` and the generated CRD, `pkg/gateway/api/admin` (`pools.go` and `runtimes.go`), and `pkg/ops/mcp`: `recycle.scrubProfile` takes `standard` or `vm-restart`, and `acknowledgeMicrovmResidualState` leaves (D39).`
   - Replacement: `- `pkg/admission/pool_config_validator`, `pkg/apis/lenny/v1alpha1` and the generated CRD, `pkg/gateway/api/admin` (`pools.go` and `runtimes.go`), and `pkg/ops/mcp` while it exists (change 0195 removes it, LR-10): `recycle.scrubProfile` takes `standard` or `vm-restart`, and `acknowledgeMicrovmResidualState` leaves (D39).`
   - Reason: LR-10.

#### 0148 Tenant outbound connector (5 edits)

1. change.md, "Terms from other designs and the platform", row "`lenny-ops` and the controller".
   - Current: `| `lenny-ops` and the controller | `lenny-ops` is Lenny's operations service, whose current rights include reading Secrets in `lenny-system` directly. [SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights) removes that direct read, and `lenny-ops` stays inside the PKI trust boundary after it, because it can still create or change a workload that mounts a Secret. The controller is Lenny's Kubernetes controller, which the egress design places inside the egress PKI's trust boundary. |`
   - Replacement: `| The controller | Lenny's Kubernetes controller, which the egress design places inside the egress PKI's trust boundary. |`
   - Reason: LR-14 removes lenny-ops and its RBAC, and SO-7 with it. Renaming the term changes no anchor; check the uses of "`lenny-ops` and the controller" in 0148 (the residual-risks bullet below is the only one found).

2. change.md, "Labels from other designs", row "SO-2, SO-3, and SO-7".
   - Current: `| SO-2, SO-3, and SO-7 | [`0142-security-oversight`](...) | [SO-2](...) the tenant security record, which holds a tenant's guardrails, [SO-3](...) the per-tenant destination for a security information and event management (SIEM) system, and [SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights) the narrowing of `lenny-ops` rights. |`
   - Replacement: `| SO-2 and SO-3 | [`0142-security-oversight`](...) | [SO-2](...) the tenant security record, which holds a tenant's guardrails, and [SO-3](...) the per-tenant destination for a security information and event management (SIEM) system. |`
   - Reason: LR-14 (SO-7 leaves with lenny-ops's RBAC). Applies once the four other SO-7 citations in 0148 are removed by edits 1, 3, 4, and 5; `decisions.md` keeps one in a settled decision (see "No edit").

3. change.md, "Deployment and network rules", bullet **Internal certificate.**, sentence anchored "The source Secret stays in `lenny-system`".
   - Current: `The source Secret stays in `lenny-system`, so `lenny-ops` can read this leaf until [SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights) lands, which yields impersonation of a replica alone.`
   - Replacement: `The source Secret stays in `lenny-system`.`
   - Reason: LR-14.

4. change.md, "Deployment and network rules", bullet **Reads and placement across namespaces.**, sentence anchored "The replica's database login is a Secret here".
   - Current: `The replica's database login is a Secret here, with PgBouncer's auth side in `lenny-system`, where `lenny-ops` can read Secrets directly until [SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights) removes that right, and can still reach them afterwards through a workload that mounts them.`
   - Replacement: `The replica's database login is a Secret here, with PgBouncer's auth side in `lenny-system`.`
   - Reason: LR-14.

5. change.md, "Residual risks", bullet **Grant key table.**, last two sentences.
   - Current: `` `lenny-ops` and the controller sit inside the egress PKI's trust boundary, as the egress design states, and either could obtain a login that inserts a row. [`0142-security-oversight`](../0142-security-oversight/change.md) ([SO-7](../0142-security-oversight/change.md#so-7-f-25440-lenny-ops-rights)) removes `lenny-ops`'s direct Secret read, which closes the direct path and leaves `lenny-ops` inside the trust boundary, because it can still run a workload that mounts a Secret. ``
   - Replacement: `The controller sits inside the egress PKI's trust boundary, as the egress design states, and could obtain a login that inserts a row.`
   - Reason: LR-14.

#### 0150 Tenant security settings (12 edits)

Under LR-5 the backup schedule and retention are Helm values read by a chart-rendered CronJob, and the gateway serves only `GET /v1/admin/backups` and `/backups/{id}`. `PUT /v1/admin/backups/policy` therefore goes, and no route changes `backups.retention.retainDays` at run time. That removes the reason O18 item 1 recommended (a).

1. change.md, "Deadlines and retention", invariant table, row I15, last cell.
   - Current: `| Setting | The bound is the smallest `erasure.userDeadlineHours` over all tenants, checked at `lenny-ops` start, at a backup policy write, and at a settings write, and the chart checks the 72-hour ceiling ("TSS-5"). |`
   - Replacement: `| Setting | The bound is the smallest `erasure.userDeadlineHours` over all tenants, checked at the gateway's start and at a settings write, and the chart checks the 72-hour ceiling ("TSS-5"). |`
   - Reason: LR-5 (no policy route) and LR-14 (no lenny-ops start). The location cell, "§25 `lenny-ops` Helm values; §25.11 `PUT /v1/admin/backups/policy`", records where the invariant stands in today's specification and stays.

2. change.md, "TSS-3 Admin API", paragraph anchored "The routes follow §15.1's conventions".
   - Current: `The routes follow §15.1's conventions: `If-Match` on every write, `dryRun` on every write, the error taxonomy, and an MCP tool per route on `/mcp/management` ([§15.1](../../spec/15_external-api-surface.md#151-rest-api), **Admin API design constraints:** and **Admin API MCP extension contract.**) **[design]**. Every write is mirrored to the tenant's chain under SO-4a.`
   - Replacement: `The routes follow §15.1's conventions: `If-Match` on every write, `dryRun` on every write, and the error taxonomy ([§15.1](../../spec/15_external-api-surface.md#151-rest-api), **Admin API design constraints:**) **[design]**. Lenny serves no MCP tool for them: the management MCP server leaves Lenny's core for an optional first-party repository that generates its tools from the OpenAPI document (change 0195, LR-10). Every write is mirrored to the tenant's chain under SO-4a.`
   - Reason: LR-10.

3. change.md, "TSS-4 Tenant key", bullet **Audit and posture of an override (D18).**, first sentence.
   - Current: `- **Audit and posture of an override (D18).** `lenny-ops` emits the audit event `platform.secret_encryption_mismatch_acknowledged` **[design]**, severity critical, once for each record that carries an `override`, keyed on the record's `checkedAt`.`
   - Replacement: `- **Audit and posture of an override (D18).** The gateway replica that holds the leader gate (`pkg/gateway/replica/gatewayleader`) emits the audit event `platform.secret_encryption_mismatch_acknowledged` **[design]**, severity critical, once for each record that carries an `override`, keyed on the record's `checkedAt`.`
   - Reason: LR-14 removes lenny-ops. The gateway already holds a Role to read the record (`charts/lenny` bullet of "Non-specification changes"). The emitter is a design choice for 0150: the preflight Job that writes the record is the other candidate.

4. change.md, "TSS-5 Deadlines and retention", paragraph **Backups.**
   - Current: `**Backups.** With `backups.erasureReconciler.enabled: false`, `lenny-ops` refuses at start a `backups.retention.retainDays` above the smallest `erasure.userDeadlineHours` of any tenant, `PUT /v1/admin/backups/policy` ([§25.11](../../spec/25_agent-operability.md#2511-backup-and-restore-api)) refuses a `retainDays` above that minimum with `SECURITY_SETTING_UNSATISFIABLE`, and a settings write that would lower that minimum below the retention in effect is refused with `SECURITY_SETTING_UNSATISFIABLE` **[design]**. The chart cannot read tenant rows, so the chart-render check of §12.8 refuses only a `retainDays` above 72 hours, the largest deadline a tenant can hold. How the gateway learns the retention in effect and the reconciler setting, which are `lenny-ops` values that the policy route changes at run time, is item 1 of O18 in `decisions.md`. With the reconciler enabled, no bound applies, as today.`
   - Replacement: `**Backups.** With `backups.erasureReconciler.enabled: false`, the gateway refuses at start a `backups.retention.retainDays` above the smallest `erasure.userDeadlineHours` of any tenant, and a settings write that would lower that minimum below the retention in effect is refused with `SECURITY_SETTING_UNSATISFIABLE` **[design]**. The retention and the reconciler setting are Helm values of the backup CronJob, and no route changes them at run time (change 0195, LR-5). The chart cannot read tenant rows, so the chart-render check of §12.8 refuses only a `retainDays` above 72 hours, the largest deadline a tenant can hold. How the gateway reads the two values is item 1 of O18 in `decisions.md`. With the reconciler enabled, no bound applies, as today.`
   - Reason: LR-5 and LR-14.

5. change.md, "Specification changes", row anchored "§25, "`lenny-ops` Helm Values"".
   - Current: `| §25, "`lenny-ops` Helm Values", "Downstream SIEM Scope Boundary (GDPR Erasure)", and "ArtifactStore Backup (MinIO workspace bucket replication)" | The backup bound names the smallest tenant erasure deadline, the SIEM text names the tenant's erasure deadline, and crypto-shredding names tenants with a tenant key. |`
   - Replacement: `| §25, the backup Helm values `backups.*` (under "`lenny-ops` Helm Values" until change 0195 moves them to the backup CronJob's section, LR-5), "Downstream SIEM Scope Boundary (GDPR Erasure)", and "ArtifactStore Backup (MinIO workspace bucket replication)" | The backup bound names the smallest tenant erasure deadline, the SIEM text names the tenant's erasure deadline, and crypto-shredding names tenants with a tenant key. |`
   - Reason: LR-5 and LR-14 remove the "`lenny-ops` Helm Values" heading.

6. change.md, "Specification changes", row "[§25.11 Backup and Restore API]".
   - Current: `| [§25.11 Backup and Restore API](../../spec/25_agent-operability.md#2511-backup-and-restore-api) | `PUT /v1/admin/backups/policy` refuses a `retainDays` above the smallest tenant erasure deadline while the erasure reconciler is disabled ("TSS-5"). |`
   - Replacement: remove (or, if 0150.S2 lands before 0195 removes the route, keep it for that step only and state "until change 0195 removes the route, LR-5").
   - Reason: LR-5.

7. change.md, "Specification changes", row "[§25.12 MCP Management Server]".
   - Current: `| [§25.12 MCP Management Server](../../spec/25_agent-operability.md#2512-mcp-management-server) | Tools for the new routes. |`
   - Replacement: remove.
   - Reason: LR-10.

8. change.md, "Non-specification changes", bullet anchored "`pkg/embedded/crds`, `pkg/api/openapi/openapi.json`".
   - Current: `- `pkg/embedded/crds`, `pkg/api/openapi/openapi.json`, `pkg/ops/mcp/generated_tools.go`, and `pkg/ops/driftservice/gatewayreader`: regenerated or updated for the removed field and the new routes.`
   - Replacement: `- `pkg/embedded/crds` and `pkg/api/openapi/openapi.json`: regenerated or updated for the removed field and the new routes. `pkg/ops/mcp/generated_tools.go` and `pkg/ops/driftservice/gatewayreader` are updated only while they exist; change 0195 removes the first (LR-10) and moves drift detection to `lenny-ctl drift` (LR-8), whose admin-API reads then cover the removed field.`
   - Reason: LR-8 and LR-10.

9. change.md, "Tests", row `contract`.
   - Current (two sentences of the cell): `The MCP tools generated for them.` and `` `PUT /v1/admin/backups/policy` with a `retainDays` above the smallest tenant erasure deadline while the reconciler is disabled returns `SECURITY_SETTING_UNSATISFIABLE`. ``
   - Replacement: remove both sentences.
   - Reason: LR-10 (no generated tools in Lenny) and LR-5 (no policy route).

10. change.md, "Tests", the next row (integration), clause anchored "a backup policy write and a settings write each refused".
    - Current: `a backup policy write and a settings write each refused when it would put backup retention above the smallest tenant erasure deadline with the reconciler disabled.`
    - Replacement: `a settings write refused when it would put backup retention above the smallest tenant erasure deadline with the reconciler disabled, and a gateway start refused when the retention value already does.`
    - Reason: LR-5 and LR-14.

11. decisions.md, "Open decisions", O18 item 1.
    - Current: `1. **The gateway's source for the backup settings.** "TSS-5" compares the tenants' `erasure.userDeadlineHours` with `backups.retention.retainDays` while `backups.erasureReconciler.enabled` is `false`. The settings write runs in the gateway, both values are `lenny-ops` Helm values, and `PUT /v1/admin/backups/policy` (§25.11) changes `retainDays` at run time. Options: (a) the gateway reads the retention in effect and the reconciler setting from the store in which `lenny-ops` keeps the backup policy; (b) a gateway flag rendered from the same Helm values, which the policy route would make stale; (c) only `lenny-ops` checks the bound, refusing a policy write and reporting a tenant whose new deadline the retention exceeds, and the settings write is not refused. Recommendation: (a), because the policy route changes the value at run time.`
    - Replacement: `1. **The gateway's source for the backup settings.** "TSS-5" compares the tenants' `erasure.userDeadlineHours` with `backups.retention.retainDays` while `backups.erasureReconciler.enabled` is `false`. The settings write runs in the gateway. Under change 0195 (LR-5) both values are Helm values of the backup CronJob, and no route changes them at run time. Options: (a) a gateway setting rendered from the same Helm values, with a checksum annotation so that a change of either value rolls the gateway; (b) the backup Job checks the bound before it applies retention, refuses to run, and reports a tenant whose deadline the retention exceeds, and the settings write is not refused; (c) the gateway reads the values from the backup CronJob object through the Kubernetes API. Recommendation: (a), because the values change only with a release.`
    - Reason: LR-5 removes the policy route and the lenny-ops store, which were the premise of the old recommendation. O18 stays open; this restates it for the owner.

12. decisions.md, "Decisions", D18 (O24 settled 2026-11-30), sentence anchored "with its emitter in `lenny-ops`", and steps.md, 0150.S2 body.
    - decisions.md current: `... the audit event `platform.secret_encryption_mismatch_acknowledged` with its emitter in `lenny-ops`, and the view member `secretEncryption` are marked **[design]**, ...`
    - Replacement: `... the audit event `platform.secret_encryption_mismatch_acknowledged` with its emitter, which change 0195 moves from `lenny-ops` to the gateway's leader (LR-14), and the view member `secretEncryption` are marked **[design]**, ...`
    - steps.md current: `... the event `platform.secret_encryption_mismatch_acknowledged` from `lenny-ops`, mirrored under SO-4a (0142.S4), ...`
    - Replacement: `... the event `platform.secret_encryption_mismatch_acknowledged` from the gateway's leader, mirrored under SO-4a (0142.S4), ...`
    - Reason: LR-14. Both follow edit 3 of this change.

#### 0151 User credential delivery (2 edits)

1. change.md, "Threat model", "Threats", row "Compromised gateway replica", last cell.
   - Current (last cell, last sentence): `Under the local KMS provider, one master key is mounted in the gateway, the Token Service, and `lenny-ops`, the operations service.`
   - Replacement: `Under the local KMS provider, one master key is mounted in the gateway and the Token Service.`
   - Reason: LR-14. If the backup or restore Job of LR-5 and LR-6 mounts the master key, the sentence names that Job instead; 0195 decides it.

2. change.md, "UC-1: Credential types and the `registered` source", "Who can write", bullet **Authorization.**, sentence anchored "This is a new role and permission rather than a scope".
   - Current: `This is a new role and permission rather than a scope, because `/v1/admin` routes authorize by permission, and §25.1 scopes bound tools rather than admin routes.`
   - Replacement: `This is a new role and permission rather than a scope, because `/v1/admin` routes authorize by permission.`
   - Reason: LR-11 removes the lenny-ops scope gate, and §25.1 "Authentication for Agent Callers" is rewritten under AZ-5, so the §25.1 tool scopes no longer exist as a contrast.

#### 0186 Legal hold and escrow (2 edits)

1. change.md, "Specification and non-specification changes", "Specification" table, row for LH-6, first cell, tail anchored "and §25's force-delete action tool".
   - Current: `...; §24.10 `lenny-ctl admin tenants force-delete`; §25.11 **Error Codes** and **Audit Events**, and §25's force-delete action tool |`
   - Replacement: `...; §24.10 `lenny-ctl admin tenants force-delete`; §25.11 **Error Codes** and **Audit Events**; and §25.12's force-delete tool `lenny_tenant_force_delete` while §25.12 exists (change 0195 removes it, LR-10) |`
   - Reason: LR-10 (the tool is a row of the §25.12 tool table).

2. steps.md, "0186.S5 One escrow store", body, anchored "§24.10, and §25's force-delete action tool".
   - Current: `... the preflight row of §17.6, §24.10, and §25's force-delete action tool.`
   - Replacement: `... the preflight row of §17.6, §24.10, and, while §25.12 exists (change 0195 removes it, LR-10), its force-delete tool.`
   - Reason: LR-10.

#### 0193 Wiring reachability gates (2 edits)

1. change.md, "Non-specification changes", bullet anchored "`tests/static/lint`: the G1 test".
   - Current: `- `tests/static/lint`: the G1 test and its helper package `tests/static/lint/reachability` **[design]**, the G2a test with `tests/static/lint/rpcbijection` **[design]**, and the G10 test; `ops_dead_code_test.go` is removed into G1.`
   - Replacement: `- `tests/static/lint`: the G1 test and its helper package `tests/static/lint/reachability` **[design]**, the G2a test with `tests/static/lint/rpcbijection` **[design]**, and the G10 test; `ops_dead_code_test.go` is removed into G1, unless change 0195 has already removed it with `cmd/lenny-ops` and the `pkg/ops` packages it reads (LR-14).`
   - Reason: LR-14 removes every package of `opsDeadCodePackages` (`cmd/lenny-ops`, `pkg/ops/events`, `pkg/ops/eventsubscription`, `pkg/ops/opsservice`).

2. steps.md, "0193.S1 Unreachable-surface detector", body, anchored "and the removal of `ops_dead_code_test.go` into G1".
   - Current: `... keyed by today's package paths and matched through `scripts/refactor/manifest`, and the removal of `ops_dead_code_test.go` into G1.`
   - Replacement: `... keyed by today's package paths and matched through `scripts/refactor/manifest`, and the removal of `ops_dead_code_test.go` into G1 when change 0195 has not already removed it (LR-14). Register rows for `cmd/lenny-ops` and `pkg/ops` packages that 0195 removes leave with them.`
   - Reason: LR-14.

#### 0117 Gateway package layout (1 optional edit)

1. change.md, "SP-1 The package tree", row `pkg/gateway/api`.
   - Current: `| `pkg/gateway/api` | `components/gateway/api-front.md` (GWAPI) | `middleware/{circuitbreaker, correlation, deprecation, ratelimit, recover}`, `serviceidentity`, `externalapi/{admin, admintoken}`, a new package for the pipeline and the registration helper from `sessionserver`'s plumbing files, and `requestmetrics`, the request-metrics stage that 0117.S4 moves out of the gateway metrics. |`
   - Replacement: `| `pkg/gateway/api` | `components/gateway/api-front.md` (GWAPI) | `middleware/{circuitbreaker, correlation, deprecation, ratelimit, recover}`, `serviceidentity` (until change 0195 removes it, LR-11), `externalapi/{admin, admintoken}`, a new package for the pipeline and the registration helper from `sessionserver`'s plumbing files, and `requestmetrics`, the request-metrics stage that 0117.S4 moves out of the gateway metrics. |`
   - Reason: LR-11. Optional: the move landed in 0117.S8, and the layout gate's part table, which 0117 keeps in step with SP-1, loses the row in 0195's own step. Decision 19's confinement of `serviceidentity` is a settled decision and stays.

### No edit

#### 0117
- change.md "Problem", "among them `lenny-ops`, the Token Service": describes the tree when 0117 was written.
- change.md "Current state", "Non-test imports come from 15 packages and binaries: `pkg/ops`": dated inventory.
- change.md "Current state", "§4.0 of `spec/04_system-components.md` (3: `eventbuffer`, `operability/health`, and `operability/recommendations`)": gateway packages that stay.
- change.md "SP-1", "`pkg/gateway/opsendpoints` | ... | `operability/health`": the gateway ops endpoints stay; LR-1 and LR-2 add routes there.
- change.md "SP-1", "`cmd/openapi-to-mcp` reads the OpenAPI document": describes the readers of `pkg/api/openapi` when 0117.S8 moved it (landed); LR-10 removes the reader.
- change.md "Non-specification changes", **Code.** "the importers in `pkg/ops`": landed steps.
- change.md, §4.0 bullet "the paths of `eventbuffer`, `operability/health`": gateway packages that stay.
- decisions.md decision 19, "`pkg/gateway/serviceidentity`": settled decision record.
- decisions.md decisions 66 and the recommendation anchored "flag `connector-oauth-client-secret-key`": no lenny-ops content (matched `ops`).
- steps.md 0117.S4 "§4.0 takes the new path of `operability/health`", 0117.S8 "`serviceidentity` ... to `pkg/gateway/api`", 0117.S8 "As built so far", 0117.S9 "`pkg/ops`, `pkg/ctlcli`, `cmd/lenny-ops`", 0117.S12 "`cmd/lenny-ops`, and `cmd/lenny-controller` take the new paths": all `Landed`.

#### 0119
- change.md "AR-1", proposal 0 bullet "the §25.11 rebuild of pin records from pod labels": a removal 0119 makes in §25.11, which survives in rewritten form.
- change.md "Instructions for reviewers of other designs", 0127 bullet "Remove the §12.8, §12.9, §25.11, §13.2, and §28 items for pin records": instructions to another change about pin records.
- change.md "Non-specification changes" and "What the documentation states", `docs/api/admin.md` mentions: gateway admin API documentation.

#### 0121
- change.md "Carrier (decision 17)", "the placement drift drain ([PM-6])": the WarmPoolController's drift drain, which stays in the controller.
- change.md runbook row "`storage-ledger-drift.md`", decisions.md decision 8 "admits drift", decisions.md decision 15 and row 9 "billing sinks": unrelated drift and the gateway's billing sinks; no signature is named, so LR-12 does not touch them.

#### 0123
- change.md "A stored field is refused", alternatives rows, and decisions D5 ("drift"): unrelated.

#### 0124
- change.md "Current state" bullet "In the tree on 2026-11-19, removed by 0124.S1: ... their `lenny-ops` MCP tools in `pkg/ops/mcp/generated_tools.go`": a dated inventory; the action row is edited above.
- change.md "Terms", "Connector" and the MCP-tool connector rows; decisions D1, D2, and the capability inference row: connectors, not lenny-ops.
- change.md CR-2 paragraph "an operator service can tell an operability agent holding an admin role from an ordinary service account": `caller_type` on tokens; LR-11 keeps external agents as service accounts of 0143.
- change.md "Specification changes" row "§18 Build Sequence, §21 ..., §25, and §26.1": connector claims in §25 that 0124 removes; 0124 edits whatever §25 text remains.

#### 0125
- change.md "Specification" row, "[§18.10 Phase 3.5](../../spec/18_build-sequence.md#1810-phase-35--admission-policies-lenny-ops-first-deploy)": a citation by heading anchor. The heading "18.10 Phase 3.5 — Admission policies, `lenny-ops` first deploy" names lenny-ops; if 0195 renames it, the anchor-redirect map keeps the link resolving and 0125's step uses the new heading. Flag for 0195's §18 edits.

#### 0128
- change.md "Labels" row PM-1, PM-5, PM-6, PM-9 ("the node check's drift drain"), "Quarantine" table row on the drift drain, "Placement" paragraph, and test bullet "The WarmPoolController's drift drain": the controller's drain, unchanged by LR-9.
- change.md **Restore.** "Its ledger gate (§25.11 `confirm-legal-hold-ledger`) gains `security_holds`": LR-6 keeps the ledger gate and `lenny-ctl restore confirm-legal-hold-ledger`, and the reconciler still runs in a Job.
- change.md "Specification" bullets "§12.8 ... the post-restore gate", "§17.7 and §25.7: `forensic-capture` and `abuse-report` runbooks", "§25.9 and §25.11: the partition drop guard and the restore gate": sections that survive (§25.7 runbook format under LR-1, §25.9 audit query on the gateway, §25.11 backup and restore in rewritten form).
- change.md runbook paragraph and documentation row "in the §25.7 format", test "pass the §25.7 front-matter checks": the runbook format survives (LR-1 serves the index from the bundled files).
- decisions.md decision 6, "its §25.5 subscriptions": LR-2 and LR-3 keep the event stream and its subscriptions on the gateway.
- steps.md "Notes on the steps", 0136 row "skips a quarantined pod in its drift drain": unchanged.

#### 0129, 0147, 0152
- "Service identity" and "service identities" in 0129 (UR-7), 0147 ("Service identity" term, VCS table row), and 0152 ("Service identity" term, UR-7): the VCS pools' `serviceIdentities` of 0152 UG-2, an unrelated term. `pkg/gateway/api/serviceidentity` (LR-11) is the Kubernetes service-account principal.
- 0129 "Version drift [measured]", 0152 decisions row "costs a tenant its GitHub MCP tools": unrelated.

#### 0131, 0133, 0144, 0153, 0170 (drift), 0141
- Unrelated uses of "drift" and "escalation" (fail-open escalation in 0141) and `runtimeops.go` matching `ops\.`.

#### 0134
- The repeated **Revision 9.** banners, "The statements about the gateway, the reference bridge, the management server, and the client SDKs stand.": connector-removal banners; the new top-banner bullet governs the management server.
- change.md "Scope" **Added:** "on every MCP server and client Lenny ships: the gateway, the reference MCP bridge, the connector client, the management server, and the client SDKs": unmarked section that already keeps withdrawn and moved surfaces as the record; covered by the new banner bullet.
- change.md "Terms from the platform", row "Management MCP server": defines a term the record still uses.
- change.md "Requirements" MPR-7: covered by the banner bullet (moves).
- change.md "Current state" row "Management MCP server (`pkg/ops/mcp/server.go`)" and the pins in `pkg/ops/mcp/server_test.go`: dated current state.
- change.md "MP-7" bullet **Management MCP server.** with its sub-bullets: kept as the record under the new banner.
- change.md "Specification changes" row "§25.12, on the page `OPSMCP`", "Non-specification changes" **Code:** "the management server", "Documentation" row for `docs/operator-guide/agent-operability.md` and `lenny-ctl mcp-management`, and "Tests" bullet "Management server: each era": mixed rows that the banner moves.
- change.md "Non-specification changes" `BUILD-GAPS.md` bullet "the stale §25.12 M9": a record entry.

#### 0135, 0146, 0166, 0122, 0126, 0191
- Mentions of "MCP tools", "generated MCP tool", and `docs/api/admin.md`: the gateway's client MCP tools and platform tools, which 0138 moves; no lenny-ops content.

#### 0137
- change.md "The whole pool" paragraph, "the pool diagnosis of §25.6 behind `lenny-ctl diagnose pool` where it reads pods from Kubernetes": LR-1 keeps §25.6 diagnostics (served by the gateway) and `lenny-ctl diagnose`.
- change.md "Non-specification changes" rows naming `pkg/ops/backup/runner` and `exportPools` in `pkg/ops/backup/runner/export.go`, test row "the backup export writes one pool entry", steps.md 0137.S2 "the backup export in `pkg/ops/backup/runner`": the backup runner survives LR-5 and moves under LR-14; the step uses the path that exists when it lands.

#### 0139
- change.md "Current state" list with `pkg/ops/backup/runner/export.go` **[source]**: dated inventory.
- change.md "Non-specification changes" bullet "`cmd/lenny-gateway/pod_lifecycle.go`, `pkg/embedded/stack/`, and `pkg/ops/backup/runner/export.go`": backup runner path (survives, moves).
- change.md D10 paragraph "so an operator sees the drift", decisions.md recommendation "drift between the definition and the binary", decisions.md O-entry "during a platform upgrade", steps.md `runtimeops.go`: unrelated.
- change.md "CH-ADAPTEREVENTS" term (operational events from adapter to gateway): unrelated to §25.5.

#### 0140
- change.md rows naming `pkg/runtime/runtimeupgrade` and `pkg/runtime/upgrade/state`: runtime pool rollout, distinct from the §25.8 platform upgrade state machine of LR-7.

#### 0145
- change.md "Security context" "no privilege escalation"; "CH-ADAPTEREVENTS" term; `docs/api/admin.md` row: unrelated.

#### 0148
- change.md "the gateway sweeper ... emits `outbound_connector.offline` ... on §25.5 Operational Event Stream": LR-2 keeps the stream on the gateway; the gateway sweeper already emits there.
- change.md "Specification changes" bullet "§25.5 Operational Event Stream, §25.7 Operational Runbooks, and §25.13 Bundled Alerting Rules": sections that survive.
- decisions.md "Local allowlist default" ("drift failure"): unrelated.
- decisions.md "Grant signing key storage": a settled decision ("which the owner accepted with "ok"") that records the costs, including lenny-ops's Secret rights and SO-7, at the time it was taken. Not edited; the residual-risks text edited above carries the current analysis.

#### 0150
- change.md I11 row "§25.11, "ArtifactStore Backup (MinIO workspace bucket replication)"": that subsection is about object-store replication and survives LR-5 in the backup section.
- change.md I15 row location cell "§25 `lenny-ops` Helm values; §25.11 `PUT /v1/admin/backups/policy`": where the invariant stands in today's specification (only the design cell is edited).
- change.md I16 row "§25, "Downstream SIEM Scope Boundary (GDPR Erasure)"": §25.9 survives.
- change.md settings table row `erasure.userDeadlineHours`, "A value below `backups.retention.retainDays` ...": the `backups.*` Helm values survive under LR-5.
- change.md "Non-specification changes" "`pkg/ops/backup/runner`: export of the new tenant fields, and the retention bound": the runner survives LR-5 and moves (LR-14). The retention bound it holds is the one edit 4 assigns; if 0150 chooses option (b) of the restated O18, the bound lives here.
- change.md bullet "A bootstrap seed and the backup export carry `securityTemplate`": backup export survives.
- change.md documentation list with `api/admin.md`: gateway admin documentation.

#### 0151
- change.md "Events are durable | False. §25.5 says `Emit()` skips the Redis write ...", change.md "§25.5's events are best effort **[source]**", decisions.md row 21 "which §25.5 says is best effort": LR-2 keeps the stream best-effort (Redis stream with a per-replica buffer fallback).
- change.md rows on connector `clientSecretRef` ("no tenant escalation"), decisions.md 44 ("had already drifted") and 3 ("a lower bound on drift"): unrelated.
- change.md "the MCP tools, the translator handlers, and the adapter prefixes leave the gateway in 0138.S6": gateway client MCP tools.

#### 0170
- change.md **Notices [design].**, "Specification changes" §25.5 bullet, decisions.md decision 26, and the example "through the webhook subscription that `alice` holds on the operational event stream": LR-2 and LR-3 keep the stream and its webhook subscriptions, on the gateway and on the 0138 R6 engine. No signature format is named.

#### 0175, 0176, 0187, 0188, 0190, 0156
- No hit for any term.

#### 0177 (`Implemented`)
- decisions.md decisions 13 and 14 ("the MCP tool `admin.rotate_upload_token_keys` of `lenny-ops` translates each call ... (`pkg/ops/mcp/server.go` ...)", "the runbook's escalation"), steps.md 0177.S5 (`Cancelled`) and 0177.S2: finished record; decisions 13 and 14 are already withdrawn by 0182.

#### 0178 (`Implemented`)
- change.md lines summarized under "0178 and 0182" above, decisions 10, 19, 20, steps 0178.S6: finished record. Its documentation statement about lenny-ops in `docs/operator-guide/security.md` is a docs edit that 0195 owes (listed under "Documentation" in `change.md`).

#### 0180 (`In progress`)
- steps.md 0180.S4 "the ops-stream escalation (`opsescalate.go`)": the audit outbox's escalation onto the gateway's event stream, which LR-2 keeps. No edit.
- change.md row "§25.9, the raw-canonical output": §25.9 survives on the gateway.

#### 0181 (`Implemented`)
- change.md GATE-I17 bullet "embedded manifest drift": unrelated and finished.

#### 0182 (`Implemented`)
- change.md "Scope" ("its `lenny-ops` tool"), "Out of scope" ("The `lenny-ops` idempotency records (APICONV-I16)"), "Current state" and US-6 lists ("the `lenny-ops` tool `admin.rotate_upload_token_keys`"), "Non-specification changes" (`pkg/ops/mcp`), steps.md 0182.S2, decisions 7 and 8 (edge MCP tools): finished record.

#### 0186
- change.md and steps.md "§25.11 **Error Codes** and **Audit Events**" and "`LEGAL_HOLD_ESCROW_UNRESOLVABLE` in §15.1 and §25.11": the §25.11 tables survive in rewritten form; only the tool clause is edited.

#### 0192
- decisions.md decision 1, "0184 adds only a note on remediation locks to `docs/runbooks/postgres-failover.md`": settled decision record.

#### 0193
- change.md "Problem" bullet on `TestOpsPackagesHaveNoUnreferencedFunctions` (`cmd/lenny-ops`, `pkg/ops/events`, ...) and "Current state" bullet on `ops_dead_code_test.go`: dated current state.

# Part 3: corrections and additions of revision 2

The reviews of 2026-12-01 found errors in Parts 1 and 2 and hits that the sweeps missed. Where a correction could be made in place, Parts 1 and 2 carry it: the new open decision of 0185 is numbered O8, because 0185 already has an open O7 ("The `mc` bucket job and the MinIO names on signals that every provider emits"); the pointers to a "Surprises" section now name the section of `change.md` that holds the point; the 0149 edits cite "Specification sections affected", the heading 0149 uses; `placement.checkIntervalSeconds` carries no "name to settle" mark, because LR-9 names it; and the 0189 edit that closes T-25.4.18 and T-25.4.20 names both findings. The entries below supersede the edits they name.

## Corrections

1. **0136 and 0118, the destination of the continuous checks.** The edits of Part 1 name the controller (the WarmPoolController) as the place of the continuous placement check and the disk-quota pass, which is O16 (b). Under O16's recommended option (a), every such destination reads "the `lenny-placement-audit` CronJob, under a read-only ServiceAccount" instead, and 0136 D23 and 0118 D29 gain amendments naming that CronJob. The records step applies the variant that matches the owner's answer to O16.
2. **0136 edit 2.** The `lenny-ops` row of "Terms from other designs and the platform" is still referenced after the other edits (by the "Current state" bullet that edit 3 keeps). Replacement: keep the row and append ", which [`0195-retire-lenny-ops`](../0195-retire-lenny-ops/change.md) removes".
3. **0127 edit 1.** Edit 6 keeps citing SO-6 for the certificate windows, so the label row keeps SO-6. Replacement: `| SO-1, SO-2, SO-3, SO-5a, SO-5b, and SO-6 | ... | SO-1 ...; SO-5b repository write approvals; and SO-6 the certificate windows of F-25.6.9. |`, dropping only SO-7.
4. **0142 edit 15.** Its reason names who links the SO-6 anchor. The records step lists the links with `git grep -n 'so-6-f-2569'` across `changes/` before applying the edit, rather than relying on the list in the reason.
5. **0189 edit 3.** It names, without staging text, two further statements of the release-namespace copy of `lenny-mtls-gateway-ca`. Staged here: in TI-1 **The gateway trust bundle.**, current `to each agent namespace and to the release namespace`, replacement `to each agent namespace`; in 0189.S2's body, current `which 0189.S4 builds for the release namespace when it lands first`, replacement remove the clause. Reason: LR-14. Both are dropped if the owner keeps the copy or TI-5 (the withdrawal of TI-5 waits for the owner).
6. **0185 edits 1, 3, and 4.** They leave the probe's component to the new O8. `change.md` (LR-5) recommends option (b) of that O8, the backup Job probing with its own credential, and the three edits are read under that recommendation: the component is the backup Job, the credential is `lenny-backup-minio`, and the connectivity report shows the newest result with its age.
7. **0128 edit 2.** Once `x-lenny-mcp-tool` leaves the OpenAPI document (LR-10), no tag marks an operation as excluded from the optional server. Replacement text for the sentence: `The release and export operations require the \`platform-forensics\` role and its approval model whatever client calls them, including an operations agent through the optional management MCP server of [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) (LR-10), so no MCP-specific exclusion is needed.`
8. **0119 edit 1.** The row sits in the "stays" column of the table **What stays: MCP as a protocol.**. Replacement: remove the row from that table and add `the management MCP server, which leaves Lenny's core for an optional first-party repository ([\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md), LR-10)` to the list of what leaves in "AR-1", **What leaves.**.
9. **0151 edit 2.** The replacement stands; the reason is corrected: `§25.1 scopes do gate admin routes through \`x-lenny-scope\`, so the contrast the sentence draws is inaccurate; the new role and permission stand on the permission model of the admin routes.`
10. **F-25.6.9.** One rule for its owners: the certificate windows (the health half) stay with 0142.S8, which keeps `F-25.6.9 (part)` in `closes`, and the removal of the Secret-deleting remedy is 0195.S2, which lists `F-25.6.9 (part)`. 0127 edit 6 and 0142 edit 28 are read with this split.
11. **The working-practices edit.** In `.claude/rules/working-practices.md`, "Formal models first", current: `` - `lockrecovery`: the lock tiers of §25.4 across a Postgres or Redis outage and its recovery, with the design of change 0184 and the drain design that its open decision O9 proposes. ``; replacement: `` - `lockrecovery`: the lock tiers of the retired `lenny-ops` service, with the design of change 0184 and its drain design, kept as the record of that analysis; since change 0195 it describes no rule of Lenny. `` Reason: O13 (a), LR-4.
12. **`changes/BOARD.md`.** Its rows for 0142.S9, 0189.S4, 0134.S4, and the steps of 0183 and 0184 change with those steps' statuses; the records step regenerates it with `python3 scripts/changes/changes.py board`.

## Additions: hits the sweeps missed

13. **0127**, `change.md`, "Transport security", **The egress PKI.**. Current: `and leaves for the decision service, the mirror, the Token Service, \`lenny-evidence\`, the gateway, the controller, at level 1 \`lenny-ops\`, and later \`lenny-siem-forwarder\``. Replacement: `and leaves for the decision service, the mirror, the Token Service, \`lenny-evidence\`, the gateway, the controller, at level 1 the \`lenny-egress-probe\` Job, and later \`lenny-siem-forwarder\``. Reason: LR-9.
14. **0127**, `change.md`, "Target state" of ref resolution, the sentence ending `as \`lenny-ops\` holds it.`. Replacement: end the sentence at `name.` and drop `as \`lenny-ops\` holds it`. Reason: LR-14; `lenny-ops` no longer holds the permission, and the grant stands on its own.
15. **0127**, `change.md`, "Level 1 replacement", **Network rules.**, current `and the gateway's, the mirror's, the Token Service's, and \`lenny-ops\`'s \`lenny-system\` rows gain the same peer`; replacement `and the gateway's, the mirror's, the Token Service's, and the \`lenny-egress-probe\` Job's rows gain the same peer`. Reason: LR-9.
16. **0138**, `change.md`, "RO-6 Conformance", current `The adapter's token is refused at token exchange, at both playground mints, and at \`lenny-ops\`.`; replacement `The adapter's token is refused at token exchange and at both playground mints.` Reason: LR-11. (0196 removes the playground mints; whichever lands second writes onto the other's text.)
17. **0138**, `change.md`, "RO-11 What leaves Lenny", **A2A and Agent Protocol:**, current `its \`lenny-ops\` tool \`admin.regenerate_runtime_cards\`, and`; replacement `its \`lenny-ops\` tool \`admin.regenerate_runtime_cards\` while \`pkg/ops/mcp\` exists (0195 removes it, LR-10), and`. Reason: LR-10.
18. **0138**, `change.md`, "Non-specification changes", **Code.**, current `the token verifier, the Token Service, \`lenny-ops\`, and a new adapter listener.`; replacement `the token verifier, the Token Service, and a new adapter listener.` Reason: LR-11.
19. **0142**, `change.md`, "Data model", current `` (`userstore/platformroles.go`, and `cmd/lenny-ops/platformroles.go` for `lenny-ops`) ``; replacement `` (`userstore/platformroles.go`) ``. Reason: LR-11.
20. **0148**, `change.md`, "Deployment and network rules", **Placement.**, current `` `lenny-ops`'s Role is scoped to the release namespace, so it gains no Secret, Job, or Certificate right here. ``; replacement: remove. Reason: LR-14.
21. **0149**, `change.md`, "Verifier registry", step 7, the sentence naming `lenny-ops` (as quoted in the hit list of 2026-12-01). Replacement: drop `lenny-ops` from the list of places the check runs. Reason: LR-11.
22. **0149**, `change.md`, "Verifier registry", the snapshot paragraph, current `` `lenny-ops` keeps its single issuer, and a customer source's user reaches it only through a Lenny-issued token. ``; replacement: remove. Reason: LR-11.
23. **0149**, `change.md`, "Defects found while verifying", the Minor row on `allow-token-service`, current `as \`allow-gateway-egress\` and \`lenny-ops-egress\` do`; replacement `as \`allow-gateway-egress\` does`. Reason: LR-14.
24. **0149**, `change.md`, "Tests", `integration`, current `on the gateway, on \`/v1/oauth/token\` for each token, and on \`lenny-ops\`.`; replacement `on the gateway and on \`/v1/oauth/token\` for each token.` Reason: LR-11. Part 1 listed this line as unrelated, which was wrong.
25. **0150**, `change.md`, "Non-specification changes", `pkg/preflight` bullet, current `` `cmd/lenny-ops` emits `platform.secret_encryption_mismatch_acknowledged` once per record that carries an override ``; replacement `` the gateway replica that holds the leader gate emits `platform.secret_encryption_mismatch_acknowledged` once per record that carries an override ``. Reason: LR-14, consistent with Part 2's 0150 edits 3 and 12.
26. **0150**, `change.md`, "Non-specification changes", `charts/lenny` bullet, current `with the \`lenny-ops\` Role to read the record (D18)`; replacement `with the gateway's Role to read the record (D18)`. Reason: LR-14.
27. **0150**, `change.md`, "Tests", `unit` row, current `` `lenny-ops` emits the event once for a record with an override and not again for the same `checkedAt`. ``; replacement `` The gateway's leader emits the event once for a record with an override and not again for the same `checkedAt`. `` Reason: LR-14.
28. **0150**, a note for open decision O18 that leaves its options as Part 2 restates them. Part 2's edit 4 moves the retention check to the gateway's start. A gateway that refuses to start over a retention value takes client traffic down for a backup setting, so the restated O18 records that option (b), the backup Job refusing to run and alerting, avoids that risk. O18 stays open.
29. **0151**, `change.md`, "Who can write", **Storage.**, current `the chart mounts one master key in the gateway, the Token Service, and \`lenny-ops\`, so this separation`; replacement `the chart mounts one master key in the gateway and the Token Service, so this separation`. Reason: LR-14.
30. **0185**, `change.md`, "Non-specification changes", current `` - `pkg/ops/opsservice/probes.go`: the probe of OS-3 in place of `MinIOProbe`, and the key `objectStore`. ``; replacement `` - The backup Job (`cmd/lenny-backup`): the probe of OS-3, and the gateway's connectivity diagnostic: the key `objectStore` with the newest result (0195 LR-5). `` Reason: LR-5, under the recommended answer to 0185's new O8.
31. **0194**, `change.md`, "Non-specification changes", the regenerated-files bullet, current `` `pkg/api/openapi/openapi.json`, `pkg/ops/mcp/generated_tools.go`, and ``; replacement `` `pkg/api/openapi/openapi.json`, `pkg/ops/mcp/generated_tools.go` while it exists (0195 removes it, LR-10), and ``. Reason: LR-10.

## Declined

- **Listing history hits one by one.** Hits in `review-history.md`, `digests/`, `evidence/`, and settled decision records stay listed by category in `change.md`. They record what was true when written, are not edited under `.claude/rules/spec-driven-development.md` and "Decisions, planned changes, and the specification in step", and listing several hundred lines adds no edit.

# Part 4: the edits of revision 3

The owner settled O1 to O21 on 2026-12-01 as their recommended options (decisions 1 to 21 of `decisions.md`). Two of those decisions change edits drafted in Parts 1 to 3: decision 15 removes Lenny's backup pipeline, and decision 16 places the continuous checks in a read-only CronJob. The entries below supersede the edits they name. Every other edit of Parts 1 to 3 was drafted on the option the owner chose and stands as written, except that a replacement which says "under O*n*'s recommendation" or "while the owner decides" now reads as settled by decision *n*. The edits still wait for the owner's go-ahead to be applied.

## Decision 16: the continuous checks

1. **0136 and 0118.** Part 3, correction 1, now applies without a variant: every destination that Part 1's 0136 and 0118 edits name as the controller or the WarmPoolController reads "the `lenny-placement-audit` CronJob, under a read-only ServiceAccount", and 0136 D23 and 0118 D29 gain amendments that name that CronJob and cite decision 16 of 0195.

## Decision 15: Lenny's backup pipeline leaves

2. **0185, OS-3 and its step.** Part 1's 0185 edits that move the backup bucket probe into the backup Job and add a new open decision (numbered O8 in Part 3) are withdrawn, with Part 3's correction 6 and addition 30. In their place: `change.md`, "OS-3", replacement of the section body: `Withdrawn. [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) decision 15 removes Lenny's backup pipeline, so Lenny holds no backup bucket and no component probes one; the connectivity diagnostic reports the artifact store alone.` `steps.md`, `### 0185.S3 The backup object-store probe`: `- status: Cancelled`, with the body `Cancelled: OS-3 is withdrawn under decision 15 of change 0195.` `decisions.md`, settled O4 and O5: append to each `Amended on <date of the records merge>: under decision 15 of change 0195, Lenny holds no backup bucket, so O4 has no subject and O5's flag half has none; O5's connectivity key half stands for the artifact store.` The `lenny-ops` part of OS-1's flags leaves as Part 1 states. Reason: LR-5.
3. **0194, SR-5's backup half.** `change.md`, "SR-5 Backups and replication in one region", bullet **Backups.**: replacement `**Backups.** Lenny keeps no backup pipeline under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) decision 15. \`backups.regions\`, \`backups.shardRegions\`, the per-region dispatch, and \`BACKUP_REGION_UNRESOLVABLE\` leave with it. The deployer's backup tool writes the copies, and the operator guide states that a copy in another region needs the acknowledgement of decision 5 when a tenant declares a residency requirement.` In **Target region.**, the clause on `backups.acknowledgeCrossRegionTransfer` leaves and the artifact-replication clause stays. `decisions.md`, decision 5: append `Amended on <date>: under decision 15 of change 0195, the backup half of this decision is a statement of the operator guide rather than a check, because Lenny holds no backup target; the artifact replication half stands.` `steps.md`, 0194.S4: its backup half (`pkg/ops/backup/region.go`, the per-region path of `orchestrator.go`, and `backups.regions`) leaves, and the step keeps the artifact replication. Part 1's 0194 edit 8 (the `component` test "`lenny-ops` runs one dump") becomes: remove the row. Reason: LR-5.
4. **0150, the backup bound and the export.** `change.md`, **TSS-5 Deadlines and retention**, paragraph **Backups.** (Part 2's edit 4): replacement `**Backups.** Lenny keeps no backup pipeline under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) decision 15 and always runs the erasure reconciler after a restore, so no Lenny setting bounds backup retention. The operator guide tells the deployer to keep the backup tool's retention within the smallest \`erasure.userDeadlineHours\` of any tenant or to rely on the reconciler, which replays every erasure on restore.` Part 2's edits 1, 5, 6, 9, and 10 drop their backup clauses with it. `change.md`, "Non-specification changes", current `` - `pkg/ops/backup/runner`: export of the new tenant fields, and the retention bound. ``: remove. `change.md`, current `- A bootstrap seed and the backup export carry \`securityTemplate\` and \`securitySettings\` in place of \`workspaceTier\`.`: replacement `- A bootstrap seed carries \`securityTemplate\` and \`securitySettings\` in place of \`workspaceTier\`.` `decisions.md`, open O18 item 1 (Part 2's edit 11 restated it): replace the restatement with a note that leaves O18 open for 0150's owner: `Under decision 15 of change 0195, Lenny holds no backup retention, so item 1 has no subject; 0150's owner settles it.` Part 3's entry 28 is withdrawn. Reason: LR-5.
5. **0137, the backup export.** `change.md`, "Non-specification changes", row anchored `` `pkg/ops/backup/runner`, and `tests/testinfra/lifecycleharness` ``: current `` `cmd/lenny-gateway`, `pkg/embedded/stack`, `pkg/ops/backup/runner`, and `tests/testinfra/lifecycleharness` ``; replacement `` `cmd/lenny-gateway`, `pkg/embedded/stack`, and `tests/testinfra/lifecycleharness` ``. The row anchored "Readers that take a `PodSet` name as the pool name", the clause `` `exportPools` in `pkg/ops/backup/runner/export.go` ``: remove. "Tests", the `unit` row, current `, and the backup export writes one pool entry named \`web\` (PLCR-13).`; replacement `(PLCR-13).` with the list closed by `and`. `steps.md`, 0137.S2, the clause `the backup export in \`pkg/ops/backup/runner\``: remove. Reason: LR-5; the configuration export leaves with the pipeline.
6. **0139, the backup export.** `change.md`, "Non-specification changes", current `` - `cmd/lenny-gateway/pod_lifecycle.go`, `pkg/embedded/stack/`, and `pkg/ops/backup/runner/export.go`: the level references replaced. ``; replacement `` - `cmd/lenny-gateway/pod_lifecycle.go` and `pkg/embedded/stack/`: the level references replaced. `` Reason: LR-5.
7. **0118, the backup export.** `change.md`, "Current state", current `the gateway's runtime registry and backup export`; replacement `the gateway's runtime registry`. "Non-specification changes", the bullet that lists `` `pkg/ops/backup/runner/export.go` ``: drop that path. Part 1's 0118 edit that names the runner's successor path is withdrawn. Reason: LR-5.
8. **0119, the backup export.** Part 2's 0119 edit 2: replacement row `| Pod state | | \`pkg/podregistry\`, \`pkg/agentpodstate\` (\`PodRecord.ExecutionMode\`), \`pkg/ops/mcp/generated_tools.go\` while it exists (change 0195 removes it, LR-10), \`pkg/embedded/stack\` |`. Reason: LR-5, LR-10.
9. **0142, posture of backup copies.** Where Part 1's 0142 edits or 0194 decision 5 have SO-2's posture report the backup acknowledgement, the posture reports the artifact replication acknowledgement alone. Reason: LR-5.
10. **The v1 program.** Part 1's v1 edits stand, with `members` adding 0195 under decision 10.

# Part 5: corrections of revision 4

The round-2 reviews of revision 3 found edits in Parts 1 to 4 that still assume Lenny's backup pipeline or the controller as the place of the continuous checks, and statements that Part 4 turned into guide text against "One region per deployment" in `.claude/rules/design-principles.md`. The entries below supersede the edits they name. Edits that depend on an open decision of 0195 (O25 to O30) say so; the records step applies the variant that matches the owner's answer.

## Decisions 15 and 16 applied to edits that missed them

1. **0136 edit 4.** The first bullet's replacement stands. The second bullet's replacement becomes: `- the chart's Jobs and CronJobs: preflight, bootstrap, migrate, CRD validation, deployment config sync, MinIO bucket lifecycle, the Redis cluster setup Job, the \`lenny-placement-audit\` CronJob, and the \`lenny-egress-probe\` CronJob with its \`lenny-egress-probe-install\` hook Job ([\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) LR-9).` The restore test leaves the list with Lenny's backup pipeline (decision 15). Reason: LR-5, LR-9.
2. **0136 edit 7.** Replacement: `The pod checks read pods and nodes in every namespace through the \`lenny-placement-audit\` CronJob's ServiceAccount, which holds \`get\`, \`list\`, and \`watch\` on \`pods\` and \`nodes\` and no write right except the status ConfigMap of [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O30.` Reason: decision 16, O30; the controller's ClusterRole is no longer the check's.
3. **0136, PM-8 component table**, current `| Chart Jobs and CronJobs, \`lenny-backup\` Jobs | \`lenny-system\` | Job, CronJob | 1 | None | None | None | system |`; replacement `| Chart Jobs and CronJobs, the placement-audit and egress-probe CronJobs, and the restore Jobs of \`lenny-ctl restore\` | \`lenny-system\` | Job, CronJob | 1 | None | None | None | system |`. Reason: LR-5, LR-6, LR-9.
4. **0127, the probe's name.** Every Part 1 edit of 0127 that names `lenny-level1-probe` names `lenny-egress-probe` (the CronJob) and `lenny-egress-probe-install` (the hook Job), the names of LR-9. Reason: one name in both changes.
5. **0185 edits 1 and 2.** Withdrawn with OS-3 (Part 4, item 2). In their place: "Terms", row `| Backup object store |`: remove the row; "High-level design", third paragraph, the sentences on the backup probe and the `--backup-minio-*` flags: remove, and state `The connectivity diagnostic probes the artifact store; Lenny holds no backup bucket under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) decision 15.` Reason: LR-5.
6. **0150, the "No edit" entries of Part 2.** The entries on the I15 location cell, the `erasure.userDeadlineHours` settings row, the `pkg/ops/backup/runner` bullet, and the backup export bullet gave reasons that held only while Lenny kept its pipeline. Replacements: the I15 location cell stays as the record of today's specification; the settings row, current `` A value below `backups.retention.retainDays` in hours, while `backups.erasureReconciler.enabled` is `false`, is refused with `SECURITY_SETTING_UNSATISFIABLE`. ``, replacement: remove the sentence, because Lenny holds neither setting (decision 15); the runner and export bullets are removed as Part 4, item 4, states. `steps.md`, 0150.S2, current `the deadlines, retention, the backup bound, and the removal`, replacement `the deadlines, retention, and the removal`. Reason: LR-5.
7. **Part 4, item 9.** 0142 holds no statement on the posture of backup copies; the statement is in 0194 SR-5 (`the posture of [0142](...) SO-2 reports to each tenant with a residency requirement`). Item 9 is withdrawn, and the 0194 entries below carry it.

## The residency acknowledgement of backup copies (O26)

8. **0194**, under O26 (a), whose recommendation keeps an audited acknowledgement in a declared setting. Part 4, item 3, is replaced by these edits; under O26 (b) the guide text of Part 4, item 3, stands.
   - `change.md`, "Terms", row "Disaster-recovery copy", current `the backup archives of §25.11 and the artifact-store replication target`; replacement `the copies that the deployer's backup tool writes, declared as \`platform.backupCopies.region\` (0195 O26), and the artifact-store replication target`.
   - "High-level design", current `Backups and the artifact-store replication write to targets the operator configures, and Lenny checks the region of those targets against the deployment region when a tenant has declared a residency requirement`; replacement `The deployer's backup tool writes its copies where the deployer declares in \`platform.backupCopies.region\`, and the artifact-store replication writes to the target the operator configures; Lenny checks both regions against the deployment region when a tenant has declared a residency requirement`.
   - "SR-3", current `` `tenant_write` ("SR-2") and `artifact_replication` and `backup` ("SR-5") ``; replacement `` `tenant_write` ("SR-2"), `artifact_replication` ("SR-5"), and `backup_copies` for the declared region of O26 ``.
   - "SR-4", current `the object-store buckets (artifact store, backups, legal-hold escrow, and evidence)`; replacement `the object-store buckets (artifact store, legal-hold escrow, and evidence), and the CloudNativePG archive endpoint when the chart renders one, against \`platform.backupCopies.region\``.
   - "SR-5", bullet **Backups.** and **Target region.**: the replacement of Part 4, item 3, with the sentence `The operator guide states the obligation` replaced by `The deployer declares the copies' region in \`platform.backupCopies.region\`; preflight refuses a region other than the deployment region while a tenant declares a residency requirement and \`platform.backupCopies.justification\` is empty, and the gateway records the acknowledgement in \`platform.cross_region_transfer_acknowledged\` and shows it in the posture of each residency tenant ([0142](../0142-security-oversight/change.md) SO-2).`
   - "Specification" table, the rows naming `backup` among the operations of `DataResidencyViolationAttempt` and **Backup pipeline residency.** items 1 to 5: the operation becomes `backup_copies`, and the items are replaced by the declared setting of O26.
   - The §25.11 row naming `lenny-ops` Helm values, **Backup Job NetworkPolicy**, **Job Pod Specification**, `BACKUP_REGION_UNRESOLVABLE`: those statements leave with 0195.S7, and the row keeps **ArtifactStore Backup**, **Runtime residency preflight**, **Cross-region replication audit**, the replication routes, and `ARTIFACT_REPLICATION_REGION_UNRESOLVABLE`.
   - "Non-specification changes", the `charts/lenny` bullet: `backups.regions` and `backups.shardRegions` leave with 0195.S7, and `platform.backupCopies.*` joins.
   - "Documentation", the configuration row: `backups.regions` and `backups.shardRegions` removed by 0195; `platform.backupCopies.*` added. The disaster-recovery row: the target region check and the acknowledgement apply to the declared backup copies and to artifact replication. The data-residency runbook row: "a backup or replication target in another region" becomes "a declared backup copy or a replication target in another region". The backup runbook row: `docs/runbooks/backup-failed.md` leaves with 0195.S7.
   - "Tests", the target check row: "The replication target check and the declared backup copy check under decision 5".
   Reason: O26 (a), "One region per deployment".

## Notes on the other changes' decisions

9. Settled 0136 D23 and 0118 D29 gain the amendment of Part 4, item 1, with the status ConfigMap of O30 named as the place of the quota agent's figures under O30 (a).

# Part 6: the edits of O25 (c)

"LR-6 proposed revision (O25 (c)): catch-up at startup" in `change.md`, revision 9, is the option the owner answered on 2026-12-02; O25 is recorded as decided after the model runs. The entries below apply only under O25 (c). Under O25 (a) or (b) none of them applies. Under the owner's direction of 2026-12-01, "Do not modify any other changes yet -just stage those edits in the new draft designs", they are staged here and applied to no other file. Each entry is an insertion: it names the file, the place by heading and the opening words of the paragraph or bullet it follows, and the text to insert. Where an entry depends on a sub-choice of O25 (c), it names the sub-choice and is written for the recommended option. Links inside the inserted text are relative to the change that receives it.

## Edits

1. **0186 Legal hold and escrow.** `change.md`, `### LH-5 The object lock on escrow objects`, after the bullet that begins `- The chart's MinIO bucket Job creates the escrow bucket`, insert:
   `- Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), each legal-hold set and clear, and each escrow release, writes a \`decision_outbox\` row in its transaction, and the entry names the escrow object keys the hold protects. The releaser deletes an escrow object only after the clear's journal entry is published. After a rewind, the catch-up re-registers the hold on each object key its entry names. The journal carries no object lock (0195 O25 (c), sub-choice B4 (iii)), and this change's clearable legal-hold lock on escrow objects is unchanged.`
   Reason: LR-6 (O25 (c)), sub-choices B1 (i) and B5 (i).

2. **0128 Forensics and evidence preservation.** `change.md`, `### FE-3: Platform-only holds and a security retention class`, after the paragraph that begins `A security hold is a separate object from the §12.8`, insert:
   `Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), setting and releasing a security hold, and opening and lifting a quarantine (FE-1), each write a \`decision_outbox\` row in their transaction, and a hold's entry names the object keys of its copies under \`security-hold/{tenant}/{case}/\`. After a rewind, the catch-up re-applies them in the order of their sequence numbers, re-registers the hold on each object key, and the sweep of unreferenced objects skips every key a journaled hold names.`
   Reason: LR-6 (O25 (c)), sub-choices B1 (i) and B8 (i).

3. **0143 Service account credentials.** `change.md`, `### SA-1 Principal-owned credentials`, after the bullet that begins `- **Rotation and revocation.** A write increments \`generation\``, insert:
   `- **After a rewind.** Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), the deletion of a service account, the lowering of its scope ceiling, and the rotation, revocation, or deletion of a credential each write a \`decision_outbox\` row in their transaction. The journal holds no secret, so the catch-up replays a rotation by disabling the credential, which its owner then writes again, and replays a deletion or revocation as written. Every token of a service account issued before the rewind is refused by \`tokens_not_before\`, so each account authenticates again.`
   Reason: LR-6 (O25 (c)), sub-choices B1 (i) and B9 (i).

4. **0124 Connector removal.** `change.md`, after the paragraph that begins `**Rotation.** The Token Service rotates a tenant's key every`, insert:
   `**Rotation after a rewind.** Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), each rotation of a tenant's key writes a \`decision_outbox\` row that names the rotated-away \`kid\` and no key material. When a rewind loses the rotation, the catch-up generates a new key for the tenant and publishes the tenant key set and the deployment key set without the rotated-away \`kid\`. A relying party that cached the key set honors that \`kid\` until its cache period ends, and the documentation states this.`
   Reason: LR-6 (O25 (c)), sub-choice B1 (i).

5. **0150 Tenant security settings.** Part 4, item 4, replacement for **TSS-5 Deadlines and retention**, paragraph **Backups.**: under O25 (c), read `` and always runs the erasure reconciler after a restore `` as `` and re-applies every journaled erasure after a rewind (the catch-up of [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) LR-6 under O25 (c)) ``, and `` or to rely on the reconciler, which replays every erasure on restore `` as `` or to rely on the catch-up, which replays every journaled erasure `` . The settings-table sentence that names `backups.erasureReconciler.enabled` is removed as Part 5, item 6, states.
   Reason: LR-6 (O25 (c)); `backups.erasureReconciler.enabled` leaves under (c) as under (a).

6. **0176 Erasure waits for the terminal pipeline.** `change.md`, `## High-level design`, after the paragraph that begins `The pod accounting does not change.`, insert:
   `Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), the catch-up after a rewind replays erasures in an offline mode that runs no drain and no pipeline wait, because the catch-up first ends every session that was not terminal in the restored database with the reason \`restore_interrupted\`, and no gateway route serves until it finishes.`
   Reason: LR-6 (O25 (c)), catch-up step 6.

7. **0170 Budgets.** `change.md`, `### BG-9 Counters, failure, and precision`, after the bullet that begins `- **User erasure (decisions 87 to 93).**`, insert:
   `- **A rewind.** Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), the catch-up after a rewind rebuilds each counter as **A Redis loss.** states, from the larger of its Redis value and the restored checkpoint, so consumption after the restore point is kept, and it rebuilds them after the replay of each journaled user erasure, whose \`QuotaStore\` step deletes the user's partitions under the fence above. A session budget of a session that the catch-up ended with \`restore_interrupted\` is settled as for any ended session.`
   Reason: LR-6 (O25 (c)), sub-choice B10 (i).

8. **0138 REST-only client API.** `change.md`, **R6. Webhook subscriptions [design].**, after the bullet that begins `- Lifetime: a subscription ends at its \`expiresAt\``, insert:
   `- After a rewind: under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), a \`DELETE\` of a subscription writes a \`decision_outbox\` row in its transaction, and the catch-up deletes the subscription again when a rewind brought it back. The delivery engine waits for the catch-up, as every writer does, and delivers nothing for a session that the catch-up ended.`
   Reason: LR-6 (O25 (c)), sub-choice B1 (i).

9. **0127 Egress and git.** `change.md`, after the paragraph that begins `**Erasure and holds.** \`egress.*\`, \`git.operation\`, and \`credential.mint\``, insert:
   `Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), a legal hold on a session names the evidence batches of the escrow operation of \`EvidenceStore\` among the object keys its journal entry carries, so the catch-up re-registers it after a rewind. The \`lenny-egress-probe\` CronJob holds the read-only journal credential and waits for a catch-up as every writer does. A token minted per session after the restore point has its durable pending-revocation record ([\`0151-user-credential-delivery\`](../0151-user-credential-delivery/change.md) UC-2) only in the rewound database; whether that record is journaled is part of the enumeration of 0195 O25 (c) sub-choice B1.`
   Reason: LR-6 (O25 (c)), sub-choices B1 and B8.

## Records

10. **0187 Tenant deletion completeness.** `change.md`, `### TD-2 Tenant state on token issuance, user creation, and request-driven writes`, after the bullet that begins `- **Read in the write's transaction.**`, insert:
   `- **After a rewind.** Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), each phase transition of a tenant deletion and each suspension writes a \`decision_outbox\` row in the transaction that writes the state, so a restore to a time before it re-applies the state, and the catch-up restarts an unfinished phase as a job keyed by the entry's identifier.`
   Reason: LR-6 (O25 (c)), sub-choice B1 (i).
11. **0149 Tenant scoping and identity.** `change.md`, `#### Who can do what`, after the table that follows the heading, insert:
   `Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), removing a platform-managed role row and lowering a role each write a \`decision_outbox\` row in their transaction, so a restore to a time before them re-applies the narrower role. Raising a role is not journaled.`
   Reason: LR-6 (O25 (c)), sub-choice B1 (i).

12. **Validation owed.** Under O25 (c), the runs of `auditchain`, `tokens`, `tokenconcurrency`, `erasuretombstones`, and the new `restorecatchup` that "Validation owed" in `steps.md` lists are owed before O25 is recorded as decided, and each model's README gains the source rows of revision 6.

# Part 7: the edits of the owner's answers of 2026-12-02

These entries stage the edits that decisions 25 to 29 and the answer to O29 need in other changes. Under the owner's instruction of 2026-12-02, "don't make edits to changes other than 0195 yet. Just stage them in 0195 itself", they are applied to no other file. The new change [0197](../../0197-deployer-operations-guide/change.md) is created, which the owner allowed the same day. Each entry names the file, the place by heading and quoted text, and the edit.

1. **0138 REST-only client API.** `change.md`, the paragraph that begins `**Eligibility and capability tags [design].**`, after its sentence that ends `from which a registration's \`scopesSupported\` is checked.`, insert:
   `Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) LR-11 (O29), every authenticated client operation carries \`x-lenny-scope\`, whether or not it is eligible, and the gateway's scope check covers the client routes; eligibility stays the separate tag \`x-lenny-adapter-eligible\`.`
   Reason: O29 as answered on 2026-12-02. The scope values of the operations R1 to R19 add follow the client scope catalogue that 0195.S1 writes.
2. **0149 Tenant scoping and identity.** `change.md`, the table row that begins `| Platform-managed role row | A user's role, which overrides the token's roles. |`, replace that cell's text with:
   `A user's role, which overrides the token's roles, and an optional \`scopeCeiling\` that bounds every token the user presents ([\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) LR-11).`
   Reason: O29 as answered on 2026-12-02; the ceiling is a field of the row this change defines.
3. **0194 Single-region deployments.** Under decision 26, SR-5's artifact-replication half leaves with 0195.S7. In the 0194 entries of Part 4 and Part 5, every replacement text that keeps the artifact replication ("the artifact replication half stands", "the step keeps the artifact replication", "and the artifact-store replication target", "the artifact-store replication writes to the target the operator configures", "the posture reports the artifact replication acknowledgement alone", and the row that keeps **ArtifactStore Backup**, **Runtime residency preflight**, and **Cross-region replication audit**) reads instead that the deployer's artifact-store replicas are copies declared under `platform.backupCopies.region` (0195 decision 25), that SR-5 holds no runtime residency preflight and no replication audit events, and that 0194.S4 keeps no artifact replication. Reason: decisions 25 and 26.
4. **The v1 program.** `changes/programs/v1.md`, `members`: add `0197-deployer-operations-guide` beside 0195 when the records step that applies "Edits to other changes" adds 0195. Reason: decision 27.


# Part 8: the edits of decision 30

These entries stage the edits that decision 30 (O32, 2026-12-06), which removes remediation locks from Lenny, needs in other records, and correct the staged edits of earlier parts that describe the locks as moving to one Postgres table. Under the owner's instruction of 2026-12-02, "don't make edits to changes other than 0195 yet. Just stage them in 0195 itself", they are applied to no other file. Where an entry below corrects an entry of an earlier part, the records step applies the corrected text in place of the earlier one. Links inside replacement text are relative to the change that receives them.

1. **0197 Deployer operations guide, coordination of agents.** `change.md`, `### OG-1 The jobs a deployer owns`, after the table that follows `**Inventory.**` and before `### OG-2 The bundled alert for Jobs`, insert:
   `**Coordination between agents.** Lenny keeps no remediation lock ([\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/decisions.md) decision 30), so the deployer's agents coordinate among themselves, and \`agent-operability.md\` states how. Work that spans several calls, such as draining a pool and then changing its settings, is held with the agents' own orchestrator or with a Kubernetes Lease in a namespace the deployer gives the agents, whose holder and renewal the agents agree on, or with the deployer's ticketing system. Each update carries \`If-Match\` with the ETag the agent read, so the gateway refuses a write made from a stale read with \`412 ETAG_MISMATCH\`, and the agent reads the resource again and decides anew. Each mutating call carries an \`Idempotency-Key\`, so a retry after a timeout does not apply the change twice (§11.5). The operational event stream and the audit log show which principal changed what, so an agent can see another agent's change before it acts. The action routes that are not updates, such as drain, revoke, and re-enable, take no \`If-Match\`, so the agents' own coordination is what keeps two of them from running one at the same time.`
   Reason: decision 30; the owner asked that the operations guide say how agents outside Lenny coordinate.
2. **0197 Deployer operations guide, the agents row.** `change.md`, the OG-1 inventory row that begins `| External DevOps agents |`.
   - Current (third cell): `The admin API, the event stream, the runbooks, the locks, and an optional scope ceiling on any account (0195 O29)`
   - Replacement: `The admin API, the event stream, the runbooks, \`If-Match\` on the admin update routes, and an optional scope ceiling on any account (0195 O29); no remediation lock (0195 decision 30)`
   - Current (in the fourth cell): `(the \`agents/\` template's allowlist: health, diagnostics, runbooks read, events read, locks, and pools)`
   - Replacement: `(the \`agents/\` template's allowlist: health, diagnostics, runbooks read, events read, and pools)`
   - Reason: decision 30; the `locks` scope domain leaves with the locks.
3. **0183 lenny-ops idempotency, no edit.** `change.md`, `### OI-4 Responses that are not stored`, bullet `- **A \`401\`, and a refusal that can clear.**`, names "a remediation lock held (`409`)" among the `lenny-ops` codes whose condition can clear. 0183 is cancelled whole (Part 2), and a cancelled change keeps its text as the record, so the bullet stays. LR-11 of 0195 no longer carries that code into the gateway's list, because the lock routes leave (decision 30), and `UPGRADE_NOT_IN_PROGRESS` leaves with the upgrade routes (decision 5).
4. **Correction of Part 1, 0142 edits 9 and 22.** In both replacement texts, `(LR-1 to LR-4)` becomes `(LR-1 to LR-3)`, and the reason of edit 9 becomes `LR-1 to LR-3, LR-11.` The remediation-lock routes leave rather than move (decision 30), so the operability routes the gateway gains are those of LR-1 to LR-3.
5. **Correction of Part 1, `changes/programs/v1.md` edits 1 to 3.**
   - Edit 1, reason: `LR-4 cancels 0184 (it moves to \`archive/\` as \`Cancelled\`), because decision 30 removes remediation locks from Lenny; 0195 joins under decision 10.` The rest of the reason stands.
   - Edit 2, replacement: `| Withdrawn on <date>: [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) removes remediation locks from Lenny (LR-4, decision 30) and cancels 0184, so the mechanism this entry checks no longer exists. The model under \`tests/formal/lockrecovery/\` stays as a record and is not run. |`
   - Edit 2, reason: `LR-4, decision 30. The row keeps its number, as decisions do.`
   - Edit 3, text: `- <date>: [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) joins the program and 0184 leaves it as \`Cancelled\`, under the owner's answer to review 3 ("Reviews before sequencing", item 3) and decision 30 of 0195, which removes remediation locks from Lenny; FV-4 is withdrawn, and the model of \`tests/formal/lockrecovery/\` stays as a record.`
6. **Correction of Part 3, correction 11 (the working-practices edit).** The replacement stands, because it describes the lock tiers of the retired `lenny-ops` service. The reason becomes `O13 (a), LR-4, decision 30.`
7. **Part 2, 0184.** The issues that 0184 lists close as Part 2 states, with two changes under decision 30: LOPSSVC-I6 closes as obsolete in 0195.S4 rather than by one set of TTL bounds, and the finding P4, which "Issues to file" in `change.md` proposed, is not filed.
8. **Part 6 and Part 7.** No entry of Part 6 or Part 7 names a remediation lock; neither needs a correction.


# Part 9: the edits of the answers of 2026-12-06 to 2026-12-11

These entries stage the edits that the owner's answers to sub-choices B18 to B46 of O25 and C1 to C5 of O29, and to BE-1 of the M3 readiness decision page, need in other changes. Under the owner's instruction of 2026-12-02, "don't make edits to changes other than 0195 yet. Just stage them in 0195 itself", they are applied to no other file. Where an entry corrects an entry of an earlier part, the records step applies the corrected text in place of the earlier one. Links inside the inserted text are relative to the change that receives it.

BE-1 (b) adopts candidate B of the erasure redesign, tombstones with a write filter and one cleanup pass, for the quota and budget data of 0170 and the erasure of 0176. BE-2 to BE-15 of the decision page stay open, and the rewrite of 0170 and 0176 for candidate B waits on them and is outside this change. The entries below state only what the catch-up of O25 (c) needs from those changes under (b).

1. **Correction of Part 6, entry 7 (0170 Budgets).** `change.md`, `### BG-9 Counters, failure, and precision`, after the bullet that begins `- **User erasure (decisions 87 to 93).**`, insert in place of the text of Part 6, entry 7:
   `- **A rewind.** Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), the catch-up after a rewind rebuilds each counter as **A Redis loss.** states, through a Redis script that sets the counter to the larger of its current value and the value it carries in one step, so consumption after the restore point is kept and a charge that lands between the read and the write is not lost. Each write of the rebuild is a writer of the budget data under the erasure design of BE-1 (b): it carries a deadline and passes the tombstone filter. The catch-up replays each journaled user erasure, which records its tombstone and runs its cleanup pass before its receipt, so a counter that the rebuild wrote for the erased user before the tombstone existed is deleted. A session budget of a session that the catch-up ended with \`restore_interrupted\` is settled as for any ended session. 0195 "Limits of the catch-up" states what the rebuild undoes and loses.`
   Reason: 0195 sub-choices B10 (i), B33 and B34 (withdrawn under BE-1 (b)), B36 (i), and B37 (i). Part 6's text names "the fence above", BGR-15 to BGR-18, which candidate B replaces, so the records step applies this entry with the rewrite of BG-9 for candidate B, or with a note that it reads against candidate B until that rewrite lands.
2. **0170 Budgets, the returning user's spend.** `change.md` has no section named "Cost", which sub-choice B35 named; the limit goes to `## Limits, and alternatives rejected`, list **Limits [design]:**, as a new last item:
   `- After a rewind under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c) that loses a user erasure, the replayed erasure deletes the user's counters, including the spend the user recorded after returning, after the erasure and after the restore point, whose Postgres records the rewind also lost; the user's per-user limits then count from zero for that period (0195 sub-choice B35).`
   Reason: 0195 sub-choice B35 (i); 0170's verification states that no counter of the user remains after an erasure.
3. **Correction of Part 6, entry 6 (0176 Erasure waits for the terminal pipeline).** `change.md`, `## High-level design`, after the paragraph that begins `The pod accounting does not change.`, insert in place of the text of Part 6, entry 6:
   `Under [\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) O25 (c), the catch-up after a rewind replays erasures in an offline mode that runs no drain and no pipeline wait, because the catch-up first ends every session that was not terminal in the restored database with the reason \`restore_interrupted\`, and no gateway route serves until it finishes. Under the erasure design of BE-1 (b), a replayed erasure still records its tombstone and runs its cleanup pass before its receipt, and the catch-up waits for that pass before it finishes.`
   Reason: 0195 catch-up steps 6 and 8, and BE-1 (b).
4. **Correction of Part 7, entry 2 (0149 Tenant scoping and identity).** `change.md`, the table row that begins `| Platform-managed role row | A user's role, which overrides the token's roles. |`, replace that cell's text with the following in place of the text of Part 7, entry 2:
   `A user's role, which overrides the token's roles, or no role, in which case the token's roles stay in force; and an optional \`scopeCeiling\` that bounds every token the user presents, so a row only subtracts ([\`0195-retire-lenny-ops\`](../0195-retire-lenny-ops/change.md) LR-11).`
   Reason: 0195 sub-choice C3 (i); the row's role becomes optional, and the role route keeps refusing `platform-admin`. The deletion rule of sub-choice C2 is stated in 0195 LR-11, which the row's link reaches.
5. **No other edit.** The answers change no entry of Parts 1 to 8 other than those above. The entries of Part 6 for 0143, 0124, 0186, 0128, 0138, 0127, 0187, and 0149 name journaled writes, which sub-choice B19's replay of every missing entry and sub-choice B45's late entries do not change.
