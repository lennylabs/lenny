---
id: DTREE-I3
status: closed
kind: spec-defect
severity: medium
requirements: []
change: 0175.S2
closed: fixed
closed-by: 0175.S2
---

# A parent's transfer of a blocked child lifts a pause that only the root's client may lift

## Specification

Change 0146 (session lifecycle), revision 24:

- "Sessions that left their parent" in SL-4: "A transferred session is re-pointed to its nearest paused ancestor on the path from the root, and when that path holds none it resumes through resume admission".
- "Who suspends and who lifts" in SL-4: "Only the root's client lifts a suspension".
- SLR-5: "No message from a session in the tree, and no system message, moves a session out of `suspended` or `blocked`."

## Evidence

- `tests/formal/sessionlifecycle/`, configuration `chain4_leave.cfg`: `OnlyRootClientLifts` fails (counterexample R3 in `changes/0175-session-lifecycle-model/change.md`). Trace on the chain r, a, b, c: the root's client suspends a; it resumes b directly; b's runtime creates c, which lands `blocked` under a; b transfers c, whose new path is r alone, so c resumes while a is still suspended.
- Found by step 0175.S1 on 2026-11-27.

## Gap

A parent session, which has no operation to suspend or resume a child (L12), resumes a child paused under a suspension of the root's client by transferring it.

## Suggested resolution

Settled on 2026-11-28 by decisions 4 and 6 of change 0175 (LS-5 and the owner's "6: (b)", open decision O8): a session that has a nearest paused ancestor or is itself paused cannot leave, and a parent under a paused ancestor performs no operation on another session. Step 0175.S2 records it in 0146 revision 25 (L49, L51, SLR-13, SLR-33) and 0166 revision 20 (DPR-16), and the issue closes when that step lands. 0166.S1 builds the refusals with `session.transfer`, `session.release`, and the root's client's leave routes, so no leave lands on `main` without them, and 0146.S4 lands the text of "SL-4" and "SL-9" on the reach over a session that left its parent (0146 revision 26).
