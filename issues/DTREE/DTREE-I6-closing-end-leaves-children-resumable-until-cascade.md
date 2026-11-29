---
id: DTREE-I6
status: open
kind: spec-defect
severity: medium
requirements: []
---

# A descendant of an ended session can be lifted, act, or leave the tree before the cascade closes it

## Specification

Change 0146 (session lifecycle), revision 26:

- "A paused session that ends (L52)" in SL-9: a session that ends while paused "records `closes_descendants`, and the cascade closes every non-terminal descendant at once by the close rule", and a cascade a crash interrupted, the backlog sweep, and the orphan cleanup job close a non-terminal child of a session that carries the flag "rather than resume it".
- "Terms", nearest paused ancestor: "A terminal session is no paused ancestor (L52)."
- SLR-31: a force-terminate, a tree terminate, and an end while paused "close every descendant at once whatever `onParentEnd` holds".
- SLR-33: a session leaves "while its parent link names a non-terminal session".

## Evidence

- `tests/formal/sessionlifecycle/`, configuration `chain2_closing.cfg`: `NoLiftUnderClosingEnd` (P19) fails (counterexample R7 in `changes/0175-session-lifecycle-model/change.md`). Trace on the chain r, a: r's runtime creates a; the root's client suspends r; a's setup commits and lands `blocked` under r; the root's client cancels r, which ends with `closes_descendants`; the root's client resumes a, whose nearest paused ancestor is now none, so a becomes `idle` with its held task before the cascade's write closes it.
- The review of branch `change/0175.S2-paused-subtree-redesign` on 2026-11-28 found the window wider. After a force-terminate, a tree terminate, a `close_all` end, or an end while paused of a session r, every intermediate descendant stays live with no paused ancestor until the cascade reaches it. On the chain r, a, b, after `ForceTerminate(r)` and before the cascade closes a, a's runtime releases b (`session.release`) or the root's client releases b (`POST /release`): the leave checks only b's own parent, a, which is not terminal, so b becomes a root and escapes the force-terminate. This is counterexample R6 of step 0175.S1 at depth two; the second round of 0175.S2 restated the model's L2 over the descendants a session had when it ended, so `chain3_end_leave` checks it. In the same window a can create children, open turns, and send messages, and the root's client can resume or message any descendant.
- The cascade closes each child in a write of its own after the parent's terminal write (`cascadeToChildren` in `pkg/gateway/core/session/sessionserver/usage.go` on `main`).
- Found by step 0175.S2 on 2026-11-28 and widened by the review of its branch the same day.

## Gap

Nothing refuses a lift, a turn-opening message, a platform operation, a send, a setup commit to a live state, or a leave of a session whose ancestor further up the path has ended, between the ancestor's terminal write and the cascade's write that reaches the session.

## Suggested resolution

Open decision O11 of change 0175, as revised on 2026-11-28: (a) a predicate "under an ended ancestor", read under 0146's "Serialization" rule, that refuses each of those steps with `409 INVALID_STATE_TRANSITION`, triggers no blocking walk, and closes such a session at its setup or restore commit (recommended); (b) count a terminal session that carries `closes_descendants` as a paused ancestor until its cascade finishes and check a live `close_all` end the same way; or (c) state the window in 0146 "Limits".
