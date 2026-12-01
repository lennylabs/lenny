---
id: TOKSVC-I2
status: open
kind: build-gap
severity: medium
requirements: []
legacy: F-4.9.42
---

# No preflight check refuses Helm values that grant the gateway `serviceaccounts/token` or `impersonate` on the Token Service ServiceAccount

## Specification

§4.9 Credential Leasing Service, **Admin-time RBAC live-probe (required).**: "the gateway's own ServiceAccount MUST NOT hold `serviceaccounts/token` or `impersonate` verbs on the Token Service SA, and the install-time RBAC bundle MUST NOT grant either (a preflight check rejects Helm values that would produce such a grant)".

## Evidence

- No check under `pkg/preflight` or `cmd/lenny-preflight` inspects the gateway's RBAC for either verb, checked on 2026-11-30, and no chart template or `values.schema.json` rule refuses such a grant.
- BUILD-GAPS F-4.9.42 records the defect, found by the review of proposal 0112 on 2026-10-31.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" makes it a direct fix rather than part of 0136.S8, whose preflight covers placement.

## Gap

An operator who adds either grant to the gateway's Role through Helm values installs without a refusal, so the impersonation path the live probe excludes is not prevented at install time.

## Suggested resolution

Direct fix, because §4.9 already states the behavior: add a preflight check that renders the gateway's Role and ClusterRole rules from the effective values and fails when a rule grants `create` on `serviceaccounts/token` or `impersonate` covering the Token Service ServiceAccount, with unit cases per verb and a preflight case.
