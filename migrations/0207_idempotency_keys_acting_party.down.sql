-- Reverse migration 0207: restore the (tenant_id, subject, session_id,
-- idempotency_key) primary key of migration 0206. Rows of different
-- acting parties may share the rest of the key, so the cache is discarded
-- before the narrower key is restored.

TRUNCATE idempotency_keys;

ALTER TABLE idempotency_keys DROP CONSTRAINT idempotency_keys_pkey;
ALTER TABLE idempotency_keys
    ADD CONSTRAINT idempotency_keys_pkey
    PRIMARY KEY (tenant_id, subject, session_id, idempotency_key);

ALTER TABLE idempotency_keys
    DROP COLUMN act_session_id,
    DROP COLUMN act_sub;
