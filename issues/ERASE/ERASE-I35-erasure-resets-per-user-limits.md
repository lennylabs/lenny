---
id: ERASE-I35
status: open
kind: question
severity: low
requirements: []
---

# User erasure resets a person's per-user budget limits

## Specification

§12.8 erasure scope, as change 0170 decisions 88, 90, and 93 restate it for step 0170.S1: user erasure deletes the open-period consumption of the user's `per: user` partitions, removes the user from the `principals` of tenant and platform budgets, and deletes a budget whose `principals` the removal empties.

## Evidence

- Found by the review of the erasure redesign for budget data (EW-20) on 2026-11-30; the redesign raises it as BE-12.
- Change 0143, "Named service account.": a named service account whose subject has "a completed erasure job" is refused, so an erased service account cannot return. No rule covers a person.

## Gap

A person whose data is erased and who later returns under the same identity starts each per-user limit with no consumption in the open period. When the person was the only entry of a budget's `principals`, that budget is deleted, so the returning person is no longer capped by it. Neither §12.8 nor 0170 states this effect.

## Suggested resolution

The owner decides under BE-12. Options:

- (a) Accept it, and state it in §12.8 and the budget documentation. An erasure is an audited administrator action.
- (b) Keep the open period's consumption of each partition under the erasure value, and count it against the person's next partition in that period.

Recommendation: (a). Option (b) links the returning person to the erasure value.
