# Decisions: 0188 Gateway–pod coordination generation and fences

## Open decisions

O1 to O9 were raised on 2026-11-30 when the change was created, and the owner settled them the same day (decisions 3 to 11); they sit under "Decisions", in "Settled open decisions O1 to O9". O10 was raised on 2026-11-30 by the check of decision 8 against [0145](../0145-session-isolation/change.md), and the owner settled it the same day (decision 12); it sits in "Settled open decision O10". No decision is open.

## Decisions

1. **Creating the change.** The owner approved on 2026-11-30, in the owner's words: "D1-D9: ok if you think these don't belong in other existing changes". D3 of the placement proposal is this change, "Gateway–pod coordination generation and fences". The placement was re-checked on 2026-11-30 against every unfinished change: no change's topic covers the generation fence on the RPCs listed, the fence's acceptance and refusal rules, the floor, or the lease and mirror lifecycle. [0145](../0145-session-isolation/decisions.md) D44 builds the `CH-ADAPTEREVENTS` consumer and the hold state's entry, which this change uses and does not repeat. [0131](../0131-incremental-checkpoint/steps.md) S7 builds the eviction checkpoint trigger, which does not touch the generation. [0146](../0146-session-lifecycle/steps.md) S1 states that CHGWPOD-I10 stays open because it does not touch the generation fence.
2. **The generation floor (F-10.1.44).** The owner answered RP-6 of the decision document "Retiring the gateway-runtime remediation plan" on 2026-11-30, in the owner's words: "RP-6: ok", to the recommendation: tighten `sessions.coordination_generation` to `CHECK (coordination_generation >= 1)` with a preflight that counts the rows below 1; clamp the in-memory snapshot import, because `ImportState` (`pkg/session/sessionstore/memstore/snapshot.go`) restores the decoded map unchecked; change the `Create` floors to raise any value below 1; delete the floor in `Fencer.loop` (`pkg/gateway/core/coordination/coordfence/coordfence.go`, `if gen <= 0 { gen = 1 }`); and add a unit case in which a reader that returns 0 errors. No phased migration applies, under the rule against compatibility machinery in `.claude/rules/design-principles.md`. This is also the owner's earlier answer of 2026-10-28, recorded in F-10.1.44 of `BUILD-GAPS.md`: tighten the constraint and retire the floor, unless the in-memory store's snapshot restore cannot be shown never to yield a value below 1; the clamp makes the restore yield 1 or more. Step 0188.S2 builds it (GC-1).
3. **A formal model before the build (O1, 2026-11-30).** The owner answered "O1: (a)". Step 0188.S1 builds the TLA+ model under `tests/formal/coordination/` **[design]** and runs its configurations before the code of steps 0188.S2 to 0188.S5, and each counterexample becomes an open decision of this change. The model checks the properties of "Tests" (`formal`), among them the minted-generation property of decision 4.
4. **The fence at the session's fenced generation, and the end of a hold (O2, F-10.1.42, F-10.1.24, 2026-11-30).** The owner answered "O2: ok (I'm assuming fences are random numbers? if not, we couldn't guarantee an equal genration comes from the same replica, right?)", settled as (a): the pod accepts a fence whose generation equals the session's fenced generation, acknowledges it with no gap, and ends hold state with it, and the coordinating replica re-fences at its own generation when it meets `coordinator_hold`. The owner received the clarification under "Settled open decisions O1 to O9" (generations are counters minted by one compare-and-swap under the lease, and the acceptance rests on the minted-generation property, which the model of decision 3 checks), and answered "O2: ok" to it the same day. Option (b), a fence identifier, stays available if the model finds a counterexample.
5. **Telling the refusal classes apart (O3, F-10.1.43, 2026-11-30).** The owner answered "O3: (a)": each refusal carries a `google.rpc.ErrorInfo` detail with a `reason` (`GENERATION_STALE`, `SESSION_NOT_BOUND`, `COORDINATOR_HOLD`) **[design]**, the status codes stay, `lenny_coordinator_handoff_stale_total` counts the stale class, and `lenny_coordinator_fence_refused_total{reason}` counts each.
6. **The generation a barrier carries (O4, CHAN-I3, F-10.1.35, 2026-11-30).** The owner answered "O4: ok", settled as (a): the barrier's target lister reads each session's generation and pod assignment from the session row for each mirror row it lists, and the Sweeper stays the only writer of `REG-COORDMIRROR`.
7. **Releasing the lease and the mirror row (O5, CHAN-I2, 2026-11-30).** The owner asked for elaboration, received the context recorded under O5 in "Settled open decisions O1 to O9", and answered "O5: (a)": the holder releases the lease and marks the mirror row released in the transaction of a terminal write, and a draining replica does the same for each session once its barrier checkpoint has ended, before it closes its stores.
8. **When a session holds the lease, and pods with several slots (O6, F-10.1.39, F-10.1.21, 2026-11-30).** The owner answered "O6: (a) but can you clarify how this work with pods with multiple slots?", settled as (a): the lease is acquired when the session's pod is bound, at the points the code uses, and renewed in every state in which the row names a pod, and the off-holder forward of §29.3 applies to a terminal write in those states. The owner received the clarification under "Settled open decisions O1 to O9" (leases are per session, and the holder of a session's lease decides the disposition of that session's slot), and answered "O6: ok" to it the same day. GC-6 **Pods with several slots.** states it. Checking it against 0145 found that the two changes state the end of a pod-scoped hold differently, which is open decision O10.
9. **The Postgres fallback of the lease (O7, F-10.1.41, 2026-11-30).** The owner answered "O7: ok", settled as (a): the specification states the code's mechanism, a transaction-scoped advisory lock and the `session_leases` row.
10. **Releases that no replica performs (O8, F-10.1.21, 2026-11-30).** The owner answered "O8: (a)": the specification states the bound, which the claim-orphan collection, the stale-slot reaper, and lease expiry meet, and the tests assert after the bound that nothing leaked.
11. **A second `Attach` stream for a session (O9, CHAN-I7, 2026-11-30).** The owner answered "O9: (a)": a new stream that passes the generation check replaces the open one, which the adapter closes with `ABORTED` and a `STREAM_REPLACED` reason **[design]**.
12. **How a hold ends on a pod with several slots (O10, 2026-11-30).** The owner answered "0188 O10 and 0145 O30: (b)", which also settles O30 of [0145](../0145-session-isolation/decisions.md#decisions), whose D53 links here. On a pod with several slots, the adapter, one per pod, enters hold state for the whole pod when the `CH-ADAPTEREVENTS` stream ends without an orderly close. Each session leaves hold separately, when its own coordinating replica re-fences it, or when a new coordinator takes over its lease, mints a new generation, and fences it. The hold timeout ends only the sessions that no fence reached in time, and leaves every session already fenced running. GC-2 **The end of a hold.** states it, with the example the owner was given.

### Settled open decisions O1 to O9

Each entry keeps its label, its options, and its recommendation, and states the answer.

**O1. A formal model before the build. Settled 2026-11-30: (a) (decision 3).**

"Formal models first" in `.claude/rules/working-practices.md` binds the rules that a model under `tests/formal/` describes. No model holds the coordination generation: `tests/formal/sessionlifecycle` has no generation, lease, or fence variable, so the rule does not require a model here.

- (a) Model the generation, the lease, the fence, and the pod's check in TLA+ under `tests/formal/coordination/` **[design]** in step 0188.S1, before the code of steps 0188.S2 to 0188.S5. The model has two or three replicas, one pod, and one or two sessions; lease expiry, adoption, the compare-and-swap with an ambiguous outcome, the fence with lost acknowledgements, the resume driver's increment, in-flight requests, a stream replaced, a terminal write on and away from the holder, and a drain. It checks the properties of "Tests" (`formal`). Each counterexample becomes an open decision of this change. The runs follow "The owner's workstation": one at a time under the lock, 8 workers and a 12 GB heap, and at most one hour each.
- (b) Extend `tests/formal/sessionlifecycle` with replicas and the generation. That model covers the session state machine of 0146 and delegation, and adding replicas multiplies its state space, whose liveness runs already exceed the workstation's hour.
- (c) Build without a model and rely on the `chaos` and `load_local` tests. Step 0188.S1 is cancelled.

**Recommendation: (a).** The fence exists to exclude a second replica under races that tests sample and a model enumerates; the design relies on a claim a test cannot establish, that no writer raises the generation while a replica holds the lease (GC-2); and F-10.1.42's equal-generation acceptance is safe only if no two replicas ever hold one generation, which is a model property.

**Settled 2026-11-30: (a)** (decision 3), in the owner's words "O1: (a)".

**O2. The fence at the session's fenced generation, and the end of a hold (F-10.1.42, F-10.1.24). Settled 2026-11-30: (a) (decision 4).**

[§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) orders the new coordinator to retry a fence at the same generation, and the pod refuses that retry as stale. [§10.1.4](../../spec/10_gateway-internals.md#1014-coordinator-loss-detection-and-hold-state) lets only a new coordinator's fence end hold state.

- (a) The pod accepts a fence whose generation equals the session's fenced generation, acknowledges it with no gap, and ends hold state with it; the coordinating replica re-fences at its own generation when it meets `coordinator_hold`.
- (b) The fence carries a fence identifier **[design]** that the pod records, and it accepts an equal generation only with the identifier it recorded. The same coordinator's re-fence after a hold uses the identifier it sent. It adds a field to `CoordinatorFenceRequest` and to the pod's state.
- (c) The pod keeps refusing an equal generation. A lost acknowledgement costs a handoff, and a hold over a recovered connection ends by the coordinating replica relinquishing the lease so that another takeover mints a new generation; the §10.1.2 retry text changes to say so.

**Recommendation: (a).** A generation is minted by one compare-and-swap under one lease, so an equal generation comes from the coordinator that minted it, which the model of O1 checks; the retry of §10.1.2 then works as written, and a hold over a recovered connection ends without a handoff.

**Settled 2026-11-30: (a)** (decision 4), in the owner's words "O2: ok (I'm assuming fences are random numbers? if not, we couldn't guarantee an equal genration comes from the same replica, right?)". The clarification the owner received: generations are not random. A generation is a counter on the session row, minted by a compare-and-swap from g to g+1 under the lease, which only one replica can win, so only the minting replica can send a fence at that generation. This rests on the property that a replica sends only generations it minted, never one it read, including the case where its compare-and-swap succeeded but it did not learn so. The model of O1 checks that property. Option (b), a random fence identifier, would make it hold by construction at the cost of a protocol field, and stays available if the model finds a counterexample. The owner answered "O2: ok" to the clarification the same day.

**O3. Telling the refusal classes apart (F-10.1.43). Settled 2026-11-30: (a) (decision 5).**

The pod returns `FailedPrecondition` for a stale fence and for a session it does not hold bound, and the gateway counts both as stale and relinquishes.

- (a) Each refusal carries a `google.rpc.ErrorInfo` detail with a `reason` (`GENERATION_STALE`, `SESSION_NOT_BOUND`, `COORDINATOR_HOLD`) **[design]**; the status codes stay; `lenny_coordinator_handoff_stale_total` counts the stale class, and `lenny_coordinator_fence_refused_total{reason}` counts each.
- (b) A distinct status code per class, such as `NotFound` for a session the pod does not hold bound. A code carries no room for a later class, and `NotFound` reads as a missing resource to generic gRPC clients.
- (c) The pod returns the response body with the refusal, and the client stops dropping it. The body is not a standard carrier for an error on a non-OK status.

**Recommendation: (a).** The codes keep stating what a caller can do, the reason is machine-readable with the standard detail type, and adding a class later adds a reason.

**Settled 2026-11-30: (a)** (decision 5), in the owner's words "O3: (a)".

**O4. The generation a barrier carries (CHAN-I3, F-10.1.35). Settled 2026-11-30: (a) (decision 6).**

The barrier's target lister reads the generation from `REG-COORDMIRROR`, which only the Sweeper refreshes.

- (a) The lister reads each session's generation and pod assignment from the session row for each mirror row it lists.
- (b) The session server writes the mirror at bind and at the resume commit, which adds a writer to `REG-COORDMIRROR` and its §28.3 row.

**Recommendation: (a).** The row holds the value the pod was fenced with, and the mirror keeps one writer, as §28.3 and §10.1.1 state.

**Settled 2026-11-30: (a)** (decision 6), in the owner's words "O4: ok".

**O5. Releasing the lease and the mirror row (CHAN-I2). Settled 2026-11-30: (a) (decision 7).**

No section states that a replica releases its lease or mirror row at a terminal write or a drain, and the code leaves both to expire.

- (a) The holder releases the lease and marks the mirror row released in the transaction of a terminal write, and a draining replica does the same for each session once its barrier checkpoint has ended, before it closes its stores.
- (b) The release at a terminal write only. A drained session waits for the lease's expiry, as today.
- (c) No release, with expiry stated as the rule. CHAN-I2 closes as declined.

**Recommendation: (a).** Another replica adopts a drained session on its next sweep, rather than after the lease's 60-second expiry, and the mirror stops listing sessions nobody coordinates.

**Context the owner received (2026-11-30).** The owner asked for elaboration, and received this. During a gateway rolling update, a draining replica's sessions keep its lease until the lease expires, up to 60 seconds, so no live replica coordinates them: client calls forwarded to a holder that is shutting down wait or fail, pod events are not consumed, and checkpoint barriers cannot run. An explicit release at the end of the drain lets another replica adopt each session on its next sweep, seconds later. A rolling update of N replicas would otherwise hit each replica's sessions in turn. The terminal-write half removes ended sessions from the mirror at once. The cost is one row update inside transactions that already run.

**Settled 2026-11-30: (a)** (decision 7), in the owner's words "O5: (a)".

**O6. When a session before `running` holds the lease (F-10.1.39, and the second departure of F-10.1.21). Settled 2026-11-30: (a) (decision 8).**

§10.1.1 says a `created` or `ready` session holds no lease, while `/start` acquires one on a `ready` row that names a pod and a delegated child's materialization acquires one on a `created` row.

- (a) The lease is acquired when the session's pod is bound, at the points the code uses, and renewed in every state in which the row names a pod; the off-holder forward of §29.3 then applies to a terminal write in those states, so the holder decides the pod's disposition from its binding.
- (b) The lease is acquired at the write of `starting`, and the code's earlier acquisitions move there. A terminal write on a `ready` session bound on a peer keeps deciding the disposition from the row, which is the departure F-10.1.21 records.

**Recommendation: (a).** A bound pod has one replica that can release it, and the specification states what the code does.

**Settled 2026-11-30: (a)** (decision 8), in the owner's words "O6: (a) but can you clarify how this work with pods with multiple slots?". The clarification the owner received: leases are per session, not per pod. On a pod with several slots each session has its own lease, and different replicas can hold them. "The lease is acquired when the session's pod is bound" means when that session is bound to its slot. The holder of session X's lease decides the disposition of X's slot when X ends, and a terminal write for X on another replica is forwarded to X's holder. The pod as a whole is released by 0145's per-slot release and its pod-wide scrub at occupancy zero, so no single session's coordinator owns the whole pod. This is separate from 0145 D44's one `CH-ADAPTEREVENTS` stream per pod, which one lease-holding replica holds. The owner answered "O6: ok" to the clarification the same day. The check of the clarification against 0145 D44, "SI-3" (the slot release), and SIR-45 found them consistent with it, and found that the two changes state the end of a pod-scoped hold differently (O10).

**O7. The Postgres fallback of the lease (F-10.1.41). Settled 2026-11-30: (a) (decision 9).**

§10.1.1 and the `CH-ATTACH` card state `SELECT ... FOR UPDATE SKIP LOCKED` on the session row, and §12.2, §12.4, and the code use a transaction-scoped advisory lock and the `session_leases` row.

- (a) The specification states the code's mechanism.
- (b) The code moves to the row lock, and §12.2 and §12.4 change.

**Recommendation: (a).** The advisory lock is transaction-scoped, so it meets the reason §10.1.1 gives for the row lock (it survives PgBouncer's recycling of connections), and the four sections then agree.

**Settled 2026-11-30: (a)** (decision 9), in the owner's words "O7: ok".

**O8. Releases that no replica performs (F-10.1.21). Settled 2026-11-30: (a) (decision 10).**

After the Sweeper evicts a dead connection, after the coordinating replica is lost, after a failed readopt, and when `ReleaseSuspendedPod` stops between clearing `pod_assignment` and the release, no replica releases the pod, slot, or credential leases.

- (a) The specification states the bound: the claim-orphan collection, the stale-slot reaper, and lease expiry release them, and the tests assert after the bound that nothing leaked.
- (b) A durable release record keyed by session and generation, which a terminal write or an eviction writes and any replica's Sweeper executes, as the remediation plan's P1 proposed. It releases sooner and adds a table, a writer, and a reader to the specification.

**Recommendation: (a).** The bounds exist and are tested today (`TestCrashBetweenTerminalCommitAndRelease_spec_4_6_1`), the cases are failures rather than normal paths, and a crash between a commit and a release reaches the same bound in any design.

**Settled 2026-11-30: (a)** (decision 10), in the owner's words "O8: (a)".

**O9. A second `Attach` stream for a session (CHAN-I7). Settled 2026-11-30: (a) (decision 11).**

- (a) A new stream that passes the generation check replaces the open one, which the adapter closes with `ABORTED` and a `STREAM_REPLACED` reason **[design]**.
- (b) The pod refuses a second stream while one is open. The coordinating replica's reconnect then waits until the pod's keepalive detects the first stream's loss, up to 15 seconds.

**Recommendation: (a).** A stream at a lower stamp is refused by the check, so a second stream that passes comes from the coordinating replica, which opens one only after it lost the first; replacing lets it reconnect at once.

**Settled 2026-11-30: (a)** (decision 11), in the owner's words "O9: (a)".

### Settled open decision O10

The owner settled O10 in chat on 2026-11-30 (decision 12). The entry keeps its options and its recommendation as a record and states the answer.

- **O10. How a pod-scoped hold ends on a pod with several slots (conflict with 0145). Settled 2026-11-30: (b) (decision 12).** 0145 and this change state the end of the hold differently. 0145 "SI-4" **Hold state on the loss of the coordinator alone (SIR-46).**, its "Limits" bullet **A pod-scoped hold.**, and its §10.1.4 row state that on a pod with several slots the hold is pod-scoped and that a successful `CoordinatorFence` ends it, so one session's fence resumes every session on the pod. GC-2 **The end of a hold.** of this change states that the pod-scoped hold ends when each session that has a coordinating replica is fenced again **[design]**. Under decision 8 each session has its own lease, which different replicas can hold, and a fence proves a coordinator for its own session only. The pod cannot tell which of its sessions still has a coordinating replica. The conflict is recorded as open decision O30 of [0145](../0145-session-isolation/decisions.md) as well, under "Members that disagree" in "Reading the program" of [the v1 program](../programs/v1.md).
  - (a) One accepted fence ends the hold for every session on the pod, as 0145 states. A session whose coordinating replica was lost resumes runtime activity with no coordinator until another replica adopts its lease and fences it, and the hold timeout no longer ends it.
  - (b) The hold is entered for the whole pod and ends per session: an accepted fence ends the hold for its own session, every other session stays held, and the hold timeout ends each session that no fence reached. GC-2 and 0145's SIR-46 and §10.1.4 row change to say so.
  - (c) The hold ends for the whole pod once every session the pod has started is fenced again, and the timeout ends every session when one is not. A session whose coordinator returned waits for the sessions of other replicas.
  - *Recommended*: (b). A fence is the evidence that a session has a coordinator, and it is evidence for that session alone. Option (a) lets a session run with no coordinator, which the hold exists to prevent, and option (c) makes one session's lost coordinator cost every session on the pod. It touches 0188.S2 (GC-2, the §10.1.4 row) and 0145.S1 (SIR-46).
  - **Settled 2026-11-30: (b)** (decision 12), in the owner's words "0188 O10 and 0145 O30: (b)". The owner was given this example as context: Pod P has three slots. Sessions A and C are coordinated by replica R1, which holds P's `CH-ADAPTEREVENTS` stream, and session B by replica R2. R1's stream ends without an orderly close, and the adapter enters hold state for the whole pod, so A, B, and C pause. R1 re-fences A and C, and they resume. R2 re-fences B, and B resumes independently of A and C. If R2 were dead, B would stay held until a replica R3 takes over B's lease, mints a new generation, and fences B, or, when no fence reaches B within `coordinatorHoldTimeoutSeconds`, the timeout ends B alone, and A and C keep running. The options not taken were (a), one fence ending the hold for every session, and (c), the hold ending only once every session is fenced.
