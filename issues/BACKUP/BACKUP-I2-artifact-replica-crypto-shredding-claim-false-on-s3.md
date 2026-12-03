---
id: BACKUP-I2
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0195.S7
---

# §25.11 claims that destroying a tenant's key makes its replicated artifacts unrecoverable, which S3 replication does not hold

## Specification

§25.11 **ArtifactStore Backup**, paragraph **ArtifactStore backups and tenant crypto-shredding.**: "`DeleteByTenant` destroys the tenant's KMS key, rendering every tenant artifact in both the primary bucket **and the replication target** cryptographically unrecoverable."

## Evidence

- Amazon S3 replicates an SSE-KMS object only when the replication rule opts in, and encrypts the replica with the destination key named by `ReplicaKmsKeyID` (<https://docs.aws.amazon.com/AmazonS3/latest/userguide/replication-config-for-kms-objects.html>, checked 2026-12-02). Destroying the tenant's source key leaves the replica readable with the destination key.
- MinIO replicates SSE-KMS objects only to a target that holds keys of the same names (<https://docs.min.io/community/minio-object-store/administration/bucket-replication/bucket-replication-requirements.html>, checked 2026-12-02); the replica stays readable unless the target's key is destroyed too.
- `pkg/blobstore/replication/driver.go`: `NewMinIODriver` is the only driver; Lenny configures no replication on S3, Google Cloud Storage, or Azure.
- `minio.artifactBackup.target.kmsKeyId` names one destination key for every tenant.
- Found on 2026-12-02 while preparing 0195 O27; 0195 decision 26 removes the section.

## Gap

The specification promises an erasure property for artifact replicas that replication with a destination key does not provide.

## Suggested resolution

0195.S7 removes §25.11 **ArtifactStore Backup** under 0195 decision 26. The deployer's obligations for erasure in a replica are stated by change 0197 OG-1, and ERASE-I39 records the residual.
