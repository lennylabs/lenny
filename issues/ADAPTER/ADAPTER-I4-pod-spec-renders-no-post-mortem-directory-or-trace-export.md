---
id: ADAPTER-I4
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0118.S4
---

# The pod spec renders neither the adapter's post-mortem directory nor its trace export inputs

## Specification

[§10.1.4](../../spec/10_gateway-internals.md#1014-coordinator-loss-detection-and-hold-state) (Coordinator-Loss Detection and Hold State), **Hold state timeout:**, which writes the `coordinator_lost` post-mortem record to local disk, and [§4.7.6](../../spec/04_system-components.md#476-adapter-manifest-field-reference) (Adapter Manifest Field Reference), which requires the manifest's `observability.otlpEndpoint` whenever the deployer sets the Helm value `observability.otlpEndpoint`.

## Evidence

- `tests/registers/exceptions-deployment-boundary.yaml`: four entries, `lenny-adapter --post-mortem-dir`, `lenny-adapter env OTEL_EXPORTER_OTLP_ENDPOINT`, `lenny-adapter --otlp-endpoint`, and `lenny-adapter --otlp-tls-disabled`, record that no rendered pod sets these inputs, with `blocker: R12`, a step of `gateway-runtime-comms-remediation.md` (the plan the v1 program deletes; read it at commit `912aefbce`), checked on 2026-11-30.
- 0118.S4 renders the four inputs and deletes the entries ("PL-5", **Post-mortem directory.** and **Trace export.**).
- Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice A, finding D1), so the entries have an open item to name once the v1 program deletes the plan.

## Gap

The adapter skips the post-mortem write while its directory is empty, and its spans never reach the collector.

## Suggested resolution

0118.S4 renders the inputs and deletes the four register entries, as "PL-5" states. Until then the entries name this issue as their blocker.
