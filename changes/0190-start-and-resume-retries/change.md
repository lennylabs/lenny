# Start and resume retries

Status: `Draft`, revision 1, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

The specification states two retry policies for the work that binds a session to a pod or a slot before the session runs. [§6.2](../../spec/06_warm-pod-model.md#62-pod-state-machine) (Pod State Machine) **Pre-attached failure retry policy:** retries a failed claim, prepare, setup, or launch of the one-call creation `POST /v1/sessions/start` up to twice on a fresh pod, with backoff of 500 ms and then 1 s, before the row is persisted. [§5.2](../../spec/05_runtime-registry-and-pool-model.md#52-pool-configuration-and-execution-modes) (Pool Configuration and Execution Modes) **Slot retry policy (`maxConcurrentSessions > 1`).** retries a failed slot on a new slot up to `sessionPolicy.slotRetries` times, by default once, and **Slot assignment atomicity (`maxConcurrentSessions > 1`).** requires that every slot a session runs on holds a reservation in the pod's slot set.

The tree does not meet these rules on the start and resume paths:

- The §6.2 retry is not built. `claimStartPersist` runs the claim and the launch once and answers the first failure (F-6.2.32), and no test injects a transient failure into an attempt of `POST /v1/sessions/start` (T-6.2.10).
- A slot reserved at create is bound once at `POST /v1/sessions/{id}/start` and at the one-call start, so a transient slot failure there runs no §5.2 slot retry. Every session on a concurrent-workspace pool carries such a reservation, so the §5.2 retry never runs on the creation paths (F-5.2.64).
- The §5.2 retry that does run, on the §7.3 resume rebuild, binds a second slot without reading the session row, so a session that a terminate, a delete, or a watchdog ended after the first attempt failed still gets a second slot reserved and launched until the terminal binding release reclaims it. §5.2 states no stop condition for that case (F-5.2.62).
- F-5.2.56 recorded a retried `/start` that bound a slot whose reservation the failed attempt had released. Since proposal 0105, every `/start` exit after the `ready → starting` write fails the session through `failStarting`, so a second `/start` of the same session is refused. A retry that this change adds inside one request reintroduces the case unless each attempt binds only a slot it holds a reservation for.
- `Binder.Resume` returns without releasing the claim it created when the slot reservation on the claimed pod fails, so the claim stays `bound` on a pod the resume does not use until the claim-orphan GC collects it (F-5.2.51).

The owner approved this change on 2026-11-30 as a single-topic change (decision 1).

## Scope

The change covers the retries that run inside one request before a session runs on a pod or a slot: the §6.2 pre-attached retry on the one-call creation, the §5.2 slot retry on every path that binds a slot (a slot reserved at create, a slot reserved by the retry itself, and the slot of a resume rebuild), the condition that stops a retry when the session has ended, the release of every pod, claim, slot reservation, and credential lease that a failed attempt holds before the next attempt starts, and the claim that a failed resume reservation leaves.

It closes F-6.2.32, T-6.2.10, F-5.2.51, F-5.2.56, F-5.2.62, and F-5.2.64.

It leaves out:

- The client's retry policy for a running session (`retryPolicy` of §7.3) and the mode `retryPolicy.mode: client_only` (F-7.3.31), which goes to an issue under the SESS page code for its area's M3 triage.
- The error catalog's `SLOT_FAILED` row (F-5.2.63), which goes to the APICONV issue group with the other error-catalog findings. This change uses the §5.2 **Client error on exhaustion:** envelope as §5.2 states it.
- The retries of `POST /v1/sessions/{id}/finalize` and of delegated-child materialization, which §6.2 **Scope:** limits to one attempt. The change keeps that rule.
- The §7.3 resume driver's own attempts across `resume_pending` and `resuming`, which 0146 owns. This change governs what one attempt does with its claim and its reservation.
- The recorded slot count against which a reservation compares, which 0145.S1 builds (SIR-16), and the slot fields of 0137.S2. This change reads the ceiling from wherever those steps leave it.
- The classification of a runtime handshake refusal as retryable (`no_hello`), which [`0139-runtime-protocol`](../0139-runtime-protocol/change.md) "RP-1" owns. That refusal is retried by the loop this change builds.

## Terms

| Term | Meaning |
| :-- | :-- |
| One-call creation | `POST /v1/sessions/start`, which claims, prepares, launches, and persists a session in the §7.1 atomic creation unit (`claimStartPersist` in `pkg/gateway/core/session/sessionserver/create_and_start.go`). |
| Two-step start | `POST /v1/sessions/{id}/start` on a `ready` session that `POST /v1/sessions` created and `POST /v1/sessions/{id}/finalize` prepared (`handleStart` in `start.go`). |
| Pre-attached retry | The §6.2 **Pre-attached failure retry policy:**: up to 2 retries, each on a fresh pod, with backoff of 500 ms and 1 s, on the one-call creation only. |
| Slot retry | The §5.2 **Slot retry policy (`maxConcurrentSessions > 1`).**: up to `sessionPolicy.slotRetries` retries (default 1), each on a new slot with a fresh workspace, except for the non-retryable reasons `oom`, `workspace_validation`, and `policy_rejection`. |
| Slot reserved at create | The member of the pod's slot set `lenny:pod:{pod_id}:active_slots` that `ClaimSlot` adds at `POST /v1/sessions` or at the one-call creation, recorded in the row's pod assignment. |
| Attempt | One claim or reservation, followed by the bind and the launch on what it claimed. Each attempt holds its own pod or slot. |
| Launch state | The session state that a start or a restore holds while its attempts run: `starting` for the two-step start, `resuming` at the row's expected coordination generation for a resume rebuild, and no row for the one-call creation, which persists the row only after the launch. |
| Stop condition | **[design]** The check that ends a retry when the session has left its launch state, made by the guarded write of SR-3. |
| Binding write | **[design]** The guarded write of a new slot's pod assignment to the session row, under the row lock, that SR-3 adds before a retried slot's launch on a persisted row. |

## Resource owners

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| Exclusive pod claim (a `PodClaim` on one pod) | `claimAtCreate` at the one-call creation, once per attempt under SR-1; `Binder.claimPod` in `Binder.Resume` | The attempt's own failure: `rollbackClaim` through `ReclaimClaimed` at the one-call creation, before the next attempt claims; `releaseResumeSlot` in `Binder.Resume`; the session's release after it runs; the claim-orphan GC of §4.6.1 as the bound after a crash |
| Slot reservation (a member of the pod's slot set) | `ClaimSlot` at create; `BindSlot` for each slot retry; `ReserveSlotOnPod` in `Binder.Resume`, or `ClaimSlot` under open decision O4 (b) | `BindReservedSlot` and `applySlotRetryPolicy` on a failed attempt, before the next attempt reserves; the refused binding write of SR-3; `releaseResumeSlot`; the session's release; the stale-slot reaper of §5.2 as the bound after a crash |
| Shared claim on a concurrent pod | The first reservation on the pod (`ClaimSlot`) | The release that empties the pod's slot set, through the occupancy-zero disposition of §5.2 |
| Credential leases minted by an attempt | The attempt's bind (`assignCredentials`, and the slot launch's credential inputs) | The attempt's own failure, by lease identifier (`failResume` on resume, and the same release on a failed start attempt), before the next attempt mints; lease expiry as the bound |
| Claim queue entry (`onPoolExhausted: queue`) | `runWithQueue` when an attempt's claim finds the pool exhausted | The queue when the claim succeeds or `maxQueueWaitSeconds` passes |
| Coordination lease | The two-step start after the `ready → starting` write; the one-call creation after the last attempt succeeds | `abandonStart` on a failed start; the session's coordinator afterwards. The retries of this change run inside the lease the start holds and neither acquire nor release it per attempt. |

The gateway replica that serves the request allocates and releases every resource above except the claim queue entry, which the replica's queue holds, and the backstops named in the last column, which the gateway leader and the warm pool controller run.

## High-level design

Every retry runs inside the request that started it, and each attempt gives back everything it took before the next attempt takes anything. An attempt that fails releases its pod or its slot reservation, and any credential lease it minted, and the next attempt claims a fresh pod or reserves a new slot.

The one-call creation runs the §6.2 pre-attached retry around its claim and launch, before it acquires the coordination lease and persists the row. On a concurrent-workspace pool a failed slot follows the §5.2 slot retry instead, with its own budget (open decision O3).

A slot reserved at create follows the §5.2 slot retry when its bind fails for a transient reason (open decision O1). On the two-step start and on the resume rebuild, the session row already exists and other writers can end the session. A retried slot therefore records its new pod assignment on the row with a guarded write that holds only while the session is still in its launch state, before the slot launches. When the write is refused, the attempt releases the new reservation and the retry ends (open decision O2).

A resume whose slot reservation fails releases the claim it took under the same rule that the creation path applies (open decision O4).

## Requirements

None by identifier. §5.2, §6.2, and §7.3 are numbered sections, and the pages that will hold their requirements (POOL, APOD, and the session lifecycle pages) are placeholders. The build steps write the statements under "Specification" and file a planned issue for any requirement the area step of M3 states later.

## Current state

On `main` at `e13b6d6d3`:

- `claimStartPersist` (`pkg/gateway/core/session/sessionserver/create_and_start.go`) calls `claimAtCreate` and then `startOnPod` once. On a `startOnPod` error it calls `rollbackClaim` when `createClaimNeedsRollback` holds (`bind_rollback.go`) and answers the error. No loop and no backoff exist. `runWithQueue` (`queue.go`) re-enters acquisition only on the pool-exhaustion sentinels of a `queue` pool. F-6.2.32 names the function `mintClaimStartPersist`, its name before the 0117 package moves.
- Delegated-child materialization (`delegated_child_materialize.go`) also calls `claimAtCreate` with `claimRouteStart`. §6.2 **Scope:** gives it one attempt.
- `bindConcurrentSlot` (`slot_bind.go`) binds a row that names a pod outside recovery through `Binder.BindReservedSlot` once. `BindReservedSlot` (`pkg/gateway/core/session/podsession/slotbinder.go`) releases the reservation on any failure, and `failReservedSlot` accounts the failure and classifies it through `classifySlotBindFailure`, which keeps a transient reason as the retryable `SESSION_CREATION_FAILED` or `STARTING_FAILED` fallback. Only a row with no pod assignment, or one in a recovery state, reaches `bindSlotWithRetry`.
- `applySlotRetryPolicy` (`slot_bind.go`) loops over `binder.BindSlot` up to `slotRetryBudget` retries, releases each failed slot through `ReleaseSlotReservation`, and returns the structured `SlotFailedError` on a non-retryable reason or exhaustion. It reads no session row between attempts.
- `handleStart` (`start.go`) writes `ready → starting`, acquires the coordination lease, launches, and commits `starting → running`. `commitStart` refuses the commit when another writer ended the session, and every exit after the `starting` write calls `abandonStart`, which fails the session through `failStarting` (`session_terminal.go`) under `startingPrecondition`. A second `/start` of a `failed` session is refused, and `docs/reference/error-catalog.md` states that a client retries `STARTING_FAILED` by creating a new session.
- `Binder.Resume` (`pkg/gateway/core/session/podsession/resume.go`) claims through `claimPod`, then calls `reserveResumeSlot`, which reserves on the claimed pod through `SlotClaimer.ReserveSlotOnPod`. When the reservation fails, `Resume` returns the error and releases nothing. A failure after the reservation releases through `releaseResumeSlot`, which deletes the claim on an exclusive pool and releases the reservation on a concurrent one. `TestResumeReservationFailureLeavesClaimForGC_spec_5_2` (`resume_reservation_departure_test.go`) pins the departure.
- `rollbackClaim` releases a create-time slot reservation through `ReclaimClaimed` (`reclaim.go`), which removes the session's member and deletes the shared claim only when the release empties the slot set.
- No test injects a failure into an attempt of the one-call creation and asserts a retried success. `TestEagerClaimPoolExhaustionAtCreate` (`tests/e2e_kind/eager_claim_e2e_test.go`) covers the fail-fast exhaustion at create, and `TestCorruptDerivedChunkFailsTheStartOnTheReservedSlot_spec_7_1` (`tests/integration/checkpoint_workspace_derive_test.go`) pins one attempt on a reserved slot.
- No model under `tests/formal/` covers claims, slot reservations, or the retries inside one request. `tests/formal/sessionlifecycle` folds the setup states into one `starting` state and models a retryable failure and the end of the resume retries at the level of the session state.

## Detailed design

### SR-1 The pre-attached retry on the one-call creation

`claimStartPersist` runs its claim and launch as attempts, up to 3 in total, with a wait of 500 ms before the second and 1 s before the third, as §6.2 states. Each attempt runs `claimAtCreate` and then `startOnPod`. A failed attempt releases what it claimed through `rollbackClaim` and any credential lease it minted, by identifier, before the wait. The coordination lease acquire and `store.Create` run once, after the attempt that succeeds.

- A failure that §6.2 **Non-retryable failures:** names, and the deterministic setup exit that surfaces as `SETUP_COMMAND_FAILED`, ends the loop on the attempt that met it.
- A claim that finds the pool exhausted keeps the handling of §7.1 and §4.6.1 on every attempt (open decision O5).
- On a concurrent-workspace pool, a failed slot follows SR-2 inside the attempt, and the attempt fails only when SR-2 has exhausted its budget or met a non-retryable reason (open decision O3).
- After the last attempt fails, the request answers the last attempt's envelope, with the correlation ID §6.2 **Exhaustion:** states.
- The waits run within the request's context. A client that disconnects ends the loop, and the release of the attempt in progress runs detached from the request, as `rollbackClaim` does today.
- Delegated-child materialization and `POST /v1/sessions/{id}/finalize` keep one attempt. The loop lives in `claimStartPersist` and not in `claimAtCreate` or `startOnPod`, which those paths share **[design]**.

### SR-2 The slot retry on a slot reserved at create

Under open decision O1 (a), a transient failure of `BindReservedSlot` starts the §5.2 slot retry with the budget that remains after the first attempt: `sessionPolicy.slotRetries`, the original attempt counting as the first of `slotRetries + 1`. `BindReservedSlot` keeps its release of the reserved slot. `bindConcurrentSlot` then calls `applySlotRetryPolicy` with the remaining budget, which reserves a new slot through `BindSlot`, on the same pod when the pod has a free slot and on another pod of the pool otherwise, as §5.2 **Max retries:** states. The retried slot receives a fresh workspace.

`failReservedSlot` no longer answers a transient reason with the retryable fallback: a transient reason retries, and a non-retryable reason or an exhausted budget answers the §5.2 structured error. A failure before `BindReservedSlot` runs, such as a pool resolve error, keeps its own mapping.

### SR-3 The stop condition and the binding write

A retried slot on a persisted row (the two-step start and the resume rebuild) records its pod assignment before it launches. The binding write runs under the row lock and holds only while the row is in the launch state: `starting` for the two-step start, and `resuming` at the attempt's expected coordination generation for the resume rebuild, the guard `reportGuard` already applies to a resuming source. When the write is refused, because a terminate, a delete, a watchdog, or a takeover moved the row, the attempt releases the new reservation with a clean disposition, sends no launch, and ends the retry with the answer for the state it found: the §15.1 precondition error on the two-step start, and an ended attempt on the resume rebuild, which the resume driver reads as it reads a failed attempt today.

The one-call creation has no row until its loop ends, so a terminal write cannot end it between attempts. Its retried slot records nothing before the launch, and the row it persists after the loop names the slot the successful attempt bound.

This is open decision O2, option (b). The stop condition therefore holds at the write that commits the new slot to the session, and a terminal write that lands after the binding write meets the slot as the session's own slot: `commitStart` refuses the commit, and the post-terminal hook releases the slot as it releases the first attempt's slot today.

### SR-4 Each attempt binds only a slot it reserved

Every attempt binds only the slot whose reservation it holds. `BindSlot` reserves before it binds, `BindReservedSlot` binds the reservation the row names, and SR-2 calls `BindReservedSlot` only on the first attempt. A retried attempt never reuses the row's earlier pod assignment, because the binding write of SR-3 replaces it before the launch. A second `POST /v1/sessions/{id}/start` of a session that a failed start ended stays refused by `startingPrecondition`. Together these close F-5.2.56.

### SR-5 The claim of a failed resume reservation

Under open decision O4 (b), `Binder.Resume` on a concurrent-workspace pool claims and reserves through `SlotClaimer.ClaimSlot`, the path that the creation uses, in place of `claimPod` followed by `ReserveSlotOnPod`. A failed reservation then leaves no claim of its own: `ClaimSlot` either reserves onto a pod whose claim the pool's sessions already share, or claims a pod and reserves its first slot, and a later release of that reservation follows the rule of `ReclaimClaimed`, which deletes the shared claim only when the release empties the slot set. On an exclusive pool, `Binder.Resume` keeps `claimPod`, which reserves nothing, and a later failure deletes the claim by name through `releaseResumeSlot`, as today.

The build step confirms that `ClaimSlot`'s path for a freshly claimed pod whose first reservation fails releases that claim. When it does not, the step adds the release there, under the same rule, because the creation path has the same case.

### SR-6 Logs and metrics

No metric is added **[design]**. A slot failure is already counted through the slot health ledger and its replacement counter. Each retried attempt writes a log line with the session ID, the attempt number, the failure reason, and whether the attempt released cleanly, and the exhaustion answer carries the correlation ID of §6.2.

## Worked example

A pool `alpha` runs with `maxConcurrentSessions: 4` and `sessionPolicy.slotRetries: 1`. Alice's client calls `POST /v1/sessions` for session `s1`. `ClaimSlot` reserves slot `s1` on pod `p1`, and the row records `p1`. Finalize prepares nothing on the slot, because a concurrent-workspace slot materializes and launches at start.

1. Alice calls `POST /v1/sessions/s1/start`. The gateway writes `ready → starting` and acquires the coordination lease.
2. `BindReservedSlot` dials `p1` and the dial fails with a connect error, a transient reason. `BindReservedSlot` releases `s1`'s member from `p1`'s slot set. The pod's health ledger counts one failed slot.
3. Under SR-2 the retry budget has one retry left. `BindSlot` finds `p1` with a free slot, reserves it, and returns the reservation.
4. Under SR-3 the gateway writes `p1` and the new slot to the row under the row lock while the row is `starting`. The write applies.
5. The new slot materializes a fresh workspace and launches, the binding is published, and `commitStart` writes `starting → running`. Alice receives `200`.

Had Bob's admin client terminated `s1` between steps 2 and 4, the binding write in step 4 would find the row `cancelled`, release the new reservation, launch nothing, and answer the §15.1 precondition error. `p1`'s slot set would hold no member for `s1`.

## Limits, and alternatives rejected

Limits:

- The waits of SR-1, up to 1.5 s, and each attempt's claim and launch add to the latency of a one-call creation that fails transiently. The request's own deadline bounds the loop.
- A slot retry on another pod of the pool is a placement change the client does not see. The row records the pod that runs the session.
- A gateway replica that stops during an attempt leaves that attempt's pod, claim, or reservation to the backstops: the claim-orphan GC and the stale-slot reaper, within `claimOrphanTimeout`.
- The retries of this change do not cross requests. A client that receives the exhaustion answer creates a new session.

Alternatives rejected:

- A retry loop in `claimAtCreate` and `startOnPod`, which delegated-child materialization shares and to which §6.2 gives one attempt.
- Re-reading the row before each retry with no guarded write (open decision O2, option (a)). A terminal write between the read and the launch still leaves a slot launched for an ended session.
- Keeping the departure of F-5.2.51 with the claim-orphan GC as its bound (open decision O4, option (c)). A by-name delete is unsafe when a sibling reserved onto the fresh claim, and the GC holds the pod until `claimOrphanTimeout`.
- Re-reserving the slot on a second `POST /v1/sessions/{id}/start` of the same session, which F-5.2.56 suggested. Proposal 0105 made that request refused, and this change keeps the refusal.

## Specification and non-specification changes

### Specification

The build steps write these edits.

- [§5.2](../../spec/05_runtime-registry-and-pool-model.md#52-pool-configuration-and-execution-modes) **Slot retry policy (`maxConcurrentSessions > 1`).**: the policy applies to a slot reserved at create, at the two-step start and at the one-call creation, with the original attempt counting against the budget (SR-2, O1); the stop condition of SR-3 and the binding write before a retried slot's launch on a persisted row (O2); every attempt binds only a slot it reserved (SR-4); and a failed attempt releases its reservation and its minted credential leases before the next attempt reserves.
- §5.2 **Slot assignment atomicity (`maxConcurrentSessions > 1`).**: the resume reserves through the same claim-and-reserve path as the creation, and a failed reservation leaves no claim (SR-5, O4).
- [§6.2](../../spec/06_warm-pod-model.md#62-pod-state-machine) **Pre-attached failure retry policy:**: on a concurrent-workspace pool a slot failure inside an attempt follows the §5.2 slot retry and its budget (O3); a retry attempt whose claim finds the pool exhausted keeps the §7.1 and §4.6.1 handling (O5); each attempt releases its pod and its minted credential leases before the next attempt claims; and the coordination lease and the row are written once, after the attempt that succeeds.
- [§7.1](../../spec/07_session-lifecycle.md#71-normal-flow) **Atomicity of session creation (steps 2–8)**: the claim, prepare, and launch steps run as the attempts of §6.2 on the one-call creation.
- [§7.3](../../spec/07_session-lifecycle.md#73-retry-and-resume): a resume rebuild's slot retry ends when the binding write finds the row outside `resuming` at its expected generation, and the resume driver reads that as an ended attempt.
- [§15.1](../../spec/15_external-api-surface.md#151-rest-api): the `POST /v1/sessions/{id}/start` row states that a transient slot failure is retried within the request, and that `STARTING_FAILED` answers only after the retries end; the `POST /v1/sessions/start` row states the pre-attached retry. Under O1 (b) and O3 (b) the edits differ as each option states.

### Non-specification changes

- `pkg/gateway/core/session/sessionserver/create_and_start.go`: the attempt loop of SR-1 in `claimStartPersist`.
- `pkg/gateway/core/session/sessionserver/slot_bind.go`: `bindConcurrentSlot` and `failReservedSlot` under SR-2; `applySlotRetryPolicy` takes the remaining budget and the binding write of SR-3 as a hook the caller supplies for a persisted row.
- `pkg/gateway/core/session/sessionserver/start.go` and the resume rebuild in the same package: the binding write of SR-3 under the row lock.
- `pkg/gateway/core/session/podsession/resume.go` and `pkg/gateway/core/podclaim/slotclaimer.go`: SR-5.
- `pkg/gateway/core/session/podsession/resume_reservation_departure_test.go`: the departure test is replaced by the test that the claim is released.
- A fault-injecting adapter stub under `tests/testinfra/` that fails the first N claim, setup, or launch attempts, which T-6.2.10 names as missing.

## Documentation

- `docs/client-guide/session-lifecycle.md` (client): `POST /v1/sessions/start` retries a transient claim, setup, or launch failure on a fresh pod, up to twice, without a visible state change; `POST /v1/sessions/{id}/start` retries a transient slot failure on a concurrent-workspace pool on a new slot; and a session that is terminated while its start retries ends without a second launch.
- `docs/client-guide/error-handling.md` and `docs/reference/error-catalog.md` (client): `STARTING_FAILED` and `SESSION_CREATION_FAILED` answer after the gateway's retries end, and a slot failure answers the §5.2 structured error with `error.category` and `error.sessionId` after the slot retry ends. The catalog row of `SLOT_FAILED` itself stays with F-5.2.63.
- `docs/reference/execution-modes.md` and `docs/reference/configuration.md` (operator): `sessionPolicy.slotRetries` applies to every slot bind, the slot reserved at create included, and counts the original attempt; a retried slot can land on another pod of the pool; a failed attempt releases its slot before the next attempt.
- `docs/operator-guide/troubleshooting.md` (operator): the log line of SR-6 and how to read a creation that succeeded after retries.
- Step 0190.S3 changes no behavior a reader sees, because the claim a failed resume reservation leaves is internal to the gateway. Its waiver:
- No reader-facing behavior changes: POOL

## Tests

Each test carries a `// spec:` annotation for §5.2, §6.2, §7.1, or §7.3 with the heading, as `spec-annotations.md` states for a page that has not landed.

### Paths and faults

The change allocates and releases pods, claims, slot reservations, credential leases, and claim queue entries, and its paths end in the failure writes of a start and of a resume attempt, so the tests follow "Releases and terminal transitions" in `.claude/rules/test-coverage.md`. A fault is an error or a timeout from the claim, the dial, the version negotiation, the materialization, a setup command, the credential assignment, the launch, the slot set script, the row write, or a replica stop. A competing write is a terminate, a delete, a watchdog expiry, or a coordinator takeover on another replica.

| Path | Steps where a fault or a competing write is injected | Expected state after the case |
| :-- | :-- | :-- |
| One-call creation, exclusive pool (SR-1) | Each step of attempts 1, 2, and 3; the wait between attempts; a client disconnect during the wait; a non-retryable failure on attempt 1 and on attempt 2 | `201` with the session `running` after a transient failure on attempts 1 or 2; the last attempt's envelope after 3; one attempt for a non-retryable failure; no row persisted for a failed creation; each failed attempt's claim deleted before the next claim |
| One-call creation, concurrent pool (SR-1 with SR-2) | Each step of the slot bind on the first slot and on the retried slot; the claim of attempt 2 | The slot budget is spent before the attempt fails; each failed slot's member removed before the next reservation; no row for a failed creation |
| One-call creation, pool exhausted on a retry attempt | The claim of attempt 2 on a `reject` pool and on a `queue` pool | The §7.1 and §4.6.1 answer, or the queue wait, as O5 settles; no queue entry left |
| Two-step start, slot reserved at create (SR-2, SR-3) | Each step of the first bind; the reservation of the retry; the binding write; each step of the retried launch; `commitStart`; a competing write before, during, and after the binding write | `running` on a retried success; the §5.2 structured error after the budget; the precondition error and the new reservation released when the binding write is refused; the session's slot released by the post-terminal hook when the competing write follows the binding write |
| Resume rebuild, concurrent pool (SR-3) | Each step of each slot attempt; a takeover or a terminal write between attempts | The attempt ends at the refused binding write with its reservation released; the next resume attempt, if any, starts from a clean slot set |
| Resume, slot reservation (SR-5) | The claim; the reservation on a fresh pod; the reservation onto a shared pod while a sibling reserves; each step after the reservation | No claim left by a failed reservation; a sibling's member and its claim kept; the occupancy-zero disposition only on the release that empties the set |
| Second `POST /v1/sessions/{id}/start` after a failed start (SR-4) | Concurrent second request during the first request's retries | The second request is refused; no slot bound without a member |

### Tiers

- **Unit** (`pkg/gateway/core/session/sessionserver` and `pkg/gateway/core/session/podsession`, with fake binders, fake slot sets, and a fake session store): each row of the table; the attempt count and the backoff of SR-1 against a fake clock; the remaining budget of SR-2 for `slotRetries` 0, 1, and 2; each non-retryable reason; the binding write's guard for each state the row can hold; and SR-5's claim release.
- **Component** (`tests/component`, envtest for the claims): `ClaimSlot` and `ReclaimClaimed` with a fresh claim whose first reservation fails, and with a shared claim and a sibling reservation; a resume reservation failure leaves no claim.
- **Integration** (`tests/integration`, on the compose stack, with the fault-injecting adapter stub): `tests/integration/pre_attached_retry_test.go` **[design]** fails the first one and then two claim, setup, or launch attempts of `POST /v1/sessions/start` and asserts `201`, the session `running`, no client-visible `resume_pending`, and no session row or claim left by the failed attempts (T-6.2.10); a two-step start whose reserved slot fails once runs on a new slot; `TestCorruptDerivedChunkFailsTheStartOnTheReservedSlot_spec_7_1` gains a second pod and asserts the retry; a terminate during the retry ends the start with no second launch. The cases run with two gateway replicas, the competing write on the other replica.
- **Load local** (`tests/load_local`): randomized interleavings of one-call creations, two-step starts, resume rebuilds, terminates, deletes, and watchdog expiries across two gateway replicas sharing the stores, with faults at random steps, under `-race` in the gate image, since `-race` builds do not link on the macOS hosts.
- **Chaos** (`tests/chaos`): a replica stopped during each attempt of each path, with the claim-orphan GC and the stale-slot reaper reclaiming what the attempt held within `claimOrphanTimeout`.
- **e2e_kind**: a pool with two slots per pod in which the first slot bind of a start fails, and the session runs on a second slot.
- **Leak checks**: after each case of every tier above, no `PodClaim` exists without a session that runs on its pod or a creation in progress; each pod's slot set holds a member only for a session that holds the slot, plus the `leaked` members the case's faults produced; no credential lease minted by a failed attempt is live; no claim queue entry remains; and no goroutine of the loop remains (`goleak`).
- **Docs**: the documentation gates of the docs tier on the edited pages.
