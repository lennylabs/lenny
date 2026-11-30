---
id: ERASE-I28
status: planned
kind: question
severity: medium
requirements: []
change: 0170.S1
---

# A budget selector's `principals` field keeps an erased user's ID

## Specification

§12.8 erasure scope table, as decisions 88 and 90 of change 0170 restate it for step 0170.S1: the `QuotaStore` row covers the user's principal budgets, the user's `per: user` partitions, the session budgets of the user's trees, the `budget_leaves` rows of the user's sessions, and the user's entries in the `usableBy` of tenant and platform budgets.

## Evidence

- Found while recording decisions 90 to 92 of change 0170 on 2026-11-29.
- `changes/0170-budgets/change.md` (revision 25), "BG-3" **Selectors**: the field `principals` of a selector matches "The session owner's subject, a user or a service account", and "An absent field matches every value". Decision 8 of 0170 added it with `groups` and `environments`.
- "BG-1": a `platform-admin` writes platform budgets that span tenants and tenant budgets of any tenant, and a `tenant-admin` writes the tenant budgets of its own tenant, each with any selector field.
- Decision 90 removes the user from `usableBy` alone, and decisions 88 and 90 name no rule for `appliesTo.principals`.
- §12.8 tenant deletion Phase 4 runs `DeleteByTenant` on each store of the erasure scope table, and change 0170 states no rule for the platform budgets, which belong to no tenant, so their `usableBy` and `appliesTo.principals` keep the IDs of a deleted tenant's users.

## Gap

After a user's erasure completes, every tenant or platform budget whose `appliesTo.principals` lists the user keeps the user's ID in its definition, and so do the budget's audit events of later changes. Removing the ID as decision 90 removes it from `usableBy` changes what the selector matches: a `principals` list that the removal empties would leave the field absent, which matches every principal, so the budget would widen from one user to the whole tenant or platform. The same IDs stay in platform budgets after the deletion of the user's tenant, for `usableBy` and `principals` alike.

## Suggested resolution

The owner decides, and a records step writes the answer into 0170 (step 0170.S1) and names the §12.8 statements it changes. Options:

- (a) User erasure removes the user from `appliesTo.principals` of every tenant and platform budget, as decision 90 does for `usableBy`, and a budget whose `principals` list the removal empties is disabled (`disabled: true`) rather than left to match every principal, with an audit event that names the budget alone; tenant deletion removes the tenant's principals from the `usableBy` and `appliesTo.principals` of every platform budget under the same rule. Recommended.
- (b) The same removal, with a budget whose list the removal empties deleted rather than disabled.
- (c) Keep the IDs in budget definitions and state why in §12.8, such as a selector being configuration that an administrator owns.

The owner answered in chat on 2026-11-30 (EW-21): "EW-21: remove the id and delete the budget entry if empty, and audit log", which is option (b) with the audit event of option (a) that names the budget alone. Decision 93 of change 0170 records it, BGR-20 and "BG-9" **User erasure.** (**`appliesTo.principals`.**) state it, and step 0170.S1 builds it, at tenant deletion for platform budgets as well. Open decisions O26 and O27 of 0170 asked what the deletion does to the budget's records and to the sessions its limits suspended; the owner settled them on 2026-11-30 as decisions 94 and 95 of 0170.
