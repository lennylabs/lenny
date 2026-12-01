---
id: CHREPLICA-I2
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-29.3.5
---

# A forward listener that does not hold `REG-COORDLEASE` answers a route's precondition refusal rather than rule 6's `TARGET_NOT_READY`

## Specification

§29.3 Interactive message send, **Forwarding.**, rule 5: "A replica that receives a forwarded request for a session whose `REG-COORDLEASE` it does not hold performs no effect and applies the not-delivered outcome of rule 6 itself"; §15.1 state-mutating endpoint preconditions.

## Evidence

- `handleInterrupt` (`pkg/gateway/core/session/sessionserver/interrupt.go`) runs `session.Validate` before `forwardToHolder`, and other routes order their precondition check the same way, so a forwarded interrupt whose re-read row is `suspended` answers `409 INVALID_STATE_TRANSITION` at a non-holder.
- `TestForwardedRequestWhoseRowLeftTheForwardStatesIsRefusedAtANonHolder_spec_29_3` pins the current answer.
- BUILD-GAPS F-29.3.5 records the defect, found during the F-29.3.4 direct fix on 2026-10-31.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

Rule 5 names the not-delivered outcome for every request at a non-holder, while the code answers the route's own refusal. Both are `409` with `currentState`, and `TARGET_NOT_READY` is retryable where `INVALID_STATE_TRANSITION` is not, so a client classifies the two differently.

## Suggested resolution

Awaits the CHREPLICA area's M3 triage under v1 decision 9. The owner decides whether rule 5 precedes a route's precondition check at a forward listener. If it does, a direct fix applies rule 5 first on a forwarded request; otherwise §29.3 states the order.
