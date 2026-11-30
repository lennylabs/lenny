---
id: ERASE-I29
status: planned
kind: spec-defect
severity: low
requirements: []
change: 0166.S2
---

# Step 16 of `DeleteByUser` names the tree budget key that 0166.S2 retires, and no planned step restates it

## Specification

§12.8 `DeleteByUser`, step 16: "For each `root_session_id`, delete tree-wide keys (`{root_session_id}:dlg:tokens`, `{root_session_id}:dlg:tree_size`, `{root_session_id}:dlg:tree_memory`) ...". §12.4 key table: the row of `{root_session_id}:dlg:tokens`, `{root_session_id}:dlg:tree_size`, `{root_session_id}:dlg:tree_memory`, and the per-parent keys.

## Evidence

- Found while recording decision 90 of change 0170 on 2026-11-29.
- `changes/0166-delegation-primitives/steps.md`, 0166.S2: "It removes the tree budget of §8.3 and `maxTokenBudget`, and with them the TTL of the tree's keys". The token budget of the tree is the key `{root_session_id}:dlg:tokens`; the tree size, tree memory, and per-parent keys stay.
- 0166's records name no §12.8 or §12.4 statement for that removal, and 0170.S1, which restates step 16 under decision 90, lands before 0166.S2, which depends on it, so the key still exists when 0170.S1 writes step 16.

## Gap

After 0166.S2 lands, step 16 of `DeleteByUser` and the §12.4 key table still name `{root_session_id}:dlg:tokens`, a key nothing writes. Deleting an absent key does nothing, so erasure is unaffected, but the specification describes a key that the build no longer has.

## Suggested resolution

The owner decides. Options:

- (a) A records step of 0166 names, for 0166.S2, the removal of `{root_session_id}:dlg:tokens` from step 16 of `DeleteByUser`, from the §12.4 key table, and from the §8.3 key list, beside the other statements of the tree budget that 0166.S2 removes. Recommended.
- (b) 0170.S1 writes step 16 so that it names the tree budget key only while the tree budget exists, and 0166.S2 removes that clause.
- (c) Leave the key name in place until a later cleanup of §12.

The owner answered in chat on 2026-11-30 (EW-22): "EW-22: (a)". Decision 60 of change 0166 records it, and step 0166.S2 removes `{root_session_id}:dlg:tokens` from step 16 of `DeleteByUser`, from the §12.4 key table, and from the §8.3 key list, with the rest of the tree budget.
