---
id: ERASE-I19
status: closed
kind: question
severity: medium
requirements: []
closed: fixed
closed-by: 0170
---

# Change 0170 replaces the per-user quota counters and their checkpoint without the erasure fences of change 0176

## Specification

§12.8 **Lifecycle fence and drain.**, *Periodic writers.*: the periodic quota checkpoint and the restore of the quota counters skip a user whose processing is restricted or whose erasure job completed at or after the pass start, or the window start, minus the pipeline wait margin (change 0176, decisions 8, 10, 11, and 12).

## Evidence

- Found by the general review of step 0176.S5 on 2026-11-29.
- `changes/0170-budgets/change.md` (v1 program, Draft, revision 22) replaces `TokenQuotaPerWindow` and `QuotaResetPeriod` with principal budgets, a `budget_checkpoints` table, a counter rebuild after a Redis loss, and a fail-open share. The file does not name `processing_restricted`, and it names erasure once, about records retention.

## Gap

When 0170 is built, its per-principal checkpoint writer and its counter rebuild replace the writers that 0176 fences. Unless 0170 carries the fences, a periodic checkpoint or a rebuild after a user's erasure writes rows or counters keyed to the erased user's id, which ERASE-I8, ERASE-I12, and ERASE-I17 closed for the current writers.

## Suggested resolution

The owner decides whether 0170's design states that its checkpoint writer and its rebuild take the fences of §12.8 *Periodic writers.* for every principal that names a user, and a records step writes that into 0170's design, its "Specification changes" section, and its tests.

The owner chose that resolution on 2026-11-29 (EW-13, option (a)). Decision 87 of change 0170 records it, "BG-9" **User erasure.** and BGR-15 of 0170's design state the fences, and step 0170.S1 builds them. What the decision leaves open is issues ERASE-I20 and ERASE-I21.
