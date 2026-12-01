# Decisions: 0186 Legal hold and escrow

## Open decisions

Raised on 2026-11-30 when the change was created. Each entry states the question, the options, and a recommendation. The design text of `change.md` follows the recommendations.

- **O1. A hold set while the tenant is being deleted (F-12.8.50).** Phase 4 does not read the holds again, and no code takes the per-tenant lock that §12.8 sub-step 1 names.
  - (a) Phase 4 reads the holds again at its start and returns the job to Phase 3.5 when a hold is new, as F-12.8.50 suggests. A hold set between that read and an eraser's deletion is still lost, with no signal to the person who set it.
  - (b) Option (a) under the tenant hold lock, which the hold-set handlers take in shared mode and Phase 3.5 and the Phase 4 entry take in exclusive mode, and a hold set after Phase 4 has started is refused with `403 TENANT_NOT_ACTIVE` naming the phase. *Recommended*: it closes the window of (a), builds the lock that §12.8 already states, and tells the requester that the data may be gone instead of accepting a hold that cannot preserve it.
  - (c) Option (b), and a hold set after Phase 4 has started is accepted and escrows whatever of the resource remains. The hold then covers partial data, and the requester is not told what is missing.

- **O2. What the escrow of a held session contains (F-12.8.51).** Phase 3.5 escrows a held session's artifacts, and Phase 4 deletes its transcript and checkpoint rows. [IC-6](../0131-incremental-checkpoint/change.md#ic-6-retention-garbage-collection-erasure-and-legal-hold) of 0131 ("Legal-hold escrow.") already copies a held snapshot's packs and "records the item's row" under the checkpoint storage that 0131 introduces, which replaces today's `checkpoint_manifests`, `checkpoint_retention`, and `checkpoint_meta` rows.
  - (a) This change escrows the transcript and today's checkpoint rows, and 0131.S6 later replaces the checkpoint half with its pack escrow. The checkpoint half is built twice.
  - (b) This change escrows the transcript, and the checkpoint half of F-12.8.51 closes in 0131.S6, which gains `F-12.8.51 (part)` in its `closes` in the records merge that records this answer. Until 0131.S6 lands, §12.8 states that the override does not escrow checkpoint metadata. *Recommended*: the checkpoint half falls within IC-6's topic, and building it on today's tables would be rework.
  - (c) §12.8 states that the escrow covers object-store artifacts only, and the override's audit event lists the rows it does not keep. No transcript survives an override.

- **O3. Which escrow objects a clear releases (F-12.8.65).** An escrow record names its session and its artifact, and a session clear releases every record of the session.
  - (a) Each record lists its causes, a session hold, an artifact hold, or both; a clear removes its own cause; the object is released when no cause remains. *Recommended*: a clear releases exactly what its hold preserved, and an artifact held twice stays until both holds clear.
  - (b) One record per cause, sharing the escrow object, with the object deleted when its last record is released. It keeps one cause per row and adds a shared-object count.
  - (c) A session clear releases only records with no `ArtifactURI`, and an artifact's escrow is released only by its own clear. It mis-handles an artifact that is held only through its session.

- **O4. The lock primitive (F-12.8.63).** §12.8 names an object lock in `COMPLIANCE` mode, which no user can shorten before it expires, while the escrow must become deletable when its hold clears.
  - (a) A legal-hold lock on each escrow object of a lock-enabled bucket, set when the object is written and cleared by the releaser before it deletes the object, as F-12.8.63 suggests. *Recommended*: it lasts exactly as long as the hold, and each backend provides it in its own package.
  - (b) A retention period in a mode that a privileged principal can bypass, renewed while the hold lasts and bypassed at release. The renewal is a periodic job, and a missed renewal ends the protection.
  - (c) Keep the `COMPLIANCE` retention, so an escrow object stays until its retention period ends after the hold clears, and the escrow GC deletes it then. Released evidence outlives its hold by up to the period.

- **O5. A backend that cannot lock objects.** The escrow store is built from the same provider options as the artifact store, which include the in-memory and filesystem stores.
  - (a) The gateway refuses to start when an escrow bucket is configured on a backend that provides no lock, or on a bucket without locking enabled, and preflight checks the same. *Recommended*: the immutability that §12.8 states holds wherever escrow is configured, and a deployment without an escrow bucket already fails an override closed.
  - (b) The escrow is written without a lock on such a backend, with a warning alert. The deployment runs, and the escrow does not meet §12.8.

## Decisions

1. **One region per deployment (2026-11-30).** The owner's words in chat: "I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows." With the owner's instruction "Single-region deployments: edits should go to the appropriate existing changes, if any. Any leftover should become a new change", the one escrow store (LH-6) joins this change, whose topic is the legal hold and its escrow, and [`0194-single-region-deployments`](../0194-single-region-deployments/change.md) holds the rest. It settles [0128](../0128-forensics-evidence-preservation/decisions.md) O5's per-region part: no per-region escrow client is built.
