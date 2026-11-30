# A formal model of the session lifecycle

Status: `In progress`, revision 17, 2026-11-30.

## Problem

Change 0146 (session lifecycle, [`changes/0146-session-lifecycle/`](../0146-session-lifecycle/change.md)) defines the session state machine that the v1 program builds in M3: the states of "SL-1", the transitions of "SL-2", suspension and the open turn ("SL-3"), tree suspension ("SL-4"), messages to a waiting or paused session ("SL-5"), idle pods and dormancy ("SL-6"), closing ("SL-7"), parents and children ("SL-8" and "SL-9"), admission, caps, and timers ("SL-10"), and the recovery of child events ("SL-12"). Change 0166 (delegation as session primitives, on branch `change/0166-delegation-primitives`) adds the delegation operations that move sessions through those states. The state machine spans several gateway replicas, the adapter, the controllers, and a tree of sessions, so an ordering of events that no section states on its own can leave a session in a state no rule leaves, or a tree in which a parent and a child disagree.

The owner asked on 2026-11-25 for a comprehensive review of the state machine with a formal validation, as prep work for M3, before the steps of 0146 are built. Changes 0165 (an Alloy model of the token rules) and 0169 (a TLA+ model of their concurrent orderings) are the precedent: each counterexample their models found was confirmed against the text and the code and became an open decision for the owner.

## Scope

The change reviews the state machine of 0146 as 0166 extends it, and builds a formal model of it (TLA+ with TLC, as 0169 does, unless decision O1 settles another tool) that checks the properties the review writes down: the safety properties, such as a session holding one state, every transition taken only from the states its rule names, and a terminal state never left, and the liveness properties, such as every suspended tree resuming or closing and every child event reaching its parent.

It leaves out:

- Fixing the state machine. Each counterexample is confirmed against the text, written as a scenario, and reported to the owner as an open decision. The fix lands in 0146, in 0166, or in another change.
- Timing bounds. The model states orderings; a timer is modelled as an event that may fire, and the values of the timers are outside what it checks.

## Ordering

The change starts after branch `change/0166-delegation-primitives` merges into `main`, so the model reads the delegation operations as they land. The owner set this order on 2026-11-25. Change 0166 merged into `main` as records with merge `6bc1c2859`, so the precondition holds, and step 0175.S1 started on 2026-11-27. Under decision 1 the step first moved the state-machine rules of 0166 into 0146 (0146 revision 24, 0166 revision 19), and the model reads 0146 as revised. The owner answered open decisions O4 to O10 on 2026-11-28 with a redesign under which a paused ancestor binds its whole subtree, after two adversarial reviews of it (decisions 4 to 15). Step 0175.S2 records the answers in 0146 (revision 25), 0166 (revision 20), 0170, 0138, 0135, 0139, and 0131, and updates and reruns the model against 0146 at revision 25. A second round of the step, after the review of its branch on 2026-11-28, revises O11, raises O12 and O13 here and SL-Q15 to SL-Q18 in 0146, fixes the other findings in 0146 (revision 26), 0166 (revision 21), 0170, 0138, 0139, 0131, and 0122 and in the model, and leaves the model's reruns until the owner answers, so the configurations run once. The owner answered O11, O12, SL-Q15, SL-Q16, and SL-Q18 on the M3 readiness decision page on 2026-11-28 (decisions 16 and 17 here, L61 to L65 of 0146), and a third round of the step applies them to 0146 (revision 27), 0166 (revision 22), 0170, 0138, and 0135 and to the model, and raises O14, which the application of decision 16 found. The owner answered O13, O14, and SL-Q17 in chat the same day (decisions 18 and 19, L66 to L68 of 0146), which the same round applies to 0146, 0166, 0122, 0138, 0139, and 0135 and to the model; no open decision remains, and the reruns follow. The run of `chain3_resume` on 2026-11-29 under decision 20 found counterexample R9, which raises open decision O16. The liveness checks of `chain3_end` and `chain3_resume` did not finish on the workstation, which raised open decision O17 on 2026-11-30; the owner answered it the same day (decision 21), and each liveness property of those configurations is checked under the fairness its argument needs. The owner answered O16 the same day (decision 22, L69 of 0146), and the run of L6 on the model that follows it found counterexample R10, which raised open decision O18; the owner answered it the same day (decision 23), and L6 holds on the model that follows it.

## Terms

| Term | Meaning |
| :-- | :-- |
| Model | The TLA+ specification of the session state machine this change adds under `tests/formal/`. |
| Counterexample | A trace of the model that breaks one of the properties. |
| Configuration | A `.cfg` file of the model that fixes the planned tree, the suspension causes in play, the cap, and the bounds on suspensions, pod losses, leaves, kills, and crashes. |
| Root's client, nearest paused ancestor, under a paused ancestor, under an ended ancestor, return state, live state, paused state | As 0146 "Terms" defines them. |

## High-level design

The model describes a tree of sessions and the parties that act on it: the root's client, through the REST routes; each parent's runtime, through the platform operations of 0166; the gateway, which commits setups and restores, runs the idle clock and the timers, resumes trees, sweeps partial suspensions, and applies `onParentEnd`; an operator, who force-terminates a session; and a tenant administrator, who terminates a tree. Each step is one guarded row write of the gateway, or one call that 0146 says returns once its rows are written. Time is not modelled: every timer is a step that may fire while its rule allows it, so the model checks every ordering of the events and none of the durations.

TLC explores every ordering of these steps within each configuration's bounds, over trees of two to four sessions (chains and a fan), and either finds no behavior that breaks a property or returns a shortest one that does. The properties are those of "Detailed design" below, each written first in plain words and then as an invariant, an action property, or a liveness property.

Each counterexample is checked against 0146, 0166, and the specification and code on `main`. A modelling error is fixed in the model. A confirmed gap becomes an open decision of this change and an issue, and the model keeps the rule as written until the change that carries the fix edits it.

The model, its configurations, its runner, and its README live under `tests/formal/sessionlifecycle/`, laid out as `tests/formal/uploadtokens/` is, so that a later change to a rule the model describes updates the model and reruns it (decision 2).

## Requirements

None. The change adds a model and tests of the specification and changes no requirement.

## Current state

Step 0175.S2 read the model on 2026-11-28 against 0146 at revision 25 and 0166 at revision 20, its second round against 0146 at revision 26 and 0166 at revision 21, and its third round against 0146 at revision 27 and 0166 at revision 22, on its branch, with the specification and the code on `main` as below, which the redesign does not change: it edits no `spec/` file and no code. Step 0175.S1 read it on 2026-11-27 against:

- **Change 0146 at revision 24** and **change 0166 at revision 19**, on this step's branch. 0146 states the states of SL-1, the transitions of SL-2, the suspension of the open turn (SL-3), the tree suspension (SL-4), the messages to a waiting or paused session (SL-5), dormancy (SL-6), the close rule and the hand-off (SL-7), the child events (SL-8), the cascade with the ordering of `onParentEnd`, the force-terminate, and the tree terminate (SL-9), admission, the parallelism count, and the timers with a child's age (SL-10), and recovery with no ordering (SL-12). 0166 states the platform operations, the leaves by `session.transfer` and `session.release` ("Leaving the parent" in DP-2, DPR-16), and the tree terminate route.
- **The specification on `main` at `cf4cb5480`.** §7.2 lists the states `created` to `starting`, `running` with the sub-state `input_required`, `suspended`, `resume_pending`, `resuming`, `awaiting_client_action`, and the terminal states; it has no `idle`, `dormant`, or `blocked`. §6.2 suspends one session on `interrupt_request` and does not cascade to children. §8.10 applies `cascadeOnFailure` (`cancel_all`, `await_completion`, `detach`) at a parent's terminal transition. §24.11 force-terminates one session to `failed` with `FORCE_TERMINATED`. §15.1 has no tree terminate route.
- **The code on `main` at `cf4cb5480`.** `pkg/api/v1/session/session.go` defines the states of §7.2. `pkg/gateway/core/session/sessionserver` holds the suspension (`handleInterrupt` in `interrupt.go`, `transitionInterrupt` in `session_transitions.go`), the resume (`handleResume` in `resume.go`), the terminate that writes `completed` (`transitionTerminate`), the pod release of a suspended session (`suspend_release.go`), the backlog resume (`suspended_backlog.go`), the force-terminate (`ForceTerminator` in `force_terminate.go`), and the cascade (`cascadeToChildren` and `cancelNodeGuarded` in `usage.go`), which cancels each child in a write of its own from a listing taken after the parent's terminal write. The watchdog in `pkg/gateway/core/session/watchdog/watchdog.go` runs the idle suspension and the timers. Delegation is the gateway-hosted tool `lenny/delegate_task` in `pkg/gateway/platformtools/mcptools`.

None of the states `idle`, `dormant`, or `blocked`, the tree suspension, the close rule, `onParentEnd`, the tree terminate, or the leaves is built: steps 0146.S1, 0146.S2, 0146.S4, 0166.S1, and 0166.S2 build them. The model therefore checks the design, and `tests/formal/sessionlifecycle/README.md` names, for each action, the text it follows and the code that carries it today or "not built".

## Detailed design

`tests/formal/sessionlifecycle/README.md` maps each action of the model to the text and the code, and lists the abstraction choices and what the model leaves out. This section states the properties and the choices behind them.

### LC-1 Properties in plain words

The review of 0146 as revised wrote these properties before the model was built, and step 0175.S2 restated them for the redesign of decisions 4 to 15: P4b became the liveness property L5, P6 left with the direct resume it checked, P5, P11, P14, and P17 follow the new rules, and P18, P19, and L6 were added. The review of step 0175.S2 restated P14 over the row's frozen interval, restated L1 and L2 over the sessions recorded at the end, and added P20, P21, and L7. Its third round, after the owner's answers, restated P5, P14, P17, P19, P20, L4, and L7 under L61 to L63. Each names the rule it comes from.

Safety, which holds in every reachable state or step:

- **P1.** The parent links form a forest: no session is its own ancestor.
- **P2.** No session leaves a terminal state (SL-1).
- **P3.** Every change of state is a transition that the SL-2 table lists.
- **P4.** A `blocked` session's `paused_ancestor_id` names one of its ancestors ("Row fields" in SL-1).
- **P5.** No session is live or in `awaiting_client_action` while it has a paused ancestor, one that carries its own `suspension_requested` included, except a session under an ended ancestor, which no walk blocks and the cascade closes (SLR-4, L49, L60, L61, L62).
- **P7.** Only the root's client lifts a pause: a session leaves `suspended` or `blocked` for a non-terminal state only by a step of the root's client, by backlog resume acting on the root's client's held message, or by the gateway's tree resume after its paused ancestor entered a live state (SL-4 "Who suspends and who lifts", SLR-5).
- **P8.** A suspension of a `running` session cuts its turn and records the resume notice, so no paused session holds an open turn (SL-3, SLR-3, SLR-7).
- **P9.** An `idle` session does not become `dormant` while a descendant is `running` (SLR-9).
- **P10.** The sessions in the counted states never exceed the tenant's cap (SLR-12).
- **P10** counts a paused session that holds its pod (L57).
- **P11.** A parent's non-terminal children never exceed `maxParallelChildren` (SL-10 "A parent's parallelism", L58).
- **P12.** A close records `completed` only for a session with no open turn whose last turn ended with a message, and `cancelled` otherwise (SLR-8).
- **P13.** `onParentEnd` only narrows down the tree: a child of a `close_all` session is `close_all` (SLR-32).
- **P14.** The frozen interval follows the row's state: a `suspended` or `blocked` session's `perChildMaxAge` and `maxAwaitingClientActionSeconds` clocks are frozen, and so are those of a session that carries `suspension_requested`, and a live or terminal session's are not, and the expiries of both clocks read the interval (SLR-21, L50 over the row, L63).
- **P15.** A terminal session's inbox is closed, so no child event opens a turn in it (SLR-10).
- **P16.** A handed-off root ended `completed`, and its successor is a root (SLR-30).
- **P17.** A parent creates or acts on a child only while the parent runs, has no paused ancestor, and is not under an ended ancestor, so no session under a pause or below a closing end acts on another session (SLR-13, SLR-34, L49, L61).
- **P18.** No session moves to `running` while it has a paused ancestor (SLR-3, SLR-26, L49).
- **P19.** No step lifts a paused session under an ended ancestor, at any depth, before the cascade closes it (SLR-31, SLR-34, L52, L61). Before the third round it read the session's parent alone.
- **P20.** Every non-terminal session under a paused ancestor, except one under an ended ancestor, has its clocks frozen once the suspension's walk has written its row (steps 5 and 6 of SL-4, L50, L61).
- **P21.** No session moves to `running` while an ancestor on its path has ended with the cascade that closes it at once, by `closes_descendants` or under `close_all`, at any depth (SLR-34, L61, the window of O11 that decision 16 closes). Below an end under `let_finish` the property is silent, as decision 19 states.

Liveness, under the fairness the README states:

- **L1.** Every session that was a non-terminal child of a session when that session ended ends: at once under `close_all`, and under `let_finish` when its turn ends or at `cascadeTimeoutSeconds` (SL-9, SLR-31).
- **L2.** Every session that was a non-terminal descendant of a session when that session ended by a force-terminate, a tree terminate, or while paused, or ended under `close_all`, ends, whatever `onParentEnd` holds (SLR-31, L52).
- **L3.** A session `blocked` under an ancestor that entered a live state, or ended live, leaves `blocked`, or moves under another paused ancestor (SL-4 "Resuming a tree", SLR-6, SLR-28).
- **L4.** A live session left under a paused ancestor by a partial suspension, and not under an ended ancestor, is paused by the backlog sweep (SLR-20).
- **L5.** A `blocked` session whose `paused_ancestor_id` names a terminal session leaves `blocked` (SLR-28, L52; P4b of step 0175.S1 as liveness).
- **L6.** A `dormant` session with no paused ancestor that holds a message in its `wakeOn` wakes (the tree resume's wake, L60).
- **L7.** A session that the suspension's walk froze without pausing it, in a setup or recovering state, and that carries no `suspension_requested` of its own, has its frozen interval ended once it has no paused ancestor (SL-10 "Frozen clocks", L63).

### LC-2 What the model abstracts

A suspension call writes the suspension root's row and each descendant's row in one step, because SL-4 says the call returns once those rows are written; a coordinator crash is a call that writes the root's row alone, which the sweep finishes one descendant per step, so `MaxCrash` also stands for a suspension whose descendant writes interleave with other steps. Each other step is one guarded write that computes the nearest paused ancestor in the write, and, under L61 and L68, whether the session is under an ended ancestor (`ClosingAnc`: a terminal ancestor that carries `closes_descendants` or ended under `close_all`, as decision 19 settles; the `let_finish` cascade keeps its rows). The model never splits a leave, a parent's terminal write, or a `session.send` into a check and a later commit, so it does not check the orderings that "Serialization" in 0146 "SL-4" rules out; the `load_local` tests of the build check them. A `blocked` row records its return state (`ret`), which a `suspended` row keeps when a `blocked` session becomes `suspended`, and which every lift honours; a session whose retries ran out under a paused ancestor records that its parent has not received the `awaiting_client_action` child event, which it sends at the return. The flag that closes descendants at once (`forced`) stands for `closes_descendants`, set by a force-terminate, a tree terminate, and an end while paused. The frozen interval is a row field (`frz`) written only at writes to that row, which the expiry steps read; the time it lasts is not modelled, so the sweep's count of the time before its repair of a missed freeze edge, from the time recorded on the suspension root's row, is not checked. Two ghost fields that no step reads record, at a session's terminal write, its non-terminal children and the non-terminal descendants its end closes at once, and L1 and L2 read them. The cascade closes one child per step, as `cascadeToChildren` does, so a child can act between its parent's end and its own close; under `let_finish`, an `idle` child with a resume notice due is left to finish the notice's turn. Resume admission and creation admission are one check against the tenant's cap. Timers are steps that may fire, so a raise of `perChildMaxAge` by `session.set_limits` changes no state of the model. Under decision 20, `FairSpecWake` assumes that `maxSessionAge` eventually expires a `running` or `idle` session (`AgeOut`, enabled by `WithSessionAge` in `chain3_resume`), because without it the live sessions could hold the cap's places for ever (counterexample R8). Under decision 22, which settled open decision O16 after counterexample R9, the caps leave out `awaiting_client_action` (L69 of 0146), and `FairSpecWake` also assumes the bounds that `maxResumeWindowSeconds` and the `resuming` watchdog put on the recovering states (`RetriesOut`, weakly fair) and the expiry of a session in `awaiting_client_action` whose clock runs (`AcaOut`, enabled by `WithAcaExpiry` in the `chain3_resume` configurations). Under decision 23, which settled open decision O18 after counterexample R10, `FairSpecWake` also assumes the expiry by `maxSuspendedSessionSeconds` of a `suspended` or `blocked` session (`SuspendOut`, enabled by `WithSuspendExpiry` in the `chain3_resume` configurations); the model still gives no fairness to the end of a pod hold (`PodRelease`). Under decision 21, each liveness property of `chain3_end` and `chain3_resume` but L6 is also checked under a fairness formula of its own (`FairL1`, `FairL2`, `FairL3`, `FairL5`, and `FairL7`), which keeps only the conditions of `FairSpec` or `FairSpecWake` that the property's argument uses; a behavior of the full specification satisfies the smaller set, so the check is sound, and the model's README states each set and its argument. Budget suspension, the egress halt, checkpoints, questions, approvals, client tools, and the `sealOnly` and `none` checkpoint policies are left out; the README lists why.

### LC-3 Configurations

The configurations split the concerns, because one configuration with every party, two suspensions, a leave, a kill, and a crash grows past what TLC explores in one hour on the workstation. The model's README lists each with its bounds and checks, and "Model results" the runs and the runs owed. At least one configuration sets the cap below the tree's size (`chain3_client`, `chain3_resume`), one sets a parallelism of 1 with two children (`fan3_admission`), one combines a crash with the expiry timers (`chain2_partial`), and one combines a suspension with a kill under the safety checks (`chain3_end_safety`), so that no checked property holds vacuously for want of the step that tests it.

## Specification and non-specification changes

None to the specification. The model and its runner are non-specification files under `tests/formal/`. Under decision 1 the step edits the records of changes 0146 (revision 24) and 0166 (revision 19), which "Ordering" names. A confirmed counterexample becomes an open decision of this change, and its fix lands in 0146, 0166, or another change. Step 0175.S2 edits the records of 0146 (revision 25), 0166 (revision 20), 0170, 0138, 0135, 0139, and 0131 under decisions 4 to 15, and each of those changes names in its specification section the statements of `spec/` that the redesign changes, so the build step that owns each statement carries it; the digest of 0175.S2 lists them. The second round added the three statements the first round left without an owner (§16.1 `lenny_delegation_parallel_children_high_watermark`, §11.2 **Crash Recovery for Delegation Budget Counters:**, and §12.4 **Delegation budget counter reconciliation on Redis recovery:**) to 0166, carried by 0166.S2. The third round applies decisions 16 and 17 and L61 to L65 of 0146 to 0146 (revision 27), 0166 (revision 22), 0170 (revision 22), 0138 (revision 21), and 0135 (revision 36), each of which names the `spec/` statements they alter for the step that carries them, and the digest of 0175.S2 lists them. The records of decision 22 edit 0146 (revision 30, L69) and 0135 (revision 38): 0146 names in its "Specification changes" the statements of §7.3, §11.1 (**Concurrent-session count.** and **Resume admission.**), §15.1, and §29.3 that L69 alters, which 0146.S1 writes, and plans ADMIT-I3 in 0146.S1. Decision 21 changes only the model.

## Documentation

The `formal/` entry of `tests/README.md` names the new model.

## Tests

The model's checks are the tests. Their results are recorded in this file per configuration, as 0169 records its results.

## Model results

### Runs under decision 23 (2026-11-30)

Decision 23 settled open decision O18 (counterexample R10) with the step `SuspendOut`, the expiry by `maxSuspendedSessionSeconds` of a `suspended` or `blocked` session, which `WithSuspendExpiry` enables in the `chain3_resume` configurations and which `FairSpecWake` and `FairL6` make weakly fair. Every other configuration sets `WithSuspendExpiry = FALSE`, so their results under decisions 21 and 22 stand, `chain2_resume` included, whose `FairSpecWake` condition on `SuspendOut` is then never enabled. The runs below use the same workstation, lock, TLC, Java, workers, heap, and `-lncheck final` as the runs under decisions 21 and 22; the workstation carried unrelated load throughout, and the coordinator gave the lock to another model's batch from 13:44.

| Configuration | Model | Fairness conditions (strong) | Distinct states (behavior graph, branches) | Time (liveness check) | Violated |
| :-- | :-- | :-- | --: | --: | :-- |
| `chain3_resume_l6`, P1, P13, L6, `FairL6` with `Backlog` | `53a47e9f7` | 17 (8) | 925,563 (2,776,689, 3) | stopped at one hour, 48 min of it in the liveness check | Not finished: no violation of P1 and P13, no verdict on L6 |
| `chain3_resume_l3`, P1, P13, L3 | `53a47e9f7` | 8 (4) | 925,563 (2,776,689, 3) | 15 min 48 s (6 min 34 s) | None |
| `chain3_resume_l6`, P1, P13, L6, `FairL6` | `9fcf36591` | 14 (5) | 925,563 (2,776,689, 3) | 21 min 7 s (11 min 14 s) | None |
| `chain3_resume_l5`, P1, P13, L5 | `9fcf36591` | 2 (2) | 925,563 (2,776,689, 3) | 2 min 36 s (55 s) | None |
| `chain3_resume_l7`, P1, P13, L7 | `9fcf36591` | 3 (0) | 925,563 (2,776,689, 3) | 2 min 37 s (12 s) | None |

The first run kept `Backlog` in `FairL6`, which the set had gained on the model of decision 22 for a `suspended` session that holds a message of the root's client and its pod; `SuspendOut` ends that session too, so `FairL6` drops `Backlog` again at `9fcf36591`, which changes nothing else, and the next run of `chain3_resume_l6` uses 14 conditions, 5 of them strong.

L6 holds on the chain r, a, b with a cap of 2 once the model assumes that `maxSuspendedSessionSeconds` ends a paused session, so counterexample R10 does not recur, and L3, L5, and L7 hold on the same model. The state space grew from 892,335 to 925,563 distinct states with `SuspendOut`. TLC's estimate of the probability of a fingerprint collision was at most 5.7E-7 by its optimistic calculation in every run that finished. No check of the model now waits for an owner's decision. `chain4_leave` and `chain4_leave_partial`, which set `WithSuspendExpiry = FALSE`, stay owed on the model of decision 22 as "Runs under decisions 21 and 22" states, and `chain3_resume` with the full `FairSpecWake` is not run, because the per-property configurations check its properties (decision 21).

### Runs under decisions 21 and 22 (2026-11-30)

The coordinator ran these configurations on 2026-11-30 on the owner's workstation, one at a time under the workstation's lock, released between runs, with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on Eclipse Adoptium 21.0.13.1, 8 workers, a 12 GB heap, and `-lncheck final`, which `run.sh` now passes by default. The time is TLC's own, from its start to its verdict; the liveness check's share follows it. The README of the model states each per-property fairness set and its argument.

**Decision 21 on the model at `0e8f310dd`.** The model of decision 20 with the per-property fairness formulas `FairL1`, `FairL2`, `FairL3`, `FairL5`, and `FairL7` and their configurations, which keep the constants of `chain3_end` and `chain3_resume`. Every property holds, and each check finishes in minutes where the same property under `FairSpec` or `FairSpecWake` ran past the hour or past 4 h 42 min without a verdict.

| Configuration | Fairness conditions (strong) | Distinct states (behavior graph, branches) | Time (liveness check) | Violated |
| :-- | :-- | --: | --: | :-- |
| `chain3_resume_l7`, P1, P13, L7 | 3 (0) | 738,030 (2,214,090, 3) | 52 s (7 s) | None |
| `chain3_resume_l5`, P1, P13, L5 | 2 (2) | 738,030 (2,214,090, 3) | 1 min 16 s (28 s) | None |
| `chain3_resume_l3`, P1, P13, L3 | 8 (4) | 738,030 (2,214,090, 3) | 3 min 54 s (2 min 6 s) | None |
| `chain3_end_l2`, P1, P13, L2 | 4 (2) | 1,301,350 (11,712,150, 9) | 9 min 39 s (4 min 57 s) | None |
| `chain3_end_l1`, P1, P13, L1 | 4 (2) | 1,301,350 (11,712,150, 9) | 9 min 40 s (5 min 6 s) | None |

TLC's estimate of the probability of a fingerprint collision was at most 1.6E-6 by its optimistic calculation in every run. The state space of `chain3_end` was explored in about 4 min 40 s under each smaller set, against 36 min under `FairSpec` with L1 and L2 together, whose behavior graph had 18 branches and 23,424,300 nodes.

**Decision 22 on the models at `5a26ca4e3` and `12ec5e7cb`.** `5a26ca4e3` applies decision 22: `CountedRow` leaves out `awaiting_client_action`, the moves from it to `resume_pending` take `Admit` and the return to it takes none, `AcaOut` stands for `maxAwaitingClientActionSeconds` under the constant `WithAcaExpiry`, `FairSpecWake` makes `RetriesOut` and `AcaOut` weakly fair, and `FairL6` and `chain3_resume_l6` check L6 under decision 21. `12ec5e7cb` adds the strong fairness of `Backlog` to `FairL6` after the first run of `chain3_resume_l6` and changes nothing else, so the other runs hold for both. Every configuration that the change of the caps reaches ran again, except `chain4_leave` and `chain4_leave_partial`, which run past one hour on the workstation, and `chain3_resume` with `FairSpecWake`, whose properties the per-property configurations check.

| Configuration | Model | Distinct states (behavior graph, branches) | Time (liveness check) | Violated |
| :-- | :-- | --: | --: | :-- |
| `chain3_resume_l6`, P1, P13, L6, first run | `5a26ca4e3` | 892,335 (2,677,005, 3) | 2 min 30 s (8 s) | L6, spurious: the trace stutters while `Backlog` stays enabled for a suspended session that holds a message of the root's client, which `FairSpecWake` excludes; `FairL6` gained `Backlog` |
| `chain3_resume_l6`, P1, P13, L6 | `12ec5e7cb` | 892,335 (2,677,005, 3) | 5 min 0 s (9 s) | L6 (R10, below) |
| `chain3_resume_l3`, P1, P13, L3 | `5a26ca4e3` | 892,335 (2,677,005, 3) | 5 min 3 s (2 min 42 s) | None |
| `chain3_resume_l5`, P1, P13, L5 | `5a26ca4e3` | 892,335 (2,677,005, 3) | 1 min 31 s (33 s) | None |
| `chain3_resume_l7`, P1, P13, L7 | `5a26ca4e3` | 892,335 (2,677,005, 3) | 1 min 2 s (8 s) | None |
| `chain2_resume`, P1, P13, L3 to L7 under `FairSpecWake` | `5a26ca4e3` | 36,687 (366,870, 10) | 2 min 43 s (2 min 33 s) | None |
| `chain2_end`, P1, P13, L1, L2, L5 under `FairSpec` | `5a26ca4e3` | 18,092 (180,920, 10) | 6 s (2 s) | None |
| `chain3_end_l2`, P1, P13, L2 | `5a26ca4e3` | 1,301,350 (11,712,150, 9) | 10 min 2 s (5 min 16 s) | None |
| `chain3_end_l1`, P1, P13, L1 | `5a26ca4e3` | 1,301,350 (11,712,150, 9) | 19 min 42 s (5 min 31 s) | None |
| `chain2_client`, P1 to P21 | `5a26ca4e3` | 164,815 | 39 s | None |
| `chain2_closing`, P19, P21 | `5a26ca4e3` | 164,815 | 27 s | None |
| `chain2_extlimit`, P1 to P21 | `5a26ca4e3` | 242,774 | 35 s | None |
| `chain2_childage`, P2, P14, P15, P19 to P21 | `5a26ca4e3` | 54,233 | 4 s | None |
| `chain2_partial`, P1 to P21 except P5 and P20 | `5a26ca4e3` | 341,040 | 51 s | None |
| `chain3_closing_kill`, P19, P21 | `5a26ca4e3` | 1,097,650 | 1 min 1 s | None |
| `chain3_client`, P1 to P21 | `5a26ca4e3` | 731,478 | 1 min 52 s | None |
| `fan3_admission`, P1 to P21 | `5a26ca4e3` | 75,260 | 15 s | None |
| `chain3_extlimit`, P1 to P21 | `5a26ca4e3` | 272,927 | 39 s | None |
| `chain3_leave`, P1 to P21 | `5a26ca4e3` | 875,834 | 6 min 38 s | None |
| `chain3_partial`, P1 to P21 except P5 and P20 | `5a26ca4e3` | 3,205,772 | 5 min 34 s | None |
| `chain3_end_safety`, P1 to P21 | `5a26ca4e3` | 1,097,650 | 4 min 13 s | None |
| `chain3_twosusp`, P1 to P21 | `5a26ca4e3` | 5,280,402 | 19 min 10 s | None |
| `chain3_letfinish`, P1 to P21 | `5a26ca4e3` | 4,327,917 | 12 min 21 s | None |
| `chain3_end_leave`, P1, P13, L1, L2 under `FairSpec` | `5a26ca4e3` | 225,225 (4,054,050, 18) | 37 min 13 s (31 min 14 s) | None |

`chain3_resume_l6` has 892,335 distinct states against 738,030 before decision 22, because `AcaOut` and the refusals of admission add states. `chain3_end_l1` explored its state space in 14 min, against about 4 min 30 s on `0e8f310dd`, with 3.8 GB of swap in use on the workstation during the run; both runs explored the same 1,301,350 states. `chain2_resume` checks L6 with a cap of 3 above its two sessions, so resume admission never refuses there, and L6 holds. `chain3_client` has 731,478 distinct states against 589,531 before decision 22, because a session in `awaiting_client_action` no longer fills its cap of 2; every other safety configuration has the state count it had on the model at `7af97ad16`. The safety runs from `chain3_leave` on ran while unrelated test runs of another project loaded the workstation to load averages of 41 to 74, so their times are longer than the earlier runs' (`chain3_twosusp` 19 min 10 s against 6 min 1 s). TLC's estimate of the probability of a fingerprint collision was at most 2.5E-5 by its optimistic calculation (`chain3_twosusp`) in every run that finished without a violation.

**R10. Paused sessions that keep their pods hold the cap's places for ever (L6, `chain3_resume_l6`).** The trace, on the chain r, a, b with a cap of 2:

1. r's runtime opens a turn and creates a, and r's idle clock cuts the turn: r becomes `dormant` while a is in setup.
2. a's setup commits to `running`, a creates b, and a ends its turn, `idle`; its `end_of_turn` child event waits in r's inbox as a message in r's `wakeOn`.
3. a loses its pod and is restored to `idle`, and b's setup commits to `running` and b ends its turn, `idle`.
4. The root's client suspends a: a becomes `suspended` and keeps its pod for the pod hold, and b becomes `blocked` under a and keeps its pod.
5. The behavior stutters. a and b hold both places of the cap under L57, so resume admission refuses r's wake, and L6 fails for r.

In the last state no step that `FairSpecWake` makes fair is enabled: no session is `running`, `idle`, recovering, or in `awaiting_client_action`, so `AgeOut`, `RetriesOut`, and `AcaOut` are not; no session has ended, so no cascade is; a holds no message of the root's client, so `Backlog` is not; b's paused ancestor a is still paused, so `AncestorLive` and `Repoint` are not; and `WakeDormant` waits for room. The trace is therefore fair under `FairSpecWake` as well as under `FairL6`, and it is not spurious. It relies on the end of the pod hold, which the model gives no fairness: `PodRelease` stands for it, and the text releases the pod of a session suspended from `idle` after `maxSuspendedPodHoldSeconds`, and of a `blocked` one as of a `suspended` one (0146 "SL-4" **Pods and timers.**). Under `checkpointPolicy: sealOnly` or `none`, which the model leaves out, the paused sessions keep their pods until they resume or end, which 0146 "Limits" states (**A paused session that keeps its pod uses a cap slot.**, L57), and `maxSuspendedSessionSeconds` ends them. R10 is therefore a missing assumption of the model, as R8 was, rather than a behavior the text allows without bound. Open decision O18 in `decisions.md` holds the options, with (a), weak fairness of `PodRelease`, recommended. No issue is filed, because the text bounds the wait and "Limits" states it.

**Which checks wait.** L6 of `chain3_resume` and `chain3_resume_l6` waits for the owner's answer to O18. L3, L5, and L7 hold on the model of decision 22, and the safety properties hold in every configuration that ran.

**Runs owed.** On the model of decision 22: `chain3_resume_l6` once O18 is answered and the model follows the answer; and `chain4_leave` (1 h 16 min on the model of decision 18) and `chain4_leave_partial` (3 h 09 min), whose P10 the change of the caps reaches and which run past one hour on the workstation, so they are listed for the owner's other machine or for a block the owner approves on the workstation. `chain3_end` and `chain3_resume` with the full `FairSpec` and `FairSpecWake` are no longer owed: decision 21 checks their properties in the per-property configurations.

### The run of `chain4_leave_partial` and the stopped liveness checks (2026-11-29 to 2026-11-30)

The coordinator ran `chain4_leave_partial` on the model at `74f8487fd`, which `main` still holds unchanged, under the owner's words in chat on 2026-11-29: "If you find time to try running the TLA models again during the night, do it. Before you do, though, try to troubleshoot the previous runs that got stalled. I don't want to repeat the same exact test and see it stall again." It ran on the owner's workstation under the workstation's lock, from 23:55 on 2026-11-29 to 03:04 on 2026-11-30, with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on Eclipse Adoptium 21.0.13.1, 8 workers, and a 12 GB heap. No other heavy run shared the machine. The configuration lists invariants and action properties alone under `Spec`, so it has no liveness check. TLC reported "Model checking completed. No error has been found.", with a fingerprint collision probability of 0.0099 by its optimistic estimate and 0.0089 from the actual fingerprints.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain4_leave_partial` | 104,928,251 (1,838,927,922 states generated; depth 50) | 3 h 09 min | None |

The run matches the estimate under "Runs owed" below, about 100 to 200 million distinct states and 3 to 7 hours. Every safety check of `chain4_leave` but P5 and P20 holds when a leave races the descendant writes of a suspension that the sweep finishes, P19 and P21 included, so correctness M2 of the redesign's second review finds no violation within these bounds. The builds of 0146.S1 and 0166.S1, which wait for this run under decision 17 (L64 of 0146), no longer wait for it.

**Why the liveness checks of `chain3_end` and `chain3_resume` stop.** Before any further run, the coordinator profiled the runs that had stopped. A run of `chain3_resume` with L3, L5, and L7 and `-lncheck final`, on the same model and under the lock from 22:51 to 23:41 on 2026-11-29, explored its 738,030 distinct states in 8 min, then began the check of 9 branches over 6,642,270 states of the behavior graph and had not finished when its limit stopped it 42 min later. The thread dumps taken each minute showed the 8 liveness workers busy in the search of strongly connected components of the behavior graph (`LiveWorker.checkSccs` and `checkComponent`), reading nodes of the graph back from disk (`AbstractDiskGraph.getNodeFromDisk`), at about 800 % CPU. TLC prints no progress during that phase, so the run looks stalled while it computes. The phase's cost grows with the number of nodes of the behavior graph, the number of branches, and the fairness conditions each component is checked against: `FairSpec` has 15 (6 strong) on the chain of three and `FairSpecWake` 27 (12 strong). The run of every check of `chain3_resume` (R9) finished its liveness check in 17 s because TLC stops at the first violating component. A rerun of `chain3_end` or of `chain3_resume` without L6 on the same model and bounds would stop at the same point, so neither ran again; open decision O17 in `decisions.md` held the options, and decision 21 settles it ("Runs under decision 21" above).

### The run of `chain3_resume` under decision 20 (2026-11-29)

The coordinator ran `chain3_resume` with every check it lists (`TypeOK`, P1, P13, and L3, L5, L6, and L7 under `FairSpecWake`, with `AgeOut` weakly fair) on 2026-11-29, on the model at `74f8487fd`, which is the model of decision 20 unchanged. It ran on the owner's workstation under the workstation's lock, from 21:57 to 22:07 local time, with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on Eclipse Adoptium 21.0.13.1, 8 workers, and a 12 GB heap. The run passed TLC's option `-lncheck final`, which checks the liveness properties once, after the state space is explored; `run.sh` does not pass it.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain3_resume`, every check | 738,030 (8,856,360 in the temporal check of 12 branches) | 10 min 22 s, of which the liveness check took 17 s | L6 (R9, below) |

TLC reported "Temporal properties were violated" and names no property when a configuration lists several. The trace breaks L6 alone: no session is `blocked` anywhere in it, which the premises of L3 and L5 require, and no session outside a paused state keeps an open frozen interval, which the premise of L7 requires. The overnight run of `chain3_resume` with P1, P13, L5, and L7, before `AgeOut` and without `-lncheck final`, ran 4 h 42 min on 682,713 distinct states without a verdict. The two runs check different properties, so the difference in time is not attributed to the option alone.

**R9. Two sessions that wait for a pod hold the cap's places while the root's client keeps resuming them (L6, `chain3_resume`).** The trace, on the chain r, a, b with a cap of 2:

1. r's runtime opens a turn, creates a, and ends the turn, and r's idle clock makes r `dormant` while a is in setup.
2. a's setup commits to `running`, a creates b, and a's idle clock cuts a's turn: a becomes `dormant`, and its child event waits in r's inbox. b's setup commits to `running`.
3. A message from the root's client wakes r through resume admission, with b alone holding a place, and r goes to `resume_pending`.
4. b ends its turn, and its `end_of_turn` child event waits in a's inbox as a message in a's `wakeOn`. a is `dormant` with no paused ancestor.
5. The root's client suspends b, b loses its pod while `suspended`, and a message from the root's client lifts b's suspension through resume admission, with r alone holding a place. b has no pod, so it goes to `resume_pending`.
6. b's retries run out, and b goes to `awaiting_client_action`. The behavior then loops: r's retries run out and r goes to `awaiting_client_action`, the root's client resumes r, which returns to `resume_pending`, and so on for ever. b stays in `awaiting_client_action`.

From step 5 on, r and b hold no pod and are in states the caps count, so resume admission refuses a's wake for ever, and L6 fails for a. The model gives no fairness to the exit from `resume_pending`, so the behavior that stays at step 5, with r and b in `resume_pending` for ever, is fair under `FairSpecWake` as well and breaks L6 in the same way; TLC printed the loop.

The printed loop relies on two bounds that the model leaves out, as R8 relied on `maxSessionAge`. b stays in `awaiting_client_action` for ever, which `maxAwaitingClientActionSeconds` rules out, because b has neither a paused ancestor nor `suspension_requested`, so its clock runs, and the **Timers** table of 0146 "SL-10" ends the session `expired` when the clock runs out; and a session leaves `resume_pending` when `maxResumeWindowSeconds` moves it to `awaiting_client_action` (§6.2 "Pod State Machine", **`resume_pending` wall-clock cap:**). `chain3_resume` runs with `WithExpiry = FALSE`, and neither `Expire` nor `RetriesOut` carries fairness.

With both bounds added, the text still allows the behavior in which the root's client resumes b as well as r each time one reaches `awaiting_client_action`, and neither restore commits. The model's actions allow it, because `RootResume` moves a session in `awaiting_client_action` with no paused ancestor to `resume_pending` with no admission check and `RetriesOut` returns it; no run has checked that behavior. The sentences that allow it:

- The caps count both states. 0146 "SL-10" **Caps**: "`CountsTowardConcurrencyCaps` and `countedStatePredicate` count every non-terminal state except `dormant`, and `suspended` and `blocked` without a pod reference." §11.1 "Admission and Fairness", **Concurrent-session count.**, on `main`, counts a session "from its creation until it reaches a terminal state, except while it is `suspended`".
- A resume from `awaiting_client_action` passes no check of the caps. 0146 "SL-10" **Resume admission**: "A retry from `awaiting_client_action` runs the budget admission of 0170 "BG-6" alone, because the caps already count that state (L41)."
- Nothing bounds the number of such resumes. §7.3 "Retry and Resume", **Retry accounting.**: "No other entry into `resume_pending` advances it." The client actions after retry exhaustion include "Resume anyway (explicit override)". **`awaiting_client_action` semantics:**, **Expiry:**: "This timer starts fresh on entry to `awaiting_client_action`". §6.2, **`resume_pending` wall-clock cap:**: "If the timer fires, the session transitions to `awaiting_client_action`, where the client can inspect the session, wait longer, or take another action." 0146 "SL-10" **Timers**, `maxSessionAge`: "It pauses in `dormant`, `suspended`, `blocked`, `resume_pending`, `resuming`, and `awaiting_client_action`".
- A restore is not guaranteed. §7.3 **Resume driver.**: "A claim that fails writes nothing to the session row. The session stays in `resume_pending`, the driver attempts again later, and step 3c bounds the wait." **Credential leases on the replacement pod.**: a lease assignment that the credential service refuses because, among other reasons, the named credential pool or user credential does not exist or is revoked "recurs on every attempt for the session".

A root's client that keeps resuming two sessions whose restores fail, under pool exhaustion or a credential refusal that recurs on every attempt, therefore holds the cap's places for as long as it keeps resuming them, and every wake, return, and creation in the tenant that needs a place waits that long. 0146 "Limits", **A tree whose parent cannot recover waits.**, bounds the hold of a parent that cannot be restored by "`maxResumeWindowSeconds` plus `maxAwaitingClientActionSeconds`", which holds only while no client resumes it. R9 is therefore a behavior the text allows, beyond the two bounds the model leaves out. Open decision O16 in `decisions.md` holds the options, with (a), counting no session in `awaiting_client_action` against the caps, recommended, and [ADMIT-I3](../../issues/ADMIT/ADMIT-I3-client-resumes-of-unrestorable-sessions-hold-cap-places.md) records the behavior.

**Which checks wait.** L6 of `chain3_resume` waits for the owner's answer to O16 and the model change it brings, under the rule that no check a known counterexample breaks is run again before the fix. L3, L5, and L7 do not wait. L3 is the property R9 could also reach, because resume admission refuses the return of a `blocked` session in the same way, but not within the bounds of `chain3_resume`: a `blocked` session whose return needs admission holds no pod and no place, so the other two sessions of the chain would have to hold both places, and one of them is the ancestor its `paused_ancestor_id` names, which L3's premise requires to be live or ended. A live ancestor that holds a place is `running` or `idle`, which `AgeOut` ends, and an ended one leaves the `blocked` session to the cascade under `close_all`. A larger tree or a lower cap can reach L3 through R9. The other liveness configurations use `FairSpec` without `AgeOut` (`chain2_end`, `chain3_end`, `chain3_end_leave`) or set a cap above the tree's size (`chain2_resume`), and the safety configurations check no liveness property, so R9 affects none of them.

**Runs owed.** Decision 17, as amended on 2026-11-29 and by decision 20, sends these configurations to the owner's other machine, each with `run.sh` at 8 workers and a 12 GB heap or more, and no time limit; the run above shows that `chain3_resume` with `-lncheck final` finishes on the workstation in about ten minutes, which `run.sh` would reach only through a change under `tests/formal/`:

| Configuration | Checks | Bounds | Expected size and time |
| :-- | :-- | :-- | :-- |
| `chain3_resume` | `TypeOK`, P1, P13, and L3, L5, L7 under `FairSpecWake`, with `AgeOut` weakly fair (decision 20); L6 waits for O16 | r, a, b; client suspensions; cap 2, parallelism 1; 1 suspension, 1 pod loss, 0 leaves, 0 kills, 0 crashes; root `close_all`; `WithExpiry = FALSE`, `WithSessionAge = TRUE` | 738,030 distinct states and 8,856,360 states of the behavior graph; 10 min 22 s on the workstation with `-lncheck final` for every check |
| `chain3_end` | `TypeOK`, P1, P13, L1, L2 under `FairSpec` | r, a, b; client suspensions; cap 3, parallelism 1; 1 suspension, 0 pod losses, 0 leaves, 1 kill, 0 crashes; both root values; `WithExpiry = FALSE` | 1,301,350 distinct states, explored in 36 min on the workstation; the liveness check of 18 branches over 23,424,300 states of the behavior graph ran past the hour without finishing |

`chain4_leave_partial` ran on the workstation on 2026-11-29 and 2026-11-30 with no violation ("The run of `chain4_leave_partial` and the stopped liveness checks" above), so the builds of 0146.S1 and 0166.S1 no longer wait for it. Decision 21 replaces the runs of `chain3_resume` and `chain3_end` in this table with one configuration per property, which ran on the workstation on 2026-11-30 ("Runs under decisions 21 and 22" above). The run of `chain3_resume` with L3, L5, and L7 there shows that its liveness check takes longer than the run with every check: 8 min of exploration and more than 42 min of liveness check without a verdict.

### Runs after the owner's answers (step 0175.S2, 2026-11-29)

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
| `chain3_end` | 1,301,350 | stopped at 60 min | Not finished: the state space was explored in 36 min (23,424,300 nodes of the behavior graph) with no violation of P1 and P13, and the check of L1 and L2 over its 18 branches had not finished; it is listed for the owner, because the overnight block of decision 17 names `chain4_leave`, `chain3_resume`, and `chain4_leave_partial` |
| `chain3_resume`, every check | 13,203 at the violation | 10 s | L6 (R8, below) |
| `chain3_resume` without L6 | 682,713 | 8 min 30 s | L3 (R8, below) |
| `chain3_resume`, P1, P13, L5, L7 | 682,713 | stopped at 60 min | Not finished: the state space was explored with no violation of P1 and P13, and the check of L5 and L7 had not finished; it joins the overnight block |

Every safety property holds in every configuration that lists it, P19 and P21 in every safety configuration among them, so the window under an ended ancestor is closed (R7 does not recur), and L1 and L2 hold in `chain2_end` and `chain3_end_leave`, so R6 does not recur at depth two. The counterexamples R1 to R5 of step 0175.S1 do not recur.

**R8. A session that resume admission refuses can wait for room forever (L6 and L3, `chain3_resume`).** With a cap of 2 on the chain r, a, b, live sessions can hold the cap's two places for ever, because the model gives no fairness to the steps that end a turn or a session: in the first trace a `dormant` r holds `a`'s `end_of_turn` event while a is `idle` and b is `running` for ever, so r's wake is never admitted (L6); in the second, after a suspension of r and its resume, b is `blocked` under a without a pod while r and a alternate between `running` and `idle` for ever, so the tree resume never returns b (L3). 0146 promises the wake and the return only once the cap has room, and `maxSessionAge` bounds the sessions that hold it, so the step judges R8 a missing assumption of the model; open decision O15 in `decisions.md` held the options, with (a), a fairness assumption that stands for `maxSessionAge`, recommended. The runs that followed left L3 and L6 out of `chain3_resume`. The owner chose (a) on 2026-11-29 (decision 20): the model gains `AgeOut`, weakly fair under `FairSpecWake` and enabled by `WithSessionAge` in `chain3_resume` alone, and `chain3_resume` lists L3 and L6 again; no configuration has run with it.

**The overnight block (2026-11-29).** The block of decision 17 took the workstation's lock at 02:16 and held it for every run: `chain4_leave` explored 42,543,136 distinct states in 1 h 16 min with no violation, P19 and P21 included, so the narrowed leave refusal of decision 18 breaks no checked property on the chain of four. `chain3_resume` (P1, P13, L5, L7) explored its 682,713 distinct states in about 6 minutes, and its check of L5 and L7 over 4,096,278 distinct states of the behavior graph had not finished when the owner stopped the block at 08:14, 4 h 42 min after the run started, with the words "Yes, stop it", because the block had run 5 h 54 min against the approved block of about three hours. The coordinator stopped the driver first, so `chain4_leave_partial` did not start, then the TLC run, and the block released the lock at 08:14. `chain3_resume` has no verdict, and `chain4_leave_partial` has not run; both are listed for the owner's other machine with `chain3_end` (below), and no further model run starts without the owner's approval.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `chain4_leave` | 42,543,136 | 1 h 16 min | None |
| `chain3_resume`, P1, P13, L5, L7 | 682,713 (4,096,278 in the temporal check) | stopped by the owner after 4 h 42 min | Not finished: no verdict |
| `chain4_leave_partial` | Not run | | |

**Runs owed on the owner's other machine.** "Runs owed" under "The run of `chain3_resume` under decision 20" above lists them as R9 leaves them: `chain3_resume` without L6, `chain3_end`, and `chain4_leave_partial`. `chain4_leave_partial` ran on the workstation on 2026-11-29 and 2026-11-30 and passed; the other two waited for open decision O17, which decision 21 settled, and their properties were checked one per configuration on 2026-11-30 ("Runs under decisions 21 and 22" above).

### Reruns under the redesign (step 0175.S2)

These runs predate the review round of step 0175.S2, which changed the model; "After the review of step 0175.S2" below lists the runs owed. Step 0175.S2 updated the model to 0146 at revision 25 and reran the configurations on 2026-11-28 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java (OpenJDK 11.0.26), 8 workers and a 12 GB heap, one run at a time under the workstation's lock, each bounded at one hour as `.claude/rules/working-practices.md` states. Every safety configuration but `chain2_closing` leaves out P19, which counterexample R7 below breaks. The time is TLC's own.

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

| Property | Result under the redesign |
| :-- | :-- |
| P1 to P5, P7 to P18 | Hold in every configuration that lists them. P4 holds with leaves (R2 does not recur), P7 holds with leaves (R3 does not recur), P11 holds in `fan3_admission` (R4 does not recur), and P14 holds as the frozen clocks state it (R5 does not recur). P18 holds in `chain3_partial`, where a suspension's descendant writes interleave with every other step. |
| P19 | Fails in `chain2_closing` (R7). |
| L1, L2 | Hold, with leaves in `chain3_end_leave`, as these runs stated them: over the children of a terminal parent. R6 does not recur at depth one, because a leave from an ended parent is refused. The review of the step found that it recurs at depth two, which this statement of L1 and L2 could not see (below). |
| L3 to L6 | Hold in `chain2_resume`, and L5 in `chain2_end`. |
| P6, P4b | Removed: P6 checked the direct resume that L49 refuses (R1), and P4b, which G1 broke, is the liveness property L5. |

The constructions that the counterexamples R1 to R5 of step 0175.S1 needed no longer exist in the model: the root's client resumes no session under a paused ancestor (R1, R3), no leave runs under a pause or with a `blocked` session in the subtree (R2, R3), and every non-terminal child counts toward the parallelism (R4). R6 at depth one needed a leave from an ended parent, which the model refuses; R6 at depth two remains (below).

**R7. A paused child of a session that ended while paused can be lifted before the cascade closes it (P19, confirmed gap).** In `chain2_closing`, r's runtime creates a; the root's client suspends r, and a's setup commits and lands `blocked` under r with its task held; the root's client cancels r, which ends with `closes_descendants` (decision 7); before the cascade's write reaches a, the root's client resumes a. a's nearest paused ancestor is none, because a terminal session pauses nothing (0146 "Terms", L52), so the resume is admitted and a becomes `idle` with its held task, after which a delivery point opens a turn. The cascade then closes a at once, so L1 and L2 hold. The same window follows a force-terminate and a tree terminate, which `ForceTerminate` and `TreeTerminate` share with an end while paused, and a child of such a session in a setup state commits to `running` in it. The cascade closes each child in a write of its own after the parent's terminal write, as `cascadeToChildren` in `pkg/gateway/core/session/sessionserver/usage.go` does on `main`. Open decision O11 and [DTREE-I6](../../issues/DTREE/DTREE-I6-closing-end-leaves-children-resumable-until-cascade.md).

**A gap the reruns found and the step settled as a default.** The first rerun of `chain2_extlimit` reached a child in `awaiting_client_action` that an external limit had named, so it carried `suspension_requested`, under a client-suspended root: the retry ran out, and the child stayed in `awaiting_client_action` under a paused ancestor, which P5 refuses. 0146 at revision 25 did not say whether such a session is moved to `blocked`. Step 3 of "Steps" in 0146 "SL-4" now states that a session with its own `suspension_requested` keeps it and its state under a walk, as a `suspended` one keeps its suspension, and the digest lists it as a default. The owner settled the case on 2026-11-28 as L62 of 0146 (SL-Q15 (a)), under which the walk blocks such a session and keeps its request.

**Modelling errors fixed during step 0175.S2.**

- The first version of the sweep wrote the return state from the field it was replacing rather than from the row, which TLC reported as an evaluation error in `chain2_resume`.
- The first liveness runs put strong fairness on backlog resume and on the wake of a dormant session in `FairSpec`, which every liveness configuration uses, and `chain3_end`'s liveness check ran past fourteen minutes on a state space it had explored in one; that run was stopped. `FairSpecWake` now adds the two conditions for `chain2_resume` alone, which checks L6.

**Run on the owner's workstation in a block of about three hours (decision 17).** `chain4_leave_partial`, the chain of four with a leave and a suspension whose descendant writes the sweep finishes, which explores the interleavings of correctness M2 of the second review: on the chain of three the partial suspension multiplies the state space by about 2.5 (`chain3_partial` against `chain3_client`), so it would run past one hour on the workstation, where `chain4_leave` took 44 minutes. It lists every safety check except P5 and P20, P19 and P21 included since the third round. Under decision 17 the builds of 0146.S1 and 0166.S1 wait for it, and it runs on the owner's workstation in a block of about three hours with no other heavy run, an exception to the one-hour limit that the owner granted for this run.

### After the review of step 0175.S2

The review of step 0175.S2 found two defects of the model's fidelity and several configurations under which a checked property held vacuously, and the model changed after the runs above. No configuration has run on the changed model: the runs waited for the owner's answers to open decision O11 and to SL-Q15 and SL-Q16 of 0146, which the model reads, and "After the owner's answers" below applies them.

**R6 recurs at depth two (L2, found by the review).** The runs above stated L1 and L2 over the children of a terminal parent, so a session that left the tree before the cascade reached its parent dropped out of both properties. On the chain r, a, b, an operator force-terminates r, and before the cascade closes a, the root's client releases b, or a's runtime does, because the leave's check reads only b's parent, a, which is not terminal, and b has no paused ancestor, because a terminal session pauses nothing. b becomes a root and keeps running, although the force-terminate was to close every descendant r had. The same window follows a tree terminate, an end while paused, and an end under `close_all`. In that window a also creates children, opens turns, and sends messages, and the root's client resumes or messages a and b. L1 and L2 now read the children and the descendants recorded at the terminal write, and `chain3_end_leave` was expected to break L2 with this trace until decision 16 refused the release. Open decision O11 (revised), settled by decision 16, and [DTREE-I6](../../issues/DTREE/DTREE-I6-closing-end-leaves-children-resumable-until-cascade.md).

**The frozen clocks.** The runs above read the frozen clocks as a guard over the nearest paused ancestor, which diverges from a mechanism written at row edges: an ancestor's resume into `resume_pending`, its restore whose retries run out into `awaiting_client_action`, and its live end change no descendant row while they change the descendant's nearest paused ancestor. The model now keeps the interval as a row field that the walk, a landing in `blocked`, a suspension, a lift, a commit, and the tree resume write, and checks P14 and P20 over it.

**Other changes of the model.** A `suspended` row keeps the return state it had as a `blocked` one, and every lift returns the session to it. A session whose retries run out under a paused ancestor sends its `awaiting_client_action` child event at the return. A `let_finish` child with a resume notice due finishes the notice's turn. `fan3_admission` is back to a parallelism of 1, because with two children a parallelism of 2 is never exceeded and P11 held vacuously there; `chain3_client` and the new `chain3_resume` set the cap below the tree's size, so that P10 is reached at its bound and a tree resume can be refused; and `chain3_end` gains a suspension. The new configurations are `chain3_closing_kill` (P19 and P21 after a kill, at depth two), `chain2_partial` (a partial suspension with the expiry timers), `chain3_end_safety` (the safety checks with a kill), and `chain3_resume`.

**Runs owed after the answers.** Every configuration of the model's README, once the model follows the answers to O11, SL-Q15, and SL-Q16, which "After the owner's answers" below applies. Scaled from the runs above, with an estimated factor of 1.5 for the new row fields on the safety configurations and 2 to 3 for the ghost fields on the liveness configurations, every configuration but three finishes within 30 minutes on the workstation. `chain4_leave` (about 65 to 75 minutes) and `chain4_leave_partial` (about 3 hours) pass one hour, and `chain3_resume` (20 to 60 minutes) may pass it. Decision 17 places `chain4_leave_partial` in a block of about three hours on the owner's workstation; `chain4_leave` and `chain3_resume` are stopped at one hour and listed for the owner unless the owner places them in the same block. The README lists the estimate of each.

### After the owner's answers (step 0175.S2, third round)

The owner answered O11, O12, SL-Q15, SL-Q16, and SL-Q18 on 2026-11-28 (decisions 16 and 17, L61 to L65 of 0146), and O13, O14, and SL-Q17 in chat the same day (decisions 18 and 19, L66 to L68). The third round changed the model to follow them and ran no configuration; SL-Q17 concerns client tools, which the model leaves out. A SANY parse of the module with the pinned jar passed. The changes:

- `ClosingAnc`, the predicate "under an ended ancestor" as decision 19 settles it (a terminal ancestor with `closes_descendants` or `close_all`), guards `Create`, the parent's operations, the leaves, `RootResume`, `RootMsg`, `Output`, `Deliver`, `WakeDormant`, `AncestorLive`, `Backlog`, `Sweep`, and `SweepStamp`; `SuspendIn` writes nothing on such a session; and `StartCommit` and `RestoreCommit` close it by the close rule, passing `forced` on when an ancestor carries it (decision 16).
- `Blockable` no longer exempts a session that carries its own `suspension_requested`, so the walk blocks it with its request kept, `RetriesOut` lands a restoring one under a paused ancestor in `blocked` with the request kept, and a lifting message of the root's client is held for a session returned to `awaiting_client_action` with an external limit's request (L62).
- The write that records `suspension_requested` sets `frz`, a lift or `Unfreeze` leaves it set while the request is held, and `Expire` with the reason "other" covers such a session for `maxSuspendedSessionSeconds` counted from the request (L63).
- P5, P14, P17, P19, P20, L4, and L7 are restated as LC-1 states, and every safety configuration lists P19 and P21.
- `LeaveOK` refuses a leave only while the leaving subtree holds a `blocked` session whose `paused_ancestor_id` names a session outside it, the leaving session included in the subtree (decision 18); `chain3_leave`, `chain4_leave`, `chain4_leave_partial`, and `chain3_end_leave` reach the newly admitted leaves, and P4 and P7 check that such a leave moves no pointer off an ancestor and lifts no pause.

Expected results: every configuration holds every property it lists, `chain2_closing`, `chain3_closing_kill`, and `chain2_extlimit` included, and `chain3_end_leave` holds L2, because the steps that broke P19, P21, and L2 (R7, the turns and operations below a closing end, and R6 at depth two) are refused under an ended ancestor. The budget path of L65 is outside the model (LC-2).

### Runs of step 0175.S1 against revision 24

The sections below record the runs of step 0175.S1 against 0146 at revision 24, which decisions 4 to 15 answered.

Step 0175.S1 ran every configuration of `tests/formal/sessionlifecycle/` on 2026-11-27 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`), 2 workers per run, in the `eclipse-temurin:21-jdk` container the runner starts, against the sources "Current state" names. Every run finished. TLC stops at the first violation, so each safety configuration was repeated without each violated check until a run explored the whole state space. `chain4_leave` lists only the checks its counterexamples break, because its state space grows past what TLC explores in ten minutes; `chain3_end_leave` was run once per liveness property and once with its invariants alone.

#### Results by property

| Property | Result |
| :-- | :-- |
| P1 to P3, P5, P8 to P10, P12, P13, P15 to P17 | Hold in every configuration that lists them. |
| P4 A `blocked` session points to an ancestor | Fails wherever a leave is allowed (R2). |
| P4b SLR-28 as written | Fails in every configuration with a suspension (G1); the safety net of SL-9 covers it, and L3 holds. |
| P6 A direct resume is not undone | Fails in every configuration with a suspension (R1). |
| P7 Only the root's client lifts a pause | Fails in `chain4_leave` (R3); holds in the other configurations, which have no session between the root and a parent that can transfer. |
| P11 Parallelism | Fails in `fan3_admission` (R4), the one configuration in which a parent has two children. |
| P14 SLR-21 | Holds under its own reading, and fails under the age rule that decision 1 moved into 0146 (R5). |
| L1, L2 The cascade reaches every child | Hold without leaves; fail when a leave races the cascade (R6). |
| L3, L4 The tree resume and the sweep | Hold. |

#### Runs

The distinct states and time are those of the last run of each configuration, which explored the whole state space.

| Configuration | Bounds | Distinct states | Time | Violated |
| :-- | :-- | --: | --: | :-- |
| `chain2_client` | r, a; two suspensions, one pod loss; cap 2; both root values; expiry | 308,647 | 24 s | P4b (G1), P6 (R1) |
| `chain3_client` | r, a, b; one suspension, one pod loss; cap 3; root `close_all`; expiry | 5,697,401 | 13 min 33 s | P4b (G1), P6 (R1) |
| `fan3_admission` | r with a and b; one suspension, one pod loss; cap 2, parallelism 1; root `close_all`; expiry | 3,532,120 | 7 min 30 s | P11 (R4), P4b (G1), P6 (R1) |
| `chain2_extlimit` | r, a; client and external-limit suspensions, two in all; one pod loss; cap 2; both root values; expiry | 512,719 | 39 s | P4b (G1), P6 (R1) |
| `chain3_extlimit` | r, a, b; one client or external-limit suspension; cap 3; root `close_all`; expiry | 1,664,783 | 3 min 51 s | P4b (G1), P6 (R1) |
| `chain3_leave` | r, a, b; one suspension, one leave or hand-off; cap 3; root `close_all` | 5,667,779 | 11 min 46 s | P4b (G1), P6 (R1), P4 (R2) |
| `chain4_leave` | r, a, b, c; one suspension, one leave; cap 3; root `close_all` | not explored to the end | | P4 (R2), P7 (R3) |
| `chain2_childage` | r, a; one suspension, one pod loss; the age rule; expiry outside `wakeOn` | 121,458 | 5 s | P14 (R5, expected) |
| `chain2_end` | r, a; one suspension, one kill; `FairSpec` | 41,355 | 15 s | None |
| `chain3_end` | r, a, b; one kill; `FairSpec` | 49,344 | 1 min 9 s | None |
| `chain3_end_leave` | r, a, b; one kill, one leave; `FairSpec` | 205,597 (invariants) | 12 s | L1, L2 (R6) |
| `chain2_resume` | r, a; two suspensions, one cut by a crash; `FairSpec` | 65,676 | 20 s | None |

`chain3_client` and `chain3_leave` run longer than the ten minutes the step aimed for; the two-suspension and `let_finish` cases moved to the chain of two for that reason, and a configuration with two suspensions on the chain of three reached 8,186,426 distinct states in 16 min 40 s during the step.

On 2026-11-27, after the step, the owner set that the models run ad hoc and belong to no gate, with 8 workers and a 12 GB heap and at most one hour per run on the workstation ("Run with 8 workers and 12GB of heap. Drop the 10 minute limit (these tests shouldn't be part of any gate, only run ad-hoc), but also don't run anything that's going to take more than 1 hr on this machine for now. I can farm those tests out to a different machine."), and that a run leaves out the checks a counterexample already breaks while its fix has not landed. Three configurations then ran the cases moved to the smaller chains on the larger ones, on the host's Java (OpenJDK 11.0.26):

| Configuration | Bounds | Distinct states | Time | Violated |
| :-- | :-- | --: | --: | :-- |
| `chain3_twosusp` | r, a, b; two suspensions, one pod loss; cap 3; root `close_all`; expiry; checks except P4b and P6 | 16,806,904 | 12 min 13 s | None |
| `chain3_letfinish` | r, a, b; one suspension, one pod loss; cap 3; both root values; expiry; checks except P4b and P6 | 22,749,016 | 15 min 8 s | None |
| `chain4_safety` | the bounds of `chain4_leave`; checks except P4, P4b, P6, and P7 | not explored to the end: stopped at 30 min with 59,444,646 distinct states and a growing queue | | None up to the stop |

`chain4_safety` was owed on a larger machine. Step 0175.S2 removed it, because `chain4_leave` lists its checks under the redesign and ran to the end on the workstation.

#### Counterexamples

Each trace below was checked against 0146 at revision 24, 0166 at revision 19, and the specification and code on `main` at `cf4cb5480`. None of the mechanisms is built on `main`, so each is a gap in the design text, which the steps of 0146 and 0166 would build as written.

- **R1. A resume the root's client asks for is undone when the session has no pod (P6, confirmed gap).** In `chain2_client`, child a's turn is cut by the idle clock and a becomes `dormant`, with no pod; the root's client suspends r, and a becomes `blocked` under r. A `blocked` session that held its pod reaches the same state when the pod is released at the end of the hold or by a suspension that cannot take hold. The root's client resumes a with `POST /resume`, which SL-2 moves to `resume_pending` because a has no pod. The restore commits, and the `resuming` row of SL-2 lands a in `blocked` under r again, because SLR-4 lists "a restore commit" without the exception it gives "a resume that the root's client did not request for that session". With a pod, the same resume moves a to `idle`, and it stays live. Open decision O6 and [SUSP-I1](../../issues/closed/SUSP/SUSP-I1-direct-resume-without-pod-lands-blocked.md).
- **R2. A leave keeps descendants paused under a session outside their tree (P4, confirmed gap).** In `chain3_leave`, child a of root r creates b, and the root's client suspends r, so a is `blocked` under r while b is still in setup. The root's client resumes a directly, which SL-2 allows, so a is `idle`. b's setup commits and lands `blocked` under r (SLR-4, step 4 of SL-4 "Steps"), because a is not paused. The root's client releases a with `POST /release`. SL-4 "Sessions that left their parent" recomputes the nearest paused ancestor of the leaving session alone, so b keeps `paused_ancestor_id` naming r, which is in another tree. b stays `blocked` while a runs, until r resumes and the tree resume reaches across trees, or until `maxSuspendedSessionSeconds`. `chain4_leave` reaches the same trace, and an exploration run reached it with a in `resume_pending` after a pod loss in place of the direct resume. Open decision O7 and [DTREE-I2](../../issues/closed/DTREE/DTREE-I2-leave-keeps-descendants-paused-under-former-ancestor.md).
- **R3. A parent's transfer lifts a pause that only the root's client may lift (P7, confirmed gap).** In `chain4_leave`, the root's client suspends a, so b is `blocked` under a; it resumes b directly, which SL-2 allows; b's runtime creates c, which lands `blocked` under a (SLR-4); b's runtime transfers c with `session.transfer`. c's new path is r alone, which holds no paused ancestor, so SL-4 "Sessions that left their parent" resumes c through resume admission while a is still suspended. SL-4 "Who suspends and who lifts" and SLR-5 reserve the lift to the root's client. Open decision O8 and [DTREE-I3](../../issues/closed/DTREE/DTREE-I3-parent-transfer-lifts-root-client-suspension.md).
- **R4. A parent's parallelism exceeds `maxParallelChildren` without a creation (P11, confirmed gap).** In `fan3_admission` with `maxParallelChildren: 1`, child a of r becomes `dormant`, which the count leaves out; r creates b, which the count admits; the root's client suspends r, and a, `dormant`, becomes `blocked`, which the count includes. The text checks the count at `session.create` and does not say whether the bound holds afterwards; a wake or a resume of a `dormant` or `suspended` child exceeds it in the same way. Open decision O9 and [ADMIT-I1](../../issues/closed/ADMIT/ADMIT-I1-parallelism-bound-exceeded-by-wake-or-block.md).
- **R5. `perChildMaxAge` and SLR-21 disagree (P14, confirmed contradiction found by decision 1).** In `chain2_childage`, which reads the age rule as decision 13 of 0166 states it, child a loses its pod while running and its restore runs out of retries, so a is in `awaiting_client_action`; the root's client suspends r; a's `perChildMaxAge` passes and a expires, while SLR-21 states that a descendant in `awaiting_client_action` does not expire while an ancestor is suspended. The `ended` event of the expiry reaches r as `nowake`, because that configuration's `wakeOn` leaves out the kind `expired`. Under the reading of SLR-21 (`AgeStopsInACA = TRUE`), P14 holds in every configuration. Open decision O4 and [TIMEOUT-I1](../../issues/closed/TIMEOUT/TIMEOUT-I1-child-age-and-aca-expiry-under-suspension-disagree.md).
- **R6. A leave that commits between a parent's end and the cascade escapes the cascade (L1, L2, confirmed gap).** In `chain3_end_leave`, an operator force-terminates a; before the cascade closes a's child b, the root's client releases b with `POST /release`, which 0166 DPR-16 allows while the root's grant is present; b becomes a root, and no cascade reaches it. A transfer, which re-links b to the live root, has the same effect, which the exploration runs of the step reached first. The run of L1 reaches the same with a non-retryable failure of a under `let_finish`. The cascade closes each child in a write of its own after the parent's terminal write, as `cascadeToChildren` does on `main`, so the window is in the design. Without leaves (`chain2_end`, `chain3_end`), L1 and L2 hold. Open decision O10 and [DTREE-I5](../../issues/closed/DTREE/DTREE-I5-leave-racing-cascade-escapes-force-terminate.md).

#### Differences between the text and itself

- **G1. SLR-28 claims more than its re-pointing gives (P4b).** In every configuration with a suspension, the root's client suspends r while a runs, so a is `blocked` under r; it lifts r with a message, so r is `idle`; before the tree resume reaches a, it cancels r. r ended from `idle`, so SLR-28's re-pointing, which applies when a `blocked` session ends, does not run, and a is `blocked` under a terminal session that is not `ended_suspended`, which SLR-28's "so no `blocked` session is left under ..." excludes. The safety net of SL-9 "A blocked session that ends", under which backlog resume recomputes such a session's nearest paused ancestor, resumes a, and L3 holds with it. The fix is a wording edit of SLR-28, which [DTREE-I4](../../issues/closed/DTREE/DTREE-I4-slr28-overstates-repointing-of-blocked-sessions.md) records. It raises no decision.

#### Gaps found by the review

- **The tree terminate's root state.** Neither 0146 nor 0166 states the terminal state the tree terminate records on the root, or what it does when the root has already ended while descendants still run. The model ends the root `failed`, as a force-terminate does, and applies the route to an ended root; both are model defaults. Open decision O5 and [DTREE-I1](../../issues/closed/DTREE/DTREE-I1-tree-terminate-root-state-and-ended-root-unstated.md).

#### Modelling errors fixed during the step

- The first version cleared a session's record of a direct resume when it became `dormant`, so a session the root's client resumed and that then went `dormant` read as live under a paused ancestor without an exemption. The record now clears when the session is paused again or woken by another sender.
- The first version let `cascadeTimeoutSeconds` expire a child in `awaiting_client_action`, which `let_finish` closes at once, and stated SLR-21 over an ended ancestor. The cascade timeout no longer applies to that state, and P14 reads a suspended ancestor that has not ended.
- The first version required the tree resume to be the step that lifts a `blocked` session whose paused ancestor had already resumed; a leave that resumes such a session is the step the tree resume would take, and P7 now accepts any step once the ancestor's pause is lifted.
- The first liveness runs let the root's client keep a `let_finish` child of an ended parent out of the states the cascade closes, by sending it a message at each turn end; the cascade timeout now runs in every state of such a child, as SL-9 states, and the cascade is strongly fair.