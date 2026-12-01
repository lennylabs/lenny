---
id: GWCOORD-I2
status: planned
kind: doc-gap
severity: low
requirements: []
change: 0188.S2
---

# The coordinator handoff runbook describes delegation and phases the metric does not carry

## Specification

[§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) (Coordinator Handoff Protocol) states the handoff: a replica that acquires a session's coordination lease reads the session row, increments `coordination_generation` with a compare-and-swap, and fences the pod with `CoordinatorFence`. [§16.1](../../spec/16_observability.md#161-metrics) states `lenny_coordinator_handoff_duration_seconds` as a "histogram labeled by `pool`, `outcome`: `success`, `fenced`, `timeout`", and the `CoordinatorHandoffSlow` alert reads its P95.

## Evidence

- `docs/runbooks/coordinator-handoff-slow.md` opens with "The coordinator handoff — the step where the parent session passes control of a delegated child session — is elevated in p95", lists the symptoms "delegation latency elevated" and "recursive sessions slow to start children", and groups the histogram by a `phase` label with the values `claim`, `materialize`, `warmup`, and `attach`.
- The histogram carries no `phase` label in §16.1, and its diagnosis steps point at warm-pool claims, the Token Service, and DNS, none of which the handoff of §10.1.2 performs.

## Gap

An operator who follows the runbook during a `CoordinatorHandoffSlow` alert looks at delegation and pod claims, and queries a label that does not exist, rather than at lease contention, the compare-and-swap, and fence retries, which the alert's own description names.

## Suggested resolution

Step 0188.S2 of [0188](../../changes/0188-coordination-generation-and-fences/steps.md) rewrites the runbook with its documentation lane: the handoff of §10.1.2, the histogram's `pool` and `outcome` labels, and diagnosis steps over `lenny_coordinator_handoff_stale_total`, `lenny_coordinator_fence_relinquished_total`, and the refusal counter that step adds, with lease contention and network partitions as causes.
