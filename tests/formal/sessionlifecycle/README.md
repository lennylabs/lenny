# Session lifecycle model

`SessionLifecycle.tla` is a TLA+ model of the session state machine of change 0146 (`changes/0146-session-lifecycle/`), as its revision 25 states it: revision 24, with the rules that decision 1 of change 0175 moved into it from change 0166 (`changes/0166-delegation-primitives/`), and the redesign under which a paused ancestor binds its whole subtree, which decisions 4 to 15 of change 0175 record and step 0175.S2 applied to the model, with the fixes of the review of that step: the frozen clocks as a row field, the return state kept on a suspended row, the `awaiting_client_action` child event at the return from `blocked`, the `let_finish` cascade of a child with a resume notice due, and the liveness of the cascade over the sessions each session had at its end; and with revision 27 of change 0146, which records the owner's answers of 2026-11-28 to the open decisions of that review: a session under an ended ancestor (L61, decision 16 of change 0175), a descendant that carries its own `suspension_requested` under a walk (L62), and the clocks of a session that carries `suspension_requested` (L63). Change 0175 (`changes/0175-session-lifecycle-model/`) builds the model, and its `change.md` records the results and the counterexamples.

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. A change that edits a rule the model describes updates the model and reruns it, as decision 2 of change 0175 states.

## Sources the model was read against

| Source | Branch | Commit |
| :-- | :-- | :-- |
| Change 0146, revision 25 ("SL-1" to "SL-12", SLR-1 to SLR-33, L49 to L60), with the amendments of the review of step 0175.S2 (the frozen clocks over the row, the return state of a `suspended` row, the `awaiting_client_action` child event at the return, and the `let_finish` child with a resume notice due), and revisions 27 and 28 (SLR-34, L61 to L63, L66, and L68; L65 concerns budget suspension and L67 client tools, which the model leaves out) | `change/0175.S2-paused-subtree-redesign` | the commit of step 0175.S2 that updates this model, the commit of its review round, and the commit that applies the owner's answers |
| Change 0146, revision 30 (L69: a session in `awaiting_client_action` holds no place under the caps, decision 22 of change 0175) | `records/0175-o16-o17` | the commit that applies decision 22 to this model |
| Change 0166, revision 23 ("DP-1", "DP-2" "Leaving the parent", "DP-3", "DP-4") | `change/0175.S2-paused-subtree-redesign` | the same commits |
| Change 0146, revision 24, and change 0166, revision 19, which step 0175.S1 read | `change/0175.S1-session-lifecycle-model` | the commit that added this model |
| §6.2, §7.2, §8.10, §11.1, §15.1, and §24.11 of the specification, and the session server, watchdog, and orphan cleanup code | `main` | `cf4cb5480` |

None of the states `idle`, `dormant`, or `blocked`, the tree suspension, the close rule, `onParentEnd`, the tree terminate, or the leaves is built on `main`; steps 0146.S1, 0146.S2, 0146.S4, 0166.S1, and 0166.S2 build them. A change that lands a different version of these rules compares it with the revisions above and edits the model where they differ.

## Plain TLA+

The module is plain TLA+ rather than PlusCal. Most rules of the state machine are guards over the tree: the nearest paused ancestor of a session, the running descendants of an idle session, the counts of the concurrency caps and of a parent's parallelism, and the descendants a suspension blocks in one call. Each is an operator over the whole session table, which plain TLA+ states directly and PlusCal does not make shorter. One action is one guarded row write of the gateway, or one call that the text says returns after its row writes, so there are no intermediate labels for PlusCal to describe. Without a translation there is no committed translation to keep current, so `run.sh` has no translator step.

## What the model covers

### Sessions and the tree

Each configuration names a planned tree: `chain2` (r creates a), `chain3` (r creates a, a creates b), `fan3` (r creates a and b), or `chain4` (r, a, b, c in a chain). The root's client has created r, which waits in `idle`; every other session is created by the runtime of its planned parent with `session.create` while that parent is `running`. The parent link of a session is the link the cascade, the tree suspension, and SLR-9 follow; a transfer re-links a session to its root, and a release makes it a root.

A session row holds the fields of "Row fields" in SL-1 that a transition reads: the state, `suspension_cause`, `paused_ancestor_id`, `return_state` (`ret`), `suspension_requested`, `last_turn_end`, `resume_notice_due`, whether `clock_frozen_since` is set (`frz`), and whether the session holds a pod, and the session's `onParentEnd`, whether its parent is its client, whether `perChildMaxAge` applies, `closes_descendants` (`forced`: the session ended by a force-terminate, a tree terminate, or while paused, or the cascade of such an end closed it), and `successorSessionId`. `ret` is `dormant`, `aca` for a session that was in `awaiting_client_action` when the walk blocked it, `aca_unreported` for a session whose retries ran out under a paused ancestor and whose parent has not received the `awaiting_client_action` child event, or `none` for a resume through resume admission; a `blocked` session that becomes `suspended` keeps it. Two ghost fields, which no step reads, record at a session's terminal write the sessions its end is to reach: `ek`, its non-terminal children, and `ed`, its non-terminal descendants when the end closes them at once (a force-terminate, a tree terminate, an end while paused, or an end under `close_all`). The liveness properties L1 and L2 read them. Its inbox is a set of message kinds: `wake` for a message that opens a turn or wakes the session, `nowake` for a child event outside the parent's `wakeOn`, and `rc` for a message of the root's client to a `suspended` session that backlog resume has not acted on. Step 0175.S2 removed `ended_suspended`, which revision 25 retires, and the history flags `direct` and `ld`, which the direct resume and the `dormant` descendant that an external limit left `dormant` needed; neither exists under the redesign.

The setup states `created` to `starting` are one state, `starting`. A session that its parent has not created is `absent`.

### Actions, the text, and the code

The code column names what `main` has today. Every state, transition, and rule of the right-hand columns that the code column calls "not built" is a rule of changes 0146 and 0166 that their steps build.

| Action | Actor | Text | Code on `main` |
| :-- | :-- | :-- | :-- |
| `Create` | runtime of the parent | 0166 "DP-1" `session.create`, with `onParentEnd` equal to or stricter than the parent's (SL-9, SLR-32), the parallelism count, and creation admission (SL-10) | `lenny/delegate_task` in `pkg/gateway/platformtools/mcptools`; no `onParentEnd` ordering and no count of `blocked` |
| `StartCommit` | gateway | SL-2 `starting` rows, SLR-4, and the close at the commit under an ended ancestor (SLR-34) | The `starting → running` write in `pkg/gateway/core/session/sessionserver`; the landing in `blocked` is not built |
| `EndTurn`, `Complete`, `Output`, `Deliver` | runtime, gateway | SL-2 `running` and `idle` rows, the delivery points of SLR-26, the resume notice of SL-3 | `running → completed` in the session server; `idle` and the resume notice are not built |
| `IdleClock`, `WakeDormant` | gateway | SL-6, SLR-9, SLR-17, the `dormant` row of SL-5 | The idle suspension of `sweepIdle` and `idleSuspendable` in `pkg/gateway/core/session/watchdog/watchdog.go`, which writes `suspended`; `dormant` is not built |
| `PodLoss`, `PodRelease`, `RestoreStart`, `RestoreCommit`, `RetriesOut` | gateway | SL-2 retry and restore rows, SL-3 "After a pod loss", SLR-16, SLR-18, the close at a restore commit under an ended ancestor (SLR-34), and the landing in `blocked` of a session whose retries run out that keeps its own `suspension_requested` (L62) | `ReleaseSuspendedPod` in `suspend_release.go`, and the resume driver in `resume_driver.go`; the landing in `suspended` or `blocked` at the commit is not built |
| `RootSuspend` | root's client | SL-4 "Routes" and "Steps", SL-3 "Stopping the turn" | `handleInterrupt` in `interrupt.go` and `transitionInterrupt` in `session_transitions.go`, which suspend one session and no subtree |
| `RootResume`, `RootMsg` | root's client | SL-2 resume rows, SL-5 first column, L45, and the refusals with `409 ANCESTOR_PAUSED` of L49 and with `409 INVALID_STATE_TRANSITION` under an ended ancestor of L61 as guards that leave the state unchanged | `handleResume` in `resume.go`, delivery path 6 of §7.2 (any message resumes a suspended session) |
| `Backlog` | gateway, on the root's client's message | SL-5 "Backlog resume", L49 and L61: only a session with no paused ancestor and no ended ancestor | `ResumeBacklog` in `suspended_backlog.go`, which reads no ancestor |
| `RootClose`, `RootCancel` | root's client | SL-7 close rule (SLR-8), `DELETE` | `transitionTerminate`, which writes `completed`, and `handleDelete`, in `session_transitions.go` |
| `ParentSend`, `ParentClose` | runtime of the parent | 0166 "DP-1" `session.send` and `session.close`, SL-5 second column, SLR-13, SLR-34 | The gateway-hosted delegation tools in `mcptools`; `session.send` and `session.close` are not built |
| `ParentTransfer`, `RootTransfer`, `ParentRelease`, `RootRelease`, `Handoff` | parent or root's client | 0166 "Leaving the parent" in "DP-2", DPR-16; SL-4 "Sessions that left their parent", SL-7 "Hand-off", SL-9, SLR-33 (no leave under a pause, with a `blocked` session in the subtree paused from outside it, from an ended parent, or under an ended ancestor) | Not built |
| `Repoint`, `AncestorLive`, `Unfreeze` | gateway | SL-2 `blocked` rows, SL-4 "Resuming a tree" with the return states of L60, SL-8 (the `awaiting_client_action` child event at the return), SL-9 "A `blocked` session under an ancestor that ended live", SL-10 "Frozen clocks", SLR-6, SLR-28 | Not built |
| `Sweep`, `SweepStamp` | gateway | SL-4 "A partial suspension", SL-10 "Frozen clocks", SLR-20 | `ResumeBacklog` and `BacklogRechecker` in `suspended_backlog.go` resume suspended sessions; the sweep that blocks descendants and repairs a missed freeze edge is not built |
| `ExtLimit` | gateway | SL-4 "External limit suspension", L42 | Not built |
| `Expire` | gateway | SL-10 "Timers", "A child's age", and "Frozen clocks", SLR-21; the age and client-action expiries read the row's frozen interval | The watchdog sweeps in `watchdog.go`, among them `expireIdle`, `sweepResumePending`, and the `suspended` expiry |
| `Fail`, `ForceTerminate` | gateway, operator | SL-2, SL-9 "Force-terminate and tree terminate", SLR-31 | `ForceTerminator.ForceTerminate` in `force_terminate.go`, which writes `failed` with `FORCE_TERMINATED` and runs the terminal pipeline |
| `TreeTerminate` | tenant administrator | SL-9, SLR-31, the route of 0166 "DP-2" | Not built |
| `Cascade`, `CascadeTimeout` | gateway | SL-9 "Order", "`onParentEnd`", and "A paused session that ends" (L52), SLR-10, SLR-25, SLR-31 | `cascadeToChildren` and `cancelNodeGuarded` in `usage.go`, which apply `cascadeOnFailure` level by level, cancelling each child, from a listing taken after each terminal write; the orphan cleanup in `pkg/gateway/platformtools/orphancleanup` |

### Abstraction choices

- **Atomic steps.** A suspension call writes the suspension root's row and every descendant's row in one step, because SL-4 "Routes" states that the call returns once they are written and "Across replicas" serializes each row with a compare-and-set. A coordinator crash between step 1 and step 2 of "Steps" is a suspension that writes the root's row alone (`MaxCrash`), which the backlog sweep finishes. The forwarded turn stops, the egress halt, the seal, and the checkpoint of SL-3 are not steps of their own: their outcome is the pod the paused session holds, and `PodRelease` releases it at any later point.
- **The cascade.** Each child of a terminal parent is closed in a step of its own, as `cascadeToChildren` closes one child per write, so a child can act between its parent's end and its own close.
- **Admission.** Resume admission and creation admission are one check against `Cap`, the tenant's concurrency cap over the counted states of SL-10, which leave out `awaiting_client_action` under L69 of change 0146 (decision 22 of change 0175). The budget admission of 0170 is left out. A message from the root's client that admission refuses is answered with `429` and changes nothing; a parent's message is held, except a `session.send` to a child in `awaiting_client_action`, which admission refuses with `429` and which changes nothing. A message of the root's client that lifts a paused session whose return state is `awaiting_client_action` moves it on to `resume_pending`, so that lift passes admission, while a resume that returns it to `awaiting_client_action` passes none.
- **Time.** No clock is modelled. Each timer of SL-10 is an action that may fire while its rule allows it. `maxResumeWindowSeconds` and the `resuming` watchdog are `RetriesOut`. With the expiry timers off, `AgeOut` stands for `maxSessionAge` of a `running` or `idle` session (`WithSessionAge`) `AcaOut` for `maxAwaitingClientActionSeconds` of a session in `awaiting_client_action` whose clock runs (`WithAcaExpiry`), and `SuspendOut` for `maxSuspendedSessionSeconds` of a `suspended` or `blocked` session (`WithSuspendExpiry`). A raise of `perChildMaxAge` by `session.set_limits` moves a deadline and changes no state, so the model covers it through `Expire`, which may fire at any instant of a child's life.
- **Messages.** Turn content is not modelled. A message that opens a turn is the inbox kind `wake`, and a child event outside `wakeOn` is `nowake`. The only `nowake` events are expiries when `WakeOnExpired` is `FALSE`.
- **The root's client.** One principal owns every root, as a released session remains a root of the same principal, so one actor acts as the root's client of every tree.
- **Turn ends.** An end-of-turn message that carries `error` is not modelled: every rule the model reads treats `last_turn_end: error` as it treats `cut`, so `cut` stands for both.
- **Under an ended ancestor.** `ClosingAnc` is the predicate of L61 as L68 settles it (decisions 16 and 19 of change 0175): a terminal ancestor on the path that carries `forced` or ended under `close_all`. The guards of `Create`, the parent's operations, the leaves, `RootResume`, `RootMsg`, `Output`, `Deliver`, `WakeDormant`, `AncestorLive`, `Backlog`, `Sweep`, and `SweepStamp` refuse such a session, `SuspendIn` writes nothing on it, and `StartCommit` and `RestoreCommit` close it by the close rule, passing `forced` on when an ancestor carries it. An end under `let_finish` is no ended ancestor, and the `let_finish` cascade keeps its rows. A session under an ended ancestor whose retries run out lands as any other, and the cascade closes it.
- **A descendant with its own request.** Under L62 the walk blocks a session in `awaiting_client_action` that carries `suspension_requested`, keeping the request (`Blockable`), and a lift returns it to `awaiting_client_action` still holding it (`LiftTo`); a message of the root's client that lifts a session returned in this way with an external limit's request is held there (`MsgLiftIn`).
- **Defaults where the text is silent.** A paused session that holds its pod passes resume admission's caps at its resume on that pod, because the caps already count it (L57).
- **Frozen clocks.** The frozen interval is a row field, `frz`, written only at writes to that row ("Frozen clocks" in 0146 "SL-10" as the review of step 0175.S2 restates it). It is set by the suspension walk's write of every non-terminal descendant of the suspension root (`SuspendIn` with the whole walk), by the write that records a session's `suspension_requested` (`RootSuspend` and `ExtLimit`, L63), by the session's own move to `suspended` (`RootSuspend`, `ExtLimit`, and `RestoreCommit` with a requested suspension), by each landing in `blocked` (`StartCommit`, `RestoreCommit`, `RetriesOut`, and `Sweep`), and by the sweep's repair of a non-terminal session under a paused ancestor whose row lacks it (`SweepStamp`). It is cleared by the write that returns or resumes the row (`AncestorLive`, and the lifts of `RootResume`, `RootMsg`, and `Backlog`), by the root's client's resume of a session in `awaiting_client_action` or of a requested suspension (`RootResume`), by a setup or restore commit that finds no paused ancestor, by the tree resume's write of a session that the walk froze without pausing it once it finds no paused ancestor (`Unfreeze`), and by the terminal write. A session that carries `suspension_requested` stays frozen through each of these until the request is cleared (`LiftTo`, `Unfreeze`, `RetriesOut`, L63), and the expiry of "other" covers its `maxSuspendedSessionSeconds`, counted from the request. A change of another row, such as an ancestor's move to `resume_pending` or `awaiting_client_action` or its live end, changes no `frz`, so a `blocked` session whose ancestor was resumed without a pod stays frozen until the tree resume returns it. The age and client-action expiries read `frz`. The sweep's repair counts the time before it as frozen from the time recorded on the suspension root's row; time is not modelled, so that count is not checked.
- **Return states.** A lift returns a paused session to the state its row records, a `suspended` one included: `dormant` with no restore and no admission, `awaiting_client_action` through resume admission, or `idle` with a pod and `resume_pending` without one (`LiftTo`). A lifting message of the root's client is then handled as a message to that state: it wakes a session returned to `dormant` through `WakeDormant`, and moves one returned to `awaiting_client_action` on to `resume_pending` (`MsgLiftIn`). The direct resume of a `blocked` session with no paused ancestor left follows the same rule.
- **The `awaiting_client_action` child event.** A session whose retries run out under a paused ancestor lands `blocked` with `ret = "aca_unreported"` and sends no child event; its parent receives the event at the return to `awaiting_client_action` (`LiftIn`). A session that was already in `awaiting_client_action` when the walk blocked it has `ret = "aca"` and sends no second event at the return.
- **A `let_finish` child with a resume notice due.** An `idle` child of an ended `let_finish` parent whose resume notice is due is treated as the `running` child the notice resumes: the cascade leaves it, the delivery point opens the notice's turn, and the child finishes it or `cascadeTimeoutSeconds` expires it.
- **Writes that serialize.** A leave, a parent's operation, and backlog resume are each one step that computes the nearest paused ancestor in its write. The model never splits an operation into a check and a later commit, so it does not check the orderings that "Serialization" in 0146 "SL-4" rules out; the `load_local` tests of the build check them.

### Left out

- **Budget suspension** (L35 to L41, L44). 0170 owns its trigger and its room, and the model includes the two causes `client` and `external_limit`. Under L60 a budget suspension blocks the subtree as the other causes do.
- **The pod holds and the frozen time.** The model states the frozen clocks of L50 as the row field `frz` that the expiry steps read, and the length of a hold as a `PodRelease` step that may fire at any time. The time a frozen interval lasts, and the sweep's count of the time before its repair, are not modelled.
- **Client-tool calls at a suspension** (L67 of 0146, the answer to SL-Q17, under which a suspension withdraws them; SUSP-I2) and the budget path of a `blocked` holder (L65 of 0146, the answer to SL-Q18), with budget suspension as a whole.
- **A tree terminate after a hand-off.** `TreeTerminate` on a root that handed off reaches only the sessions under that root, so the successor, which is a root of its own, and its subtree keep running. The text does not say whether the route follows `successorSessionId`; [DTREE-I7](../../../issues/DTREE/DTREE-I7-tree-terminate-does-not-reach-handoff-successor.md) records the gap, which predates the redesign.
- **The egress halt, the seal, checkpoints, and helper runs** of SL-3 and SL-6, other than through the pod a session holds.
- **Questions, approvals, client tools, and exports.** The close rule's condition on an open call to a client's tool is subsumed by the open turn, as SL-7 states it is under the blocking interface.
- **`sealOnly` and `none` checkpoint policies**, under which a session never becomes `dormant` (SL-6).
- **The disk watch's end** (SL-2, L34), which is a `failed` end like `Fail`.
- **Several replicas.** Each step is one row write that its compare-and-set serializes, so the model has one gateway.
- **A transfer of a root's own child**, which changes only the session's client, since the parent link the model follows already names the root.

## Properties

TLC checks the invariants and the action properties of the safety configurations on every reachable state and step, and the liveness properties of the liveness configurations under `FairSpec`, which assumes weak fairness of `CascadeTimeout`, `Repoint`, and `Sweep`, and strong fairness of `Cascade`, whose `let_finish` case a child moves in and out of, and of `AncestorLive`, whose admission other sessions take and free. `chain2_resume` and `chain3_resume` run under `FairSpecWake`, which adds strong fairness of `Backlog` and `WakeDormant` for L6, weak fairness of `Unfreeze` for L7, weak fairness of `AgeOut`, which stands for the bound `maxSessionAge` puts on the sessions that hold the cap (decision 20 of change 0175, after counterexample R8), and weak fairness of `RetriesOut`, which stands for the bounds `maxResumeWindowSeconds` and the `resuming` watchdog put on `resume_pending` and `resuming`, and of `AcaOut` (decision 22 of change 0175, after counterexample R9), and weak fairness of `SuspendOut`, which stands for the expiry by `maxSuspendedSessionSeconds` of a `suspended` or `blocked` session (decision 23, after counterexample R10).

| Property | Formula | What it states |
| :-- | :-- | :-- |
| P1 | `NoCycle` | The parent links form a forest. |
| P2 | `TerminalStays` | No session leaves a terminal state. |
| P3 | `LegalMoves` | Every change of state is a transition of the SL-2 table, the returns from `blocked` to `dormant` and `awaiting_client_action` of L60 included. |
| P4 | `BlockedUnderPausedAncestor` | A blocked session's `paused_ancestor_id` names one of its ancestors. |
| P5 | `LiveUnderPausedExempt` | No session is `running`, `idle`, `dormant`, or in `awaiting_client_action` while it has a paused ancestor, one that carries its own `suspension_requested` included, except a session under an ended ancestor, which no walk blocks and the cascade closes (SLR-4, L49, L60, L61, L62). |
| P7 | `OnlyRootClientLifts` | A session leaves `suspended` or `blocked` for a non-terminal state only by a step of the root's client, by backlog resume acting on the root's client's message, or by the tree resume after its paused ancestor entered a live state (SL-4 "Who suspends and who lifts", SLR-5). |
| P8 | `SuspensionCutsTurn` | A suspension cuts the open turn and records the resume notice (SL-3, SLR-3). |
| P9 | `IdleKeepsPodForRunningDescendant` | An idle session does not become dormant while a descendant runs (SLR-9). |
| P10 | `CapsHold` | The sessions in the counted states, and the paused sessions that hold a pod, never exceed the cap (SLR-12, L57). |
| P11 | `ParallelismHolds` | A parent's non-terminal children never exceed `maxParallelChildren` (SL-10 "A parent's parallelism", L58). |
| P12 | `CloseRule` | A close records `completed` only for a session with no open turn whose last turn ended with a message (SLR-8). |
| P13 | `OnParentEndOrder` | A child of a `close_all` session is `close_all` (SLR-32). |
| P14 | `FrozenRowState` | The frozen interval follows the row's state: a `suspended` or `blocked` session's clocks are frozen, and so are those of a session that carries `suspension_requested`, and a live or terminal session's are not (SLR-21, L50 over the row, L63). The expiry steps read the interval, so no frozen clock expires a session. |
| P15 | `InboxClosed` | A terminal session's inbox is closed (SLR-10). |
| P16 | `HandoffSuccessor` | A handed-off root ended `completed` and its successor is a root (SLR-30). |
| P17 | `ParentActsOnlyWhenRunning` | A parent creates or acts on a child only while the parent runs, has no paused ancestor, and is not under an ended ancestor (SLR-13, SLR-34, L49, L61). |
| P18 | `NoTurnUnderPausedAncestor` | No session moves to `running` while it has a paused ancestor (SLR-3, SLR-26, L49). |
| P19 | `NoLiftUnderClosingEnd` | No step lifts a paused session under an ended ancestor, at any depth (SLR-31, SLR-34, L52, L61). Revision 26 of the model stated it over the session's parent alone. |
| P20 | `FrozenUnderPausedAncestor` | Every non-terminal session under a paused ancestor, except one under an ended ancestor, which the walk leaves unwritten, has its clocks frozen once the suspension's walk has written its row (steps 5 and 6 of SL-4, L50, L61). |
| P21 | `NoTurnUnderClosingEnd` | No session moves to `running` while an ancestor on its path has ended with the cascade that closes it at once, by `closes_descendants` or `close_all`, at any depth (SLR-34, L61, the window that decision 16 of change 0175 closes). |
| L1 | `ParentEndReachesChildren` | Every session that was a non-terminal child of a session when that session ended ends (SL-9, SLR-31), read from `ek`. |
| L2 | `ForceReachesDescendants` | Every session that was a non-terminal descendant of a session when that session ended by a force-terminate, a tree terminate, or while paused, or under `close_all`, ends (SLR-31, L52), read from `ed`. |
| L3 | `TreeResumeReachesBlocked` | A session blocked under an ancestor that entered a live state, or ended live, leaves `blocked` or moves under another paused ancestor (SLR-6, SLR-28). |
| L4 | `PartialSuspensionCompletes` | A session under a paused ancestor that is live or in `awaiting_client_action`, and not under an ended ancestor, is paused by the sweep (SLR-20). |
| L5 | `BlockedUnderEndedLeaves` | A blocked session whose `paused_ancestor_id` names a terminal session leaves `blocked` (SLR-28, L52). Step 0175.S1 checked this as the invariant P4b, `NoBlockedUnderEndedSession`, which revision 25 replaces. |
| L6 | `HeldWakeWakes` | A dormant session with no paused ancestor that holds a message in its `wakeOn` wakes (L60). |
| L7 | `StampedRowThaws` | A session that the walk froze without pausing it, and that carries no `suspension_requested` of its own, has its frozen interval ended once it has no paused ancestor (SL-10 "Frozen clocks", L63). |

### Fairness per liveness property

TLC's liveness check searches the strongly connected components of the behavior graph, which it reads back from disk, once per branch of the property and against every fairness condition of the specification. `FairSpec` has 15 conditions on the chain of three, 6 of them strong, and `FairSpecWake` had 27, 12 of them strong, before decision 22 of change 0175 added 6 weak ones, and the checks of `chain3_end` and `chain3_resume` did not finish within hours on the workstation. Decision 21 of change 0175, the owner's answer to O17, checks each liveness property of those configurations under a fairness formula of its own, which keeps only the conditions of `FairSpec` or `FairSpecWake` that the property's argument uses, in a configuration of its own with the same constants. The check is sound: every behavior of `FairSpec` or `FairSpecWake` satisfies the smaller set, so a property that holds under the smaller set holds under the full one. A violation under the smaller set is checked against the dropped conditions. When it uses a behavior that a dropped condition excludes, it is spurious, and the condition is added to the set and the property checked again. When no dropped condition excludes it, it is a counterexample.

Two sets of sessions bound the quantifiers. `NonRoot` is every session but r. r never has a parent link, because a transfer re-links another session to r and a release makes a session a root, so r is never `blocked` and has no cascade, and the conditions on its `Cascade`, `CascadeTimeout`, `Repoint`, and `AncestorLive` steps hold in every behavior. `Inner` is the set of sessions with a planned child, which are the only sessions that can be a paused ancestor.

| Property | Formula | Configuration | Conditions | Argument |
| :-- | :-- | :-- | :-- | :-- |
| L1 | `FairL1` | `chain3_end_l1` | Strong fairness of `Cascade` and weak fairness of `CascadeTimeout`, for each session in `NonRoot`: 4 conditions on the chain of three, 2 of them strong. | A child of a parent that ended under `close_all` or with the flag that closes descendants at once has `Cascade` enabled until it ends; `AncestorLive`, `Repoint`, and `Sweep` play no part. Under `let_finish`, `Cascade` is enabled while the child is `dormant`, `idle` with no resume notice due, or in `awaiting_client_action`, and `CascadeTimeout` in every state but `awaiting_client_action`, so one of them is always enabled. The root's client can resume the child from `awaiting_client_action` again and again while its retries run out each time, so `Cascade` is enabled infinitely often without staying enabled, and the property needs its strong fairness, which `FairSpec` gives it. |
| L2 | `FairL2` | `chain3_end_l2` | The conditions of L1: 4 on the chain of three, 2 of them strong. | A recorded descendant is under an ended ancestor, so the cascade of each session between them stays enabled until that session ends, and each session it closes carries the flag down or is `close_all` by P13. A session between them that ends by another step, such as a close by the root's client, under `let_finish` and without the flag, leaves its children to the `let_finish` cascade and `CascadeTimeout`, as for L1. |
| L3 | `FairL3` | `chain3_resume_l3` | Strong fairness of `Cascade` and `AncestorLive` and weak fairness of `Repoint`, for each session in `NonRoot`, and weak fairness of `AgeOut` for each session in `Inner`: 8 conditions on the chain of three, 4 of them strong. | While the session is `blocked` and its paused ancestor stays live, `Repoint` is enabled when another ancestor is paused, and `AncestorLive` when none is and resume admission has room. A live ancestor holds no place while `dormant`, and then the session, which holds no pod when it needs admission, and the third session leave room under the cap of 2, so `AncestorLive` is enabled each time the ancestor is `dormant`. An ancestor that stays `running` or `idle` is ended by `AgeOut`, and under the `close_all` root of the configuration an ancestor that ended leaves the session under an ended ancestor, which the cascade closes. `CascadeTimeout`, `Sweep`, `Backlog`, `WakeDormant`, and `Unfreeze` play no part. |
| L5 | `FairL5` | `chain3_resume_l5` | Strong fairness of `Cascade` for each session in `NonRoot`: 2 conditions on the chain of three, both strong. | Every session is `close_all` under the configuration's root, so a paused ancestor that ended leaves the session under an ended ancestor, and the cascade of each session between them and of the session itself stays enabled until it ends. |
| L6 | `FairL6` | `chain3_resume_l6` | Strong fairness of `WakeDormant` and weak fairness of `AgeOut`, `RetriesOut`, and `SuspendOut`, for each session, and strong fairness of `Cascade` for each session in `NonRoot`: 14 conditions on the chain of three, 5 of them strong. | `WakeDormant` is enabled while the premise holds, the session is not under an ended ancestor, and resume admission has room. The `dormant` session holds no place, so the other two sessions have to hold both places of the cap of 2 for the wake to be refused. A `running` or `idle` session is ended by `AgeOut` while it stays in those states, and a recovering one leaves `resume_pending` and `resuming` by `RetriesOut`, into `awaiting_client_action`, which holds no place under decision 22 of change 0175, or into `blocked`. A paused session that keeps its pod is ended by `SuspendOut` (decision 23 of change 0175, after counterexample R10), which also ends the `suspended` session holding a message of the root's client that made the set gain `Backlog` on the model of decision 22; with `Backlog` kept as well, the check stopped at one hour, so the set drops it. A session under an ended ancestor is closed by the cascade. `AcaOut`, `Backlog`, `Unfreeze`, `AncestorLive`, `Repoint`, `Sweep`, and `CascadeTimeout` play no part. |
| L7 | `FairL7` | `chain3_resume_l7` | Weak fairness of `Unfreeze` for each session: 3 conditions, none strong. | `Unfreeze(d)` is enabled exactly while `StampedFree(d)` holds, so the premise cannot hold for ever. |

L3 and L5 rely on the configuration's `close_all` root: under `let_finish`, a paused ancestor that ended live leaves the session to the tree resume, and the set of L5 would need `AncestorLive` and `Repoint` as well. A set that a new configuration does not suit gives a spurious violation, which the check above finds, and never a false pass. `chain3_end` and `chain3_resume` keep their checks under the full fairness, and the per-property configurations check the same properties on the same constants. `run.sh` passes TLC's option `-lncheck final`, which checks the liveness properties once, after the state space is explored.

Step 0175.S2 removed P6 (`DirectResumeHonoured`), which checked the direct resume of a session under a paused ancestor that L49 refuses, and the constant `AgeStopsInACA`, which chose between two readings of SLR-21 that L50 replaces. The review round of step 0175.S2 replaced the action property `FrozenClocksHold`, which restated the guard of the expiry steps, with the invariants P14 and P20 over the row field `frz`, restated L1 and L2 over the sessions recorded at the end, so that a session that leaves its tree between an ancestor's end and the cascade's write counts, and added P20, P21, and L7. `TerminalStays`, `LegalMoves`, `SuspensionCutsTurn`, `IdleKeepsPodForRunningDescendant`, `CloseRule`, `OnParentEndOrder`, `InboxClosed`, `ParentActsOnlyWhenRunning`, and `NoTurnUnderPausedAncestor` hold by the construction of the guards they restate; they pin each guard to the rule it carries.

## Configurations

Every configuration sets the planned tree (`Shape`), the suspension causes in play (`Causes`), the tenant's cap (`Cap`), `maxParallelChildren` (`MaxPar`), the bounds on suspension calls and external-limit signals (`MaxSuspend`), pod losses (`MaxPodLoss`), leaves (`MaxLeave`), force-terminates, tree terminates, and non-retryable failures together (`MaxKill`), and suspensions whose descendant writes stop after the suspension root's row and that the sweep finishes (`MaxCrash`), whether a root may hand off (`AllowHandoff`), whether the parents' `wakeOn` holds the kind `expired` (`WakeOnExpired`), the root's `onParentEnd` values (`RootOpes`), whether the actor of a step is recorded (`TrackActor`, which `OnlyRootClientLifts` needs), whether the expiry timers fire (`WithExpiry`), whether `maxSessionAge` expires a `running` or `idle` session as the step `AgeOut` when the timers are off (`WithSessionAge`, set in `chain3_resume` and its per-property configurations alone, where `FairSpecWake` makes it weakly fair under decision 20 of change 0175), and whether `maxAwaitingClientActionSeconds` expires a session in `awaiting_client_action` whose clock runs as the step `AcaOut` when the timers are off (`WithAcaExpiry`, set in the same configurations, under decision 22), and whether `maxSuspendedSessionSeconds` expires a `suspended` or `blocked` session as the step `SuspendOut` when the timers are off (`WithSuspendExpiry`, set in the same configurations, under decision 23).

| Configuration | Tree | Causes | Cap, parallelism | Suspensions, pod losses, leaves, kills, crashes | Other | Checks |
| :-- | :-- | :-- | :-- | :-- | :-- | :-- |
| `chain2_client` | r, a | client | 2, 1 | 2, 1, 0, 0, 0 | both root values; expiry | P1 to P21 |
| `chain2_closing` | r, a | client | 2, 1 | 2, 1, 0, 0, 0 | both root values; expiry | P19 and P21 (the case of R7, expected to hold under L61) |
| `chain3_closing_kill` | r, a, b | client | 3, 1 | 1, 0, 0, 1, 0 | both root values; no expiry | P19 and P21 (the window under an ended ancestor after a kill, at depth two, expected to hold under L61) |
| `chain2_extlimit` | r, a | client, external limit | 2, 1 | 2, 1, 0, 0, 0 | both root values; expiry | P1 to P21 |
| `chain2_childage` | r, a | client | 2, 1 | 1, 1, 0, 0, 0 | `WakeOnExpired = FALSE`; both root values; expiry | P2, P14, P15, P19 to P21 |
| `chain2_partial` | r, a | client | 2, 1 | 2, 1, 0, 0, 1 | both root values; expiry | P1 to P21 except P5 and P20 |
| `chain3_client` | r, a, b | client | 2, 1 | 1, 1, 0, 0, 0 | root `close_all`; expiry | P1 to P21 (the cap below the tree's size) |
| `fan3_admission` | r with a and b | client | 2, 1 | 1, 1, 0, 0, 0 | root `close_all`; expiry | P1 to P21 |
| `chain3_extlimit` | r, a, b | client, external limit | 3, 1 | 1, 0, 0, 0, 0 | root `close_all`; expiry | P1 to P21 |
| `chain3_leave` | r, a, b | client | 3, 1 | 1, 0, 1, 0, 0 | hand-off; root `close_all`; no expiry | P1 to P21 |
| `chain3_twosusp` | r, a, b | client | 3, 1 | 2, 1, 0, 0, 0 | root `close_all`; expiry | P1 to P21 |
| `chain3_letfinish` | r, a, b | client | 3, 1 | 1, 1, 0, 0, 0 | both root values; expiry | P1 to P21 |
| `chain3_partial` | r, a, b | client | 3, 1 | 2, 0, 0, 0, 1 | root `close_all`; no expiry | P1 to P21 except P5 and P20 |
| `chain3_end_safety` | r, a, b | client | 3, 1 | 1, 0, 0, 1, 0 | both root values; expiry | P1 to P21 |
| `chain4_leave` | r, a, b, c | client | 3, 1 | 1, 0, 1, 0, 0 | root `close_all`; no expiry | P1 to P21 |
| `chain4_leave_partial` | r, a, b, c | client | 3, 1 | 1, 0, 1, 0, 1 | root `close_all`; no expiry | P1 to P21 except P5 and P20 (runs on the owner's workstation in a block of about three hours, decision 17 of change 0175) |
| `chain2_end` | r, a | client | 3, 1 | 1, 0, 0, 1, 0 | both root values; `FairSpec` | P1, P13, L1, L2, L5 |
| `chain3_end` | r, a, b | client | 3, 1 | 1, 0, 0, 1, 0 | both root values; `FairSpec` | P1, P13, L1, L2 |
| `chain3_end_leave` | r, a, b | client | 3, 1 | 0, 0, 1, 1, 0 | both root values; `FairSpec` | P1, P13, L1, and L2 (the case of R6 at depth two, expected to hold under L61), each alone |
| `chain2_resume` | r, a | client | 3, 1 | 2, 0, 0, 0, 1 | root `close_all`; `FairSpecWake` | P1, P13, L3 to L7 |
| `chain3_resume` | r, a, b | client | 2, 1 | 1, 1, 0, 0, 0 | root `close_all`; `FairSpecWake` | P1, P13, L3, L5, L6, L7 (a tree resume that admission refuses), with `WithSessionAge` and `AgeOut` weakly fair (decision 20 of change 0175), and `WithAcaExpiry` with `AcaOut` and `RetriesOut` weakly fair (decision 22) |
| `chain3_end_l1` | r, a, b | client | 3, 1 | 1, 0, 0, 1, 0 | both root values; `FairL1` | P1, P13, L1 (decision 21 of change 0175) |
| `chain3_end_l2` | r, a, b | client | 3, 1 | 1, 0, 0, 1, 0 | both root values; `FairL2` | P1, P13, L2 (decision 21) |
| `chain3_resume_l3` | r, a, b | client | 2, 1 | 1, 1, 0, 0, 0 | root `close_all`; `WithSessionAge`, `WithAcaExpiry`, `WithSuspendExpiry`; `FairL3` | P1, P13, L3 (decision 21) |
| `chain3_resume_l5` | r, a, b | client | 2, 1 | 1, 1, 0, 0, 0 | root `close_all`; `WithSessionAge`, `WithAcaExpiry`, `WithSuspendExpiry`; `FairL5` | P1, P13, L5 (decision 21) |
| `chain3_resume_l6` | r, a, b | client | 2, 1 | 1, 1, 0, 0, 0 | root `close_all`; `WithSessionAge`, `WithAcaExpiry`, `WithSuspendExpiry`; `FairL6` | P1, P13, L6 (decisions 21 and 22) |
| `chain3_resume_l7` | r, a, b | client | 2, 1 | 1, 1, 0, 0, 0 | root `close_all`; `WithSessionAge`, `WithAcaExpiry`, `WithSuspendExpiry`; `FairL7` | P1, P13, L7 (decision 21) |

The safety configurations use `VIEW View`, which leaves the actor of the last step out of a state's identity and writes every terminal state as one, because no step reads which terminal state a session ended in. The liveness configurations set `TrackActor = FALSE` and turn off the expiry timers, which keeps their state graphs small enough for TLC's liveness check. Under a `close_all` root every session is `close_all` (SLR-32), so the `let_finish` cases run in the `chain2_*` configurations, in `chain3_letfinish`, and in the liveness configurations on the chain of three. Every safety configuration lists P19 and P21, which the step's third round, after decision 16 of change 0175 settled open decision O11, added to the configurations that had left them out while counterexample R7 broke them. Every liveness configuration but `chain3_end_leave` that lists L2 has no leave, so `chain3_end_leave` alone checks the depth-two case of R6. `chain2_partial`, `chain3_partial`, and `chain4_leave_partial` leave out P5 and P20, because a partial suspension leaves sessions under a paused ancestor live or with their clocks running until the sweep reaches them. Step 0175.S2 removed `chain4_safety`, whose checks `chain4_leave` now lists in full. Its review round set `fan3_admission` back to a parallelism of 1, because with two children a parallelism of 2 can never be exceeded and P11 held vacuously; set `chain3_client` and `chain3_resume` to a cap of 2, below the tree's three sessions, so that P10 is reached at its bound and a tree resume can be refused; gave `chain3_end` a suspension; and added `chain3_closing_kill`, `chain2_partial` (a partial suspension with the expiry timers), `chain3_end_safety` (the safety checks with a kill), and `chain3_resume`.

## Results

### Decisions 21 and 22 of change 0175, 2026-11-30

The runs below were made on the owner's workstation, one at a time under the workstation's lock, with TLC `v1.7.4` on Eclipse Adoptium 21.0.13.1, 8 workers, a 12 GB heap, and `-lncheck final`. The time is TLC's own; the liveness check's share follows it. `changes/0175-session-lifecycle-model/change.md` ("Runs under decisions 21 and 22") records each run with its model commit and counterexample R10.

On the model of decision 21 (`0e8f310dd`), each liveness property of `chain3_end` and `chain3_resume` but L6 holds under its own fairness set:

| Configuration | Distinct states | Time (liveness check) | Violated |
| :-- | --: | --: | :-- |
| `chain3_resume_l7` | 738,030 | 52 s (7 s) | None |
| `chain3_resume_l5` | 738,030 | 1 min 16 s (28 s) | None |
| `chain3_resume_l3` | 738,030 | 3 min 54 s (2 min 6 s) | None |
| `chain3_end_l2` | 1,301,350 | 9 min 39 s (4 min 57 s) | None |
| `chain3_end_l1` | 1,301,350 | 9 min 40 s (5 min 6 s) | None |

On the model of decision 22 (`5a26ca4e3`, and `12ec5e7cb` for the second run of `chain3_resume_l6`, which adds `Backlog` to `FairL6` alone):

| Configuration | Distinct states | Time (liveness check) | Violated |
| :-- | --: | --: | :-- |
| `chain3_resume_l6`, first run | 892,335 | 2 min 30 s (8 s) | L6, spurious: `Backlog` stays enabled in the stuttering state, so `FairL6` gained it |
| `chain3_resume_l6` | 892,335 | 5 min 0 s (9 s) | L6 (R10: a `suspended` session and the session `blocked` under it keep their pods and fill the cap of 2, and no fair step is enabled; open decision O18 of change 0175) |
| `chain3_resume_l3` | 892,335 | 5 min 3 s (2 min 42 s) | None |
| `chain3_resume_l5` | 892,335 | 1 min 31 s (33 s) | None |
| `chain3_resume_l7` | 892,335 | 1 min 2 s (8 s) | None |
| `chain2_resume` | 36,687 | 2 min 43 s (2 min 33 s) | None |
| `chain2_end` | 18,092 | 6 s (2 s) | None |
| `chain3_end_l2` | 1,301,350 | 10 min 2 s (5 min 16 s) | None |
| `chain3_end_l1` | 1,301,350 | 19 min 42 s (5 min 31 s) | None |
| `chain2_client` | 164,815 | 39 s | None |
| `chain2_closing` | 164,815 | 27 s | None |
| `chain2_extlimit` | 242,774 | 35 s | None |
| `chain2_childage` | 54,233 | 4 s | None |
| `chain2_partial` | 341,040 | 51 s | None |
| `chain3_closing_kill` | 1,097,650 | 1 min 1 s | None |
| `chain3_client` | 731,478 | 1 min 52 s | None |
| `fan3_admission` | 75,260 | 15 s | None |
| `chain3_extlimit` | 272,927 | 39 s | None |
| `chain3_leave` | 875,834 | 6 min 38 s | None |
| `chain3_partial` | 3,205,772 | 5 min 34 s | None |
| `chain3_end_safety` | 1,097,650 | 4 min 13 s | None |
| `chain3_twosusp` | 5,280,402 | 19 min 10 s | None |
| `chain3_letfinish` | 4,327,917 | 12 min 21 s | None |
| `chain3_end_leave` | 225,225 | 37 min 13 s (31 min 14 s) | None |

L6 waited for the owner's answer to O18, which decision 23 gave. `chain4_leave` and `chain4_leave_partial` run past one hour on the workstation and are owed on the model of decision 22.

On the model of decision 23 (`53a47e9f7`, and `9fcf36591`, which drops `Backlog` from `FairL6` alone), with `SuspendOut` enabled in the `chain3_resume` configurations and weakly fair in `FairSpecWake` and `FairL6`, counterexample R10 does not recur:

| Configuration | Distinct states | Time (liveness check) | Violated |
| :-- | --: | --: | :-- |
| `chain3_resume_l6`, `FairL6` with `Backlog` (17 conditions, 8 strong) | 925,563 | stopped at one hour, 48 min of it in the liveness check | Not finished |
| `chain3_resume_l6`, `FairL6` (14 conditions, 5 strong) | 925,563 | 21 min 7 s (11 min 14 s) | None |
| `chain3_resume_l3` | 925,563 | 15 min 48 s (6 min 34 s) | None |
| `chain3_resume_l5` | 925,563 | 2 min 36 s (55 s) | None |
| `chain3_resume_l7` | 925,563 | 2 min 37 s (12 s) | None |

### Step 0175.S2, against 0146 at revision 28

Step 0175.S2 ran the configurations on 2026-11-28 and 2026-11-29 on the model at `7af97ad16`, which follows 0146 at revision 28 and decisions 16 to 19, with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java (Eclipse Adoptium 21.0.13.1), 8 workers and a 12 GB heap, one run at a time under the workstation's lock, released between runs, and each stopped at one hour. The time is the wall time of the run, the JVM's start included. `chain4_leave` and `chain4_leave_partial` wait for the overnight block of decision 17.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain2_client` | 164,815 | 10 s | None |
| `chain2_closing` | 164,815 | 10 s | None (P19 and P21 hold) |
| `chain2_extlimit` | 242,774 | 21 s | None |
| `chain2_childage` | 54,233 | 10 s | None |
| `chain2_partial` | 341,040 | 20 s | None |
| `chain2_end` | 18,092 | 20 s | None |
| `chain3_closing_kill` | 1,097,650 | 50 s | None (P19 and P21 hold) |
| `chain3_client` | 589,531 | 40 s | None |
| `fan3_admission` | 75,260 | 10 s | None |
| `chain3_extlimit` | 272,927 | 30 s | None |
| `chain3_leave` | 875,834 | 1 min 10 s | None |
| `chain3_partial` | 3,205,772 | 2 min 50 s | None |
| `chain2_resume` | 36,687 | 3 min 10 s | None |
| `chain3_end_safety` | 1,097,650 | 1 min 40 s | None |
| `chain3_twosusp` | 5,280,402 | 6 min 1 s | None |
| `chain3_letfinish` | 4,327,917 | 4 min 40 s | None |
| `chain3_end_leave`, P1, P13, L1 | 225,225 | 11 min 51 s | None |
| `chain3_end_leave`, P1, P13, L2 | 225,225 | 11 min 41 s | None (L2 holds: R6 at depth two does not recur) |
| `chain3_end` | 1,301,350 | stopped at 60 min | Not finished: the state space was explored in 36 min (23,424,300 nodes of the behavior graph) with no violation of P1 and P13, and the check of L1 and L2 over its 18 branches had not finished |
| `chain3_resume`, every check | 13,203 at the violation | 10 s | L6 (R8) |
| `chain3_resume` without L6 | 682,713 | 8 min 30 s | L3 (R8) |
| `chain3_resume`, P1, P13, L5, L7 | 682,713 | stopped at 60 min | Not finished: the state space was explored with no violation of P1 and P13, and the check of L5 and L7 had not finished; it joins the overnight block |

Every safety property holds in every configuration that lists it, P19 and P21 in every safety configuration among them, so the window under an ended ancestor is closed (R7 does not recur), and L1 and L2 hold in `chain2_end` and `chain3_end_leave`, so R6 does not recur at depth two. The counterexamples R1 to R5 of step 0175.S1 do not recur.

**R8. A session that resume admission refuses can wait for room forever (L6 and L3, `chain3_resume`).** With a cap of 2 on the chain r, a, b, live sessions can hold the cap's two places for ever, because the model gives no fairness to the steps that end a turn or a session: in the first trace a `dormant` r holds `a`'s `end_of_turn` event while a is `idle` and b is `running` for ever, so r's wake is never admitted (L6); in the second, after a suspension of r and its resume, b is `blocked` under a without a pod while r and a alternate between `running` and `idle` for ever, so the tree resume never returns b (L3). 0146 promises the wake and the return only once the cap has room, and `maxSessionAge` bounds the sessions that hold it, so the step judges R8 a missing assumption of the model; open decision O15 of change 0175 holds the options, with (a), a fairness assumption that stands for `maxSessionAge`, recommended and not applied. The runs that follow leave L3 and L6 out of `chain3_resume` until O15 is answered.

**The overnight block (2026-11-29).** The block of decision 17 took the workstation's lock at 02:16 and held it for every run: `chain4_leave` explored 42,543,136 distinct states in 1 h 16 min with no violation, P19 and P21 included, so the narrowed leave refusal of decision 18 breaks no checked property on the chain of four. `chain3_resume` (P1, P13, L5, L7) explored its 682,713 distinct states in about 6 minutes, and its check of L5 and L7 over 4,096,278 distinct states of the behavior graph had not finished when the owner stopped the block at 08:14, 4 h 42 min after the run started, with the words "Yes, stop it", because the block had run 5 h 54 min against the approved block of about three hours. The coordinator stopped the driver first, so `chain4_leave_partial` did not start, then the TLC run, and the block released the lock at 08:14. `chain3_resume` has no verdict, and `chain4_leave_partial` has not run; both are listed for the owner's other machine with `chain3_end` (below), and no further model run starts without the owner's approval.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain4_leave` | 42,543,136 | 1 h 16 min | None |
| `chain3_resume`, P1, P13, L5, L7 | 682,713 (4,096,278 in the temporal check) | stopped by the owner after 4 h 42 min | Not finished: no verdict |
| `chain4_leave_partial` | Not run | | |

**Runs owed on the owner's other machine.** Decision 17, as amended on 2026-11-29 and by decision 20, sends these configurations to the owner's other machine, each with `run.sh` at 8 workers and a 12 GB heap or more, and no time limit:

| Configuration | Checks | Bounds | Expected size and time |
| :-- | :-- | :-- | :-- |
| `chain3_resume` | `TypeOK`, P1, P13, and L3, L5, L6, L7 under `FairSpecWake`, with `AgeOut` weakly fair (decision 20) | r, a, b; client suspensions; cap 2, parallelism 1; 1 suspension, 1 pod loss, 0 leaves, 0 kills, 0 crashes; root `close_all`; `WithExpiry = FALSE`, `WithSessionAge = TRUE` | About 682,713 distinct states before `AgeOut`, somewhat more with it, explored in minutes; the liveness check over more than 4,096,278 states of the behavior graph ran past 4 h 42 min on the workstation without finishing |
| `chain3_end` | `TypeOK`, P1, P13, L1, L2 under `FairSpec` | r, a, b; client suspensions; cap 3, parallelism 1; 1 suspension, 0 pod losses, 0 leaves, 1 kill, 0 crashes; both root values; `WithExpiry = FALSE` | 1,301,350 distinct states, explored in 36 min on the workstation; the liveness check of 18 branches over 23,424,300 states of the behavior graph ran past the hour without finishing |
| `chain4_leave_partial` | Every safety check of `chain4_leave` but P5 and P20 (a partial suspension), P19 and P21 included | r, a, b, c; client suspensions; cap 3, parallelism 1; 1 suspension, 0 pod losses, 1 leave, 0 kills, 1 crash; root `close_all`; `WithExpiry = FALSE` | `chain4_leave` explored 42,543,136 distinct states in 1 h 16 min; a partial suspension multiplied the chain of three by about 2.5 in step 0175.S2's earlier runs, so about 100 to 200 million distinct states and 3 to 7 hours on comparable hardware |

The builds of 0146.S1 and 0166.S1 waited for `chain4_leave_partial`, which ran on the workstation on 2026-11-29 and 2026-11-30 with no violation (104,928,251 distinct states, 3 h 09 min). Decision 21 of change 0175 replaced the runs of `chain3_resume` and `chain3_end` in this table with one configuration per property ("Decisions 21 and 22 of change 0175" above).

### Step 0175.S2, against 0146 at revision 25

Step 0175.S2 ran the configurations on 2026-11-28 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java (OpenJDK 11.0.26), 8 workers and a 12 GB heap, one run at a time under the workstation's lock and each bounded at one hour. The time is TLC's own.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain2_client` | 135,280 | 5 s | None |
| `chain2_closing` | 2,326 | under 1 s | P19 (R7) |
| `chain2_extlimit` | 196,637 | 8 s | None |
| `chain2_childage` | 49,943 | 1 s | None |
| `chain3_client` | 935,872 | 1 min 9 s | None |
| `fan3_admission` | 618,787 | 41 s | None |
| `chain3_extlimit` | 247,512 | 18 s | None |
| `chain3_leave` | 788,011 | 38 s | None |
| `chain3_twosusp` | 3,847,505 | 4 min 49 s | None |
| `chain3_letfinish` | 3,726,899 | 5 min 5 s | None |
| `chain3_partial` | 2,375,846 | 1 min 24 s | None |
| `chain2_end` | 17,045 | 4 s | None |
| `chain3_end` | 49,344 | 43 s | None |
| `chain3_end_leave` | 205,597 | 4 min 29 s | None |
| `chain2_resume` | 30,755 | 2 min 4 s | None |
| `chain4_leave` | 37,628,966 | 44 min 16 s | None |

Every property holds in every configuration that lists it, except P19, which `chain2_closing` breaks: the root's client resumes a `blocked` child of a session it cancelled while that session was suspended, before the cascade closes the child (counterexample R7 of `changes/0175-session-lifecycle-model/change.md`, open decision O11 of change 0175, which decision 16 settled). The counterexamples R1 to R5 of step 0175.S1 do not recur, because the steps they needed are refused under revision 25. R6 does not recur at depth one, because a leave from an ended parent is refused, but the review of the step found it at depth two, which these runs could not see: L1 and L2 then read only the children of a terminal parent, and the leave checks only the leaving session's own parent (see "After the review of step 0175.S2" below). `chain4_leave` ran to the end in 44 minutes. `chain4_leave_partial` was owed on a larger machine: on the chain of three a partial suspension multiplies the state space by about 2.5, so it would run past one hour on the workstation.

### After the review of step 0175.S2

The review of step 0175.S2 changed the model after the runs above: the frozen clocks became the row field `frz` with the invariants P14 and P20, a `suspended` row keeps its return state and every lift honours it, the `awaiting_client_action` child event of a session whose retries ran out under a paused ancestor moved to the return, a `let_finish` child with a resume notice due finishes the notice's turn, L1 and L2 read the sessions recorded at the end, and the configurations above were added or changed. The results above predate these changes, and no configuration has run on the changed model. The runs waited for the owner's answers to open decision O11 of change 0175 and to the open decisions of 0146 that the model reads (SL-Q15, SL-Q16), which the owner gave on 2026-11-28 (decision 16 of change 0175, L62 and L63 of 0146) and which "After the owner's answers of 2026-11-28" below applies. Decision 17 of change 0175, which settled open decision O12, makes the builds of 0146.S1 and 0166.S1 wait for `chain4_leave_partial`.

Expected results on the model of the review round, before the answers: `chain2_closing` and `chain3_closing_kill` break P19 (R7), and `chain3_closing_kill` breaks P21 after a close, a cancel, or a kill; `chain3_end_leave` breaks L2, with a force-terminate of r followed by a release of b, by the root's client or by a's runtime, before the cascade closes a (R6 at depth two), and holds L1.

The estimates below scale the times of the runs above, on the same workstation with 8 workers and a 12 GB heap: `chain4_leave` explored 37,628,966 distinct states in 44 min 16 s, `chain3_partial` 2,375,846 in 1 min 24 s against `chain3_client`'s 935,872 in 1 min 9 s, and `chain3_twosusp` 3,847,505 in 4 min 49 s. The field `frz` and the kept return state enlarge every state space, by an estimated factor of 1.5 for the safety configurations, and the ghost fields `ek` and `ed`, which `View` leaves out, enlarge the liveness configurations by an estimated factor of 2 to 3. A configuration that breaks a property stops at the first violation and runs in seconds.

| Configuration | Estimate on the workstation |
| :-- | :-- |
| `chain2_client`, `chain2_extlimit`, `chain2_childage`, `chain2_closing` | under 30 s each |
| `chain3_closing_kill` | under 1 min per property (stops at the violation) |
| `chain2_partial` | about 1 min |
| `chain3_client` (cap 2), `fan3_admission` (parallelism 1), `chain3_extlimit`, `chain3_leave` | 1 to 2 min each |
| `chain3_partial` | about 3 min |
| `chain3_end_safety` | 5 to 10 min |
| `chain3_twosusp`, `chain3_letfinish` | 7 to 10 min each |
| `chain4_leave` | about 65 to 75 min: past one hour |
| `chain4_leave_partial` | about 3 hours: on the owner's workstation in a block of about three hours with no other heavy run (decision 17 of change 0175) |
| `chain2_end` | under 1 min |
| `chain3_end` (with a suspension) | 10 to 30 min |
| `chain3_end_leave` | about 10 min per property |
| `chain2_resume` | about 5 min |
| `chain3_resume` | 20 to 60 min, uncertain: it may pass one hour |

`chain4_leave_partial` runs in the block of about three hours that decision 17 of change 0175 grants. `chain4_leave` is expected to pass one hour on the workstation, and `chain3_resume` may; each is stopped at one hour and listed for the owner if it has not finished, unless the owner places it in the same block.

### After the owner's answers of 2026-11-28

The third round of step 0175.S2 changed the model to follow revision 27 of change 0146: the predicate `ClosingAnc` of L61 and L68 guards the steps listed under "Abstraction choices", and `StartCommit` and `RestoreCommit` close a session under an ended ancestor; `Blockable` no longer exempts a session that carries its own `suspension_requested` (L62); the write that records `suspension_requested` sets `frz`, which stays set until the request is cleared, and the expiry of "other" covers such a session (L63). P5 and P20 exempt a session under an ended ancestor, P14 requires `frz` on a session that carries `suspension_requested`, P17 adds the ended ancestor to its guard, P19 reads every ancestor rather than the parent alone, and L4 and L7 follow. `LeaveOK` refuses a leave only while the leaving subtree, the leaving session included, holds a `blocked` session whose `paused_ancestor_id` names a session outside it (L66, decision 18 of change 0175). A SANY parse of the module passed; no configuration has run on it. Every open decision the model reads is answered, so each configuration runs once on this model.

Expected results on the model as it stands: every configuration holds every property it lists. In particular `chain2_closing` and `chain3_closing_kill` hold P19 and P21, because the lift, the turn, and the operations that broke them are refused under an ended ancestor, and `chain3_end_leave` holds L1 and L2, because the release of b after the force-terminate of r is refused. A counterexample on the next run is a defect of the model or of the text, which the step records as an open decision.

### Step 0175.S1, against 0146 at revision 24

Step 0175.S1 ran every configuration on 2026-11-27 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`), 2 workers per run. TLC stops at the first violation, so each safety configuration was run again without each violated check until a run explored the whole state space; the states and time are those of that run. `chain4_leave` lists only the checks its counterexamples break and was not explored to the end. `chain3_end_leave` was run once per liveness property and once with its invariants alone.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain2_client` | 308,647 | 24 s | P4b (G1), P6 (R1) |
| `chain3_client` | 5,697,401 | 13 min 33 s | P4b (G1), P6 (R1) |
| `fan3_admission` | 3,532,120 | 7 min 30 s | P11 (R4), P4b (G1), P6 (R1) |
| `chain2_extlimit` | 512,719 | 39 s | P4b (G1), P6 (R1) |
| `chain3_extlimit` | 1,664,783 | 3 min 51 s | P4b (G1), P6 (R1) |
| `chain3_leave` | 5,667,779 | 11 min 46 s | P4b (G1), P6 (R1), P4 (R2) |
| `chain4_leave` | not explored to the end | | P4 (R2), P7 (R3) |
| `chain2_childage` | 121,458 | 5 s | P14 (R5, expected under this reading) |
| `chain2_end` | 41,355 | 15 s | None |
| `chain3_end` | 49,344 | 1 min 9 s | None |
| `chain3_end_leave` | 205,597 (invariants) | 12 s | L1, L2 (R6) |
| `chain2_resume` | 65,676 | 20 s | None |

| Property | Result |
| :-- | :-- |
| P1, P2, P3, P5, P8, P9, P10, P12, P13, P15, P16, P17 | Hold in every configuration that lists them. |
| P4 | Fails wherever a leave is allowed (R2), and holds in the other configurations. |
| P4b | Fails in every configuration with a suspension (G1): SLR-28 as written. The safety net of SL-9 resumes the session, and L3 holds. |
| P6 | Fails in every configuration with a suspension (R1). |
| P7 | Fails in `chain4_leave` (R3), where a parent transfers a child past a suspended session, and holds in the other configurations. |
| P11 | Fails in `fan3_admission` (R4), the one configuration in which a parent has two children. |
| P14 | Holds under the reading of SLR-21 (`AgeStopsInACA = TRUE`), and fails under the age rule of decision 13 of 0166 (R5). |
| L1, L2 | Hold without leaves, and fail when a leave can race the cascade (R6). |
| L3, L4 | Hold. |

#### Larger runs of 2026-11-27

The three larger configurations ran on 2026-11-27 with the same TLC release and jar, on the host's Java (OpenJDK 11.0.26), with 8 workers and a 12 GB heap. A run on the owner's workstation is stopped at one hour, or at 30 minutes when TLC's queue is still growing.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain3_twosusp` | 16,806,904 | 12 min 13 s | None |
| `chain3_letfinish` | 22,749,016 | 15 min 8 s | None |
| `chain4_safety` | not explored to the end: stopped at 30 min with 59,444,646 distinct states, depth 21, and 24,238,740 states on the queue | | None up to the stop |

`chain4_safety` is owed on a larger machine: its queue grew through the 30 minutes, which puts the full run well past one hour on the workstation. Step 0175.S2 removed `chain4_safety`, and `chain4_leave`, which lists its checks, ran to the end under revision 25.

`changes/0175-session-lifecycle-model/change.md` states each counterexample, its trace, and the open decision it raised. The model is checked for counterexamples only; no separate run confirmed that each holding property is reachable rather than vacuous, beyond the traces of the counterexamples, which reach `blocked`, `suspended`, `dormant`, `resume_pending`, `awaiting_client_action`, a release, a transfer, a force-terminate, and an expiry.

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4`, from `https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar`, and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs. It runs TLC on the host's Java: `TLC_JAVA` names the `java` binary, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`. `TLC_DOCKER=1` runs TLC in an `eclipse-temurin:21-jdk` container with no network instead, with the model directory and the jar mounted read-only.

```sh
tests/formal/sessionlifecycle/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> [property ...]
tests/formal/sessionlifecycle/run.sh <path-to-tla2tools.jar> <output-dir> all
```

With no property named, TLC checks every invariant and property the configuration lists; with properties named, it checks only those. `all` runs every configuration in turn. TLC stops at the first violation, so a run that finds one is repeated with the other checks named. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the JVM heap (default 12g), `TLC_LNCHECK` TLC's option `-lncheck` (default `final`, which checks the liveness properties once, after the state space is explored), `TLC_NODEADLOCK=1` turns off TLC's deadlock check, and with `TLC_DOCKER=1`, `TLC_DETACH=1` starts each container detached. On the host, the runner removes its work directory and the TLC state in it when the run ends, including a run stopped by INT or TERM, and it refuses to start when the volume holding the directory that `mktemp -d` makes has less than `TLC_MIN_FREE_GB` GiB free (default 100). The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, the Java version on a host run, the checks, the `-lncheck` value, and the start and finish times.

The model belongs to no gate and is run ad hoc. On the owner's workstation, take the shared lock before a run and stop any run at one hour, as `.claude/rules/working-practices.md` states: create `scratchpad/gate.lock` with `mkdir` (retry until it succeeds), and remove it with `rmdir` afterwards.
