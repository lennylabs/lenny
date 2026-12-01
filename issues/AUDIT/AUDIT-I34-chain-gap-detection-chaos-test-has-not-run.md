---
id: AUDIT-I34
status: open
kind: test-gap
severity: low
requirements: []
legacy: T-25.9.17
---

# The chaos-tier `TestAuditChainGapDetection` has not run since its rewrite onto the §25.9 list

## Specification

§25.9 Audit Log Query API, **Chain gap detection.**; §11.7 Audit Logging.

## Evidence

- `TestAuditChainGapDetection` (`tests/chaos/audit_chain_test.go`) writes to the cluster's Postgres directly and needs a full Lenny install on a cluster whose database it may write to, so it was compiled and vetted but not run.
- The same scenario runs as the component test `TestAdminAuditListReportsDeletedRowBrokenOverPostgres` (`tests/component/auditstore/chain_gap_test.go`).
- TEST-GAPS T-25.9.17 records the gap.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" groups it with F-25.9.20 (AUDIT-I33) after 0180.S4 merges.

## Gap

The §25.9 gap-detection assertion has not run against a live chain.

## Suggested resolution

After 0180.S4 merges, run the chaos test on a cluster whose Postgres it may write to and confirm it passes, or retire it in favor of the component test.
