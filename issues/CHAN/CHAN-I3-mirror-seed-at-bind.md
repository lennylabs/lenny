---
id: CHAN-I3
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0188.S4
---

# The coordination mirror is not refreshed at bind

## Specification

§28.3 (Registers), register-entry register, `REG-COORDMIRROR`: the writer set is the gateway sweeper, and the row is "A single-valued row per tenant and session, and a projection rather than an exclusion primitive".

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Mirror seed at bind", status `ABSENT`, anchor `#register-entry-register`, deferral `R13`.
- Surface recorded on the row: "no `coordlease` reference in `pkg/gateway/sessionserver/`".
- Revert `54292da1b` (2026-07-27) removed the specification statement that the session server seeds the mirror at bind.

## Gap

The mirror is refreshed only by the sweeper, so a barrier sent within one sweeper interval of a resume commit carries a stale generation (F-10.1.35).

## Suggested resolution

Step 0188.S4 of [0188](../../changes/0188-coordination-generation-and-fences/change.md) closes it with F-10.1.35 (GC-6, open decision O4): under the recommended option, the barrier's target lister reads each session's generation and pod assignment from the session row for each mirror row it lists, and the Sweeper stays the mirror's only writer. Under option (b) the session server writes the mirror at bind and at the resume commit, and §28.3 gains that writer. The claim-register row deferred the work to step R13 of `gateway-runtime-comms-remediation.md`, which no longer carries it.
