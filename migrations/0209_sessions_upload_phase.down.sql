-- Reverse 0209: drop the §7.1 upload phase marker and the index of live
-- upload token digests.
DROP INDEX IF EXISTS idx_sessions_upload_token_digest_live;
ALTER TABLE sessions DROP CONSTRAINT IF EXISTS sessions_upload_phase_check;
ALTER TABLE sessions DROP COLUMN IF EXISTS upload_phase;
