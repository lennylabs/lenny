---
id: SUSP-I3
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0146.S1
---

# A transport error on the interrupt signal is recorded as an acknowledged interrupt

## Specification

[§7.2](../../spec/07_session-lifecycle.md#72-interactive-session-model) (Interactive Session Model): `running → suspended (interrupt_request + interrupt_acknowledged)` and `running → suspended (interrupt_request timeout — deadlineMs elapsed without interrupt_acknowledged; adapter forces suspended, RPC returns INTERRUPT_TIMEOUT)`.

## Evidence

- `pkg/gateway/core/session/sessionserver/interrupt.go`: `signalAdapterInterrupt` returns `InterruptStatusUnspecified` and `timedOut` false when the `Interrupt` RPC fails, and the handler then stamps `SuspendedReasonInterruptAcknowledged` through `suspendReason`, checked on 2026-11-30.
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §4.3 (Interrupt, terminate, and delete). Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D9).
- 0146 "SL-3" releases the pod at once when the runtime does not acknowledge a suspension; a failed signal is not an acknowledgement.

## Gap

The session's condition history records an acknowledgement that never happened, and the pod is held as if the runtime had stopped.

## Suggested resolution

0146.S1, which rewrites the suspension under "SL-3", treats an RPC or transport error on the signal as no acknowledgement, takes the unacknowledged path, records a reason other than `interrupt_acknowledged`, and adds a unit case with a failing adapter client.
