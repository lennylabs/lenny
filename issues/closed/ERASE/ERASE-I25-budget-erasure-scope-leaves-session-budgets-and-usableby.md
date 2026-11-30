---
id: ERASE-I25
status: closed
kind: question
severity: medium
requirements: []
closed: fixed
closed-by: 0170
---

# Decision 88 of change 0170 names no erasure rule for the session budgets of a user's trees, `budget_leaves`, or `usableBy`

## Specification

§12.8 `DeleteByUser`, step 16: "Delegation budget keys (Redis) and the tree's `delegation_tree_budget` row (Postgres) — enumerate the user's root session IDs ... For each `root_session_id`, delete tree-wide keys (`{root_session_id}:dlg:tokens`, `{root_session_id}:dlg:tree_size`, `{root_session_id}:dlg:tree_memory`) ... also delete the root's `delegation_tree_budget` row under the tenant's RLS context." The erasure scope table: "`QuotaStore` | Redis + Postgres | Per-user rate-limit counters and budget tracking".

## Evidence

- Found while recording decisions 88 and 89 of change 0170 on 2026-11-29.
- `changes/0170-budgets/change.md` (revision 24), "BG-9" **User erasure.** (**What the step deletes.**) names principal budgets of the user, `per: user` partitions, closed periods, adjustments, and `external_charges.owner`, as decision 88 states.
- "BG-8" **Counting at the root.** and "BG-9" **Redis**: the session budget of a tree's root counts the whole tree in one hash, `{bdg:<budgetId>:<partition>}`, with the caps and subtree counters of its capped sessions. It replaces the tree budget that step 16 deletes, which 0166.S2 removes ("BG-11", decision 43).
- "BG-9" **No key expiry.**: the leader sweep deletes a session budget's keys 900 seconds plus `budgets.external.maxReportDelaySeconds` (default 86400) after every session of its tree has ended.
- "BG-9" **A leave.**: each transfer and release writes a `budget_leaves` row with the session and the old and new root.
- "BG-1": the `usableBy` field of a tenant or platform budget lists the principals that may name it in `budgetRefs`.
- No step of 0166 or 0170 names step 16 of `DeleteByUser`.

## Gap

After a user's erasure completes, the session budgets of the user's trees keep their Redis hash, their `budget_checkpoints` rows, and their records until the leader sweep deletes them, up to a day after the drain, and step 16 names keys that 0166.S2 retires. The `budget_leaves` rows of the user's sessions keep their session identifiers. A budget whose `usableBy` names the user keeps the user's ID. None of these is a partition that names a user, so decision 88 says nothing of them.

## Suggested resolution

The owner decides, and a records step writes the answer into 0170 and names the §12.8 statements it changes. Options: (a) step 16 is restated for the session budgets of the user's trees, which the job deletes with their Redis hash, checkpoints, and records, together with the `budget_leaves` rows of the user's sessions, and the job removes the user from every `usableBy` and checks each in the verification, built by 0170.S1 (recommended); (b) the session budgets are left to the leader sweep, the delay is stated in §12.8, and the job removes the user from `usableBy`; (c) state that these records are kept and why.

The owner chose that resolution on 2026-11-29 (EW-17, option (a), "EW-17 to EW-19: (a)"). Decision 90 of change 0170 records it, "BG-9" **User erasure.** (**The session budgets of the user's trees.**, **`usableBy`.**, and **Verification.**) and BGR-18 of 0170's design state it, and step 0170.S1 builds it. The writers that can recreate a session budget after step 16 are issue ERASE-I27, a budget selector's `principals` naming the user is issue ERASE-I28, and the tree budget key that step 16 names after 0166.S2 is issue ERASE-I29.
