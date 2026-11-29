---
id: ERASE-I16
status: closed
kind: test-gap
severity: medium
requirements: []
closed: fixed
closed-by: fix/erasure-test-idempotency-scope-digest
---

# The erasure integration test seeds an idempotency record with the column migration 0209 dropped

## Specification

§12.8 **Compliance Interfaces**: user erasure deletes the user's records in every wired store, which `TestErasureDeletesTheUsersRowsInEveryWiredStore_spec_12_8` in `tests/integration/erasure_job_test.go` verifies.

## Evidence

- Migration `0209_idempotency_keys_scope_digest` (change 0178, merged in a20cf2e73) drops `idempotency_keys.session_id` and keys a row by `(tenant_id, subject, scope_digest)`.
- The test's seed for the `idempotency_keys` store still inserted `session_id`, and failed with `ERROR: column "session_id" of relation "idempotency_keys" does not exist (SQLSTATE 42703)` in gate-main workflow runs 46230251204 (a20cf2e73) and 46234451669 (d52191346).
- The 0178 branch merged on the v1 merge policy, which leaves the integration tier to the gate on `main`, so the failure first showed there.

## Gap

The gate on `main` was red, and the test verified nothing about the erasure of idempotency records until the seed was fixed.

## Resolution

The seed inserts `scope_digest` (`sha256('seed-scope')`), a scope other than the session create the test performs, so the row's key does not collide with the stored create record.
