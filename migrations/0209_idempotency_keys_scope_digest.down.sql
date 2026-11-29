-- Reverse migration 0209: restore the (tenant_id, subject, session_id,
-- idempotency_key) primary key of migration 0206. Rows of different scopes
-- may share the narrower key, so the cache is discarded before the key is
-- restored.

TRUNCATE idempotency_keys;

ALTER TABLE idempotency_keys DROP CONSTRAINT idempotency_keys_pkey;
ALTER TABLE idempotency_keys DROP COLUMN IF EXISTS scope_digest;
ALTER TABLE idempotency_keys DROP COLUMN IF EXISTS stored_by_jti;
ALTER TABLE idempotency_keys DROP COLUMN IF EXISTS stored_by_client;
ALTER TABLE idempotency_keys
    ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE idempotency_keys
    ADD CONSTRAINT idempotency_keys_pkey
    PRIMARY KEY (tenant_id, subject, session_id, idempotency_key);
