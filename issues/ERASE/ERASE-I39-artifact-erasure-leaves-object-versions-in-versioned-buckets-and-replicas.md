---
id: ERASE-I39
status: open
kind: build-gap
severity: high
requirements: []
---

# An artifact erasure leaves earlier object versions in a versioned bucket and in its replica

## Specification

§12.8 erases a user's or a tenant's artifacts from the artifact store (the erasure scope table and §12.8 step 7), and §25.11 **ArtifactStore Backup** requires source-bucket versioning (`minio.artifactBackup.versioning: true`, "so that delete markers replicate without destroying prior versions").

## Evidence

- `pkg/blobstore` issues no version-aware delete: no call passes a version identifier or lists object versions. On a versioned bucket, a delete adds a delete marker and keeps every earlier version.
- Amazon S3 does not replicate the deletion of a specific object version, and replicates delete markers only when the rule enables it (<https://docs.aws.amazon.com/AmazonS3/latest/userguide/replication-what-is-isnot-replicated.html>, checked 2026-12-02).
- Under 0195 decision 26 the deployer replicates the artifact store with the provider's tools, which need source versioning.
- Found on 2026-12-02 while preparing 0195 O27.

## Gap

After an erasure, the erased artifacts stay readable as noncurrent versions in the source bucket and in a replica until a lifecycle rule expires them, if one exists.

## Suggested resolution

Either the blob store deletes every version of an erased object (listing versions and deleting each), or the deployer guide of change 0197 requires a lifecycle rule that expires noncurrent versions within the shortest tenant erasure deadline on the bucket and its replica, which 0197 OG-1 and its `objectstore/` template state today. The owner chooses at the ERASE area's triage.
