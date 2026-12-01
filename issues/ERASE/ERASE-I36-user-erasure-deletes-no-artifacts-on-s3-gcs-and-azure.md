---
id: ERASE-I36
status: open
kind: build-gap
severity: high
requirements: []
legacy: F-12.8.49
---

# User erasure deletes no artifacts on the s3, gcs, and azureblob backends

## Specification

[§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) (Compliance Interfaces), **`DeleteByUser` dependency-ordered deletion sequence**, step 7: "`ArtifactStore` — delete workspace snapshots, checkpoints, uploaded files, session transcripts, and eviction context objects from MinIO for all sessions owned by the user." The **Storage backends in erasure scope:** table lists the `ArtifactStore` row. [§12.5](../../spec/12_storage-architecture.md#125-artifact-store) (Artifact Store) states that the S3, GCS, and Azure Blob backends share the `ArtifactStore` interface and its key layout `/{tenant_id}/{object_type}/{session_id}/{filename}`.

## Evidence

- `pkg/blobstore/cataloging/cataloging.go`: `Store.DeleteBySession` returns `(0, nil)` when the wrapped store does not implement `DeleteBySession`.
- The in-memory, filesystem, and MinIO stores implement `DeleteBySession` (`pkg/blobstore/blobstore.go`, `pkg/blobstore/fsstore.go`, `pkg/blobstore/miniostore/miniostore.go`). The S3, GCS, and Azure Blob stores (`pkg/blobstore/s3`, `pkg/blobstore/gcs`, `pkg/blobstore/azureblob`) do not.
- `cmd/lenny-gateway/adminrouter.go`: `buildSessionScopedErasers` wires the decorator's `DeleteBySession` as the `artifacts` session eraser, which the erasure orchestrator calls once per session of the erased user.
- BUILD-GAPS F-12.8.49, filed by proposal 0095 on 2026-10-23. Tenant deletion is unaffected, because its `artifacts` entry is the tenant prefix delete.

## Gap

On the s3, gcs, and azureblob backends, user erasure completes and its receipt counts zero artifacts while the user's objects remain in the bucket.

## Suggested resolution

Implement the per-session delete once, over the methods every production backend already has (`ListByPrefix`, `HardDeleteObject`, and `StatIncludingTombstones`, which `blobstore.CheckpointStore` requires), keeping the legal-hold refusal of the MinIO sweep, and make a backend that cannot sweep fail the erasure instead of returning `(0, nil)`.
