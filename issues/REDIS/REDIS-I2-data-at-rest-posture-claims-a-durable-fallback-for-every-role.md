---
id: REDIS-I2
status: open
kind: spec-defect
severity: medium
requirements: []
legacy: F-12.4.34
---

# The §12.4 data-at-rest posture says every Redis-backed role has a durable fallback, while several roles have no durable copy

## Specification

§12.4 Redis HA and Failure Modes, **Data-at-rest posture:** ("every Redis-backed role ... has a durable fallback or reconstruction path"); §28.5.7 repeats it.

## Evidence

- The §12.4 key table lists Redis-only state: circuit breaker state, the playground revocation markers, the durable session inbox and its dead-letter list, and the billing write-ahead stream, none of which has a Postgres copy until it drains.
- `spec/12_storage-architecture.md` and `spec/28_communication-channels.md` still state the posture, and `docs/operator-guide/disaster-recovery.md` states that Redis loss is recoverable, checked on 2026-11-30.
- BUILD-GAPS F-12.4.34 records the defect, filed from proposal 0099 on 2026-10-25.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

After a total Redis loss, open circuit breakers close, revoked playground bearers become valid until they expire, undelivered inbox and dead-letter messages are lost, and staged billing entries are lost, while the specification and the disaster-recovery guide state that none of this happens.

## Suggested resolution

Awaits the REDIS area's M3 triage under v1 decision 9. The fix restates the posture per role in §12.4 and §28.5.7 and corrects the disaster-recovery page.
