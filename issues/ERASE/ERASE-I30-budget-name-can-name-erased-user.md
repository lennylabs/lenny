---
id: ERASE-I30
status: open
kind: question
severity: low
requirements: []
---

# A budget's name can name an erased user, and user erasure does not rewrite it

## Specification

§12.8 erasure scope table, the `QuotaStore` row, as decisions 88, 90, and 93 of change 0170 restate it for step 0170.S1: user erasure deletes the user's principal budgets, removes the user from the `usableBy` and `appliesTo.principals` of tenant and platform budgets, and deletes a budget whose `principals` list the removal empties, with a `budget.deleted` event that names the budget alone.

## Evidence

- Found while recording decision 93 of change 0170 on 2026-11-30.
- `changes/0170-budgets/change.md` (revision 27), "BG-1": a budget's `name` is "Unique within its scope: the platform, one tenant, or one principal", and an administrator chooses it. Nothing in 0170 restricts what it holds, so a `tenant-admin` can name a budget after a person, such as `alice-cap`.
- "BG-9" **User erasure.** (**`appliesTo.principals`.**): the job writes `budget.deleted` naming the budget, and each removal writes `budget.updated`. "BG-10" **Audit events [design].**: `budget.created` and `budget.updated` record the fields of each administrator's change, the name included.
- Decision 94 of 0170: the deletion removes the budget's records, so the name leaves the `budgets` table, and it stays in the audit events.

## Gap

When a tenant or platform budget's name holds an erased user's name, user erasure leaves it in the definition of a budget that the erasure does not delete, and in the `budget.created`, `budget.updated`, and `budget.deleted` audit events of every budget, the event that the erasure job itself writes included. 0170 states neither a rule on the name nor a reason to keep it, and §12.8 does not name budget names among the data user erasure reaches. The same question applies to any other text an administrator writes into a budget, such as an adjustment's `reason`.

## Suggested resolution

The owner decides. The redesign of erasure for budget data that a design agent is drafting for EW-20 may cover it. Options:

- (a) State in §12.8 and in 0170 that a budget's name and an adjustment's reason are an administrator's configuration that user erasure does not inspect, and document in the operator guide that a budget is named after a team or a purpose, never a person.
- (b) The erasure job writes `budget.deleted` and `budget.updated` with the budget's identifier alone, without its name, and (a) applies to the stored definitions and the earlier events.
- (c) Restrict budget names to a pattern that a validator checks against the tenant's user directory at write time, and refuse a name that matches a user.

Recommendation: (a). The name is configuration that an administrator controls, as a pool's or an environment's name is, and a rule in the operator guide addresses it at its source. (b) also keeps the erasure job's own events free of the name, and (c) adds a directory lookup to every budget write and cannot catch every spelling.
