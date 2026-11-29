---
id: ERASE-I15
status: planned
kind: question
severity: low
requirements: []
change: 0176.S4
---

# The quota fence's completion check compares the erasure runner's clock with the checkpoint pass's clock

## Specification

Decision 10 of change [0176](../../changes/0176-erasure-waits-for-terminal-pipeline/decisions.md), which step 0176.S4 builds into §12.8 **Lifecycle fence and drain.**, *Periodic writers.*: the periodic quota checkpoint pass records the time it started, before it lists its subjects, and its write transaction skips a user who has an erasure job whose `completed_at` is at or after that time. §12.8 **Lifecycle fence and drain.** states that the pipeline wait margin covers clock skew between replicas.

## Evidence

- Found while recording decision 10 on 2026-11-28.
- `pkg/storage/erasurejob/runner_phases.go`, `finish`, fixes `ReceiptAt` once from the runner's clock (`r.clock()`, `time.Now().UTC()` by default) and passes it to `Complete`, and `erasurejob.CompleteJob` sets `CompletedAt` to it, which `pkg/storage/erasurejob/pgstore/pgstore.go` writes to `erasure_jobs.completed_at`.
- `pkg/quota/quotacheckpoint/service.go`, `Checkpoint`, takes its time from `Service.Now`, `time.Now().UTC()` by default, on the replica that runs the pass.
- The erasure runner is leader-gated (`pkg/storage/erasurejob/pgstore/pgstore.go`, package comment), and `cmd/lenny-gateway/reconciler_workers.go` starts the quota checkpoint reconciler on every replica, so the pass and the completion generally run on different replicas.

## Gap

A pass that starts before the job's `QuotaStore` step starts before `ReceiptAt` in real time, and the interval between them is the time the job spends deleting the remaining stores, pseudonymizing, and verifying, which can be under a second. When the clock of the replica that runs the pass is ahead of the runner's clock by more than that interval, the pass records a start after `completed_at`, the check does not skip the user, and a write that commits after the completion writes a per-user row keyed to the raw user id, which ERASE-I12 describes.

## Suggested resolution

Settled by decision 11 of change 0176 (owner, 2026-11-28, option (a)); step 0176.S4 builds it.


Open decision O9 of change 0176, which step 0176.S4 waits for. Options: (a) the check compares `completed_at` with the pass start minus the pipeline wait margin, which §12.8 already sets to cover clock skew between replicas, so a skip can also drop a checkpoint of a user whose job completed up to one margin before the pass started (recommended, because it reuses the stated clock assumption and adds no column); (b) the pass reads its start from the Postgres primary's clock, and `Complete` records the primary's time of the completion transaction in a new column that the check reads, which removes the replica clocks from the comparison and adds a migration; (c) keep the comparison as decided and state the clock assumption in §12.8.
