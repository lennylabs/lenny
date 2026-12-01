---
id: WPC-I2
status: open
kind: build-gap
severity: low
requirements: []
legacy: F-4.6.24
---

# The `WarmPoolOversized` recommendation rule compares idle pod-minutes against `minWarm × 30`, ignores pinned idle inventory, and may not run

## Specification

§4.6.1 warm-pool idle cost visibility; §17.8.2 first-week monitoring workflow ("if idle pod-minutes per hour exceeds `minWarm × 30` ... `minWarm` is oversized; reduce by 25%").

## Evidence

- `pkg/recommendations/rules/rules.go` defines `WarmPoolOversized` with the condition `increase(lenny_warmpool_idle_pod_minutes[1h]) > 30 * lenny_pool_min_warm`.
- BUILD-GAPS F-4.6.24 records that no evaluator runs the rule and that its formula ignores pinned idle inventory, filed by proposal 0079 on 2026-10-02. Whether an evaluator runs the rule today was not re-checked on 2026-11-30.
- Change 0145 decision D50 (2026-11-30) adds `recycle.pinnedIdleTimeoutSeconds`, which bounds how long a pinned pod stays idle and changes the idle inventory the rule reads.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The recommendation counts pinned idle pods, which `minWarm` does not govern, so it can recommend reducing `minWarm` for a pool whose idle minutes are pinned inventory.

## Suggested resolution

Awaits the WPC area's M3 triage under v1 decision 9, after 0145.S6 lands the pinned idle timeout of D50. The fix excludes pinned idle inventory from the condition, or states that it counts, and confirms that the rule is evaluated.
