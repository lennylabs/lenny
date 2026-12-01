---
id: LOPSSVC-I6
status: open
kind: build-gap
severity: low
requirements: []
---

# The remediation lock TTL bounds differ across the specification, the chart, and the configuration reference

## Specification

[§25.4](../../spec/25_agent-operability.md#lenny-ops-helm-values) (The `lenny-ops` Service), **`lenny-ops` Helm Values**: `ops.locks.minTTLSeconds: 10` ("reject lock acquire requests with TTL < 10s"), `maxTTLSeconds: 1800` ("reject lock acquire requests with TTL > 30 min"), and `defaultTTLSeconds: 300`. **Holding a Lock Across Long Remediations** refers to "`ttlSeconds` up to the documented maximum, see Helm values `ops.locks.maxTTLSeconds`".

## Evidence

- `coordination.SetTTLBounds` and `normalizeTTL` (`pkg/ops/coordination/locks.go`) clamp a requested TTL into the bounds, and the built-in bounds are 0, 300, and 3600 seconds. No path rejects a TTL outside them.
- `charts/lenny/values.yaml` sets `ops.locks.minTTLSeconds: 0`, `defaultTTLSeconds: 300`, and `maxTTLSeconds: 3600`, and its comment says a request outside the bounds is clamped. The fix of F-25.4.9 wired these values.
- `docs/reference/configuration.md` names the settings `lennyOps.remediationLocks.defaultTTLSeconds` (default 900) and `lennyOps.remediationLocks.maxTTLSeconds` (default 3600), keys the chart does not define.
- Found while writing change 0184, whose recovery bound reads `ops.locks.maxTTLSeconds`, 2026-11-30.

## Gap

An operator who reads the specification expects a TTL above 30 minutes to be refused, and the platform grants up to 60 minutes. The configuration reference names keys and a default that do not exist. The recovery bound of change 0184 is the longest TTL a Tier 2 lock can carry, which is the value in force whatever its default, so the bound does not wait on this issue.

## Suggested resolution

The owner picks the bounds and the behavior, rejection or clamping, through a change that edits §25.4 **`lenny-ops` Helm Values**, the chart, the code if it rejects, and `docs/reference/configuration.md`. The configuration reference's keys are corrected to `ops.locks.*` in the same change.
