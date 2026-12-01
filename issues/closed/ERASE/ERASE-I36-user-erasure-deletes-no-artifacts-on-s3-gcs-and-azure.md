---
id: ERASE-I36
status: closed
kind: build-gap
severity: high
requirements: []
closed: fixed
closed-by: fix/artifact-erasure-cloud-stores
legacy: F-12.8.49
---

# User erasure deletes no artifacts on the s3, gcs, and azureblob backends

## Specification

[§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) (Compliance Interfaces), **`DeleteByUser` dependency-ordered deletion sequence**, step 7: "`ArtifactStore` — delete workspace snapshots, checkpoints, uploaded files, session transcripts, and eviction context objects from MinIO for all sessions owned by the user." The **Storage backends in erasure scope:** table lists the `ArtifactStore` row. [§12.5](../../spec/12_storage-architecture.md#125-artifact-store) (Artifact Store) states that the S3, GCS, and Azure Blob backends share the `ArtifactStore` interface and its key layout `/{tenant_id}/{object_type}/{session_id}/{filename}`.

## Evidence

- `pkg/blobstore/cataloging/cataloging.go` (before the fix): `Store.DeleteBySession` returned `(0, nil)` when the wrapped store does not implement `DeleteBySession`.
- The in-memory, filesystem, and MinIO stores implement `DeleteBySession` (`pkg/blobstore/blobstore.go`, `pkg/blobstore/fsstore.go`, `pkg/blobstore/miniostore/miniostore.go`). The S3, GCS, and Azure Blob stores (`pkg/blobstore/s3`, `pkg/blobstore/gcs`, `pkg/blobstore/azureblob`) do not.
- `cmd/lenny-gateway/adminrouter.go`: `buildSessionScopedErasers` wires the decorator's `DeleteBySession` as the `artifacts` session eraser, which the erasure orchestrator calls once per session of the erased user.
- BUILD-GAPS F-12.8.49, filed by proposal 0095 on 2026-10-23. Tenant deletion is unaffected, because its `artifacts` entry is the tenant prefix delete.

## Gap

On the s3, gcs, and azureblob backends, user erasure completes and its receipt counts zero artifacts while the user's objects remain in the bucket.

## Suggested resolution

Implement the per-session delete once, over the methods every production backend already has (`ListByPrefix`, `HardDeleteObject`, and `StatIncludingTombstones`, which `blobstore.CheckpointStore` requires), keeping the legal-hold refusal of the MinIO sweep, and make a backend that cannot sweep fail the erasure instead of returning `(0, nil)`.

## Resolution

Branch `fix/artifact-erasure-cloud-stores`. `cataloging.Store.DeleteBySession` uses the inner store's own `DeleteBySession` when it has one (memory, filesystem, and MinIO), and otherwise the generic sweep in `pkg/blobstore/cataloging/sessionsweep.go`, which needs only `ListByPrefix`, `HardDeleteObject`, and `StatIncludingTombstones`. The sweep refuses the whole session with `ErrSessionLegalHold` when any of its catalog rows carries a legal hold, deletes the live objects under each object type's session prefix (`blobstore.SessionObjectTypes`, which the MinIO sweep now shares) whatever their TTL, and deletes the soft-deleted objects its catalog rows name. A catalog row that does not parse or names another session, and any listing, stat, or delete error, fails the call. An inner store with neither surface fails with `ErrSessionSweepUnsupported`. Unit tests in `pkg/blobstore/cataloging/sessionsweep_test.go` and the component test `TestArtifactSessionSweepOnBackendsWithoutOwnDeleter` (S3 over MinIO and GCS over fake-gcs-server, with the Postgres catalog) cover it. A soft-deleted object with no catalog row is left for the ghost sweep and is filed as ERASE-I37.
