# Steps: 0176 Erasure waits for the terminal pipeline

## Validation owed

None.

## Steps

### 0176.S1 The pipeline mark and the erasure wait
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [ERASE-I1]

§7.1 **Terminal pipeline context:** and **Post-terminal window:**, and §12.8 **Lifecycle fence and drain.**, as EW-4 in `change.md` states (decision 1). Then the migration adding `sessions.terminal_pipeline_done_at`, the field and the mutator in `pkg/session/sessionstore` (EW-1), the mark write at the end of `recordSessionCompleted`, `TerminalPipelinePending` and `admin.TerminalPipelinesPending` in place of `ReleasePending` for user erasure and tenant deletion (EW-2), and the unit, component, load_local, integration, and security tests. The digest lists the terminal writers that run no pipeline (EW-3). Then the "Erasure Process" list of `docs/operator-guide/security.md`.

### 0176.S2 The budget margin and the terminal writers in §7.1
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0176.S1]
- closes: [ERASE-I3]

Decisions 3, 4, and 6. The `session.completed` billing event of the terminal pipeline is written with `user_id` empty, §11.2.1's `user_id` row and the billing documentation state that a consumer joins it to `session.created` on `session_id`, and a test shows that a `session.completed` event appended after the erasure of its session's user carries no user identifier (decision 6). §7.1 names, in a new paragraph "Terminal writers and the pipeline steps:" after "Terminal pipeline context:", the terminal writers that run the session-log close, the final quota checkpoint, and the `session.completed` billing event, those that run the post-terminal hook and the pipeline mark without them, and those that run no pipeline (decision 4, issue SEND-I1 for the behaviour); §7.1 and §12.8 state the margin. Then an operator-tunable margin, default 30 seconds, on the budget arm of the erasure gate and the tenant-deletion terminator only (decision 3), with unit tests of the margin and the gate, and the configuration page and `docs/operator-guide/security.md`.

### 0176.S3 The periodic writers after an erasure, and the margin ceiling
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0176.S2]
- closes: [ERASE-I7, ERASE-I8, ERASE-I9]

Decisions 7, 8, and 9. §11.2.1's `user_id` row states that `token_usage.checkpoint` leaves it empty, as `session.completed` does. Then `billingcheckpoint.Checkpoint` emits the event with an empty user id, with a unit test that the emitted event carries no user id and a test that a checkpoint event appended after the erasure of its session's user carries no user identifier. §12.8 names the periodic quota checkpoint among the fenced writers (decision 8), and §7.1 and §12.8 state the margin's ceiling (decision 9). Then the fence on the periodic quota write, with a test that a pass whose write follows the erasure leaves no quota row for the user, and the startup refusal of a margin above the terminal pipeline budget, with a unit test. Then the billing documentation's join on `session_id`, and the ceiling on the configuration page.

### 0176.S4 The quota fence after the erasure job completes
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0176.S3]
- closes: [ERASE-I12, ERASE-I15]

Decisions 10 and 11. §12.8 **Lifecycle fence and drain.**, *Periodic writers.*, states that the pass records the time it started before it lists its subjects, and that its write transaction, after the shared-lock read of the user's row, also skips a user who has an erasure job whose `completed_at` is at or after that time, so a pass that read the user's counter before the `QuotaStore` step and writes after the job completed writes no row for the user; item (5) of **Processing restriction during erasure (GDPR Article 18)** and the §11.2 sentence that points to the fence state the same scope. Then `quotacheckpoint.Service.Checkpoint` records the pass start from its clock before `ListActiveSubjects` and passes it to `Store.WriteUnlessRestricted`, and the Postgres store (`pkg/quota/quotacheckpoint/pgstore`) reads, in the tenant's transaction and after `userRestricted`, whether the user has an `erasure_jobs` row with `status = 'completed'` and `completed_at` at or after the pass start, and skips the per-user row when it has; the final checkpoint (`CheckpointSubject`, `Store.Write`) is unchanged. The fakes in `service_test.go` and `reconciler_internal_test.go` take the new parameter. A unit test shows that `Checkpoint` passes a start taken before it lists its subjects, and a test against embedded Postgres in `pkg/quota/quotacheckpoint/pgstore` shows the skip at the boundary of `completed_at`, a user whose job completed before the pass started is written, and the rollup row is written. A component test in `tests/component/stores` runs a pass whose reader reads the user's counter, then runs the job's `QuotaStore` deletion and `erasurejob/pgstore.Store.Complete`, and shows that the pass's write leaves no per-user row for the user. Then the "Quota checkpoints" item of the "Erasure Process" list in `docs/operator-guide/security.md`. Under decision 11, the comparison is with the pass start minus the pipeline wait margin: §12.8 and item (5) state it, `quotacheckpoint.Service` gains the margin, which `cmd/lenny-gateway` passes from `--terminal-pipeline-wait-margin`, and the store reads `completed_at` at or after the pass start minus the margin. The test against embedded Postgres covers the boundary at the pass start minus the margin, a job that completed one margin plus one second before the pass started, and a pass whose start is ahead of `completed_at` by less than the margin; a unit test in `cmd/lenny-gateway` shows that the service receives the flag's value.

### 0176.S5 The fail-open restore after an erasure
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0176.S4]
- closes: [ERASE-I17]

Decision 12. EW-8 in `change.md`. First the specification: §12.8 **Lifecycle fence and drain.**, *Periodic writers.*, and the restore by the MAX rule that §12.4 and §11.2 state for Redis recovery and `POST /v1/admin/quota/reconcile` gain the fence: a per-user window from the fail-open accumulator is not restored for a user whose processing is restricted or whose erasure job completed at or after the window's start minus the pipeline wait margin. Then the code: `reconcileNoCheckpointWindows` in `pkg/quota/quotacheckpoint/service.go` reads the fence through the store before each `RestoreUserWindow`, with the pass's clock and the margin the service already holds, and the Postgres store reads the `users` row `FOR SHARE` and the completed erasure jobs in one transaction; the tests of "Tests". Then `docs/operator-guide/security.md` ("Quota checkpoints") states that the restore skips the same users.

The step closes [ERASE-I17](../../issues/closed/ERASE/ERASE-I17-failopen-accumulator-of-other-replicas-restores-erased-user-counter.md) as fixed.

### 0176.S6 The fail-open restore writes inside the fence transaction
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0176.S5]
- closes: [ERASE-I13, ERASE-I22]

Decision 13. EW-9 in `change.md`. First the specification: §12.8 **Lifecycle fence and drain.**, *Periodic writers.*, states that the restore writes each per-user window to Redis inside the transaction that reads the user's row under a shared row lock and the user's completed erasure jobs, before that transaction commits, so the transaction that sets `processing_restricted` and the transaction that records the job `completed` wait for the write, and that a failed Redis write restores nothing of the window and keeps it in the accumulator for the next restore. Then the code: the quota checkpoint store gains the method of decision 13, which reads the fence and, when it is clear, runs the caller's restore before it commits, in place of `Store.RestoreFenced`; both passes of `Reconcile` in `pkg/quota/quotacheckpoint/service.go` call `RestoreUserWindow` through it; the Postgres store (`pkg/quota/quotacheckpoint/pgstore`) runs it in the tenant's transaction; the fakes in `service_test.go` and `reconciler_internal_test.go` follow; the tests of "Tests". Then `docs/operator-guide/security.md` ("Quota checkpoints") states that the restore writes the counter while it holds the user's row, so an erasure that starts meanwhile waits for the write.

Under decision 14, §12.8 *Periodic writers.* and the security page also state the limit of a Redis command delivered after the client's read timeout, naming that timeout and its default.

The step closes [ERASE-I13](../../issues/closed/ERASE/ERASE-I13-quota-reconcile-restores-erased-user-redis-counter.md) as fixed, and [ERASE-I22](../../issues/closed/ERASE/ERASE-I22-restore-redis-command-delivered-after-client-timeout.md) by the limit decision 14 states.
