---
id: ERASE-I32
status: open
kind: spec-defect
severity: low
requirements: []
---

# §12.8 and §15.1 describe a salt rotation re-hash that cannot run

## Specification

- §12.8 **Rotation:** "On rotation: (1) generate and store the new salt; (2) run a one-time re-hash migration job that re-pseudonymizes all billing events from the old-salt hash to the new-salt hash; (3) delete the old salt only after migration completes and is verified."
- §15.1, `POST /v1/admin/tenants/{id}/rotate-erasure-salt`: "On rotation, the old salt is retained during a one-time re-hash migration job that re-pseudonymizes historical billing records under the new salt; the old salt is deleted only after migration completes."

## Evidence

- Found by the second review of the erasure redesign for budget data (EW-20), and checked against the tree on 2026-11-30.
- `pkg/storage/erasurejob/billing.go`, `RotateErasureSalt`: overwrites the tenant's salt under the `erasure_salt_migration:{tenant_id}` advisory lock and runs no migration. Its doc comment states that previously pseudonymized rows "remain keyed under the destroyed old salt and become effectively anonymous".
- `pseudonymizeLocked` in the same file nulls the salt at the end of each erasure, so the salt is absent between erasures, and the pseudonymized rows no longer carry the original user ID that a re-hash would start from.

## Gap

The specification and the API reference describe a migration that the code does not run and that cannot run: a hash cannot be recomputed under a new salt without its input, and the old salt no longer exists.

## Suggested resolution

Rewrite **Rotation** in §12.8 and the §15.1 row to state what the endpoint does, which is to replace any pending salt with a fresh one, or retire the endpoint if the owner adopts the per-erasure value of the erasure redesign's BE-2.
