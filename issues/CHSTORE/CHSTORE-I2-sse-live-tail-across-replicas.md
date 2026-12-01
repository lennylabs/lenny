---
id: CHSTORE-I2
status: open
kind: build-gap
severity: medium
requirements: []
---

# The event stream has no live tail across replicas

## Specification

§28.5.7 (Gateway-to-store), `CH-EVENTRELAY` **Messages.**: "A reader consumes the stream with `XRANGE` for history and `XREAD BLOCK` for live delivery".

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "SSE live tail across replicas", status `UNWIRED`, anchor `#2857-gateway-to-store`, deferral `R19`.
- Surface recorded on the row: "`pkg/gateway/session/sessionevents/redisrelay.go:157` has no caller".
- `RedisRelay.LiveFromCursor` in `pkg/gateway/streamproxy/sessionevents/redisrelay.go` (formerly `pkg/gateway/session/sessionevents/redisrelay.go`) has no caller (triage, 2026-11-17).

## Gap

A client attached to a replica that does not hold the session receives the stream's history and no live events.

## Suggested resolution

The claim register deferred this row to a step of `gateway-runtime-comms-remediation.md`, which the v1 program retires; the owner approved on 2026-11-30 the carry-over of the plan's remaining items into v1 changes. Open decision O14 of `changes/0138-rest-only-client-api/decisions.md` decides the step that wires the live tail. It recommends 0138.S1, and the carry-over approved on 2026-11-30 placed the issue in 0135.S4 of `changes/0135-message-delivery/steps.md`, which O14 now records as its option (b). The issue becomes planned when the owner settles O14.
