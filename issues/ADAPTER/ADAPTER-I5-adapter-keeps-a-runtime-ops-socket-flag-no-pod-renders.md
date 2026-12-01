---
id: ADAPTER-I5
status: planned
kind: build-gap
severity: low
requirements: []
change: 0139.S1
---

# The adapter keeps a `--runtime-ops-socket` flag that no pod renders

## Specification

[§28.5](../../spec/28_communication-channels.md#285-contract-cards) (Contract cards), the `CH-RUNTIMEOPS` card of §28.5.3, which 0139 removes under its O7 (a) with the channel's frames moved onto `CH-MSGSOCK`.

## Evidence

- `cmd/lenny-adapter/main.go` declares `--runtime-ops-socket`, which no rendered pod sets.
- `tests/registers/exceptions-deployment-boundary.yaml`: the entry `lenny-adapter --runtime-ops-socket` records the gap with `blocker: R17`, a step of `gateway-runtime-comms-remediation.md` (the plan the v1 program deletes; read it at commit `912aefbce`) that 0139 supersedes, checked on 2026-11-30.
- 0139.S1 removes `runtimeOps` from the manifest and `CH-RUNTIMEOPS` from the specification and the tree. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice A, finding D1), so the entry has an open item to name once the v1 program deletes the plan.

## Gap

The flag and its register entry outlive the channel they configure.

## Suggested resolution

0139.S1 removes the flag with `CH-RUNTIMEOPS` and deletes the register entry in the same step, which "Review changes to the merge gate" in `.claude/rules/git-workflow.md` reviews.
