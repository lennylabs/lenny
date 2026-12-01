# Steps: 0190 Start and resume retries

## Validation owed

- Before step 0190.S3 is built, read `SlotClaimer.ClaimSlot` (`pkg/gateway/core/podclaim/slotclaimer.go`) as 0145.S1 leaves it, and confirm whether a freshly claimed pod whose first reservation fails has its claim released. Under open decision O4 (b) the step adds that release when it is missing.

## Steps

The steps follow the recommended answers to the open decisions. The milestone that holds them is left to the step that sequences M3, under "Sequencing and validation of M3" in the v1 program. Each step depends on [0145.S1](../0145-session-isolation/steps.md#steps), which records the slot count that every reservation compares against (SIR-16) and builds the dead slots of D38, and on [0137.S2](../0137-pod-lifecycle-controller/steps.md#steps), which adds `spec.slotCount` and the claim scope that the claims of these paths read. Under open decision O7 (a) each step also gains an edge to [0145.S3](../0145-session-isolation/steps.md#steps).

### 0190.S1 Slot retry at start and its stop condition
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0145.S1, 0137.S2]
- closes: [F-5.2.64, F-5.2.62, F-5.2.56]

SR-2, SR-3, and SR-4 of `change.md`, under open decisions O1 and O2. First the specification: the §5.2 **Slot retry policy (`maxConcurrentSessions > 1`).** statements, the §7.3 statement for the resume rebuild, and the §15.1 `POST /v1/sessions/{id}/start` row, as "Specification" in `change.md` lists them. Then the code: `bindConcurrentSlot` and `failReservedSlot` run the slot retry with the remaining budget after a transient failure of `BindReservedSlot`, `applySlotRetryPolicy` takes the remaining budget and the binding write as a hook for a persisted row, and the binding write runs under the row lock in the two-step start and the resume rebuild (`pkg/gateway/core/session/sessionserver`). The tests of the two-step, resume-rebuild, and second-start rows of "Tests" in `change.md`, at the unit, integration, load_local, chaos, and e2e_kind tiers, with the leak checks. Then `docs/client-guide/session-lifecycle.md`, `docs/client-guide/error-handling.md`, `docs/reference/error-catalog.md`, `docs/reference/execution-modes.md`, and `docs/reference/configuration.md`.

It closes F-5.2.56 with SR-4: every attempt binds only a slot it reserved, and a second `POST /v1/sessions/{id}/start` of a session a failed start ended stays refused, which a test pins.

### 0190.S2 Pre-attached retry on the one-call creation
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0190.S1, 0145.S1, 0137.S2]
- closes: [F-6.2.32, T-6.2.10]

SR-1 and SR-6 of `change.md`, under open decisions O3 and O5. First the specification: the §6.2 **Pre-attached failure retry policy:** statements, §7.1 **Atomicity of session creation (steps 2–8)**, and the §15.1 `POST /v1/sessions/start` row. Then the code: the attempt loop in `claimStartPersist` (`pkg/gateway/core/session/sessionserver/create_and_start.go`), with the release of each failed attempt's claim, reservation, and minted credential leases before the wait, and the coordination lease and `store.Create` after the attempt that succeeds; the fault-injecting adapter stub under `tests/testinfra/`; and the tests of the one-call rows of "Tests" in `change.md`, including `tests/integration/pre_attached_retry_test.go`, which closes T-6.2.10. Then the one-call creation in `docs/client-guide/session-lifecycle.md` and the log line in `docs/operator-guide/troubleshooting.md`.

It depends on 0190.S1 because, on a concurrent-workspace pool, an attempt's slot failure runs the slot retry that 0190.S1 builds for a slot reserved at create (O3).

### 0190.S3 The claim of a failed resume reservation
- status: Planned
- lanes: [specification, code]
- depends-on: [0145.S1, 0137.S2]
- closes: [F-5.2.51]

SR-5 of `change.md`, under open decision O4, after the validation owed above. First the specification: the §5.2 **Slot assignment atomicity (`maxConcurrentSessions > 1`).** statement for the resume. Then the code: `Binder.Resume` on a concurrent-workspace pool claims and reserves through `SlotClaimer.ClaimSlot` (`pkg/gateway/core/session/podsession/resume.go`, `pkg/gateway/core/podclaim/slotclaimer.go`), and `TestResumeReservationFailureLeavesClaimForGC_spec_5_2` is replaced by a test that the failed reservation leaves no claim and keeps a sibling's member and claim. The tests of the resume-reservation row of "Tests" in `change.md`, at the unit and component tiers, and the randomized interleavings in `tests/load_local`. No documentation page describes the claim of a resume, and "Documentation" in `change.md` waives the POOL page for this step.
