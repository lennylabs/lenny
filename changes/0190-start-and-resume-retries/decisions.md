# Decisions: 0190 Start and resume retries

## Open decisions

Raised on 2026-11-30 when the change was created. Each entry states the question, the options, and a recommendation. The design text of `change.md` follows the recommendations and names the edits each other option would make.

- **O1. Whether the §5.2 slot retry covers a slot reserved at create (F-5.2.64).** §5.2 **Slot retry policy (`maxConcurrentSessions > 1`).** says "When a slot fails, the gateway applies the following retry policy" and does not distinguish a slot reserved at create. Every session on a concurrent-workspace pool carries such a reservation, so in the tree the policy never runs on the creation paths.
  - (a) It does. A transient failure of the reserved slot's bind starts the slot retry with the budget left after the original attempt, and the retried slot records its pod assignment before it launches (SR-2, SR-3). *Recommended*: the policy then runs where §5.2 says it runs, and a client does not re-create a session for a failure the gateway can retry.
  - (b) It does not. §5.2 states the exception for a slot reserved at create, and a transient failure there keeps the retryable `STARTING_FAILED` or `SESSION_CREATION_FAILED` answer of today. SR-2 and SR-3 are dropped for the two-step start, and the tests of the table's two-step row assert one attempt.

- **O2. The stop condition of the slot retry when the session ends between attempts (F-5.2.62).** §5.2 states none, and a retry today launches a second slot for a session that a terminate, a delete, a watchdog, or a takeover ended after the first attempt failed.
  - (a) Re-read the row on the Postgres primary before each retry and stop on a state other than the launch state. A terminal write between the read and the launch still leaves a slot launched for an ended session, which the terminal binding release then reclaims.
  - (b) Reserve the new slot, then write its pod assignment to the row under the row lock while the row is in the launch state, and launch only after the write applies; on a refused write, release the new reservation and stop (SR-3). *Recommended*: the check and the commit of the new slot to the session are one write, so no slot launches for a session that ended before it, and a terminal write after it meets the slot as the session's own slot, which the existing release covers.
  - (c) State that the retry has no stop condition and that the terminal binding release and the stale-slot reaper bound the extra slot. The test asserts the bound.

- **O3. The budgets on the one-call creation on a concurrent-workspace pool.** §6.2 gives the one-call creation 2 retries on a fresh pod, and §5.2 gives a failed slot `sessionPolicy.slotRetries` retries on a new slot. F-6.2.32 says a slot failure "follows the §5.2 **Slot retry policy** and is outside" the §6.2 loop.
  - (a) A slot failure inside an attempt runs the §5.2 slot retry with its own budget, and the attempt fails, and the §6.2 loop moves to its next attempt, only on a failure that is not a slot failure, such as a claim error. *Recommended*: each policy governs the failures its section names, and an operator's `slotRetries` bounds the slots one creation can consume.
  - (b) A slot failure that exhausts the §5.2 budget also fails the §6.2 attempt, and the next attempt claims again with a fresh slot budget. One creation can consume up to 3 times `slotRetries + 1` slots.
  - (c) One combined budget: the larger of the two counts, shared by every failure of the creation.

- **O4. The claim a failed resume reservation leaves (F-5.2.51).** `Binder.Resume` claims a pod, then reserves a slot on it, and returns without releasing the claim when the reservation fails. A sibling session can reserve onto the fresh claim before that failure, so a by-name delete of the claim would drain the sibling's pod.
  - (a) On a failed reservation, delete the claim only when the pod's slot set holds no member. The check and the delete are separate operations, so a sibling that reserves between them loses its pod.
  - (b) Resume through `SlotClaimer.ClaimSlot`, the claim-and-reserve path of the creation, whose release rule deletes a shared claim only when a release empties the slot set (SR-5). *Recommended*: the resume and the creation then allocate and release by one rule, and the departure test is replaced. The build confirms that `ClaimSlot` releases a fresh claim whose first reservation fails, and adds that release when it does not.
  - (c) Keep the departure, with the claim-orphan GC as its bound, and state it in §5.2. The claim holds the pod until `claimOrphanTimeout`.

- **O5. A retry attempt of the one-call creation whose claim finds the pool exhausted (F-6.2.32).** F-6.2.32 says pool exhaustion "keeps its §7.1 and §4.6.1 handling and is not retried by this loop", and §6.2 **Exhaustion:** returns the last attempt's error.
  - (a) The attempt's claim follows the pool's `onPoolExhausted` as a first attempt does: a `queue` pool waits in the claim queue up to `maxQueueWaitSeconds`, and a `reject` pool answers `WARM_POOL_EXHAUSTED`, which ends the loop. *Recommended*: exhaustion means the same thing on every attempt, and the client learns that the pool has no capacity.
  - (b) The loop ends with the previous attempt's failure envelope. The client sees the failure that caused the retry and not the exhaustion that stopped it.

- **O6. A formal model before the build.** "Formal models first" in `.claude/rules/working-practices.md` binds a change that edits a rule a model under `tests/formal/` describes. `tests/formal/sessionlifecycle` folds the setup states into one `starting` state and models no claim, slot reservation, or retry inside a request, and no other model covers them, so the rule does not bind this change.
  - (a) Build without a model, with the randomized interleavings across two replicas and the leak checks of "Tests". *Recommended*: the rules are per request, each attempt releases what it holds before the next starts, and the one concurrent rule, the binding write of SR-3, is a guarded row write of the kind the existing terminal writers use.
  - (b) Model the attempts, the slot set, the claims, and the competing terminal writes in TLA+ before the build, and check that no slot is bound without a member and that no member or claim outlives its session beyond the backstops.

- **O7. An edge from this change's steps to 0145.S3.** [0145.S3](../0145-session-isolation/steps.md#steps) builds the launch at bind and the asynchronous worker, which change the sequence that a slot's bind runs, the sequence that SR-2 wraps. The placement analysis ordered this change after 0145.S1 and 0137.S2.
  - (a) Steps 0190.S1 and 0190.S2 also depend on 0145.S3, so the retry wraps the bind sequence once, in its final form. *Recommended*: it avoids rebuilding the retry when 0145.S3 lands.
  - (b) Keep the edges to 0145.S1 and 0137.S2 only, and 0145.S3 rebases the bind under the retry when it lands.

## Decisions

1. **The change exists as a single-topic change.** The owner approved it on 2026-11-30, in the words "D1-D9: ok if you think these don't belong in other existing changes", for item D5, "Start and resume retries", of the placement analysis of the remaining items of `gateway-runtime-comms-remediation.md`. Before the change was created, the unfinished changes were searched for F-6.2.32, T-6.2.10, F-5.2.51, F-5.2.56, F-5.2.62, F-5.2.64, `applySlotRetryPolicy`, `BindReservedSlot`, `Binder.Resume`, the slot retry, `slotRetries`, and the pre-attached retry. No unfinished change carries these items: 0145.S1 changes where a reservation's ceiling comes from (SIR-16), 0146.S1 does not touch the start retry, 0139 "RP-1" relies on the §6.2 retry for a `no_hello` refusal without building it, and 0147 checks what `Binder.Resume` claims without changing how it releases.
