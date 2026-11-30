---
id: DTREE-I5
status: closed
kind: spec-defect
severity: medium
requirements: []
change: 0175.S2
closed: fixed
closed-by: 0175.S2
---

# A leave that commits between a parent's end and the cascade takes the session out of a force-terminate

## Specification

Change 0146 (session lifecycle), revision 24: SLR-31, "A force-terminate of the parent, and a tree terminate, close every descendant at once whatever `onParentEnd` holds"; "Sessions that left their parent" in SL-9, "A transferred session is no longer its former parent's child, so its former parent's end ... does not reach it". Change 0166 DPR-16: a session leaves "only while the grant that governs the call is present", and "the grant that governs a call of the root's client through the REST route is the root's".

## Evidence

- `tests/formal/sessionlifecycle/`, configuration `chain3_end_leave.cfg`: `ForceReachesDescendants` fails (counterexample R6 in `changes/0175-session-lifecycle-model/change.md`). Trace on the chain r, a, b: an operator force-terminates a; before the cascade closes b, the root's client releases b, which becomes a root; b keeps running. A transfer to the live root has the same effect.
- `cascadeToChildren` and `cancelNodeGuarded` in `pkg/gateway/core/session/sessionserver/usage.go` close each child in a write of its own after the parent's terminal write, so the window exists in the code's design.
- Found by step 0175.S1 on 2026-11-27.

## Gap

The text does not say whether a leave may commit after the session's parent has ended. When it may, a force-terminate or a tree terminate does not stop every descendant the session had when it ended.

## Suggested resolution

Settled on 2026-11-28 by decision 10 of change 0175 (the owner's answer "(a)" to LS-7, open decision O10): a leave whose parent link names a terminal session is refused with `409 INVALID_STATE_TRANSITION`, whatever ended the parent. Step 0175.S2 records it in 0146 revision 25 (L54, SLR-33) and 0166 revision 20 (DPR-16), and the model's `chain3_end_leave` held L1 and L2 under it as they were then stated, over the children at each step. The review of the branch found that the parent-link check misses a grandchild: after an end of r and before the cascade closes a, a grandchild b can still leave, so the window recurs at depth two. The second round of 0175.S2 records that case under open decision O11 of change 0175 and DTREE-I6, with L2 restated over the descendants a session had when it ended, and decision 16 of change 0175 (the owner's "(a)" of 2026-11-28) settles it by refusing a leave of a session under an ended ancestor (0146 L61, SLR-34). This issue, the leave from an ended parent, closes when step 0175.S2 lands. 0166.S1 builds the refusal with `session.transfer`, `session.release`, and the root's client's leave routes, so no leave lands on `main` without it, and 0146.S4 lands the text of "SL-4" and "SL-9" on the reach over a session that left its parent (0146 revision 26).
