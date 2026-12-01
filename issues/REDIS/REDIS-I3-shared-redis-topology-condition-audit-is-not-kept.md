---
id: REDIS-I3
status: open
kind: build-gap
severity: medium
requirements: []
---

# No record or check keeps the Shared Redis topology condition audit current

## Specification

[§12.4](../../spec/12_storage-architecture.md#124-redis-ha-and-failure-modes) (Redis HA and Failure Modes), **Shared Redis topology.**: one Redis deployment may serve every concern "while all of the following are true", and the Redis Cluster migration pre-plan, item 3: "Before migration, verify that every Redis store meets the conditions of **Shared Redis topology** above."

## Evidence

- `gateway-runtime-comms-remediation.md` (the plan the v1 program deletes; read it at commit `912aefbce`), §10.2, P6 "Condition audit.": a table with one row per package that imports go-redis and one column per condition (single slot, cross-slot `SCAN`, coordination durability, failure path, lease TTL, and separation), with the finding that each unmet cell names. Proposal 0099 (REC-2) wrote the table there and nowhere else.
- `tests/docs/remediation_plan_redis_condition_audit_test.go` reads the table from the plan and fails when a go-redis package has no row, a row names a package that is gone, or an unmet cell names no finding. The v1 program's deletion of the plan removes the test with it.
- The table predates the moves of 0117: rows name `pkg/gateway/mcpfabric/playground` and `pkg/gateway/quota/quotastore`, which no longer exist, checked on 2026-11-30.
- After the deletion, `TestRedisStoresInstallSlotGuard_spec_12_4` and `TestRedisScanRoutesByNode_spec_12_4` still check the single-slot and `SCAN` conditions. The durability, failure-path, lease, and separation conditions keep neither a record nor a check. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice C, finding D1).

## Gap

A new Redis store is not audited against four of the conditions that §12.4 requires before a deployment shares one Redis or migrates to Redis Cluster.

## Suggested resolution

Re-audit every package that imports go-redis against the tree after 0117, keep the result as a register under `tests/registers/` with a test that fails on a package without a row, a row without a package, or an unmet condition without an issue, and name each unmet condition's issue. Awaits the REDIS area's M3 triage under v1 decision 9.
