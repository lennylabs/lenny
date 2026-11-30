---
id: TIMEOUT-I1
status: closed
kind: spec-defect
severity: low
requirements: []
change: 0175.S2
closed: fixed
closed-by: 0175.S2
---

# perChildMaxAge and SLR-21 disagree on a child in awaiting_client_action under a suspended ancestor

## Specification

Change 0146 (session lifecycle), revision 24, which the specification takes on in step 0146.S1:

- SLR-21: "A descendant in `awaiting_client_action` does not expire while an ancestor is suspended."
- "A child's age" in SL-10, moved from decision 13 of change 0166 by decision 1 of change 0175: `perChildMaxAge` is a deadline "counted in every non-terminal state of the child", and the term in 0146 says no pause stops it.

## Evidence

- `tests/formal/sessionlifecycle/`, configuration `chain2_childage.cfg`: `ACANoExpiryWhileAncestorPaused` fails when the age rule applies to a child in `awaiting_client_action` under a suspended root (counterexample R5 in `changes/0175-session-lifecycle-model/change.md`).
- Found on 2026-11-27 when step 0175.S1 moved the age rule from 0166 into 0146.

## Gap

The two rules give different outcomes for the same child: the age expires it, and SLR-21 says it does not expire. A build of 0146.S1 and 0166.S2 would implement one of them and contradict the other.

## Suggested resolution

Settled on 2026-11-28 by decision 5 of change 0175 (the owner's answer "(b)" to LS-1, widened by "1-3: ok", open decision O4): `perChildMaxAge` and `maxAwaitingClientActionSeconds` stop while the session has a nearest paused ancestor or is itself suspended, which amends decision 13 of 0166 and rewrites SLR-21. Step 0175.S2 records it in 0146 revision 25 (L50) and 0166 revision 20, and the issue closes when that step lands; the mechanism the build owes is TIMEOUT-I2.
