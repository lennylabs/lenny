---
id: ERASE-I26
status: closed
kind: question
severity: medium
requirements: []
closed: fixed
closed-by: 0170
---

# The storage writers of change 0170 and a late regular flush can write an erased user's budget partition after the `QuotaStore` step

## Specification

§12.8 **Lifecycle fence and drain.**, *Periodic writers.*: the gateway's periodic writers write data of a user's sessions on their own schedule, outside the terminal pipeline, so neither the drain nor the wait orders their writes before the deletion. §12.8 `DeleteByUser` runs step 6, `QuotaStore`, before step 7, `ArtifactStore`, which deletes the user's stored objects.

## Evidence

- Found while recording decisions 88 and 89 of change 0170 on 2026-11-29.
- `changes/0170-budgets/change.md` (revision 24), "BG-6" **Per meter**: `storageBytes` settles "at deletion, by the deleted size", and for `storageCost` "a leader sweep adds bytes held times elapsed time every `budgets.storage.accrualIntervalSeconds` (default 300)".
- "BG-1" **Partitions**: a partition that still holds stored bytes under a capacity limit stays open across a period boundary.
- "BG-9" **User erasure.** (**The wait before the budget part.**): the job runs the budget part of the `QuotaStore` step one `budgets.shared.flushSeconds` plus the pipeline wait margin after its pipeline wait ended, and the regular flush takes no fence (decision 89).

## Gap

Three writers can recreate a counter of a partition that names the user, under the user's ID, after the budget part of the `QuotaStore` step deleted it:

1. Step 7's deletion of the user's artifacts releases their bytes from the budgets that hold them, and the release in a `per: user` partition writes that partition again unless it skips it.
2. A `storageCost` accrual pass that read the partition's bytes held before the deletion and writes after it adds the accrual to a deleted counter.
3. A regular flush sent later than one `budgets.shared.flushSeconds` plus the margin after the pipeline wait ended, such as from a replica stalled between flushes without losing its lease, adds a settled charge to a deleted counter.

The counter then stays until its period closes, the close records it in `budget_periods` under the user's ID, and the erasure verification finds it only when it lands before the `verifying` phase. "Limits" in 0170 states the third as a residue of decision 89.

## Suggested resolution

The owner decides, and a records step writes the answer into 0170 (steps 0170.S1 and 0170.S4) and names the §12.8 statements it changes. Options: (a) the release of bytes and the accrual pass skip a partition that names a user whose processing is restricted, the accrual pass taking the fence of decision 87 with its pass start, and the late flush is stated as a limit in §12.8 *Periodic writers.* (recommended); (b) the job runs the budget part of the `QuotaStore` step after step 7 and one `budgets.storage.accrualIntervalSeconds`, which orders the release and the accrual before the deletion, and the late flush is stated as a limit; (c) state all three as limits in §12.8.

The owner chose that resolution on 2026-11-29 (EW-18, option (a), "EW-17 to EW-19: (a)"). Decision 91 of change 0170 records it, "BG-9" **User erasure.** (**The release of stored bytes.** and **The storage accrual.**), BGR-15, and BGR-19 of 0170's design state it, step 0170.S4 builds the release and the accrual, and step 0170.S1 writes the limit of the late regular flush in §12.8 *Periodic writers.*
