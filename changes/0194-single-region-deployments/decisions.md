# Decisions: 0194 Single-region deployments

## Open decisions

The session's reply that the owner accepted on 2026-11-30 (decision 3) left these points for the owner.

**O1. Disaster-recovery copies in another region.**

§25.11 lets the operator point the backup bucket and the artifact-store replication target at another bucket, and its guidance recommends a copy in another region. Under decision 1 the deployment's own stores are in its region, and a copy elsewhere is the only path by which a tenant's data leaves it.

- (a) The copies stay operator-configured. When any tenant or environment declares a `dataResidencyRegion`, a backup bucket or replication target whose region differs from the deployment region is refused unless the operator sets `backups.acknowledgeCrossRegionTransfer` or `minio.artifactBackup.target.acknowledgeCrossRegionTransfer` to `true` with a justification. The acknowledgement is recorded in the audit event `platform.cross_region_transfer_acknowledged` at each start of `lenny-ops` and the gateway, and the posture of [0142](../0142-security-oversight/change.md) SO-2 reports it to each tenant with a residency requirement. Without a residency tenant no check applies.
- (b) A backup bucket or replication target in another region is refused whenever a tenant declares a residency requirement, with no acknowledgement.
- (c) No check. The operator documentation states that a copy in another region moves residency tenants' data out of the region.

**Recommendation: (a).** It keeps a second-region copy possible for operators whose agreements allow one, makes the choice explicit and visible to the affected tenants, and follows the rule that [0142](../0142-security-oversight/change.md) states for a tenant's SIEM destination in another region (`acknowledgeCrossRegionTransfer`). (b) removes regional disaster recovery for any deployment with a residency tenant, and (c) leaves the transfer unrecorded. It blocks 0194.S4.

**O2. Availability zones.**

- (a) §17 states that a deployment spreads its nodes, Postgres, Redis, and object store over the availability zones of its region, that a zone is not a region, and that `dataResidencyRegion` names a region and never a zone. No zone setting is added.
- (b) Option (a), and a tenant may also require a set of zones, which placement and the location checks enforce.

**Recommendation: (a).** Residency rules name countries and regions, and zone pinning would bring back per-tenant routing inside the deployment. It blocks 0194.S6.

**O3. Moving a tenant to another region.**

- (a) Out of scope. §12.8 states that moving a tenant to another region is an export from one deployment and an import into the deployment of that region, which the operator performs outside Lenny, and Lenny adds no tool for it.
- (b) Lenny adds a tenant export and import, such as `lenny-ctl tenant export` and `lenny-ctl tenant import`, that move a tenant's records, artifacts, and audit chain between deployments.

**Recommendation: (a)**, as the accepted reply stated. A tenant export with its audit chain and key custody is a design of its own, which the owner can ask for later. It blocks 0194.S6.

## Decisions

1. **One region per deployment (2026-11-30).** The owner's words in chat: "I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows. Let me know if this makes sense and if you disagree". `.claude/rules/design-principles.md` ("One region per deployment") states the principle.
2. **Where the edits go (2026-11-30).** The owner's words: "Single-region deployments: edits should go to the appropriate existing changes, if any. Any leftover should become a new change". This change holds the leftover. [0136](../0136-placement/decisions.md), [0128](../0128-forensics-evidence-preservation/decisions.md), [0150](../0150-tenant-security-settings/decisions.md), [0186](../0186-legal-hold-and-escrow/decisions.md), [0127](../0127-egress-and-git/decisions.md), [0142](../0142-security-oversight/decisions.md), [0147](../0147-tenant-derived-runtimes/decisions.md), and [0185](../0185-object-store-fixes/decisions.md) carry the parts their topics cover and record decision 1 as a decision of their own. [0121](../0121-billing-resource-attribution/change.md), [0131](../0131-incremental-checkpoint/change.md), [0141](../0141-runtime-routing/change.md), [0144](../0144-session-derive/change.md), [0148](../0148-tenant-outbound-connector/change.md), and [0149](../0149-tenant-scoping-identity/change.md) name a retired region mechanism only in passing; each follows it in a revision that cites decision 1 or 0136's D27.
3. **The accepted reply (2026-11-30).** The owner accepted the session's reply, which stated: a deployment has one region, set by a deployment-level configuration value; Lenny keeps no region routing; it refuses a tenant whose residency requirement names a different region; preflight confirms, where the provider's API can tell, that the object store, Postgres, and Redis are in the deployment's region; availability zones within the region stay supported; moving a tenant between regions is a cross-deployment export and import outside Lenny. O1 to O3 hold the points the reply left open.
4. **Settles 0136 O10, 0150 O19, 0128 O13, and 0128 O5 (2026-11-30).** Decision 1 settles each as its option (b): per-region storage routing is retired in favour of one deployment per region, and the legal-hold escrow is one store in the deployment's region, so no per-region escrow client is built. F-12.8.47, F-12.8.52, and F-12.8.62 are obsolete and are filed as closed issues `RESID-I1` to `RESID-I3`.
