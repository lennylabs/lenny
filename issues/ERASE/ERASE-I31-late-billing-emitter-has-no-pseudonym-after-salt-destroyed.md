---
id: ERASE-I31
status: open
kind: spec-defect
severity: medium
requirements: []
---

# A billing emitter that closes a window after the erasure job has pseudonymized cannot write the pseudonym

## Specification

- Change 0121, "Erasure and teardown.": "An emitter that writes a window for a user whose erasure has started writes the §12.8 pseudonym in place of `user_id`, which covers a window that closes after the billing write-ahead buffer step."
- §12.8 **Access control:** "Only the erasure job reads the salt, and only during pseudonymization. The KMS decrypt permission required to unwrap the salt is scoped to the erasure job's service account — gateway replicas and runtime pods cannot decrypt it."

## Evidence

- Found by the second review of the erasure redesign for budget data (EW-20), and checked against the tree on 2026-11-30.
- `pkg/storage/erasurejob/billing.go`, `pseudonymizeLocked`: after it pseudonymizes the user's billing events, it sets `t.ErasureSalt = nil` and the tenant store deletes the wrapped salt, so no salt exists once the job's billing step returns.
- Before that point, §12.8 **Access control** forbids any process but the erasure job to read the salt, and the emitters run in the gateway and the controllers.

## Gap

An emitter that closes a window for the erased user after the billing step has no salt from which to compute the pseudonym, and before that step the specification does not let it read the salt. The window is written either with the raw user ID or not at all, and 0121 states neither outcome.

## Suggested resolution

The owner decides. Options:

- (a) Emit `session.pod_usage` with `user_id` empty for a user whose erasure has started, as change 0176 decisions 6 and 7 do for `session.completed` and `token_usage.checkpoint`, with consumers joining on `session_id`.
- (b) If the owner adopts the per-erasure value of the erasure redesign's BE-2, the emitter reads that value from the erasure tombstone while the tombstone is live.

Recommendation: (a), which needs no access to any secret and matches 0176.
