---
id: CHPODGW-I3
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0145.S1
---

# The gateway does not consume the AdapterEvents stream

## Specification

§28.5.2 (Pod-to-gateway): "The §28.3 channel register places one channel on this boundary, `CH-ADAPTEREVENTS`, and it is carried on the same `LNK-POD-GRPC` connection the gateway dials for the §28.5.1 channels".

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "gRPC control stream `Adapter/AdapterEvents` (client)", status `UNWIRED`, anchor `#2852-pod-to-gateway`, deferral `R12`.
- Surface recorded on the row: "handler `pkg/adapter/adapterevents.go:108`; one comment in `pkg/gateway`".
- No production code under `pkg/` or `cmd/` calls the stream (triage, 2026-11-17).

## Gap

Events the adapter emits on `CH-ADAPTEREVENTS` reach no gateway consumer.

## Suggested resolution

Step 0145.S1 of change 0145 builds the gateway's `CH-ADAPTEREVENTS` consumer, under the owner's decision D44 of 2026-11-30 ("SI-4", **The `CH-ADAPTEREVENTS` consumer (D44).**). With the consumer it lands one stream per pod with the `FailedPrecondition` refusal and a holder arbitrated against `REG-COORDLEASE`, the hold state entered only when the stream ends without an orderly close, the consumption of `AdapterTerminating`, the dead-slot event, and the delivery guarantee of §28.5.2. 0139.S1 adds its `runtime_handshake` event to this consumer, and 0131.S7 adds the preStop eviction signal.
