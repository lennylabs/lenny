---
id: DTREE-I2
status: closed
kind: spec-defect
severity: medium
requirements: []
change: 0175.S2
closed: fixed
closed-by: 0175.S2
---

# A leave keeps descendants blocked under a session that is no longer their ancestor

## Specification

Change 0146 (session lifecycle), revision 24, "Sessions that left their parent" in SL-4: "A leave of a `blocked` session recomputes its nearest paused ancestor in its new position." "Row fields" in SL-1: `paused_ancestor_id` is "set on a `blocked` session to its nearest paused ancestor". Change 0166 "Leaving the parent" in DP-2: a released session's "own children ... move with it", and a transferred session is re-linked to its root.

## Evidence

- `tests/formal/sessionlifecycle/`, configurations `chain3_leave.cfg` and `chain4_leave.cfg`: `BlockedUnderPausedAncestor` fails (counterexample R2 in `changes/0175-session-lifecycle-model/change.md`). Trace: the root's client suspends root r while a's child b is in setup, so a is `blocked`; it resumes a directly; b's setup commits and lands `blocked` under r; the root's client releases a; b stays `blocked` with `paused_ancestor_id` naming r, which is in another tree.
- An exploration run reached the same with a in `resume_pending` after a pod loss in place of the direct resume. A transfer past a paused session between the root and the former parent leaves the same kind of pointer.
- Found by step 0175.S1 on 2026-11-27.

## Gap

Only the leaving session is re-pointed. A descendant whose `paused_ancestor_id` names a session above the leaving one stays `blocked` while every session above it is live, until the former ancestor resumes, when the tree resume reaches into another tree, or until `maxSuspendedSessionSeconds` expires it.

## Suggested resolution

Settled on 2026-11-28 by decision 11 of change 0175 (the owner's "5: ok", which supersedes LS-4 (a), open decision O7): a leave is refused while any session in the leaving subtree is `blocked`, so a leave changes no `paused_ancestor_id`. Step 0175.S2 records it in 0146 revision 25 (L55, SLR-33) and 0166 revision 20 (DPR-16), and the issue closes when that step lands. 0166.S1 builds the refusals with `session.transfer`, `session.release`, and the root's client's leave routes, so no leave lands on `main` without them, and 0146.S4 lands the text of "SL-4" and "SL-9" on the reach over a session that left its parent (0146 revision 26). The owner narrowed that refusal on 2026-11-28 with "LS-11: ok" (decision 18 of change 0175, 0146 L66): a leave is refused only while the subtree holds a `blocked` session whose `paused_ancestor_id` names a session outside it, which still changes no `paused_ancestor_id`.
