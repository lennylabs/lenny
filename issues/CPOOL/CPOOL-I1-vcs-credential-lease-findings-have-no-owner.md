---
id: CPOOL-I1
status: open
kind: build-gap
severity: medium
requirements: []
legacy: [F-4.9.41, F-4.9.34, F-4.9.40, F-4.9.38, F-4.6.29]
---

# The VCS halves of the credential-lease findings have no owner after the LLM pools leave

## Specification

[§4.9](../../spec/04_system-components.md#49-credential-leasing-service) (Credential Leasing Service), **Emergency Credential Revocation**, **Revocation granularity.**: "Emergency revocation of a single compromised credential ... invalidates only the specific `secretRef` Secret", and the lease return of §4.9.

## Evidence

- `changes/0133-llm-upstreams-and-cost-budgets/change.md` keeps VCS credential pools ("VCS pools stay"), their emergency revocation, and the VCS parts of `denylist` and `revocation`, and its records table states that F-4.9.34, F-4.9.38, F-4.9.40, and F-4.9.41 are "Obsolete under LU-B for the LLM half. F-4.9.41 is re-checked for VCS pools." No step or issue owned that re-check.
- `pkg/credential/lease.go`: `CredentialKey` builds a pool key from the pool and the credential and sets the tenant only for a user-backed key, while a pool name is unique only within a tenant (F-4.9.41), checked on 2026-11-30.
- F-4.9.34 (a failed release is not retried), F-4.9.40 (`LeasesBySession` and `Remove` swallow store errors), F-4.9.38 (a store error reads as "no credential"), and the credential-lease half of F-4.6.29 apply to VCS leases if VCS mints keep a lease record, which 0133's "Validation owed" confirms before deletion.
- Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice C, finding D3).

## Gap

Once 0133.S2 removes the LLM half of each finding, the VCS half of each stays unowned.

## Suggested resolution

Once 0133's validation establishes which lease records VCS mints keep, re-check each finding against them: add the tenant to the VCS deny-list key, retry or reconcile a failed VCS release, return store errors from the lease store, and report a store error from the availability check as an error. A finding with nothing left on the VCS path closes as obsolete. 0133.S2 closes the LLM half of each.
