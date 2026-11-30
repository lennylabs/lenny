---
id: ERASE-I20
status: closed
kind: question
severity: medium
requirements: []
closed: fixed
closed-by: 0170
---

# Change 0170 does not state what user erasure deletes of budget data

## Specification

§12.8, the erasure scope table: "`QuotaStore` | Redis + Postgres | Per-user rate-limit counters and budget tracking". §12.8 `DeleteByUser`, step 6: "`QuotaStore` — delete per-user rate-limit counters and budget tracking (Redis + Postgres)."

## Evidence

- Found while recording decision 87 of change 0170 on 2026-11-29, which fences the budget writers for every partition that names a user and assumes that the `QuotaStore` step deletes those partitions.
- `changes/0170-budgets/change.md` (revision 23) adds principal budgets, whose record names their principal, `per: user` partitions keyed to a user ID in Redis (`{bdg:<budgetId>:<partition>}`) and in `budget_checkpoints`, `budget_periods` rows with consumption by partition, `budget_adjustments` rows that can name a partition such as `user:bob`, and `external_charges` rows that record the owner of a direct charge. Its text names user erasure once, in "BG-12" **Record.**, about the session row and its budget set.

## Gap

No change states which of these records user erasure deletes, pseudonymizes, or keeps, or whether the erasure verification reads them. When 0170 is built, the `QuotaStore` step's "budget tracking" has no defined scope for budgets, so a principal budget, a `per: user` partition's counters and rows, and an owner's charges can keep the erased user's ID. No planned step owns the §12.8 statements above for budgets.

## Suggested resolution

The owner decides the erasure scope of budget data, and a records step writes it into 0170's design, its "Specification changes" section (the §12.8 erasure scope table and `DeleteByUser` step 6), and its tests. Options: (a) the `QuotaStore` step deletes every principal budget of the user with its counters, checkpoints, periods, and adjustments, deletes the counters, checkpoints, and adjustments of every `per: user` partition of the user, rewrites the partition key in closed `budget_periods` rows to the erasure pseudonym, and pseudonymizes `external_charges.owner`, and the verification checks each (recommended); (b) the same deletions, with closed periods and charges deleted rather than pseudonymized; (c) state that budget data is kept and why.

The owner chose that resolution on 2026-11-29 (EW-14, option (a)). Decision 88 of change 0170 records it, "BG-9" **User erasure.** (**What the step deletes.** and **Verification.**) and BGR-16 of 0170's design state it, and steps 0170.S1 and 0170.S6 build it. The budget data the decision does not name is issue ERASE-I25.
