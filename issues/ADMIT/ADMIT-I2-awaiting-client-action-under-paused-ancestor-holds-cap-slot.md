---
id: ADMIT-I2
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0175.S2
---

# A session in awaiting_client_action under a paused ancestor holds a cap slot for the whole pause

## Specification

Change 0146 (session lifecycle), revision 24: step 5 of SL-4 "Steps", "A descendant in `awaiting_client_action` keeps waiting, and its `maxAwaitingClientActionSeconds` clock stops while an ancestor is suspended (SLR-21)", and SL-10 **Caps**, under which the caps count `awaiting_client_action`.

## Evidence

- The first review of the decision LS-1 of change 0175 and the security review of the redesign of 2026-11-28 (finding M3) found that such a session counts against the tenant's concurrency caps and its parent's parallelism with no running clock for as long as the pause lasts, up to `maxSuspendedSessionSeconds`. A runtime that crash-loops its children into `awaiting_client_action` and then sends `external_limit` on itself pins those slots.
- Recorded by step 0175.S2 on 2026-11-28.

## Gap

Under revision 24 a paused tree could hold cap slots in `awaiting_client_action` with no clock bounding them except `maxSuspendedSessionSeconds`.

## Suggested resolution

Settled on 2026-11-28 by decision 15 of change 0175 (the owner's "4 and 7: go with your recommendation"): every non-terminal descendant of a paused session is `blocked` and records its return state, so a session in `awaiting_client_action` under a paused ancestor becomes `blocked` with no pod, which the caps do not count, and returns to `awaiting_client_action` through resume admission when the pause lifts. Step 0175.S2 records it in 0146 revision 25 (L60), and the issue closes when that step lands; 0146.S1 builds it.
