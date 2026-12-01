# Decisions: 0194 Single-region deployments

## Open decisions

None. The owner settled O1 to O3 on 2026-11-30 (decisions 5 to 7), and they sit in "Settled open decisions O1 to O3".

## Decisions

1. **One region per deployment (2026-11-30).** The owner's words in chat: "I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows. Let me know if this makes sense and if you disagree". `.claude/rules/design-principles.md` ("One region per deployment") states the principle.
2. **Where the edits go (2026-11-30).** The owner's words: "Single-region deployments: edits should go to the appropriate existing changes, if any. Any leftover should become a new change". This change holds the leftover. [0136](../0136-placement/decisions.md), [0128](../0128-forensics-evidence-preservation/decisions.md), [0150](../0150-tenant-security-settings/decisions.md), [0186](../0186-legal-hold-and-escrow/decisions.md), [0127](../0127-egress-and-git/decisions.md), [0142](../0142-security-oversight/decisions.md), [0147](../0147-tenant-derived-runtimes/decisions.md), and [0185](../0185-object-store-fixes/decisions.md) carry the parts their topics cover and record decision 1 as a decision of their own. [0121](../0121-billing-resource-attribution/change.md), [0131](../0131-incremental-checkpoint/change.md), [0141](../0141-runtime-routing/change.md), [0144](../0144-session-derive/change.md), [0148](../0148-tenant-outbound-connector/change.md), and [0149](../0149-tenant-scoping-identity/change.md) name a retired region mechanism only in passing; each follows it in a revision that cites decision 1 or 0136's D27.
3. **The accepted reply (2026-11-30).** The owner accepted the session's reply, which stated: a deployment has one region, set by a deployment-level configuration value; Lenny keeps no region routing; it refuses a tenant whose residency requirement names a different region; preflight confirms, where the provider's API can tell, that the object store, Postgres, and Redis are in the deployment's region; availability zones within the region stay supported; moving a tenant between regions is a cross-deployment export and import outside Lenny. O1 to O3 hold the points the reply left open.
4. **Settles 0136 O10, 0150 O19, 0128 O13, and 0128 O5 (2026-11-30).** Decision 1 settles each as its option (b): per-region storage routing is retired in favour of one deployment per region, and the legal-hold escrow is one store in the deployment's region, so no per-region escrow client is built. F-12.8.47, F-12.8.52, and F-12.8.62 are obsolete and are filed as closed issues `RESID-I1` to `RESID-I3`.
5. **Disaster-recovery copies in another region (O1, 2026-11-30).** "0194 O1: (a)". The copies stay operator-configured. When any tenant or environment declares a `dataResidencyRegion`, a backup bucket or replication target whose region differs from the deployment region is refused unless the operator sets `backups.acknowledgeCrossRegionTransfer` or `minio.artifactBackup.target.acknowledgeCrossRegionTransfer` to `true` with a justification, which is recorded in `platform.cross_region_transfer_acknowledged` at each start of `lenny-ops` and the gateway and shown in the posture of [0142](../0142-security-oversight/change.md) SO-2. SR-5 states it.
6. **Availability zones (O2, 2026-11-30).** Option (c), written from the owner's words: "should we be so prescriptive? I can see how some deployers may choose a separate deployment per zone to reduce cross AZ traffic (which costs money), or maybe keep k8s to one AZ but replicate Postgres and Redis across AZs, etc.. I wouldn't bring back per-tenant routing inside a deployment, but we shouldn't say a deployment always spans all AZs in a region". The specification prescribes no zone topology, and states only that a zone is not a region, that `dataResidencyRegion` names a region and never a zone, and that Lenny adds no per-tenant zone routing or zone setting. SR-6 states it, and `.claude/rules/design-principles.md` ("One region per deployment") carries it.
7. **Moving a tenant to another region (O3, 2026-11-30).** "0194 O3: ok", option (a): out of scope. §12.8 states that a move is an export from one deployment and an import into another, which the operator performs outside Lenny. SR-6 states it.

### Settled open decisions O1 to O3

The owner answered O1 to O3 in chat on 2026-11-30. Each entry keeps its options and its recommendation as a record and states the answer.

**O1. Disaster-recovery copies in another region. Settled 2026-11-30: (a) (decision 5).**

§25.11 lets the operator point the backup bucket and the artifact-store replication target at another bucket, and its guidance recommends a copy in another region. Under decision 1 the deployment's own stores are in its region, and a copy elsewhere is the only path by which a tenant's data leaves it.

- (a) The copies stay operator-configured. When any tenant or environment declares a `dataResidencyRegion`, a backup bucket or replication target whose region differs from the deployment region is refused unless the operator sets `backups.acknowledgeCrossRegionTransfer` or `minio.artifactBackup.target.acknowledgeCrossRegionTransfer` to `true` with a justification. The acknowledgement is recorded in the audit event `platform.cross_region_transfer_acknowledged` at each start of `lenny-ops` and the gateway, and the posture of [0142](../0142-security-oversight/change.md) SO-2 reports it to each tenant with a residency requirement. Without a residency tenant no check applies.
- (b) A backup bucket or replication target in another region is refused whenever a tenant declares a residency requirement, with no acknowledgement.
- (c) No check. The operator documentation states that a copy in another region moves residency tenants' data out of the region.

**Recommendation: (a).** It keeps a second-region copy possible for operators whose agreements allow one, makes the choice explicit and visible to the affected tenants, and follows the rule that [0142](../0142-security-oversight/change.md) states for a tenant's SIEM destination in another region (`acknowledgeCrossRegionTransfer`). (b) removes regional disaster recovery for any deployment with a residency tenant, and (c) leaves the transfer unrecorded. It blocks 0194.S4.

**Settled 2026-11-30: (a)** (decision 5), in the owner's words "0194 O1: (a)", as written. The options not taken were (b), a refusal with no acknowledgement, and (c), no check.

**O2. Availability zones. Settled 2026-11-30: (c) (decision 6).**

- (a) §17 states that a deployment spreads its nodes, Postgres, Redis, and object store over the availability zones of its region, that a zone is not a region, and that `dataResidencyRegion` names a region and never a zone. No zone setting is added.
- (b) Option (a), and a tenant may also require a set of zones, which placement and the location checks enforce.
- (c) The specification prescribes no zone topology. A deployment runs in one zone or in several, and the deployer chooses how its nodes, Postgres, Redis, and object store use the region's zones, for example one deployment per zone to reduce cross-zone traffic, or Kubernetes in one zone with Postgres and Redis replicated across zones. The specification states only that a zone is not a region, that `dataResidencyRegion` names a region and never a zone, and that Lenny adds no per-tenant zone routing or zone setting. The documentation describes zone layouts as deployer choices with their trade-offs, the cost of cross-zone traffic and the availability left after a zone failure. Option (c) was written from the owner's answer.

**Recommendation: (a).** Residency rules name countries and regions, and zone pinning would bring back per-tenant routing inside the deployment. It blocks 0194.S6.

**Settled 2026-11-30: (c)** (decision 6), in the owner's words: "0194 O2: should we be so prescriptive? I can see how some deployers may choose a separate deployment per zone to reduce cross AZ traffic (which costs money), or maybe keep k8s to one AZ but replicate Postgres and Redis across AZs, etc.. I wouldn't bring back per-tenant routing inside a deployment, but we shouldn't say a deployment always spans all AZs in a region". The answer keeps out the per-tenant zone requirement of (b) and the statement of (a) that a deployment spreads over the zones of its region. The options not taken were (a) and (b).

**O3. Moving a tenant to another region. Settled 2026-11-30: (a) (decision 7).**

- (a) Out of scope. §12.8 states that moving a tenant to another region is an export from one deployment and an import into the deployment of that region, which the operator performs outside Lenny, and Lenny adds no tool for it.
- (b) Lenny adds a tenant export and import, such as `lenny-ctl tenant export` and `lenny-ctl tenant import`, that move a tenant's records, artifacts, and audit chain between deployments.

**Recommendation: (a)**, as the accepted reply stated. A tenant export with its audit chain and key custody is a design of its own, which the owner can ask for later. It blocks 0194.S6.

**Settled 2026-11-30: (a)** (decision 7), in the owner's words "0194 O3: ok": out of scope. The option not taken was (b), a tenant export and import in Lenny.
