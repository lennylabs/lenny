---
id: TIMEOUT-I2
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0146.S1
---

# The frozen clocks of perChildMaxAge and maxAwaitingClientActionSeconds are not built

## Specification

Change 0146 (session lifecycle), revision 25, "Frozen clocks" in SL-10 (L50, decision 5 of change 0175): a session's `perChildMaxAge` and `maxAwaitingClientActionSeconds` clocks stop while it has a nearest paused ancestor or is `suspended`, whatever the suspension's cause. Each row records `clock_frozen_since` and `clock_frozen_total`, each write at a freeze edge updates them, a nested ancestor resumed while a higher one stays paused leaves the clocks below it frozen, and the backlog sweep repairs an edge that a crash missed, counting the time before the repair as frozen from the time recorded on the suspension root's row. SLR-21 states the requirement.

## Evidence

- `spec/06_warm-pod-model.md` §6.2 "Interaction with other timers during podless suspension" and "`suspended → expired` trigger mechanism", and `spec/07_session-lifecycle.md` §7.2's `suspended → expired` transition, state that `perChildMaxAge` keeps running during a suspension.
- §7.3 "`awaiting_client_action` semantics" starts `maxAwaitingClientActionSeconds` fresh on entry to the state and stops it under no pause.
- The watchdog in `pkg/gateway/core/session/watchdog/watchdog.go` expires sessions on wall-clock deadlines, and the session row in `pkg/session/sessionrow/sessionrow.go` has no frozen-time fields.
- Recorded by step 0175.S2 on 2026-11-28 from the second adversarial review of the redesign (correctness H2), which found that the freeze needs a durable mechanism rather than a computation at expiry time.

## Gap

Nothing in the tree records when a session's clocks were frozen, so the build of 0146.S1 owes the row fields, the writes at each freeze edge in the suspension walk, the landing in `blocked`, the direct suspension, the resume, and the tree resume, the expiry computation that leaves out the frozen time, and the sweep's repair, with the specification statements above rewritten.

## Suggested resolution

Step 0146.S1 builds the mechanism with the specification edits of the §6.2, §7.2, and §7.3 rows of 0146 "Specification changes", and its `unit` and `chaos` tests cover each edge and a crash between the suspension root's write and the descendant writes. 0166.S2 reads the same frozen time for `perChildMaxAge`. Under 0146 revision 26 the frozen interval is a property of the session's own row, opened and closed only by writes to that row ("Frozen clocks" in SL-10), so a move of an ancestor to `resume_pending` or `awaiting_client_action`, or its end, leaves the descendants' clocks frozen until the tree resume writes their rows; the build follows that rule. The owner answered open decision SL-Q16 of change 0146 on 2026-11-28 with "(a)", recorded as L63 in 0146 revision 27: the frozen interval also opens at the write that records a session's `suspension_requested` and closes at the write that clears it, so a suspended top-level session in `awaiting_client_action` does not expire on its client-action clock, and `maxSuspendedSessionSeconds` counts from the request; the build covers those edges as well, with the §6.2 `suspended → expired` statements and §7.3 "`awaiting_client_action` semantics" **Expiry:** rewritten.
