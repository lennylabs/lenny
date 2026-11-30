---
id: UPLOAD-I24
status: closed
kind: spec-defect
severity: low
requirements: []
change: 0182.S2
closed: fixed
closed-by: 0182.S2
---

# A reused upload token is accepted on a later session

## Specification

§7.1 **`uploadToken` format and security properties**, **Single-use invalidation:** "The token is invalidated immediately upon successful `FinalizeWorkspace`. Any subsequent attempt to use the same token returns `410 UPLOAD_TOKEN_CONSUMED`."

§7.1 **Digest in use:** "The gateway refuses a digest that the row of another session of the same tenant and the same user records while that session is in `created` or `finalizing`".

§7.1 **Format:** a client "uses a new token for each session".

## Evidence

- `migrations/0208_sessions_upload_phase.up.sql`: the partial unique index `idx_sessions_upload_token_digest_live` covers rows `WHERE upload_token_digest <> '' AND state IN ('created', 'finalizing')`, and `memstore.uploadDigestInUseLocked` (`pkg/session/sessionstore/memstore/memstore.go`) holds the same predicate.
- `checkUploadToken` (`pkg/gateway/core/session/sessionserver/upload_seam.go`) reads only the presented session's row, so the consumed mark of another session does not refuse the token.
- The TLA+ model of change 0179 (`tests/formal/uploadtokens/`), invariant `SecretConsumedOncePerUser`, configuration `r2_digest`, run on 2026-11-28 in step 0179.S2: user u1 creates s1 with secret x1 and finalizes it to `ready`, which sets the consumed mark; u1 then creates s2 with x1, which the index admits because s1 is no longer in `created` or `finalizing`; a finalize of s2 with x1 is accepted and reaches `ready`. The token was accepted after a successful `FinalizeWorkspace` had invalidated it.

## Gap

The single-use sentence says that any later use of a consumed token is refused, and the gateway refuses it only on the session that consumed it. A client that reuses a token for a later session, against the duty that **Format:** states, has the token accepted there, including after an idempotent create's stored response expires and a retry with the same body inserts a new session. Every such request still needs the owner's bearer and passes the route's ownership check, so a holder of a captured token who lacks the bearer gains nothing.

## Suggested resolution

Decision 4 of change 0179, the owner's answer to O4 in chat on 2026-11-29, option (a): §7.1 **Single-use invalidation:** states that single use holds per session, the code is unchanged, and the model's `SecretConsumedOncePerUser` leaves its checks. Step 0182.S2 writes the sentence and edits the model.
