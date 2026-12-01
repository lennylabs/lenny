---
id: CHGWPOD-I20
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0139.S1
---

# No conformance harness runs the slot-bind rules against a third-party adapter

## Specification

§15.4 (Runtime Adapter Specification), "Bind attempt token contract", states the slot-bind rules and that the statement is normative for a third-party adapter. §28.5.1 (Gateway-to-pod) carries the RPCs they govern.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "third-party adapter conformance harness for the §15.4 slot-bind rules", status `ABSENT`, anchor `#2851-gateway-to-pod`, deferral `R8`.
- Surface recorded on the row: "`tests/contract/adapter_bind_attempt/`, `tests/conformance/slot_bind_attempt_conformance_test.go`".
- Note recorded on the row: "the rules are normative for any adapter implementation; cmd/lenny-compliance drives a runtime binary over JSONL against a fake adapter and imports no gRPC, so the project runs the clauses against its own adapter only".

## Gap

The project runs the slot-bind rules against its own adapter only.

## Suggested resolution

Decision D18 of [`0139-runtime-protocol`](../../changes/0139-runtime-protocol/decisions.md#decisions) settled open decision O26 on 2026-11-30 as option (a), in the owner's words "C3 (0139 O26): No (option (a))": a third-party runtime adapter is not supported after `0118-agent-pod-layout`. Step 0139.S1 confirms that no pool, runtime, or chart value lets an operator replace the adapter container, deletes the statement of §15.4 that the bind attempt token contract is normative for a third-party adapter, and closes this issue as that deletion. The contract stays the statement of Lenny's own adapter, against which the project already runs the rules. If the step finds a value that lets an operator replace the adapter container, the issue stays open and the step raises the finding as an open decision of 0139.

0138's conformance kit (0138.S5) covers client-facing protocol adapters rather than the runtime adapter.
