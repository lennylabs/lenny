-- §11.5 idempotency records are scoped by the record scope of the request:
-- the tenant, the subject, the principal source and rotation chain, the
-- method, the route and its path parameters, the effective audience, and
-- the key (change 0178, decision 8). The table keys a row by
-- (tenant_id, subject, scope_digest), where scope_digest is the SHA-256
-- digest of every part of the scope but the tenant and the subject, which
-- keeps the key bounded. The bound session of migration 0206 gives way to
-- the rotation chain, so session_id is dropped. idempotency_key stays as
-- data.
--
-- The rows are a 24-hour response cache and no deployment exists, so the
-- migration discards them (TRUNCATE, which the row-level security policy
-- and the per-row tenant guard do not filter) rather than keeping rows
-- whose scope was never recorded. scope_digest carries an empty default so
-- the column addition satisfies the expand-contract rule (no NOT NULL
-- column without a DEFAULT); the stores always write the digest.
--
-- The lenny_tenant_guard trigger, the row-level security policy, and the
-- (tenant_id, stored_at) index of migration 0082 are unchanged.
--
-- spec: §11.5.

-- The whole up-file runs in one transaction (pkg/schemamigrate), so the
-- TRUNCATE below holds the table's ACCESS EXCLUSIVE lock until the
-- migration commits, and no replica writes a row between it and the drop.
TRUNCATE idempotency_keys;

-- §10.5 preflight gate: refuse the contract when any row remains, because
-- a row keyed by session_id has no scope digest to move to. The TRUNCATE
-- above leaves none, so the gate reads the relation's size, which needs no
-- tenant context under the table's row-level security.
--
-- gate-index: none (the gate reads pg_relation_size, not the rows)
DO $$
BEGIN
    IF pg_relation_size('idempotency_keys') > 0 THEN
        RAISE EXCEPTION 'Phase 3 gate failed: idempotency_keys still holds rows after TRUNCATE';
    END IF;
END $$;

ALTER TABLE idempotency_keys DROP CONSTRAINT idempotency_keys_pkey;
ALTER TABLE idempotency_keys DROP COLUMN IF EXISTS session_id;
ALTER TABLE idempotency_keys
    ADD COLUMN scope_digest BYTEA NOT NULL DEFAULT '\x'::bytea;
ALTER TABLE idempotency_keys
    ADD CONSTRAINT idempotency_keys_pkey
    PRIMARY KEY (tenant_id, subject, scope_digest);
