---
id: ERASE-I12
status: closed
kind: build-gap
severity: medium
requirements: []
change: 0176.S4
closed: fixed
closed-by: 0176.S4
---

# The periodic quota checkpoint's fence ends when the erasure job completes, so a late write can recreate the erased user's row

## Specification

§12.8 **Lifecycle fence and drain.**, *Periodic writers.*: a pass that read the user's counter before user erasure deleted the user's `QuotaStore` rows, and whose write commits while the restriction is set, writes no row for the user. §12.8 **Processing restriction during erasure (GDPR Article 18)**: one transaction records the job `completed` and clears `processing_restricted`.

## Evidence

- Found by the general and the security review of step 0176.S3 on 2026-11-28.
- `pkg/quota/quotacheckpoint/pgstore/pgstore.go`, `WriteUnlessRestricted`, reads the current value of `users.processing_restricted` when it writes.
- `pkg/storage/erasurejob/pgstore/pgstore.go`, `Complete`, clears the flag with `userpg.SetErasureRestrictionTx(..., false, j.ID)`, and user erasure deletes no `users` row.
- `pkg/quota/quotacheckpoint/service.go`, `Checkpoint`, lists every subject and reads every counter before it writes the tenants one transaction at a time, and `Reconciler.tick` runs it with no deadline, so the gap between the read and the write has no bound.
- `pkg/storage/erasurejob/runner_phases.go`: the verification checks billing events only.

## Gap

A pass that read the user's counter before the job's `QuotaStore` step, and whose write commits after `Complete`, finds the flag clear and writes a `ScopeUser` row keyed to the raw user id after the receipt. Nothing deletes it, and a later Redis-recovery reconcile restores it into the Redis counter.

## Suggested resolution

Decision 10 of change [0176](../../changes/0176-erasure-waits-for-terminal-pipeline/decisions.md), the owner's answer to EW-9 of 2026-11-28, option (a): the periodic pass records the time it started before it lists its subjects, and its write transaction also skips a user who has an erasure job whose `completed_at` is at or after that time. Step 0176.S4 builds it.
