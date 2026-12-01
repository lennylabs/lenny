---
id: RESID-I1
status: closed
kind: build-gap
severity: medium
requirements: []
closed: obsolete
closed-by: 0194
legacy: F-12.8.47
---

# The session, tenant, and user stores are not routed by region

## Specification

§12.8 Compliance Interfaces, **Data residency.** item 2: "The `StorageRouter` interface accepts `dataResidencyRegion` as a parameter and directs writes (Postgres, MinIO, Redis) to the region-local backend." **Lifecycle fence and drain** names a `StorageRouter` that places a residency tenant's rows on a region-local instance.

## Evidence

- `cmd/lenny-gateway/stores.go` builds the session, tenant, and user stores over one Postgres pool, as `BUILD-GAPS.md` F-12.8.47 records.

## Gap

A residency tenant's session, tenant, and user rows are written to the deployment's one Postgres rather than to a region-local endpoint.

## Suggested resolution

None. The owner decided on 2026-11-30 that a deployment runs in one region: "I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows." Change 0194 (single-region deployments) retires per-region storage routing, so the single pool is the design.
