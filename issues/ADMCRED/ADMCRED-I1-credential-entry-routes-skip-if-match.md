---
id: ADMCRED-I1
status: open
kind: build-gap
severity: medium
requirements: []
legacy: [F-15.1.70, F-15.1.71]
---

# The per-credential `PUT` and `DELETE` routes of a credential pool do not check `If-Match`

## Specification

§15.1 REST API: every admin `PUT` requires `If-Match`, and a missing or stale value is refused with `412`; a `DELETE` validates `If-Match` when the header is present.

## Evidence

- `handleUpdateCredentialEntry` and `handleRemoveCredential` (`pkg/gateway/api/admin/credential_pools.go`) never call `enforceIfMatch` or `enforceIfMatchIfPresent`, while the pool routes in the same file do, checked on 2026-11-30.
- BUILD-GAPS F-15.1.70 and F-15.1.71 record the defects, found by the review of proposal 0112 on 2026-10-31.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" makes it a direct fix rather than part of 0133.S2, whose topic is LLM credentials; these handlers survive for VCS credentials.

## Gap

Two concurrent admin writers overwrite each other on a credential update without the `412` that §15.1 requires, and a removal with a stale `If-Match` succeeds.

## Suggested resolution

Direct fix, because §15.1 already states the behavior: read the current version and call `enforceIfMatch` before the update, including the `dryRun=true` path, and `enforceIfMatchIfPresent` before the removal, with unit cases for a missing, a stale, and a matching value and a contract case.
