# Steps: 0188 Gateway–pod coordination generation and fences

## Validation owed

- Under decision 3, the model of step 0188.S1 runs its configurations before the code of steps 0188.S2 to 0188.S5 is written, and each counterexample becomes an open decision of this change. The runs follow "The owner's workstation" in `.claude/rules/working-practices.md`: one at a time under the lock, 8 workers and a 12 GB heap, and at most one hour each. A configuration that needs longer is listed for the owner's other machine.

## Steps

The steps follow decisions 3 to 11, which settled O1 to O9 on 2026-11-30. Decision 12, which settled O10 on the same day, sets how a hold ends on a pod with several slots, which 0188.S2 builds. The steps stay outside the v1 milestones until the M3 sequencing step places them.

### 0188.S1 Model of the coordination generation
- status: Planned
- lanes: [non-specification]
- depends-on: []
- closes: []

Decision 3. Builds the TLA+ model under `tests/formal/coordination/` with a `run.sh` that pins TLC `v1.7.4` as the other models do, writes the properties of "Tests" (`formal`) in `change.md` against GC-2 to GC-7, among them the minted-generation property of decision 4 (a replica sends a fence or a request only at a generation its own compare-and-swap wrote, never at one it read, including when its compare-and-swap succeeded and it did not learn so) over every place a replica reads a generation, and a configuration with two sessions on one pod whose leases different replicas hold, runs the configurations, and records the results, each counterexample as an open decision of this change, and the configurations that need more than an hour for the owner's other machine. A counterexample to the minted-generation property reopens the choice of decision 4, whose option (b), a fence identifier, the owner kept available.

### 0188.S2 Fence acceptance, refusal classes, and the generation floor
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0188.S1]
- closes: [F-10.1.42, F-10.1.43, F-10.1.44, F-10.1.24, F-10.1.30, GWCOORD-I2]

GC-1, GC-2, and the helper of GC-3, with decision 2. First the specification statements of "Specification" in `change.md` that name this step. Then the code: the migration with its preflight; the `ImportState` clamp and the `Create` floors; the removal of the floor in `Fencer.loop` with the unit case for a reader that returns 0; the pod's generation check helper, onto which `CoordinatorFence`, `CheckpointBarrier`, `SealSession`, and `UnsealSession` move; the acceptance of a fence at the session's fenced generation and the end of hold state by it (decision 4), for its own session only on a pod with several slots, with the timeout ending only the sessions no fence reached (decision 12); the refusal reasons and their counters (decision 5); the coordinating replica's re-fence on `coordinator_hold`; and the re-read after an ambiguous compare-and-swap in `Sweeper.RecordHandoff`. Then `docs/reference/metrics.md`, `docs/runbooks/coordinator-handoff-slow.md`, `docs/operator-guide/troubleshooting.md`, and `docs/reference/glossary.md`.

[0131.S3](../0131-incremental-checkpoint/steps.md#steps) and [0131.S5](../0131-incremental-checkpoint/steps.md#steps) call the check helper for `Checkpoint` and `Resume`, so they depend on this step. The part of [0145.S1](../0145-session-isolation/steps.md#steps) that refuses a second `CH-ADAPTEREVENTS` stream and the session-bound refusal of the fence use the refusal reasons of this step, and depend on it. The steps of [0135](../0135-message-delivery/steps.md#steps) that build `CH-OUTPUTFILE` and `CH-FILEIMPORT` call the helper; whichever of those steps and this one lands second moves the stream's comparison onto the helper, so the order stays a sentence. The end of a pod-scoped hold on a pod with several slots waits on open decision O10, which the same rule in [0145.S1](../0145-session-isolation/steps.md#steps) shares as 0145's O30.

### 0188.S3 The generation check on every request
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0188.S2, 0135.S1, 0146.S1]
- closes: [CHGWPOD-I4, F-10.1.22, CHGWPOD-I8, CHGWPOD-I10, CHGWPOD-I14, CHGWPOD-I17, CHGWPOD-I18, CHAN-I1, CHAN-I7]

GC-3. The specification statements that name this step; the stamp on every request and every `AttachRequest` frame in the adapter client; the check on `Attach` per frame, `ExportPaths`, `Interrupt`, `RevokeCredentials`, `Shutdown`, and `SignalDeadline`; the cancellation of lower-stamped in-flight requests and streams at each accepted raise; the one `Attach` stream per session with replacement (decision 11); and the protobuf comments of `schemas/lenny-adapter.proto` for the stamp and the reasons. It depends on the shared branch of [0135.S1](../0135-message-delivery/steps.md#steps) and [0146.S1](../0146-session-lifecycle/steps.md#steps), because 0135.S1 rewrites the `CH-ATTACH` send path (`Deliver` in `PodExecutor`) and 0146.S1 removes the hard mode of `Interrupt` and rewrites the terminal edges, so this step stamps and checks the requests as they stand after both. If [0133.S2](../0133-llm-upstreams-and-cost-budgets/steps.md#steps) finds no VCS path that uses the adapter's credentials file and removes `RevokeCredentials`, CHGWPOD-I14 closes as obsolete with that step and this step leaves the RPC out.

### 0188.S4 Gateway-side guards, the coordination lease, and its mirror
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0188.S2, 0146.S1]
- closes: [F-10.1.32, F-10.1.21, F-10.1.39, F-10.1.40, F-10.1.41, CHAN-I2, CHAN-I3, F-10.1.35, F-12.4.31, GWCOORD-I4]

GC-5, GC-6, and GC-7. The specification statements that name this step; `reportGuard`'s generation comparison for every source state; the forward of a terminal write to the holder of that session's lease in every state with a bound pod, one lease per session on a pod with several slots (decision 8); the lease's release with the mirror row in the transaction of a terminal write, and at the end of a drain once each session's barrier checkpoint has ended and before the stores close (decision 7); the at-bind TTL from `--coordination-interval` with `DefaultCoordinationLeaseTTL` removed; the barrier lister's read of the session row (decision 6); the advisory-lock fallback stated as the code has it (decision 9); and the bound of GC-7 with its tests (decision 10). Then `docs/operator-guide/upgrades.md` and `docs/reference/configuration.md`. It depends on [0146.S1](../0146-session-lifecycle/steps.md#steps), because the guard, the acquisition points, and the release land on that step's states and terminal edges.

Under the review of 2026-11-30 that checked that nothing of the remediation plan and the frozen reference is dropped, the step also closes GWCOORD-I4: a crash takeover whose re-adopt fails before it starts, as `ReadoptAndFence` in `cmd/lenny-gateway/coordination_seams.go` does when a collaborator is nil, releases the lease it acquired, so a peer adopts the session, and the guard's doc comment states what the code does.

### 0188.S5 Barrier quiescence against operational requests
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0188.S3, 0139.S2]
- closes: [CHAN-I4]

GC-4. The `CH-BARRIER` and §28.6 statements, the adapter's refusal of `Interrupt`, `ExportPaths`, and `SignalDeadline` with `SESSION_QUIESCED` while a barrier holds the session, the stop of tool-call dispatch on the frames of [0139.S2](../0139-runtime-protocol/steps.md#steps), and the `contract` and `integration` tests. It depends on 0139.S2 because that step moves tool calls onto `CH-MSGSOCK` frames, so the dispatch it stops is the one that remains, and on 0188.S3 because the refusal reasons and the check sit in the same handlers.
