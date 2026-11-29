---
id: APICONV-I27
status: open
kind: doc-gap
severity: low
requirements: []
---

# The gateway's idempotency flags have no Helm value and no entry in the configuration reference

## Specification

[§11.5](../../spec/11_policy-and-controls.md#115-idempotency) Idempotency, **Mechanism.** and **Responses that are not stored.**: the gateway buffers and hashes a keyed request's body, garbage-collects records after the 24-hour window, and stores or releases a record after the operation ran within a bounded time. `.claude/rules/code-best-practices.md` ("Configuration and compatibility") requires a default the specification does not fix to be operator-tunable and documented.

## Evidence

- `pkg/idempotency/idempotencymw/flags.go` registers `--idempotency-max-body-bytes` (`LENNY_IDEMPOTENCY_MAX_BODY_BYTES`, 8 MiB) and `--idempotency-final-write-timeout-seconds` (`LENNY_IDEMPOTENCY_FINAL_WRITE_TIMEOUT_SECONDS`, 5 seconds), and `cmd/lenny-gateway/testdata/flag-surface.golden` lists them with `--idempotency-gc-interval-seconds` (`LENNY_IDEMPOTENCY_GC_INTERVAL_SECONDS`, 3600 seconds).
- `charts/lenny/values.yaml` and `charts/lenny/templates/gateway-deployment.yaml` set none of the three, and `docs/reference/configuration.md` lists none of them.
- `docs/operator-guide/security.md` names `--idempotency-final-write-timeout-seconds` only, which step 0178.S4 added.
- Found while building steps 0178.S3 and 0178.S4, 2026-11-28.

## Gap

An operator who installs with the chart cannot set the three bounds without patching the gateway Deployment's environment, and the configuration reference does not name them.

## Suggested resolution

Add Helm values for the three settings, render them into the gateway's environment, generate their schema from `pkg/chart/values`, and list them in `docs/reference/configuration.md` with their defaults and bounds.
