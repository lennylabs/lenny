---
id: CHPODGW-I1
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0131.S7
---

# The gateway does not consume the preStop eviction signal

## Specification

§28.5.2 (Pod-to-gateway), `CH-ADAPTEREVENTS` **Messages.**: the channel carries "the signal an agent pod's preStop hook sends to its coordinating replica to have that replica drive the eviction checkpoint (§4.6.1)", and the specification states no message name for it.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "`AdapterEvicting` producer and consumer (consumer)", status `ABSENT`, anchor `#2852-pod-to-gateway`, deferral `R16`.
- Surface recorded on the row: "`pkg/adapter/adapterevents.go:248`; no hit outside `pkg/adapter`".
- The row named the event `AdapterEvicting`, which no longer exists in the tree after revert `54292da1b` (triage, 2026-11-17).

## Gap

No gateway code reacts to an eviction signal from a pod.

## Suggested resolution

Step 0131.S7 of change 0131 adds the gateway's handling of the eviction signal to the `CH-ADAPTEREVENTS` consumer that 0145.S1 builds, under the owner's decision D33 of change 0131, 2026-11-30 (IC-7, **Eviction trigger (D33).**). The preStop hook signals the pod's coordinating replica on `CH-ADAPTEREVENTS` through the adapter, and that replica drives the eviction checkpoint of each slot's session on `CH-CHECKPOINT` under its held lease, within `evictionCheckpointCapSeconds` per slot. 0131.S7 depends on 0145.S1, which builds the gateway's `CH-ADAPTEREVENTS` consumer. How the signal reaches the coordinating replica of a session that the stream's holder does not coordinate is open decision D40 of change 0131. The step names the signal's message in the §28.5.2 card. CHGWPOD-I2 records the checkpoint it drives and CHPODGW-I2 the producer, which the same step closes.
