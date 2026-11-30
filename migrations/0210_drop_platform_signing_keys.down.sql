-- Reverse 0210: recreate platform_signing_keys empty, as migrations 0205
-- and 0207 left it, with the forced column and the grant to lenny_app. The
-- keys the table held are not restored.
--
-- platform-global
CREATE TABLE IF NOT EXISTS platform_signing_keys (
    purpose        TEXT        NOT NULL,
    key_id         TEXT        NOT NULL,
    algorithm      TEXT        NOT NULL,
    wrapped_secret BYTEA       NOT NULL,
    public_key     BYTEA,
    kek_alias      TEXT        NOT NULL,
    rotation_slot  BIGINT      NOT NULL CHECK (rotation_slot >= 1),
    active_from    TIMESTAMPTZ NOT NULL,
    retire_after   TIMESTAMPTZ,
    delete_after   TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    forced         BOOLEAN     NOT NULL DEFAULT false,
    PRIMARY KEY (purpose, key_id),
    CONSTRAINT platform_signing_keys_slot_unique UNIQUE (purpose, rotation_slot)
);

GRANT SELECT, INSERT, UPDATE, DELETE ON platform_signing_keys TO lenny_app;
