-- §7.1 the client-chosen upload token: the upload phase marker and the
-- refusal of a digest in use (change 0182, step 0182.S1).
--
-- sessions.upload_phase records whether a session has an upload phase open
-- to a client. 'secret' marks a session whose creation recorded the digest
-- of an upload token the client generated (POST /v1/sessions, the
-- environment create, derive, replay, and the edge MCP lenny/create_session
-- tool); 'none' marks every other session, such as a create-and-start
-- session or a delegated child. The default 'none' opens no upload phase
-- for an insert that writes no marker, and it is the value of every row
-- written before this migration, so an HMAC token issued before the upgrade
-- is refused from then on.
--
-- The partial unique index refuses a second session of one user that
-- records the same digest while either session is in created or
-- finalizing, which the gateway answers with 400 VALIDATION_ERROR, reason
-- digest_in_use. Rows with no digest are outside the predicate and never
-- collide. The index is per user, because every upload and finalize also
-- needs the owner's bearer and the ownership check.
--
-- spec: §7.1 (uploadToken format and security properties), §12.3 (Upload
-- token columns).
ALTER TABLE sessions
    ADD COLUMN upload_phase TEXT NOT NULL DEFAULT 'none';

ALTER TABLE sessions
    ADD CONSTRAINT sessions_upload_phase_check CHECK (upload_phase IN ('secret', 'none'));

CREATE UNIQUE INDEX IF NOT EXISTS idx_sessions_upload_token_digest_live
    ON sessions (tenant_id, user_id, upload_token_digest)
    WHERE upload_token_digest <> '' AND state IN ('created', 'finalizing');
