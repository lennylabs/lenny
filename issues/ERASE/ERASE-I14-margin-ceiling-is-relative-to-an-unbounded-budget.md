---
id: ERASE-I14
status: open
kind: question
severity: low
requirements: []
---

# The pipeline wait margin's ceiling is the terminal pipeline budget, which has no upper bound

## Specification

§12.8 **Lifecycle fence and drain.**: the gateway refuses to start with a pipeline wait margin greater than the terminal pipeline budget. §7.1 **Terminal pipeline context:**: the budget is the largest `maxWorkspaceSealDurationSeconds` plus the release allowance. The erasure deadline is 72 hours for T3 data and 1 hour for T4 data.

## Evidence

- Found by the security and the general review of step 0176.S3 on 2026-11-28.
- `cmd/lenny-gateway/startupgates.go`, `sealSecondsInEffect` and `terminalPipelineBudgetInEffect`, and `pkg/gateway/core/session/sessionserver/sessionserver.go`, `TerminalPipelineBudgetFor`, replace only a non-positive seal window or allowance, and no startup gate caps either.
- With the margin at most the budget, the wait for a session without a pipeline mark is at most twice the budget. A seal window above about 15 minutes makes twice the budget exceed the T4 deadline, and a wrong-unit `--stream-failure-report-timeout=36h` raises the budget and the ceiling together past the T3 deadline.

## Gap

Decision 9 bounds the margin by the budget, which closes the wrong-unit margin of ERASE-I9 and leaves a wrong-unit budget able to hold every erasure that drained such a session past its deadline.

## Suggested resolution

Options: (a) refuse at startup a budget plus margin above a fixed ceiling derived from the shortest erasure deadline; (b) a startup warning above such a ceiling; (c) keep the relative bound, which the configuration page states, and rely on the `ErasureJobOverdue` alert (recommended, because the chart's defaults keep the budget at 330 s and a fixed ceiling would also refuse a deployment that needs a long seal window).
