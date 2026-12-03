---
id: AUDIT-I35
status: open
kind: test-gap
severity: low
requirements: []
---

# The `auditchain` property `AnchoredByReceipt` reads only the final tables

## Specification

[§11.7](../../spec/11_policy-and-controls.md#117-audit-logging) (Audit Logging), **Superuser bypass mitigation**, and the receipts of [§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) step 14 (**`RedactionReceipt` schema**): a receipt binds the stored hash of the row it redacts, so a change to the rows its anchor pins is detectable.

## Evidence

- `tests/formal/auditchain/AuditChain.tla`, property `AnchoredByReceipt` (P2 for the `dba` adversary), and the README's results for `rewind_dba`, run on 2026-12-03 for change 0195 O25 (c): the property met four cases its definition did not foresee (D1 to D4). D1 to D3 are limits L5 and L1, and the property's `Anchors` was tightened for them; the configurations without a rewind reach the same distinct states with the changed property and hold.
- D4 remains: before the restore point a superuser deletes the newest row (limit L2), the catch-up's `platform.rewind_detected` links over the gap, and the superuser marks that row dead-lettered for the erasure job to redact. The property reads the tables at the end of the behavior, while it is meant to cover tampering after the anchor row was written.
- `rewind_dba` therefore checks the receipt properties only (231,114,327 distinct states, 34 min 26 s, holds).

## Gap

The model cannot state, for a superuser beside a rewind, that tampering after an anchor row was written is detected, so that part of P2 is unchecked for the restore of change 0195.

## Suggested resolution

Add a ghost variable that records, for each anchor, the effects present when its row was written, define `AnchoredByReceipt` over the effects after that point, and rerun `dba` and `rewind_dba` with it under the workstation rules.
