# Gateway–pod coordination generation and fences

Status: `Draft`, revision 2, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

One gateway replica coordinates each session. It holds the session's coordination lease, `REG-COORDLEASE`, and stamps the session's `coordination_generation` on every RPC it sends to the session's pod. A replica that takes over coordination increments the generation and fences the pod with `CoordinatorFence`, and from the fence onward the pod refuses an RPC that carries an older generation ([§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) **Generation counters:**, [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) step 3, [§28.6](../../spec/28_communication-channels.md#286-exclusivity-and-concurrency-model)). The fence is the mechanism that keeps a replica that has lost coordination from acting on the session after another replica takes it over.

The tree does not meet that contract, and parts of the contract are unstated or contradict each other:

- The gateway stamps no generation on most RPCs, and the adapter compares the generation only in `CoordinatorFence`, `CheckpointBarrier`, `SealSession`, and `UnsealSession`. A replica that has lost coordination keeps delivering client messages on its open `Attach` stream to a pod that a new coordinator has fenced (CHGWPOD-I4, F-10.1.22, High), and its `ExportPaths`, `Interrupt`, `RevokeCredentials`, `Shutdown`, and `SignalDeadline` calls are served (CHGWPOD-I8, CHGWPOD-I10, CHGWPOD-I14, CHGWPOD-I17, and CHGWPOD-I18).
- The adapter detects a generation gap and leaves the session's in-flight RPCs running (CHAN-I1), accepts a second `Attach` stream for a session that has one (CHAN-I7), and runs tool-call dispatch and the other operational RPCs while a barrier holds the session quiesced (CHAN-I4).
- The adapter refuses a fence at the generation it last fenced, which [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) orders the new coordinator to retry when an acknowledgement is lost, so a handoff that succeeded can relinquish its lease (F-10.1.42). The same status code carries three refusal classes, which the gateway counts as one (F-10.1.43). A coordinating replica whose connection to the pod recovers inside the sweep interval cannot end the hold state the adapter entered, so the session ends at the hold timeout (F-10.1.24).
- The gateway raises a stored generation of 0 or less to 1 before it fences, a floor that a landed proposal promised to retire once the database refuses values below 1 (F-10.1.44). The owner settled the retirement on 2026-11-30 (decision 2).
- An ambiguous error from the generation compare-and-swap leaves the generation raised with no adopter (F-10.1.30). The failure funnel compares only the state for an active source, so a stale replica writes the failure edge after a takeover (F-10.1.32, High).
- A release issued on a replica that does not hold the session's binding is a no-op, and in the cases F-10.1.21 lists after an eviction, a coordinator loss, or a failed readopt, nothing releases the pod, slot, or credential leases (the remainder of F-10.1.21, High).
- A barrier sent soon after a resume commit carries a stale generation, because the barrier reads the generation from the coordination mirror, which only the Sweeper refreshes (CHAN-I3, F-10.1.35).
- The specification does not state when a session before `running` acquires the coordination lease, while two paths acquire one (F-10.1.39). It does not state the Sweeper's release of a terminal session's binding (F-10.1.40), states a Postgres fallback that the code does not use (F-10.1.41), and states no release of the lease or the mirror row when a replica drains (CHAN-I2).
- The lease that a bind acquires carries a fixed 60-second TTL while `--coordination-interval` is configurable, so an interval above 15 seconds breaks the four-interval condition of [§12.4](../../spec/12_storage-architecture.md#124-redis-ha-and-failure-modes) at bind (F-12.4.31).
- The runbook for `CoordinatorHandoffSlow` describes the handoff as a step of delegation and names phases that the metric does not carry (GWCOORD-I2, filed with this change).

The owner approved this change on 2026-11-30 as a single-topic change (decision 1), and settled O1 to O9 the same day (decisions 3 to 11). Open decision O10 records a conflict with 0145 on how a pod-scoped hold ends.

## Scope

The change covers the coordination generation and every fence that reads it: the pod's check of the generation on each gateway-to-pod RPC and stream, the fence's acceptance and refusal rules, the generation's floor and its database constraint, the gateway's compare-and-swap and its stale-writer guards, and the coordination lease and its mirror row through the session's life: when they are acquired, renewed, mirrored, and released, and who releases a binding that its holder does not release.

Every item concerns the same generation and the same lease, and building them apart would rewrite the pod's check and the gateway's lease handling more than once, which is the case for one change under the rule on the topic of a change in `.claude/rules/working-practices.md`.

It leaves out:

- The generation fence on `Checkpoint` and `Resume` (CHGWPOD-I7 and CHGWPOD-I13). Open decision D31 of [`0131-incremental-checkpoint`](../0131-incremental-checkpoint/decisions.md) recommends that 0131.S3 and 0131.S5 close them, because those steps rewrite the `Checkpoint` stream and the restore. They call the pod's generation check that step 0188.S2 builds. If the owner settles D31 as option (b), both issues join step 0188.S3.
- The generation fence on the RPCs that [`0133-llm-upstreams-and-cost-budgets`](../0133-llm-upstreams-and-cost-budgets/steps.md) removes (CHGWPOD-I9, CHGWPOD-I12, and CHGWPOD-I15, planned in 0133.S2) and on `SendMessage` (CHGWPOD-I16), which open decision O19 of [`0135-message-delivery`](../0135-message-delivery/decisions.md) recommends deleting.
- The generation fence on the new streams `CH-OUTPUTFILE` and `CH-FILEIMPORT` of [`0135-message-delivery`](../0135-message-delivery/change.md). 0135 states their fence, and the steps that build them call the pod's check of step 0188.S2.
- The hold state's entry condition and the `CH-ADAPTEREVENTS` consumer, which [`0145-session-isolation`](../0145-session-isolation/change.md) builds in 0145.S1 under its decision D44. This change states how a hold ends.
- A gateway reaction to the loss of a concurrent pod's whole connection (F-10.1.23 and F-10.1.38). It is a pod-level failure path rather than a fence.
- The cost of the per-state sweeps (F-10.1.36), which is filed for a SESS issue.
- A `starting` session that no replica adopts (F-10.1.26), which concerns adoption rather than the generation.

## Terms

| Term | Meaning |
| :-- | :-- |
| Coordinating replica | The gateway replica that holds a session's `REG-COORDLEASE` lease and sends the RPCs to the session's pod ([§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination)). |
| `REG-COORDLEASE` | The coordination lease: one holder per tenant and session, in Redis on a compare-and-set with a TTL, and in the Postgres table `session_leases` during a Redis outage ([§28.3](../../spec/28_communication-channels.md#283-registers), register-entry register). |
| `REG-COORDMIRROR` | The `coordination_lease` table in Postgres, one row per tenant and session that projects the lease's holder and generation. The barrier reads it to find the sessions a draining replica coordinates ([§10.1.8](../../spec/10_gateway-internals.md#1018-rolling-updates-and-the-checkpointbarrier-protocol)). |
| Coordination generation | The `coordination_generation` column of the session row. A takeover's compare-and-swap and the resume driver's `resume_pending → resuming` write each add one. |
| Generation stamp | The generation a gateway-to-pod request carries in its `coordination_generation` field. |
| Fence | The `CoordinatorFence` RPC on `CH-FENCE`, with which a new coordinator installs its generation on the pod ([§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) step 2). |
| Fenced generation | The generation of the last fence the pod accepted for a session, held per bound session (`last_fenced_generation`). A session the pod has not fenced has none. |
| Generation check | The pod's comparison of a request's stamp with the session's fenced generation. This change builds it as one helper that every fenced RPC and stream calls **[design]**. |
| Refusal class | One reason the pod refuses a fence or a request: a stale generation, a session the pod does not hold bound, or hold state. |
| Generation floor | The `if gen <= 0 { gen = 1 }` in `Fencer.loop` (`pkg/gateway/core/coordination/coordfence/coordfence.go`), which raises a stored generation below 1 before a fence. |
| Hold state | The adapter's state after it loses its coordinating replica: it pauses the runtime and refuses every RPC other than a fence with `UNAVAILABLE` and a `coordinator_hold` detail ([§10.1.4](../../spec/10_gateway-internals.md#1014-coordinator-loss-detection-and-hold-state)). 0145.S1 restates when it is entered. |
| Failure funnel | `ReportSessionFailure` and its guard `reportGuard` in `pkg/gateway/core/session/sessionserver/failure.go`, through which a stream failure writes the session's failure edge. |
| Sweeper | The coordination Sweeper in `pkg/gateway/core/coordination/coordination/coordination.go`, which renews leases, adopts lapsed ones, writes the mirror, and releases terminal bindings on each replica. |
| Off-holder forward | A request that reaches a replica other than the coordinating one and is forwarded to it on `CH-HOLDERFORWARD` ([§29.3](../../spec/29_communication-scenarios.md#293-interactive-message-send) **Forwarding.**). |

## Resource owners

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| `REG-COORDLEASE` lease of a session | The replica that binds the session's pod at `/start` or `POST /v1/sessions/start`, the replica that materializes a delegated child, the resume driver, and the Sweeper when it adopts a lapsed lease (GC-6). Each session has its own lease, also on a pod with several slots (decision 8) | The holder when it writes a terminal state or a `suspended` session's row stops naming a pod; the holder at the end of its drain (decision 7); the holder when a fence is refused or relinquished; otherwise the lease's expiry |
| `REG-COORDMIRROR` row | The Sweeper, when it renews or adopts a lease | The holder, in the transaction of a terminal write and at the end of its drain (decision 7); the Sweeper, which marks the row released when the session is terminal or the lease lapses |
| The pod's fenced generation of a session | The adapter, when it accepts a fence | The adapter, when the session is unbound from the pod |
| A session's `Attach` stream on the pod | The coordinating replica at the session's first message delivery | The coordinating replica when it releases the binding; the adapter when a newer stream at the fenced generation replaces it, or when a fence raises the generation (GC-3) |
| In-flight RPCs of a session on the pod | The coordinating replica | The adapter, which cancels each one whose stamp a fence superseded (GC-3) |
| The pod or slot, the claim, and the credential leases of a terminal session | The bind | The holder of the binding; the Sweeper on the replica that holds a binding whose terminal write ran elsewhere; and, for a binding no replica holds, the claim-orphan collection, the stale-slot reaper, and lease expiry within their bounds (GC-7) |

## High-level design

The pod checks the generation stamp on every request for a session, through one helper, and the gateway stamps the coordinating replica's generation on every request. A fence at the generation the pod already holds is a retry and is accepted, so a lost acknowledgement no longer costs the lease, and a coordinating replica whose connection recovered ends the pod's hold state with that same fence. When a fence raises the generation, the adapter cancels every in-flight request and closes every stream of the session that carries the older generation. Each refusal names its class, and the gateway counts each class apart.

The database refuses a generation below 1, the in-memory store's snapshot import clamps one, and the floor in the gateway's fence loop goes away, so a stray 0 fails loudly. The gateway re-reads the generation after an ambiguous compare-and-swap, and every failure edge from an active state compares the generation as well as the state.

The specification states when a session acquires and releases its lease, which replica releases a binding that its holder did not release, and the Postgres fallback that the code uses. The barrier reads the generation from the session row. The lease a bind acquires carries the same TTL as the Sweeper's renewals.

A TLA+ model of the generation, the lease, and the fence runs before the code (decision 3). It checks the property on which the acceptance of an equal generation rests: a replica sends only generations it minted (decision 4).

## Requirements

The build steps write the requirements on the GWCOORD page (`spec/components/gateway/session-coordination.md`) and the CHGWPOD page (`spec/interfaces/channels/gateway-to-pod.md`) when those pages have landed, and in the numbered sections of "Specification changes" until then. No requirement identifier exists for this change yet.

## Current state

Checked against the tree at `e13b6d6d3`.

- **The pod's checks.** `Server.CoordinatorFence` (`pkg/adapter/coordination.go`) refuses a generation of 0 or less with `InvalidArgument` and a generation at or below the fenced one with `FailedPrecondition` and a `coordinator_handoff_stale` message; its doc comment states that the in-flight cancellation of [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) is not performed. `CheckpointBarrier` (same file) and `SealSession` and `UnsealSession` (`pkg/adapter/sessionseal.go`) compare the generation. `Server.Attach` (`pkg/adapter/attach.go`), `ExportPaths` (`pkg/adapter/exportpaths.go`), `Interrupt` and `SignalDeadline` (`pkg/adapter/lifecycle.go`), `RevokeCredentials` (`pkg/adapter/credentials.go`), and `Shutdown` (`pkg/adapter/session.go`) read no generation. `Attach` keeps no registry of open streams per session. `checkSessionBound` (`pkg/adapter/slotsession.go`) refuses a session the slot registry does not hold bound with `FailedPrecondition`, the code of a stale fence. The quiesced flag `coord.quiesced` is set and cleared by `CheckpointBarrier`, and only the test accessor reads it.
- **The gateway's stamps.** The adapter client (`pkg/gateway/core/session/adapterclient/client.go`) sets `CoordinationGeneration` on `CheckpointBarrier`, `SealSession`, and `UnsealSession` only. `Attach`, `Interrupt`, `SignalDeadline`, `ExportPaths`, and `Shutdown` send none.
- **The fence loop.** `Fencer.loop` (`pkg/gateway/core/coordination/coordfence/coordfence.go`) raises `gen <= 0` to 1 and reads every `FailedPrecondition` as a stale generation, re-reads the generation, and relinquishes when it has not advanced.
- **The floor and the constraint.** Migration `0050_session_record_fields` created `coordination_generation BIGINT NOT NULL DEFAULT 0 CHECK (coordination_generation >= 0)`. Migration `0181_sessions_coordination_generation_baseline` set the default to 1, backfilled 0 to 1, and kept the `>= 0` check for binaries of the rolling window, citing a Phase 3 of [§10.5](../../spec/10_gateway-internals.md#105-upgrade-and-rollback-strategy). The `Create` methods of `memstore` (`pkg/session/sessionstore/memstore/memstore.go`) and `pgstore` (`pkg/session/sessionstore/pgstore/pgstore.go`) raise a generation of exactly 0 to 1, so a negative value passes. `ImportState` (`pkg/session/sessionstore/memstore/snapshot.go`) restores the decoded map with no check.
- **The compare-and-swap.** `Sweeper.RecordHandoff` returns 0 on any error, and `Sweeper.takeover` then releases the lease, so a write that committed before its error leaves the generation raised with no adopter.
- **The failure funnel.** `reportGuard` (`pkg/gateway/core/session/sessionserver/failure.go`) compares the generation only for `resuming` and returns true for every other state after the state comparison.
- **Releases.** `PodExecutor.Release` (`pkg/gateway/core/session/executor/pod.go`) returns nil when `unbind` finds no binding. `Sweeper.sweepTerminal` hands a terminal row this replica binds to `ReleaseTerminalBinding` (`pkg/gateway/core/session/sessionserver/terminal_binding.go`); no specification text states that release.
- **Lease acquisition.** `acquireCoordinationLease` (`pkg/gateway/core/session/sessionserver/coordination_lease.go`) is called from `launchAndPublish` in `start.go` on a `ready` row that names a pod, from `create_and_start.go`, from `bind_registration.go`, from `resume_driver.go`, and from `delegated_child_materialize.go` on a `created` row. [§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) **Primary:** says a session in `created`, `finalizing`, or `ready` holds no lease.
- **The fallback.** The Postgres lease store (`pkg/gateway/core/coordination/leasestore/pgstore/pgstore.go`) takes `pg_advisory_xact_lock` and reads and writes a `session_leases` row. [§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) **Fallback:** and the `CH-ATTACH` **Exclusivity.** field of [§28.5.1](../../spec/28_communication-channels.md#2851-gateway-to-pod) state `SELECT ... FOR UPDATE SKIP LOCKED` on the session row; [§12.2](../../spec/12_storage-architecture.md#122-storage-roles) and [§12.4](../../spec/12_storage-architecture.md#124-redis-ha-and-failure-modes) state advisory locks.
- **The mirror and the barrier.** `Sweeper.upsertMirror` is the only writer of `coordination_lease`. `barrier.MirrorTargetLister` (`pkg/gateway/core/checkpoint/barrier/wiring.go`, wired in `cmd/lenny-gateway/httpsurface.go`) reads the barrier's generation from that table.
- **Drain.** `shutdownSequence.run` (`cmd/lenny-gateway/shutdown.go`) stops the listener, waits for terminal work, and closes the stores. It releases no lease and no mirror row.
- **The at-bind TTL.** `DefaultCoordinationLeaseTTL` is 60 seconds (`pkg/gateway/core/session/sessionserver/sessionserver.go`). `coordinationOptions` (`cmd/lenny-gateway/redis_quota.go`) passes `--coordination-interval` to `NewSweeper`, which stamps four intervals; the session server's wiring sets no `CoordinationLeaseTTL`.
- **The model.** No model under `tests/formal/` holds the generation: `tests/formal/sessionlifecycle/SessionLifecycle.tla` has no generation, lease, or fence variable.

## Detailed design

### GC-1 The generation floor and its constraint (decision 2)

A migration replaces the `>= 0` check of `sessions.coordination_generation` with `CHECK (coordination_generation >= 1)` **[design]** and sets the `coordination_lease.coordination_generation` check to match. The migration begins with a preflight that counts the rows below 1 in both tables and stops with an error naming the count when it is not zero. No phased rollout applies: Lenny has no deployments to keep compatible, and every binary since 2026-09-06 writes 1 or more. `ImportState` sets a restored session's generation to 1 when it is below 1 **[design]**, and both `Create` methods raise any value below 1, rather than exactly 0, to 1. `Fencer.loop` loses its floor: a reader that returns a value below 1 is an error, and the loop relinquishes the lease with that error.

### GC-2 The fence: acceptance, refusal classes, and the end of a hold

- **The same generation.** Under decision 4, the pod accepts a fence whose generation equals the session's fenced generation as a retry: it acknowledges with no gap and changes nothing else. It refuses a lower generation as stale. The retry of [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) step 2 then succeeds after a lost acknowledgement.
- **Why an equal generation comes from one replica.** A generation is not random. It is a counter on the session row, and a replica mints the next value by a compare-and-swap from g to g+1 under the session's lease, which only one replica can win. The acceptance of an equal generation is safe because a replica sends a fence or a request only at a generation that its own compare-and-swap wrote, and never at a generation it read from a store that another replica wrote. That includes the case where its compare-and-swap succeeded and it did not learn so, which the re-read below resolves (the minted-generation property). The model of decision 3 checks the property over every place a replica reads a generation: the re-read after an ambiguous compare-and-swap, the barrier's read of the session row (GC-6), and the stale replica's re-check of [§10.1.5](../../spec/10_gateway-internals.md#1015-stale-replica-behavior). If the model finds a counterexample, the fence identifier of O2's option (b), which makes the property hold by construction at the cost of a field in `CoordinatorFenceRequest`, is the alternative the owner kept available.
- **The end of a hold.** A fence the pod accepts ends hold state, whether it carries a higher generation or the session's fenced one. A coordinating replica that meets `UNAVAILABLE` with `coordinator_hold` on any RPC, and still holds the lease, re-fences the pod at its own generation and sends the RPC again once the fence is acknowledged (F-10.1.24). On a pod with several slots the hold is pod-scoped under 0145 SIR-46, and it ends when each session that has a coordinating replica is fenced again **[design]**. 0145 states that one successful fence ends it, and open decision O10 settles which rule holds.
- **Refusal classes.** Under decision 5, each refusal carries a `google.rpc.ErrorInfo` detail whose `reason` names its class: `GENERATION_STALE`, `SESSION_NOT_BOUND`, or `COORDINATOR_HOLD` **[design]**. The status codes stay as they are: `FailedPrecondition` for the first two and `UNAVAILABLE` for hold state. `Fencer.loop` relinquishes only on `GENERATION_STALE` after the re-read. On `SESSION_NOT_BOUND` it ends the fence with an error and keeps the lease, and the caller's bind path decides. `lenny_coordinator_handoff_stale_total` counts `GENERATION_STALE` only, and a new counter `lenny_coordinator_fence_refused_total`, labeled by `reason` **[design]**, counts each class.
- **The ambiguous compare-and-swap.** When `RecordHandoff`'s update returns an error other than the refused compare, the Sweeper re-reads the row. When the generation is the expected value plus one and the replica still holds the lease, the write landed, and the replica adopts at that value; no other writer can raise the generation while the replica holds the lease, because the resume driver and the takeover both require it **[design]**. Otherwise it releases the lease as today (F-10.1.30). The model of decision 3 checks the claim that no other writer raises the generation under a held lease.

### GC-3 The generation check on every request

- **The helper.** The adapter checks every request that names a session through one function **[design]**: when the pod holds a fenced generation for the session and the request's stamp differs from it, the request is refused with `FailedPrecondition` and `GENERATION_STALE`; when the pod holds none, the request passes, as [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) step 3 states. `CoordinatorFence`, `CheckpointBarrier`, `SealSession`, and `UnsealSession` move onto it in step 0188.S2, and step 0188.S3 adds `Attach`, `ExportPaths`, `Interrupt`, `RevokeCredentials`, `Shutdown`, and `SignalDeadline`. 0131.S3 and 0131.S5 add `Checkpoint` and `Resume`, and the steps of 0135 that build `CH-OUTPUTFILE` and `CH-FILEIMPORT` add those streams.
- **The stamp.** The adapter client stamps the binding's generation on every request it sends, including each `AttachRequest` frame. A stream is checked on each frame, so a frame from a replica that a fence superseded is refused even on a stream that opened before the fence.
- **In-flight requests.** When the pod accepts a fence that raises a session's generation, the adapter cancels every in-flight request of the session that carries a lower stamp and closes every open stream of the session at a lower stamp, with `GENERATION_STALE` (CHAN-I1). This states the cancellation of [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) **Gap detection on the pod:** (a) for every raise, with or without a gap, and matches the cancellation of the previous generation's `Checkpoint` and `ExportOutputFile` streams that 0131 and 0135 state **[design]**.
- **One `Attach` stream per session.** Under decision 11, the pod keeps one `Attach` stream per session. A new stream that passes the generation check replaces the open one, which the adapter closes with `ABORTED` and a `STREAM_REPLACED` reason **[design]**. A new stream at a lower stamp is refused by the check (CHAN-I7).
- **The replica's side.** A replica that receives `GENERATION_STALE` on any request follows [§10.1.5](../../spec/10_gateway-internals.md#1015-stale-replica-behavior): it cancels its in-flight requests for the session, discards its cached state, and backs off before it re-checks the generation.

### GC-4 Barrier quiescence

While a barrier holds a session quiesced, the adapter dispatches no new tool call for that session and refuses `Interrupt`, `ExportPaths`, and `SignalDeadline` for it with `UNAVAILABLE` and a `SESSION_QUIESCED` reason **[design]**, until the barrier's `Checkpoint` stream ends and quiescence is released (CHAN-I4). The gateway's barrier dispatcher sends nothing else for the session while it waits. The step lands after [0139.S2](../0139-runtime-protocol/steps.md#steps), which moves tool calls onto `CH-MSGSOCK` frames, so the dispatch it stops is the dispatch of frames.

### GC-5 Gateway-side guards

- **The failure funnel.** `reportGuard` compares the report's expected generation with the row's for every source state, and a report with no expected generation is refused (F-10.1.32). A stale replica's report then writes nothing. The rule lands on the states of [0146.S1](../0146-session-lifecycle/steps.md#steps).
- **Releases away from the holder.** Under decision 8, a session whose pod is bound holds the lease from the bind, so a terminal write that reaches a replica other than the holder is forwarded to the holder over `CH-HOLDERFORWARD` in every state with a bound pod, including `ready` and `created`, and the holder decides the disposition of the session's pod or slot from its own binding. This closes the second accepted departure of F-10.1.21.

### GC-6 The coordination lease and its mirror

- **Acquisition.** Under decision 8, [§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) **Primary:** states that a session acquires the lease when its pod is bound: at `/start` on a `ready` row that names a pod, at `POST /v1/sessions/start`, at a delegated child's materialization on a `created` row, at the resume driver's bind, and at adoption. The coordinating replica renews it in every state in which the row names a pod, on 0146's states (F-10.1.39).
- **Pods with several slots.** The lease is per session rather than per pod. On a pod with several slots each session has its own lease, and different replicas can hold them. A session's lease is acquired when that session is bound to its slot. The holder of session X's lease decides the disposition of X's slot when X ends, and a terminal write for X on another replica is forwarded to X's holder. The pod as a whole is released by the per-slot release of [0145](../0145-session-isolation/change.md) "SI-3" and its pod-wide scrub at occupancy zero, so no single session's coordinating replica owns the whole pod. The pod's one `CH-ADAPTEREVENTS` stream, which one replica that holds the lease of a session bound to the pod holds under 0145 D44 (SIR-45), is a separate rule (decision 8).
- **The TTL at bind.** The session server's wiring sets the at-bind TTL to the TTL the Sweeper stamps, four times `--coordination-interval`, and `DefaultCoordinationLeaseTTL` is removed (F-12.4.31).
- **Release.** Under decision 7, the holder releases the lease and marks the mirror row released in the transaction of a terminal write, and a draining replica releases each lease it holds and marks each mirror row released after the barrier's checkpoint of that session has ended, before it closes its stores (CHAN-I2). A session whose lease a drain released is adopted on the next sweep of another replica, without waiting for the lease's expiry. Without the release, a draining replica's sessions keep its lease for up to 60 seconds with no live replica coordinating them: client calls forwarded to the shutting-down holder wait or fail, the pod's events are not consumed, and barriers cannot run, and a rolling update of N replicas reaches each replica's sessions in turn. The release adds one row update to transactions that already run.
- **The Sweeper's terminal release.** [§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) states the Sweeper's release of a terminal session's binding on the replica that holds it, with its trigger (a listed terminal row this replica binds), its interval (`--coordination-interval`), and its generation check, and §28.3 adds the Sweeper as an actor that releases bindings (F-10.1.40).
- **The fallback.** Under decision 9, the **Fallback:** bullet of §10.1.1 and the `CH-ATTACH` **Exclusivity.** field state the code's mechanism: a transaction-scoped advisory lock keyed by tenant and session, held while the replica reads and writes the `session_leases` row (F-10.1.41).
- **The barrier's generation.** Under decision 6, the barrier's target lister reads each session's generation and pod assignment from the session row for each mirror row it lists, and the mirror keeps the Sweeper as its only writer (CHAN-I3, F-10.1.35).

### GC-7 Releases that no replica performs

Under decision 10, the specification states the bound for the cases in which no replica holds the binding: the Sweeper's eviction of a dead connection, the loss of the coordinating replica, a failed readopt, and `ReleaseSuspendedPod` stopping between clearing `pod_assignment` and the release. In each, the claim-orphan collection releases an exclusive claim after `claimOrphanTimeout`, the stale-slot reaper releases a concurrent slot, and the credential leases expire. The tests assert, after each case and once the bound has passed, that nothing leaked (the remaining cases of F-10.1.21).

## Worked example

Replica A coordinates session S on pod P at generation 4, and S is `running` with an open `Attach` stream. A's lease lapses during a long garbage-collection pause. Replica B adopts the lease, its compare-and-swap writes 5, and it sends `CoordinatorFence(S, 5)`. The pod accepts, records 5, cancels A's in-flight `ExportPaths` stamped 4, and closes A's `Attach` stream with `GENERATION_STALE`. B's acknowledgement is lost, so B retries the fence at 5, and the pod acknowledges it as a retry. A resumes, sends a frame stamped 4 on a new `Attach` stream, and receives `GENERATION_STALE`; it cancels its requests for S, discards its state, finds generation 5 in Postgres, and stops contending. A's watchdog then ends S on A: the terminal write is forwarded to B, the holder, which writes the terminal state, releases the pod, releases the lease, and marks the mirror row released in the same transaction.

## Limits, and alternatives rejected

- A replica partitioned from Postgres and Redis keeps serving its sessions under [§10.1.3](../../spec/10_gateway-internals.md#1013-dual-store-unavailability). The fence bounds what it can do once another replica fences the pod, and it does not bound what it does before.
- A session the pod has not fenced has no value to compare, so the pod admits any stamp for it. A session is fenced at its first takeover, and before that only one replica has coordinated it.
- Under decision 10, a binding that no replica holds is released only within the orphan bounds. The durable release record of the remediation plan's P1 (option O8 (b)) would release it sooner at the cost of a new table and a new writer.
- A distinct gRPC code per refusal class (O3 (b)) was not taken, because `FailedPrecondition` and `UNAVAILABLE` already state what the caller can do.
- A refresh of the mirror at bind and at the resume commit (O4 (b)) was not taken, because it adds a writer to a register that states one, and the session row holds the value.
- A random fence identifier (O2 (b)) was not taken, because a generation minted by one compare-and-swap under one lease already comes from one replica. It stays available if the model of decision 3 finds a counterexample to the minted-generation property.
- A release at a terminal write only (O5 (b)), and no release (O5 (c)), were not taken, because a drained session would then wait for the lease's expiry.

## Specification and non-specification changes

### Specification

Each statement is written by the step named after it, in the numbered section until the GWCOORD or CHGWPOD page lands and on that page afterwards.

| Section | Statement | Step |
| :-- | :-- | :-- |
| [§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) **Generation counters:** | The database refuses a generation below 1; every store returns 1 or more. | 0188.S2 |
| [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol) step 1 | The re-read after an ambiguous compare-and-swap (GC-2). | 0188.S2 |
| §10.1.2 step 2 and [§29.8](../../spec/29_communication-scenarios.md#298-coordinator-handoff-and-crash-takeover) | The pod accepts a fence at the session's fenced generation as a retry, and why an equal generation comes from one replica; the refusal classes and their reasons (decisions 4 and 5). | 0188.S2 |
| [§10.1.4](../../spec/10_gateway-internals.md#1014-coordinator-loss-detection-and-hold-state) **Hold state semantics:** | A fence at the session's fenced generation from the coordinating replica ends hold state, and the coordinating replica re-fences when it meets `coordinator_hold`; on a pod with several slots, the end of the pod-scoped hold as open decision O10 settles it. | 0188.S2 |
| [§10.1.5](../../spec/10_gateway-internals.md#1015-stale-replica-behavior) and [§16.1](../../spec/16_observability.md#161-metrics) | `lenny_coordinator_handoff_stale_total` counts `GENERATION_STALE` only; `lenny_coordinator_fence_refused_total{reason}` is added. | 0188.S2 |
| §10.1.2 **Gap detection on the pod:** and step 3, [§28.5.1](../../spec/28_communication-channels.md#2851-gateway-to-pod) **Preconditions.** of each gateway-to-pod card, and [§28.6](../../spec/28_communication-channels.md#286-exclusivity-and-concurrency-model) | The check on every request and frame, the cancellation at every raise, and the one `Attach` stream per session with replacement (GC-3). | 0188.S3 |
| [§28.5.1](../../spec/28_communication-channels.md#2851-gateway-to-pod) `CH-BARRIER` **Messages.** and §28.6 | The refusal of operational requests while quiesced (GC-4). | 0188.S5 |
| [§10.1.1](../../spec/10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) **Primary:** and **Fallback:**, §28.5.1 `CH-ATTACH` **Exclusivity.**, [§28.3](../../spec/28_communication-channels.md#283-registers) `REG-COORDLEASE` and `REG-COORDMIRROR` rows, [§12.2](../../spec/12_storage-architecture.md#122-storage-roles), and [§12.4](../../spec/12_storage-architecture.md#124-redis-ha-and-failure-modes) | Acquisition points, one lease per session including on a pod with several slots, release at a terminal write and at drain, the Sweeper's terminal release, the advisory-lock fallback, and the at-bind TTL (GC-6, decisions 7 to 9). | 0188.S4 |
| [§10.1.7](../../spec/10_gateway-internals.md#1017-prestop-hook-drain) and [§29.7](../../spec/29_communication-scenarios.md#297-gateway-drain) | The drain's release of leases and mirror rows. | 0188.S4 |
| [§10.1.8](../../spec/10_gateway-internals.md#1018-rolling-updates-and-the-checkpointbarrier-protocol) step 1 | The barrier reads the generation and pod from the session row. | 0188.S4 |
| [§7.3](../../spec/07_session-lifecycle.md#73-retry-and-resume) and [§29.3](../../spec/29_communication-scenarios.md#293-interactive-message-send) **Off-holder matrix.** | The generation guard on every failure edge; the forward of a terminal write in every state with a bound pod to the holder of that session's lease (GC-5). | 0188.S4 |
| [§4.6.1](../../spec/04_system-components.md#461-warm-pool-controller-pod-lifecycle) (orphaned-claim detection) and §10.1.1 | The bound for releases that no replica performs (GC-7). | 0188.S4 |

### Non-specification changes

- `migrations/`: the check of GC-1 with its preflight.
- `pkg/adapter`: the generation check helper, its callers, the cancellation at a raise, the `Attach` stream registry, the refusal reasons, the same-generation fence, the end of a hold, and the quiescence refusals.
- `pkg/gateway/core/session/adapterclient`: the stamp on every request and frame, and the reading of refusal reasons.
- `pkg/gateway/core/coordination/coordfence`: the removed floor and the handling of each refusal class.
- `pkg/gateway/core/coordination/coordination`: the re-read after an ambiguous compare-and-swap, and the release of the lease and mirror row.
- `pkg/session/sessionstore/memstore` and `pgstore`: the `Create` floors and the `ImportState` clamp.
- `pkg/gateway/core/session/sessionserver`: `reportGuard`, the terminal write's lease release, the off-holder forward in the added states, and the at-bind TTL.
- `pkg/gateway/core/checkpoint/barrier`: the lister's read of the session row.
- `cmd/lenny-gateway`: the drain's release and the at-bind TTL wiring.
- `pkg/observability/metrics`: `lenny_coordinator_fence_refused_total`.
- `tests/formal/coordination/` (decision 3).

## Documentation

- `docs/reference/metrics.md` (operator): `lenny_coordinator_handoff_stale_total` counts stale generations only, and the new `lenny_coordinator_fence_refused_total{reason}` with each reason.
- `docs/runbooks/coordinator-handoff-slow.md` (operator): rewritten to describe the coordinator handoff of [§10.1.2](../../spec/10_gateway-internals.md#1012-coordinator-handoff-protocol), the labels the duration histogram carries, and the refusal counters as a diagnosis step (GWCOORD-I2).
- `docs/operator-guide/upgrades.md` (operator): a draining replica releases its leases and marks their mirror rows released once each session's barrier checkpoint has ended, so its sessions move to another replica on the next sweep rather than after the lease's 60-second expiry.
- `docs/operator-guide/troubleshooting.md` (operator): what each refusal reason means, and that a coordinating replica ends a pod's hold state by fencing it again.
- `docs/reference/configuration.md` (operator): `--coordination-interval`, its default of 15 seconds, and that the coordination lease's TTL is four intervals at bind and at renewal.
- `docs/reference/glossary.md` (every reader): the coordination generation, a counter minted by a compare-and-swap under the lease; the fence; and the coordination lease, one per session, including on a pod with several slots.
- An adapter author reads the gateway-to-pod contract from the specification and the protobuf comments in `schemas/lenny-adapter.proto`, which step 0188.S3 updates for the stamp on every request and the refusal reasons.

## Tests

### Paths and faults

The change releases leases, mirror rows, streams, in-flight requests, and the pod, slot, claim, and credential leases of a terminal session, and it writes failure and terminal states, so the tests follow "Releases and terminal transitions" in `.claude/rules/test-coverage.md`. A table lists each path that reaches a release or a terminal write: a terminal write on the holder and away from it in each state with a bound pod; a failure report from the holder and from a stale replica; a takeover by fence with and without a lost acknowledgement; an ambiguous compare-and-swap that committed and one that did not; a drain; a hold that ends by a re-fence and one that times out; a replaced `Attach` stream; and each case of GC-7. Each test injects a fault at each step of each path (a lost acknowledgement, a store error, a replica stop, a pod restart), runs randomized interleavings of two and three replicas under `-race` in the gate image, and asserts after each case that no lease, mirror row, stream, pod, slot, claim, or credential lease leaked, waiting for the bound of GC-7 where it applies.

### Tiers

| Tier | What it verifies |
| :-- | :-- |
| `formal` (ad hoc) | Under decision 3: at most one replica's requests take effect on a session after a fence is acknowledged; the generation never decreases; no two replicas hold the same generation for a session; the minted-generation property of decision 4, that a replica sends a fence or a request only at a generation its own compare-and-swap wrote, never at one it read that another replica wrote, including when its compare-and-swap succeeded and it did not learn so, checked over the re-read after an ambiguous compare-and-swap, the barrier's read of the session row, and the stale replica's re-check; a stale replica writes no failure edge; every lease that a terminal session or a finished drain held is released or expires. A configuration with two sessions on one pod whose leases different replicas hold checks the same properties per session. |
| `unit` | The check helper's table; the same-generation fence; each refusal reason; the floor's removal with a reader that returns 0, which errors; the `ImportState` clamp and the `Create` floors at 0 and below; `reportGuard` in each state; the re-read after an ambiguous compare-and-swap. |
| `component` | The migration's preflight with a row at 0 and with none; the advisory-lock fallback against Postgres. |
| `contract` | Every gateway-to-pod request stamped, and refused at a lower stamp after a fence; an `Attach` frame refused after a fence on a stream opened before it; a replaced `Attach` stream; the refusals while quiesced. |
| `integration` | Two replicas: a takeover cancels the old replica's in-flight requests; a terminal write away from the holder in `ready` and `created` with a bound pod is forwarded; a drain releases its leases and marks the mirror rows released, and another replica adopts on its next sweep, before the 60-second expiry; a terminal write releases the lease and marks the mirror row released in its transaction; on a pod with two slots whose sessions different replicas coordinate, a terminal write for one session that reaches the other session's holder is forwarded to its own holder, which releases that session's slot and leaves the other session's slot and lease untouched; the barrier's generation right after a resume commit; the at-bind TTL with a non-default `--coordination-interval`. |
| `chaos` | A lost fence acknowledgement; a connection that recovers inside the sweep interval and the re-fence that ends the hold; a replica killed between its terminal write and its release; each case of GC-7 with the leak check after the bound. |
| `load_local` | Randomized interleavings of takeovers, failure reports, terminal writes, and drains across three replicas under `-race`, with the leak check. |
