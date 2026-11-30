-- The stored hash of each audit_log row and the INSERT checks of the
-- lenny_audit_immutability trigger (change 0180, decisions 7, 9, 10, and
-- 12).
--
-- row_hash holds the row's own hash, the SHA-256 of the canonical tuple the
-- writer computes at INSERT. No role holds UPDATE on it: the lenny_erasure
-- grant of migration 0165 covers payload and payload_canonical_json only,
-- and the trigger below refuses any UPDATE that changes it. A successor's
-- prev_hash is its predecessor's row_hash, so a redaction, which rewrites
-- the payload and leaves row_hash, keeps the chain linked, and every
-- verifier compares a row's recomputed hash with row_hash.
--
-- The migration adds the column NOT NULL and refuses to run on an
-- audit_log that already holds rows, because SQL cannot recompute the hash
-- of a row written before it (the hash covers the RFC 8785 canonical form
-- the gateway computes). How such rows are filled is open decision O14 of
-- change 0180.
--
-- spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces), §16.4 (Logging)

DO $$
BEGIN
    -- audit_log is under FORCE ROW LEVEL SECURITY; the all-tenants sentinel
    -- of migration 0057 lets a migration role that is not a superuser read
    -- every tenant's rows, so a non-empty table raises the message below.
    PERFORM set_config('app.current_tenant', '__all__', true);
    PERFORM set_config('lenny.allow_all_sentinel', 'true', true);
    IF EXISTS (SELECT 1 FROM public.audit_log) THEN
        RAISE EXCEPTION
            'migration 0211: audit_log holds rows written before the row_hash column; this migration runs only on an empty audit_log';
    END IF;
END $$;

ALTER TABLE audit_log
    ADD COLUMN row_hash BYTEA NOT NULL,
    ADD CONSTRAINT audit_log_row_hash_length CHECK (octet_length(row_hash) = 32);

-- audit_integrity_settings holds the values the audit triggers read. Only
-- the migration role, which owns it, writes it: lenny-migrate up sets
-- max_created_at_skew_seconds from the deployment's
-- audit.maxCreatedAtSkewSeconds. No other role holds a privilege on it; the
-- trigger reads the bound through the SECURITY DEFINER function below, so
-- the application and erasure roles gain no grant (the erasure role's grant
-- set stays the one VerifyErasureRoleScope checks) and no role the trigger
-- guards can change the bound the trigger applies.
CREATE TABLE audit_integrity_settings (
    name  TEXT   PRIMARY KEY,
    value BIGINT NOT NULL,
    CONSTRAINT audit_integrity_settings_positive CHECK (value > 0),
    -- change 0180, decision 15: the bound on created_at lies between 1 and
    -- 86,400 seconds, so it never overflows the trigger's comparison or turns
    -- the check off.
    CONSTRAINT audit_integrity_settings_skew_range CHECK (
        name <> 'max_created_at_skew_seconds' OR value BETWEEN 1 AND 86400)
);
INSERT INTO audit_integrity_settings (name, value) VALUES ('max_created_at_skew_seconds', 300);
REVOKE ALL ON audit_integrity_settings FROM PUBLIC;

-- lenny_audit_max_created_at_skew_seconds returns the bound, or NULL when
-- the row is missing, which the trigger refuses. Every name is
-- schema-qualified and pg_temp is searched last, so a temporary table a
-- session creates cannot stand in for the settings table.
CREATE FUNCTION public.lenny_audit_max_created_at_skew_seconds() RETURNS BIGINT
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
    SELECT s.value FROM public.audit_integrity_settings s WHERE s.name = 'max_created_at_skew_seconds'
$$;

-- lenny_audit_sequence_name derives the name of a tenant's audit sequence as
-- seqname.AuditSequenceName does in Go (§10.2): audit_seq_ and the hex form
-- of the first 20 bytes of the SHA-256 of the tenant id.
CREATE FUNCTION public.lenny_audit_sequence_name(tenant TEXT) RETURNS TEXT
    LANGUAGE sql IMMUTABLE STRICT SET search_path = pg_catalog, public, pg_temp AS $$
    SELECT 'audit_seq_' || pg_catalog.encode(
        pg_catalog.substr(pg_catalog.sha256(pg_catalog.convert_to(tenant, 'UTF8')), 1, 20), 'hex')
$$;

-- The trigger reads the last value of the inserting tenant's sequence
-- (change 0180, decision 18), which needs SELECT or USAGE on it. lenny_app
-- holds USAGE through the default privileges of migration 0173; lenny_erasure,
-- which INSERTs gdpr.* rows and draws their sequence numbers, gains USAGE on
-- the sequences lenny_ddl creates and on the audit sequences that exist.
ALTER DEFAULT PRIVILEGES FOR ROLE lenny_ddl IN SCHEMA public
    GRANT USAGE ON SEQUENCES TO lenny_erasure;
DO $$
DECLARE
    seq TEXT;
BEGIN
    FOR seq IN
        SELECT c.relname FROM pg_catalog.pg_class c
        WHERE c.relkind = 'S' AND c.relnamespace = 'public'::regnamespace
          AND c.relname LIKE 'audit\_seq\_%'
    LOOP
        EXECUTE format('GRANT USAGE ON SEQUENCE public.%I TO lenny_erasure', seq);
    END LOOP;
END $$;

-- lenny_audit_immutability now also fires on INSERT. The INSERT checks run
-- before the erasure-mode bypass, because the erasure role sets
-- lenny.erasure_mode itself: under the tenant's audit advisory lock, the
-- trigger reads the tail and refuses a prev_hash other than the tail's
-- row_hash (the genesis sentinel for an empty chain), a sequence_number
-- not above the tail's, and a created_at more than the stated skew ahead of
-- the database's clock, or a sequence_number above the last value of the
-- tenant's audit sequence. The erasure-mode bypass clause of the UPDATE and
-- DELETE path is retained verbatim (the gateway startup check in
-- pkg/audit/integrity inspects pg_proc.prosrc for it); an UPDATE that
-- changes row_hash is refused in every mode.
--
-- The function runs with the writer's privileges, so every table and
-- function it names is schema-qualified and its search_path puts pg_temp
-- last: a temporary audit_log or audit_integrity_settings that a session
-- creates, or a function a role with CREATE on public adds, cannot stand in
-- for the ones the checks read. The INSERT checks also refuse a transaction
-- that is not READ COMMITTED, whose snapshot would hide rows committed while
-- it waited for the advisory lock, and a created_at that is not finite,
-- which the gateway cannot read back.
CREATE OR REPLACE FUNCTION public.lenny_audit_immutability() RETURNS trigger
    SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
    tail_seq  BIGINT;
    tail_hash BYTEA;
    skew      BIGINT;
    seq_rel   REGCLASS;
    seq_last  BIGINT;
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
            RAISE EXCEPTION
                'lenny_audit_immutability: INSERT rejected; the transaction is not READ COMMITTED'
                USING ERRCODE = 'integrity_constraint_violation';
        END IF;
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtext('audit:' || NEW.tenant_id));
        SELECT a.sequence_number, a.row_hash INTO tail_seq, tail_hash
            FROM public.audit_log a
            WHERE a.tenant_id = NEW.tenant_id
            ORDER BY a.sequence_number DESC
            LIMIT 1;
        IF NOT FOUND THEN
            IF NEW.prev_hash IS DISTINCT FROM '\x0000000000000000000000000000000000000000000000000000000000000000'::bytea THEN
                RAISE EXCEPTION
                    'lenny_audit_immutability: INSERT rejected; prev_hash of the first row is not the genesis sentinel'
                    USING ERRCODE = 'integrity_constraint_violation';
            END IF;
        ELSE
            IF NEW.prev_hash IS DISTINCT FROM tail_hash THEN
                RAISE EXCEPTION
                    'lenny_audit_immutability: INSERT rejected; prev_hash does not link to the row_hash of tail row %', tail_seq
                    USING ERRCODE = 'integrity_constraint_violation';
            END IF;
            IF NEW.sequence_number <= tail_seq THEN
                RAISE EXCEPTION
                    'lenny_audit_immutability: INSERT rejected; sequence_number % is not above tail row %', NEW.sequence_number, tail_seq
                    USING ERRCODE = 'integrity_constraint_violation';
            END IF;
        END IF;
        skew := public.lenny_audit_max_created_at_skew_seconds();
        IF skew IS NULL THEN
            RAISE EXCEPTION
                'lenny_audit_immutability: INSERT rejected; audit_integrity_settings holds no max_created_at_skew_seconds'
                USING ERRCODE = 'integrity_constraint_violation';
        END IF;
        IF NOT pg_catalog.isfinite(NEW.created_at) THEN
            RAISE EXCEPTION
                'lenny_audit_immutability: INSERT rejected; created_at % is not finite', NEW.created_at
                USING ERRCODE = 'integrity_constraint_violation';
        END IF;
        IF NEW.created_at > pg_catalog.clock_timestamp() + pg_catalog.make_interval(secs => skew) THEN
            RAISE EXCEPTION
                'lenny_audit_immutability: INSERT rejected; created_at % is more than % seconds ahead of the database clock', NEW.created_at, skew
                USING ERRCODE = 'integrity_constraint_violation';
        END IF;
        -- change 0180, decision 18: no row lies ahead of the tenant's
        -- sequence, so every later nextval stays above the tail.
        seq_rel := pg_catalog.to_regclass('public.' || public.lenny_audit_sequence_name(NEW.tenant_id));
        IF seq_rel IS NULL THEN
            RAISE EXCEPTION
                'lenny_audit_immutability: INSERT rejected; the audit sequence of tenant % does not exist', NEW.tenant_id
                USING ERRCODE = 'integrity_constraint_violation';
        END IF;
        seq_last := pg_catalog.pg_sequence_last_value(seq_rel);
        IF seq_last IS NULL THEN
            RAISE EXCEPTION
                'lenny_audit_immutability: INSERT rejected; the audit sequence of tenant % has handed out no value', NEW.tenant_id
                USING ERRCODE = 'integrity_constraint_violation';
        END IF;
        IF NEW.sequence_number > seq_last THEN
            RAISE EXCEPTION
                'lenny_audit_immutability: INSERT rejected; sequence_number % is above the last value % of the tenant''s audit sequence', NEW.sequence_number, seq_last
                USING ERRCODE = 'integrity_constraint_violation';
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.row_hash IS DISTINCT FROM OLD.row_hash THEN
        RAISE EXCEPTION
            'lenny_audit_immutability: audit_log is append-only; UPDATE of row_hash rejected'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF pg_catalog.current_setting('lenny.erasure_mode', true) = 'true' THEN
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
    -- TG_OP = 'UPDATE'. Permit the §11.7 state-machine write
    -- only: the hash-input columns and the audited payload must be
    -- unchanged. ocsf_translation_state, eventbus_publish_state, and
    -- retry_count are the non-hash bookkeeping columns the translator
    -- and the retranscribe worker advance.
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

DROP TRIGGER lenny_audit_immutability ON public.audit_log;
CREATE TRIGGER lenny_audit_immutability
    BEFORE INSERT OR UPDATE OR DELETE ON public.audit_log
    FOR EACH ROW EXECUTE FUNCTION public.lenny_audit_immutability();
