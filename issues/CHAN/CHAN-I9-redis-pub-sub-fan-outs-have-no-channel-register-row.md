---
id: CHAN-I9
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-28.3.1
---

# The credential revocation, mTLS deny list, credential renewal, and event bus Redis pub/sub fan-outs appear in no §28 register

## Specification

§28.3 Registers (the channel register declares each conversation between participants on this surface); §28.7 Wire-contract artifact register.

## Evidence

- Each gateway replica publishes and subscribes on Redis pub/sub for the token revocation propagator (channel `token:revocations`), the mTLS deny-list propagator (`pkg/mtls/denylist/propagator`), the credential renewal and deny-list propagator, and the event bus (`pkg/storage/eventbus`).
- The §28.3 channel register lists `CH-EVENTRELAY` for the session event backlog stream and no row for these fan-outs, checked on 2026-11-30.
- BUILD-GAPS F-28.3.1 records the defect, filed from proposal 0101 on 2026-10-26.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

Cross-replica conversations, three of which carry revocation state, have no identifier, contract card, or failure row in §28.8.

## Suggested resolution

Awaits the CHAN area's M3 triage under v1 decision 9. The fix adds a `CH-` row and a contract card for each fan-out, or one row per shared channel, with the §28.8 degradation rows, under the naming law.
