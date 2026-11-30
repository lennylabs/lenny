---
id: DTREE-I1
status: closed
kind: spec-defect
severity: medium
requirements: []
change: 0175.S2
closed: fixed
closed-by: 0175.S2
---

# The tree terminate states neither the root's terminal state nor its effect on a tree whose root already ended

## Specification

Change 0146 (session lifecycle), revision 24, "Force-terminate and tree terminate" in SL-9: a `tenant-admin` terminates a tree of its own tenant with `POST /v1/admin/sessions/{rootId}/terminate-tree`, "which writes the same audit event as a force-terminate, closes each descendant of the root at once by the close rule whatever `onParentEnd` holds, and also reaches each session transferred in the tree" (SLR-31). Change 0166 "Ending a tree" in DP-2 keeps the route.

## Evidence

- Neither 0146 nor 0166 states the terminal state the route records on the root. A force-terminate records `failed` with `FORCE_TERMINATED` (SL-2; §24.11; `ForceTerminator.ForceTerminate` in `pkg/gateway/core/session/sessionserver/force_terminate.go`).
- Neither states what the route does when the root has already ended while descendants run under `let_finish` or stay `blocked` under an `ended_suspended` root (SL-9).
- The model under `tests/formal/sessionlifecycle/` ends the root `failed` and applies the route to an ended root; both are defaults of the model (`TreeTerminate` in `SessionLifecycle.tla`).
- Found by the review of step 0175.S1 on 2026-11-27.

## Gap

Step 0166.S1, which builds the route, has no rule for the root's state or for an ended root.

## Suggested resolution

Settled on 2026-11-28 by decision 8 of change 0175 (the owner's answer to LS-2, open decision O5): the root ends `cancelled` with the reason `TREE_TERMINATED`, and on a root that has already ended the route closes the remaining descendants and answers `200` with the count. Step 0175.S2 records it in 0146 revision 25 (L53, SL-9) and 0166 revision 20 ("Ending a tree" in DP-2), and the issue closes when that step lands; 0166.S1 and 0146.S1 build it.
