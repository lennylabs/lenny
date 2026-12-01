---
id: AUTHZ-I2
status: open
kind: build-gap
severity: medium
requirements: []
legacy: F-10.2.33
---

# `tenant-viewer` cannot read its tenant's credential pools, because the credential-pool `GET` routes require `manage_credential_pools`

## Specification

§10.2 Authentication, **Permission matrix:**, row "Manage credential pools", which gives `tenant-viewer` "Read-only (own tenant)".

## Evidence

- `pkg/gateway/api/admin/routes.go` wraps `GET /v1/admin/credential-pools` and `GET /v1/admin/credential-pools/{name}` in `requirePermission(auth.PermManageCredentialPools)`, checked on 2026-11-30, and `auth.RolePermissions` (`pkg/auth/auth.go`) does not give that permission to `tenant-viewer`.
- BUILD-GAPS F-10.2.33 records the defect, found by the review of proposal 0112 on 2026-10-31.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" makes it a direct fix rather than part of 0133.S2, whose topic is LLM credentials.

## Gap

A `tenant-viewer` receives `403` on the credential-pool reads that the matrix grants it.

## Suggested resolution

Direct fix, because §10.2 already states the behavior: gate the credential-pool `GET` routes on a read check that admits `platform-admin`, `tenant-admin`, and `tenant-viewer` in the caller's tenant, keep the writes on `manage_credential_pools`, and add unit and security-tier cases.
