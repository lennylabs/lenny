---
id: LOPSSVC-I9
status: open
kind: build-gap
severity: medium
requirements: []
---

# `lenny-ops` panicked with a nil pointer in its webhook delivery setup when it had no kube config

## Specification

§25.4 (the `lenny-ops` service) and §25.5 (webhook subscriptions): `lenny-ops` serves its API and delivers webhooks; the specification states no dependency of webhook delivery on a kube config.

## Evidence

- The final verification of proposal 0079 (2026-10-03), recorded only in `gateway-runtime-comms-remediation.md` §10.2, found that the tier-4 test `TestOpsMCPToolsCallScopeGateRejectsLiveBearerE2E` fails because `lenny-ops` panics with a nil pointer in `buildWebhookDelivery` (`cmd/lenny-ops/deps.go`) when it has no kube config, on the base commit as well.
- `buildWebhookDelivery` still exists in `cmd/lenny-ops/deps.go`. Whether the panic reproduces on today's tree was not checked on 2026-11-30.
- Filed on 2026-11-30 from the plan, which the v1 program retires, so that the record outlives it.

## Gap

A `lenny-ops` started without a kube config, as a tier-4 test starts it, may crash at startup rather than serve with webhook delivery limited.

## Suggested resolution

Run `TestOpsMCPToolsCallScopeGateRejectsLiveBearerE2E` on today's tree. If the panic reproduces, make `buildWebhookDelivery` handle a missing kube client and state in §25.5 what webhook delivery does without one; otherwise close the issue as fixed. Awaits the lenny-ops area's M3 triage under v1 decision 9.
