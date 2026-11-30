---
id: QUOTA-I3
status: open
kind: build-gap
severity: low
requirements: []
---

# A failed restore fence read leaves the user's window unrestored until the next Redis recovery edge or a manual reconcile

## Specification

§12.8 *Periodic writers.*: when the marker read or the job read fails, the gateway restores nothing of that user's window and keeps the window in its accumulator for the next restore.

## Evidence

- Found by the security review of step 0176.S5 on 2026-11-29.
- `pkg/quota/quotacheckpoint/reconciler.go`, `tick`, runs `Reconcile` only on a Redis down-to-up edge, and the same tick then runs `Checkpoint`.
- `pkg/quota/quotacheckpoint/service.go` logs a failed fence read and counts no `lenny_quota_checkpoint_reconcile_total` outcome for it.

## Gap

When the Postgres primary does not answer during the recovery edge, the user's restore waits for the next edge or for `POST /v1/admin/quota/reconcile`; until then the user's per-user quota is under-enforced for the window, and the next periodic checkpoint writes the lower Redis value. The failure is visible only in the gateway log; `docs/runbooks/redis-failure.md` tells the operator to rerun the reconcile when the log shows it.

## Suggested resolution

The reconciler retries the reconcile on later ticks while a fence read of the last reconcile failed, and the reconcile counts the failure under a new outcome of `lenny_quota_checkpoint_reconcile_total`, which the metrics catalog in §16.1 gains through a change.
