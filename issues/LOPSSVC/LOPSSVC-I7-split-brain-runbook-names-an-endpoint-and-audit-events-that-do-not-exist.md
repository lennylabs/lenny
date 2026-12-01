---
id: LOPSSVC-I7
status: planned
kind: doc-gap
severity: low
requirements: []
change: 0184.S2
---

# The split-brain runbook names an endpoint and audit events that do not exist

## Specification

[§25.4](../../spec/25_agent-operability.md#tier-transitions-and-split-brain-prevention) (The `lenny-ops` Service), **Tier Transitions and Split-Brain Prevention**: a split-brain is a Postgres lock and a Redis lock on one scope at reconciliation time, resolved by the deterministic rule and recorded in `ops_lock_conflicts`; **Endpoints** lists `GET /v1/admin/remediation-locks`; **Audit Events** lists `remediation.lock_acquired`, `remediation.lock_released`, and `remediation.lock_split_brain_detected` among the lock events.

## Evidence

- `docs/runbooks/ops-lock-split-brain.md` runs `GET /v1/admin/locks` and reads the fields `name`, `holder`, and `outage_epoch`; queries the audit events `ops.lock.acquired`, `ops.lock.released`, `ops.lock.outage_epoch_advanced`, and `ops.lock.split_brain_reconciled`; and restarts `lenny-ops` when no `split_brain_reconciled` event is found. No route serves `/v1/admin/locks` in `pkg/ops/opsserver`, and no code emits those event types.
- The runbook and the alert's description say that two `lenny-ops` replicas held the same lock; the resolution rule concerns two lock holders across the Postgres and Redis tiers.
- `docs/operator-guide/agent-operability.md`, "Remediation locks", says a split-brain is a lock "stolen while original holder was still live".
- Found while writing change 0184, 2026-11-30.

## Gap

An operator who follows the runbook calls an endpoint that does not exist, finds none of the events it names, and restarts `lenny-ops` because the event it expects is absent. The operator guide describes the cause of a split-brain as a steal, which §25.4 handles as an audited takeover.

## Suggested resolution

Change [0184](../../changes/0184-lenny-ops-lock-tier-recovery/change.md), "Documentation": the runbook reads `GET /v1/admin/remediation-locks`, `remediation.lock_split_brain_detected`, and `ops_lock_conflicts`, and states the cause; the operator guide's sentence states the outage case. Step 0184.S2 writes both.
