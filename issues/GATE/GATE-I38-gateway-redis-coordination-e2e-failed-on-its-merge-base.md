---
id: GATE-I38
status: open
kind: test-gap
severity: low
requirements: []
---

# `TestGatewayRedisCoordinationE2E` failed on its merge base, and no record states whether it passes now

## Specification

§12.4 Redis Runtime Coordination Store: the coordination lease lives in Redis under the tenant prefix.

## Evidence

- `gateway-runtime-comms-remediation.md` §10.2, the entry for the direct fix of F-12.4.28 and F-12.4.29 (merge `4114b2c95`, 2026-10-21), records that `TestGatewayRedisCoordinationE2E` (`tests/integration/gateway_redis_e2e_test.go`) "fails identically on the merge base `757a997b6` (the lease never appears in Redis)" and calls it a pre-existing condition rather than a defect of that fix. No finding or issue records it.
- The latest full run of the gate-main workflow, 46466368787 on `a2a8515e4`, passed its integration tier with 897 passed, 0 failed, and 17 skipped. The verdict does not list tests by name, so whether this test ran or skipped is not verified (2026-11-30).
- Filed on 2026-11-30 from the plan, which the v1 program retires, so that the record outlives it.

## Gap

A test that failed for a reason no one diagnosed may still be skipped or failing, and nothing outside the retired plan records it.

## Suggested resolution

Read the integration log of the next full gate-main run for this test. Close the issue as fixed if it passed; otherwise diagnose why the lease never appears in Redis and file the defect under REDIS or GWCOORD. Awaits the GATE triage.
