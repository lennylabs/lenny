---
id: DTREE-I7
status: open
kind: spec-defect
severity: low
requirements: []
---

# A tree terminate on a root that handed off does not reach its successor

## Specification

Change 0146 (session lifecycle), revision 25:

- "Force-terminate and tree terminate" in SL-9: `POST /v1/admin/sessions/{rootId}/terminate-tree` "closes each descendant of the root at once by the close rule whatever `onParentEnd` holds, and also reaches each session transferred in the tree". "On a root that has already ended, the route closes each remaining non-terminal descendant at once and answers `200` with the count it closed."
- "Hand-off" in SL-7 and SLR-30: a root that releases a child with `handoff: true` ends `completed` with `successorSessionId` naming the released session.
- "Sessions that left their parent" in SL-9: "A released session is a root. No cascade, force-terminate, or tree terminate of its former tree reaches it."

## Evidence

- `tests/formal/sessionlifecycle/SessionLifecycle.tla`: `Handoff` releases the child with `ReleaseIn`, so the successor's parent link is empty, and `TreeTerminate` on an ended root records `closes_descendants` and reaches only the sessions whose parent links lead to that root. The successor and its subtree are outside the route's reach.
- Change 0166 "DP-2" keeps the route and cites SL-9; neither change states whether the route follows `successorSessionId`.
- Found by the review of step 0175.S2 on 2026-11-28. The gap predates the redesign of decisions 4 to 15 of change 0175.

## Gap

A tenant administrator who terminates a tree by the identifier of a root that handed off closes nothing of the work that continues under the successor: the root is terminal, its successor is a root of its own, and the route answers `200` with a count of zero. The text does not say whether the route follows the hand-off or whether the administrator terminates the successor's tree by its own identifier.

## Suggested resolution

The owner decides between (a) the route follows `successorSessionId` from an ended root and terminates the successor's tree as well, recording each successor it reached in the audit event, and (b) the route stays on the tree it names, and SL-9, 0166 "DP-2", and the administrator guide state that a handed-off tree is terminated by the successor's identifier, which the ended root's `successorSessionId` names. 0146.S4, which lands the hand-off, and 0166.S1, which lands the route, carry the outcome.
