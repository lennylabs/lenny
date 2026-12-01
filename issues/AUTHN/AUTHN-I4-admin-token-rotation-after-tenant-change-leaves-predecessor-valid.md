---
id: AUTHN-I4
status: open
kind: build-gap
severity: medium
requirements: []
legacy: F-17.6.24
---

# Rotating the initial admin token after `--admin-token-tenant` changes leaves the predecessor token valid

## Specification

§17.6 Packaging and Installation, the initial admin token rotation procedure (the predecessor is revoked when the token rotates).

## Evidence

- `Provisioner.durableRevoke` (`pkg/gateway/api/admintoken/admintoken.go`) revokes the predecessor under the current `p.cfg.AdminTenant`, checked on 2026-11-30; the revocation matches on `jti` and `tenant_id`, and a miss is treated as success.
- BUILD-GAPS F-17.6.24 records the defect, filed by proposal 0095 on 2026-10-23.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" makes it a direct fix rather than part of 0149.S2.

## Gap

After the admin tenant changes, a rotation leaves the token minted under the old tenant valid until it expires.

## Suggested resolution

Direct fix: revoke the predecessor under the tenant it was minted for, and treat a revoke miss as an error.
