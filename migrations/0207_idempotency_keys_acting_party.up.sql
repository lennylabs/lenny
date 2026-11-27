-- §11.5 idempotency records are also scoped by the acting party: the sub
-- and the session_id of the act claim of the principal's bearer (change
-- 0178, decision 5). The primary key becomes
-- (tenant_id, subject, session_id, act_sub, act_session_id,
-- idempotency_key).
--
-- The rows are a 24-hour response cache and no deployment exists, so the
-- migration discards them (TRUNCATE, which the row-level security policy
-- and the per-row tenant guard do not filter) rather than keeping rows
-- whose acting party was never recorded. act_sub and act_session_id hold
-- the empty string for a bearer with no act claim, because a primary-key
-- column cannot be NULL, and the default satisfies the expand-contract
-- rule (no NOT NULL column without a DEFAULT).
--
-- The lenny_tenant_guard trigger, the row-level security policy, and the
-- (tenant_id, stored_at) index of migration 0082 are unchanged.

TRUNCATE idempotency_keys;

ALTER TABLE idempotency_keys
    ADD COLUMN act_sub        TEXT NOT NULL DEFAULT '',
    ADD COLUMN act_session_id TEXT NOT NULL DEFAULT '';

ALTER TABLE idempotency_keys DROP CONSTRAINT idempotency_keys_pkey;
ALTER TABLE idempotency_keys
    ADD CONSTRAINT idempotency_keys_pkey
    PRIMARY KEY (tenant_id, subject, session_id, act_sub, act_session_id, idempotency_key);
