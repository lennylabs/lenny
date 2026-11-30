---
id: AUDIT-I29
status: open
kind: build-gap
severity: low
requirements: []
---

# lenny-preflight does not check that the audit and billing integrity triggers are enabled

## Specification

§11.7 (Audit Logging), item 1, **Trigger-enabled check**: the check is "also performed by the `lenny-preflight` Job".

## Evidence

- `cmd/lenny-preflight` and `pkg/preflight` probe only `lenny_tenant_guard` (`pkg/preflight/cloud_pooler_sentinel.go`); nothing there reads `lenny_audit_immutability` or `lenny_billing_immutability`, or the INSERT checks of step 0180.S3. Found by the general review of step 0180.S3 on 2026-11-29 (finding F10); the gap predates the step.

## Gap

A deployment with a disabled or weakened audit trigger passes the preflight Job and fails only at the gateway's startup check.

## Suggested resolution

Run `integrity.VerifyTriggersEnabled` and `integrity.VerifyAuditInsertChecks` from the preflight Job against the audit instance.
