-- Reverse migration 0211: restore the lenny_audit_immutability trigger of
-- migration 0041 (BEFORE UPDATE OR DELETE, no INSERT checks), and drop the
-- audit_integrity_settings table and the row_hash column.

DROP TRIGGER lenny_audit_immutability ON audit_log;

CREATE OR REPLACE FUNCTION lenny_audit_immutability() RETURNS trigger AS $$
BEGIN
    IF current_setting('lenny.erasure_mode', true) = 'true' THEN
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION
            'lenny_audit_immutability: audit_log is append-only; DELETE rejected'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id
        OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id
        OR NEW.sequence_number IS DISTINCT FROM OLD.sequence_number
        OR NEW.prev_hash IS DISTINCT FROM OLD.prev_hash
        OR NEW.event_type IS DISTINCT FROM OLD.event_type
        OR NEW.event_schema_version IS DISTINCT FROM OLD.event_schema_version
        OR NEW.payload IS DISTINCT FROM OLD.payload
        OR NEW.payload_canonical_json IS DISTINCT FROM OLD.payload_canonical_json
        OR NEW.created_at IS DISTINCT FROM OLD.created_at
    THEN
        RAISE EXCEPTION
            'lenny_audit_immutability: audit_log is append-only; UPDATE may touch only ocsf_translation_state, eventbus_publish_state, retry_count'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER lenny_audit_immutability
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION lenny_audit_immutability();

DROP FUNCTION IF EXISTS lenny_audit_max_created_at_skew_seconds();
DROP FUNCTION IF EXISTS lenny_audit_sequence_name(TEXT);
ALTER DEFAULT PRIVILEGES FOR ROLE lenny_ddl IN SCHEMA public
    REVOKE USAGE ON SEQUENCES FROM lenny_erasure;
DO $$
DECLARE
    seq TEXT;
BEGIN
    FOR seq IN
        SELECT c.relname FROM pg_catalog.pg_class c
        WHERE c.relkind = 'S' AND c.relnamespace = 'public'::regnamespace
          AND c.relname LIKE 'audit\_seq\_%'
    LOOP
        EXECUTE format('REVOKE USAGE ON SEQUENCE public.%I FROM lenny_erasure', seq);
    END LOOP;
END $$;
DROP TABLE IF EXISTS audit_integrity_settings;

ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_row_hash_length;
ALTER TABLE audit_log DROP COLUMN IF EXISTS row_hash;
