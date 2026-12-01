---
id: PG-I2
status: open
kind: spec-defect
severity: medium
requirements: []
legacy: F-12.3.27
---

# §12.3 states RPO 0 for committed writes, while a commit whose standby acknowledgement wait is interrupted stays visible on the primary and can be lost at failover

## Specification

§12.3 Postgres HA Requirements, **RPO/RTO targets:** ("RPO: 0 (synchronous replication — no committed transaction lost)") and **Write durability categories during failover:**.

## Evidence

- Under Postgres synchronous replication, a backend whose wait for the standby acknowledgement is cancelled has already committed locally, and the transaction is visible to every other session on the primary before any standby holds it.
- The tree configures no `synchronous_commit` or `synchronous_standby_names` value; synchronous replication is operator-supplied.
- BUILD-GAPS F-12.3.27 records the defect, filed from proposal 0100 on 2026-10-25. Change 0192 leaves it to this area (0192 "Scope").
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

A reader can act on a write that a failover then loses, so "no committed transaction lost" does not hold for writes other sessions have already read.

## Suggested resolution

Awaits the PG area's M3 triage under v1 decision 9. The fix restates the RPO for writes visible on the primary before the standby acknowledgement, and states which readers tolerate a lost write or which writes confirm replication before a dependent action.
