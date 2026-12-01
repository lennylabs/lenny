---
id: GATE-I37
status: open
kind: test-gap
severity: medium
requirements: []
---

# No test lane boots two real gateway replicas against shared stores with sessions on a pod with several slots

## Specification

`.claude/rules/test-coverage.md`, "Releases and terminal transitions": a change that releases a pod, a slot, a claim, a credential lease, or a queue entry, or that writes a terminal state, includes cases with more than one gateway replica.

## Evidence

- Step R7 of `gateway-runtime-comms-remediation.md`, "Multi-replica and concurrent-slot harness, and default-values parity", asked for a harness that boots two `cmd/lenny-gateway` subprocesses against one Postgres and one Redis, with a dimension for pods with several slots, and a smoke case that routes a request to a replica that does not hold the session. The plan's checklist recorded on 2026-10-28: "Not started. About half its harness exists as `lifecycleharness` from 0091 to 0093, and 0101 added its forward lane."
- The parts exist: `gateway.StartWith` in `tests/testinfra/gateway/gateway.go` boots the gateway subprocess with arbitrary flags, `resolveReplicaID` in `cmd/lenny-gateway` honors `LENNY_REPLICA_ID`, and `tests/testinfra/matrix` runs a cross-product.
- The default-values parity half of R7 is carried by G6 of `changes/0193-wiring-reachability-gates`, and the e2e overlay with `mtls.enabled: true` by `changes/0189-in-cluster-tls-identities`.
- Filed on 2026-11-30 from the plan, which the v1 program retires, because no change carries the two-replica lane and the decision document "Retiring the gateway-runtime remediation plan" did not place it.

## Gap

The tests of 0145.S1, 0145.S6, 0146.S1, 0131.S7, and 0188, which "Releases and terminal transitions" requires to include cases with more than one gateway replica, have no shared lane that runs the real gateway binary twice.

## Suggested resolution

A question for the owner at the M3 sequencing step: which change builds the lane. Candidates are 0193 (static and test infrastructure before the first M3 area) and the first step whose tests need it, 0145.S1. Until then, each step builds the cases it needs on the harness parts above. Step R7's risk note asked for a stress run of the lane (`lenny-test stress`) before any step depends on it, because a harness of several processes is a source of flaky tests; the change that builds the lane runs it (added by the review of 2026-11-30 that checked that nothing of the plan is dropped).
