---
id: DTREE-I4
status: closed
kind: spec-defect
severity: low
requirements: []
change: 0175.S2
closed: fixed
closed-by: 0175.S2
---

# SLR-28 claims more than the re-pointing it states gives

## Specification

Change 0146 (session lifecycle), revision 24, SLR-28: "When a `blocked` session ends, every session whose `paused_ancestor_id` names it is re-pointed to the ended session's own `paused_ancestor_id`, so no `blocked` session is left under a terminal session that is not `ended_suspended`." "A blocked session that ends" in SL-9 adds the safety net: "backlog resume recomputes the nearest paused ancestor of a `blocked` session whose `paused_ancestor_id` names a terminal session that is not `ended_suspended`."

## Evidence

- `tests/formal/sessionlifecycle/`: the invariant `NoBlockedUnderEndedSession`, which states the second half of SLR-28, fails (counterexample G1 in `changes/0175-session-lifecycle-model/change.md`). Trace: the root's client suspends root r, and child a becomes `blocked` under r; the root's client resumes r by a message, so r is `idle`; before the tree resume reaches a, the root's client cancels r. r ended from `idle`, not from `blocked`, so nothing re-points a, and a is `blocked` under a terminal r that is not `ended_suspended`.
- The safety net of SL-9 resumes or re-points a, and the model's liveness property `TreeResumeReachesBlocked` holds with it.
- Found by step 0175.S1 on 2026-11-27.

## Gap

The "so no `blocked` session is left under ..." clause of SLR-28 does not follow from the re-pointing it states, because a session's `paused_ancestor_id` can name an ancestor that became live and then ended before the tree resume reached the session. A test written from SLR-28 alone would fail on this ordering.

## Suggested resolution

Settled on 2026-11-28 by decision 7 of change 0175 (M6 "(a)", widened by "1-3: ok"): a session that ends while paused closes its descendants at once, `ended_suspended` leaves, and SLR-28 is rewritten to state that a `blocked` session whose pointer names a session that ended live is returned by the tree resume or backlog resume. Step 0175.S2 records it in 0146 revision 25 (L52, SLR-28, SL-9), and the issue closes when that step lands.
