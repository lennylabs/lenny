---
id: ERASE-I37
status: open
kind: build-gap
severity: low
requirements: []
---

# The generic session sweep misses a soft-deleted object that has no catalog row

## Specification

[§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) (Compliance Interfaces), **`DeleteByUser` dependency-ordered deletion sequence**, step 7: the `ArtifactStore` deletes the objects of every session the user owns.

## Evidence

- `pkg/blobstore/cataloging/sessionsweep.go`: `sweepSession`, which serves the S3, GCS, and Azure Blob stores after ERASE-I36, finds a session's live objects with `ListByPrefix`, which leaves out soft-deleted (tombstoned) objects, and finds the soft-deleted ones through the session's `artifact_store` catalog rows.
- A soft-deleted object normally has a catalog row: the decorator's `SoftDelete` moves the row to `soft_deleted` with the bucket tombstone, and the catalog-driven hard prune deletes the object before the row. An object that was written without a row, such as one written before the catalog was wired, and was then tombstoned on the inner store directly, has neither a live listing entry nor a row.
- `pkg/blobstore/miniostore/miniostore.go`: the MinIO sweep lists raw keys, tombstoned ones included, so the MinIO backend does not have this gap.

## Gap

On the S3, GCS, and Azure Blob backends, such an object stays in the bucket after the user's erasure completes, until the out-of-band `HardPrune` ghost sweep removes it after `gc.tombstoneRetentionSeconds`.

## Suggested resolution

Give `blobstore.PrefixLister` (or a sibling interface every backend implements) a listing that includes tombstoned objects, and have the sweep use it, so the sweep no longer depends on the catalog to find soft-deleted objects.
