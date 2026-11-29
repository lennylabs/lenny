---
id: DTREE-I6
status: open
kind: spec-defect
severity: medium
requirements: []
---

# A child of a session that ended while paused can be lifted before the cascade closes it

## Specification

Change 0146 (session lifecycle), revision 25:

- "A paused session that ends (L52)" in SL-9: a session that ends while paused "records `closes_descendants`, and the cascade closes every non-terminal descendant at once by the close rule", and a cascade a crash interrupted, the backlog sweep, and the orphan cleanup job "close a non-terminal child of a session that carries the flag, rather than resume it".
- "Terms", nearest paused ancestor: "A terminal session is no paused ancestor (L52)."
- SLR-31: a force-terminate, a tree terminate, and an end while paused "close every descendant at once whatever `onParentEnd` holds".

## Evidence

- `tests/formal/sessionlifecycle/`, configuration `chain2_closing.cfg`: `NoLiftUnderClosingEnd` (P19) fails (counterexample R7 in `changes/0175-session-lifecycle-model/change.md`). Trace on the chain r, a: r's runtime creates a; the root's client suspends r; a's setup commits and lands `blocked` under r; the root's client cancels r, which ends with `closes_descendants`; the root's client resumes a, whose nearest paused ancestor is now none, so a becomes `idle` with its held task before the cascade's write closes it.
- The cascade closes each child in a write of its own after the parent's terminal write (`cascadeToChildren` in `pkg/gateway/core/session/sessionserver/usage.go` on `main`), so the window exists for a force-terminate and a tree terminate as well. A child in a setup state commits to `running` in the same window.
- The liveness properties L1 and L2 hold: the cascade closes the resumed child afterwards.
- Found by step 0175.S2 on 2026-11-28.

## Gap

The redesign closes the subtree of a session that ends while paused "at once", and the gateway does not resume the leftovers, but nothing stops the root's client from resuming or messaging such a child, or a setup commit from landing it `running`, between the parent's terminal write and the cascade's write.

## Suggested resolution

Open decision O11 of change 0175: treat a terminal session that carries the flag as a paused ancestor until its cascade finishes, so the lift is refused with `409 ANCESTOR_PAUSED` and a setup or restore commit lands `blocked` (recommended); refuse the lift with `409 INVALID_STATE_TRANSITION`; or state the window in "Limits".
