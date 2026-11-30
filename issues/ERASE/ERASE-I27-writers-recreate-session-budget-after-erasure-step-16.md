---
id: ERASE-I27
status: open
kind: question
severity: medium
requirements: []
---

# The writers of a session budget can recreate a deleted session budget of the user's trees after step 16 of `DeleteByUser`

## Specification

§12.8 `DeleteByUser`, step 16, as decision 90 of change 0170 restates it for step 0170.S1: the erasure job deletes every session budget held by a session of the user, with its Redis hash `{bdg:<budgetId>:<partition>}` and its rows of `budget_checkpoints`, `budgets`, `budget_periods`, and `budget_adjustments`, before step 18 deletes the user's sessions. §12.8 **Lifecycle fence and drain.**, *Periodic writers.*, states the fences of the periodic writers for a user's quota windows, and decision 87 of 0170 extends them to every partition that names a user.

## Evidence

- Found while recording decisions 90 to 92 of change 0170 on 2026-11-29.
- `changes/0170-budgets/change.md` (revision 25), "BG-9" **User erasure.** (**Charges for a restricted user.**): under decision 89, a charge for a session whose owner's processing is restricted still counts in the session budget of the session's tree and the caps on its path.
- "BG-12" **Ended sessions.**: charges for an ended session are accepted within `budgets.external.maxReportDelaySeconds` while the session's record exists, and refused with `404 RESOURCE_NOT_FOUND` after it is gone, which happens at step 18.
- "BG-9" **Postgres**, **A Redis loss.**, **A replica crash.**, and **A leave.**: the `budget_checkpoints` writer checkpoints every open budget's counters every `quotaSyncIntervalSeconds`; the rebuild after a Redis loss restores a session budget's counters from its checkpoint and the durable records on its first charge; the recovery sweep settles an expired reservation from its durable record; the leader sweep finishes the second step of a release, which writes the released session's hash.
- "BG-9" **No key expiry.**: the leader sweep deletes a session budget's keys once every session of its tree has reached a terminal state. After step 18 deletes the sessions, the sweep has no session rows to read for a recreated hash.
- A session budget is not a partition that names a user, so none of these writers takes the fence of decisions 87 and 89.

## Gap

Between step 16 and step 18, a late charge for one of the user's ended sessions writes the session budget's hash again, and the rebuild that a charge triggers after a Redis loss writes it from the checkpoint and the durable records. At any time after step 16, a checkpoint pass that read the hash before the deletion can write a `budget_checkpoints` row of the deleted budget, and the leader sweep can finish a release whose second step had not run. The recreated hash and rows hold session identifiers of the user's sessions and are no partition that the verification of decision 90 checks after it has run. A hash recreated after step 18 has no session row from which the leader sweep can tell that its tree ended, so it can stay indefinitely.

## Suggested resolution

The owner decides, and a records step writes the answer into 0170 (step 0170.S1, with the ingestion part in 0170.S6) and names the §12.8 statements it changes. Options:

- (a) The session budget's `budgets` row is the fence: every writer of a session budget's hash or rows, charge ingestion, the reservation and settlement scripts, the checkpoint writer, the rebuild, the recovery sweep, and the leave finisher, writes only inside a Postgres transaction that reads that row under a shared row lock and writes nothing when the row is gone, and step 16 deletes the `budgets` row first under an exclusive lock and the hash and the other rows after it. This keeps decision 89's rule that a restricted user's charge counts in its session budget while the budget exists. Recommended.
- (b) Extend the fence of decisions 87 and 89 to every session budget whose holder session belongs to a user whose processing is restricted or whose erasure completed: charge ingestion counts a restricted user's charge in no session budget, which amends decision 89, and the checkpoint writer, the rebuild, the recovery sweep, and the leave finisher skip such a session budget.
- (c) State the residue as a limit in §12.8, with a leader sweep that deletes any session budget hash whose holder session no longer exists.
