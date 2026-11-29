---
id: GWCLAIM-I1
status: open
kind: test-gap
severity: low
requirements: []
---

# `TestBinderReleaseClaimWritesOutlastCallerContext_spec_5_2` failed once and passed on the rerun of the same commit

## Specification

§5.2 **Recycle lifecycle** and §4.6.3 (PodClaim: a release that ends the occupancy without reuse): a release whose caller's context ended still deletes the claim or patches it to `recycling`.

## Evidence

- `pkg/gateway/core/session/podsession/release_detached_test.go`, `TestBinderReleaseClaimWritesOutlastCallerContext_spec_5_2`, subtest `retire path, Shutdown outlasts the caller's deadline`.
- Gate run `d4a2fc860b38a4bd7628cabd` on commit `3546ad9e7` (branch `change/0176.S3-periodic-writers-and-margin-ceiling`, image `lenny-gate:7d2b778c8f53`), unit tier: the test and that subtest failed, the only failures of the run. The branch does not touch the package; the restricted gate selected it as a direct importer of a changed package.
- Rerun `f895587bdbb5e304efc4947d` (`lenny-test gate --rerun-failed`) on the same commit: 3 of 3 passed.

## Gap

The subtest races the adapter Shutdown against the caller's deadline, and it fails intermittently. Whether the failure is a timing assumption of the test or a release path that sometimes leaves the claim to the orphan GC, as the test's diagnosis comment states, has not been checked.

## Suggested resolution

Run `lenny-test stress --test TestBinderReleaseClaimWritesOutlastCallerContext_spec_5_2 --runs 200` in the gate image and read the failing output. If the test waits a fixed time for the Shutdown or the deadline, make it wait for the event; if the claim is left behind, file the release path as a product defect.
