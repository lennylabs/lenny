---
id: CHGWPOD-I2
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0131.S7
---

# Agent pod eviction does not trigger a checkpoint

## Specification

§28.5.1 (Gateway-to-pod), `CH-CHECKPOINT` **Preconditions.**: "On the eviction path the agent pod cannot open the stream itself: it signals its coordinating replica on `CH-ADAPTEREVENTS`, and that replica drives the stream under its held lease (§4.6.1)."

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Agent-pod eviction checkpoint", status `ABSENT`, anchor `#2851-gateway-to-pod`, deferral `R16`.
- Surface recorded on the row: "no trigger on that edge".
- `pkg/adapter/prestop/prestop.go` signals the adapter and polls; the gateway drives `TriggerEviction` only from its own drain (triage, 2026-11-17).

## Gap

An agent pod's preStop hook does not signal its coordinating replica, so an evicted pod's sessions get no eviction checkpoint.

## Suggested resolution

Step 0131.S7 of change 0131 builds the trigger and the eviction checkpoint it drives, under the owner's decision D33 of change 0131, 2026-11-30 (IC-7, **Eviction trigger (D33).**). The preStop hook signals the pod's coordinating replica on `CH-ADAPTEREVENTS` through the adapter, and that replica drives the eviction checkpoint of each slot's session on `CH-CHECKPOINT` under its held lease, within `evictionCheckpointCapSeconds` per slot. 0131.S7 depends on 0145.S1, which builds the gateway's `CH-ADAPTEREVENTS` consumer. How the signal reaches the coordinating replica of a session that the stream's holder does not coordinate is open decision D40 of change 0131. CHPODGW-I2 records the signal's producer and CHPODGW-I1 its consumer, which the same step closes.
