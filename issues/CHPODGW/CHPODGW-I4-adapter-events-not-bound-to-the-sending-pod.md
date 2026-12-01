---
id: CHPODGW-I4
status: open
kind: spec-defect
severity: medium
requirements: []
---

# An event on `CH-ADAPTEREVENTS` is not bound to the pod that sends it

## Specification

§28.3 (Registers) lists `CH-ADAPTEREVENTS` on `LNK-POD-GRPC`, "Adapter-to-gateway operational events". [`0145-session-isolation`](../../changes/0145-session-isolation/change.md) SIR-45 states that "the holder consumes every event of the pod whether or not a session is bound", and SIR-47 that "The gateway consumes `AdapterTerminating` and moves each named session to the state §10.1.4 names". Neither states that a session an event names must be assigned to the pod whose stream carries it.

## Evidence

- 0145 "SI-4", **The `CH-ADAPTEREVENTS` consumer (D44).**: the holder consumes each event "for its own sessions and for sessions that other replicas coordinate, through the shared records each event changes", and 0145.S1 builds the consumer (CHPODGW-I3).
- [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) TI-4 binds the forwarded calls on `LNK-GWCONTROL` to the calling pod and leaves `CH-ADAPTEREVENTS` out of its scope.
- Found by the adversarial general review of 0189 on 2026-11-30 (finding M3).

## Gap

A compromised adapter can send `AdapterTerminating`, or a dead-slot report, that names a session on another pod, including a session of another tenant, and the consumer would move that session to `resume_pending` or `awaiting_client_action`, or record a dead slot on the wrong pod.

## Suggested resolution

State in §28.5.2 and in 0145's consumer rules that the gateway applies an event only to a session assigned to the pod it dialled for that stream, whose identity 0189 TI-2 verifies at the dial, and drops any other event with a log and a counter. 0145.S1, which builds the consumer, is the natural step; the owner places it, under the program's "Members that disagree" if 0145's text is read as stating otherwise.
