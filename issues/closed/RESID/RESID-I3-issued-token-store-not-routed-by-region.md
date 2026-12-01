---
id: RESID-I3
status: closed
kind: build-gap
severity: medium
requirements: []
closed: obsolete
closed-by: 0194
legacy: F-12.8.62
---

# The issued-token revocation store is not routed by region

## Specification

§12.8 Compliance Interfaces, **Data residency.** item 2, which directs a residency tenant's Postgres writes to the region-local backend through the `StorageRouter`.

## Evidence

- The Token Service opens the issued-token store on its one pool (`cmd/lenny-token-service/stores.go`), and the gateway and `lenny-ops` open it on theirs, with no `StorageRouter` call, as `BUILD-GAPS.md` F-12.8.62 records.

## Gap

A residency tenant's issued-token rows are written to the deployment's one Postgres.

## Suggested resolution

None. The owner decided on 2026-11-30 that a deployment runs in one region ("I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows."). Change 0194 (single-region deployments) retires per-region storage routing.
