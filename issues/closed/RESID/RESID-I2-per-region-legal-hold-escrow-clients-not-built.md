---
id: RESID-I2
status: closed
kind: build-gap
severity: medium
requirements: []
closed: obsolete
closed-by: 0194
legacy: F-12.8.52
---

# Per-region legal-hold escrow clients are not built

## Specification

§12.8 Compliance Interfaces, the tenant-scope override sub-step 2: the controller "consults the per-region escrow configuration map `storage.regions.<region>.legalHoldEscrow.{endpoint, bucket, kmsKeyId, escrowKekId}` to locate that region's escrow bucket and escrow KEK".

## Evidence

- The gateway builds one escrow store from `--legal-hold-escrow-bucket` and `--legal-hold-escrow-endpoint` (`cmd/lenny-gateway/adminrouter.go`, `pkg/legalholdescrow/blobescrow`), and no store for any `storage.regions.*.legalHoldEscrow` entry, as `BUILD-GAPS.md` F-12.8.52 records.
- `legalholdescrow.Config.Resolve` (`pkg/legalholdescrow/escrow.go`) fails a residency tenant with `ErrRegionUnresolvable`, because no region entry is built.

## Gap

A residency tenant's escrow copies have no region-specific bucket.

## Suggested resolution

None. Under the owner's decision of 2026-11-30 that a deployment runs in one region ("I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows."), the escrow is one store in the deployment's region. Change 0194 records the decision and settles open decision O5 of change 0128, and step 0186.S5 (LH-6) replaces the per-region entries with `storage.legalHoldEscrow`.
