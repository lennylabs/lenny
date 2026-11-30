---
id: QUOTA-I5
status: open
kind: build-gap
severity: low
requirements: []
---

# A checkpoint-row restore that fails on Redis is retried by the no-checkpoint pass without the checkpoint value

## Specification

§11.2 and §12.4 **Quota counter reconciliation after fail-open:**: the restore writes MAX of the live Redis value, the Postgres checkpoint, the in-memory fail-open counter, and the pod-reported cumulative total.

## Evidence

- Found by the general review of step 0176.S6 on 2026-11-29; the behavior predates the step.
- `pkg/quota/quotacheckpoint/service.go`, `Reconcile`: when `restoreRow` fails with a Redis error, the window is not added to `restored`, so `reconcileNoCheckpointWindows` restores it again from the fail-open and pod-reported sources alone, as `maxInt64(w.failOpen, w.podUsage)`, and counts it restored.

## Gap

When the first write fails and the second succeeds, the counter is restored without the checkpoint row's `token_total`, which can be the largest source, and the reconcile reports the window restored.

## Suggested resolution

Mark the window handled after a failed checkpoint-row restore, or carry the checkpoint value into the no-checkpoint pass for that window.
