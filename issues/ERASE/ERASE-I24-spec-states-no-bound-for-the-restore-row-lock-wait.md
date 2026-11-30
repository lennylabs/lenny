---
id: ERASE-I24
status: open
kind: spec-defect
severity: low
requirements: []
---

# The specification states no bound for the time a restore holds the user's row

## Specification

§12.8 **Lifecycle fence and drain.**, *Periodic writers.*, as step 0176.S6 writes it: the transactions that set `processing_restricted` and record the erasure job `completed` wait for a restore that holds the user's row "until the restore's Redis write returns or the Redis client's timeouts and retries end it". §12.4 states no timeout or retry count for the gateway's Redis clients.

## Evidence

- Found by the general and security reviews of step 0176.S6 on 2026-11-29.
- `pkg/redisconn/redisconn.go`, `NewClient`, builds the client from `redis.ParseURL` for `--redis-url` and `--redis-quota-url` and sets no timeout or retry count on any client, so the go-redis v9.19.0 defaults apply: a 5-second dial timeout, 3-second read and write timeouts, a pool wait of the read timeout plus one second, and up to 3 retries.
- `redis.ParseURL` honors the `dial_timeout`, `read_timeout`, `write_timeout`, `max_retries`, and `pool_timeout` query parameters of the URL, and a `read_timeout` of 0 or less removes the read deadline.
- `pkg/quota/quotastore/checkpoint.go`, `restoreWindow`, runs the restore script with EVALSHA and falls back to EVAL when Redis has lost the script, so the first restore after a Redis restart sends two commands.
- The documentation page `docs/operator-guide/security.md` ("Quota checkpoints") states the wait without values, because the specification states none (`.claude/rules/doc-content.md`, "Verify against the spec before asserting behavior").

## Gap

An operator cannot learn from the specification or the documentation how long an erasure job's start or completion, or another write of the user's row, can wait for a restore, and a Redis URL can remove the bound.

## Suggested resolution

State in §12.4 the Redis client's timeouts and retries that the gateway applies, or a per-restore deadline that the gateway enforces with a context the client honors, and the effect of the URL parameters; then document them on the security and configuration pages.

Under decision 14 of change 0176 (2026-11-29), step 0176.S6 states in §12.8 and on the security page the Redis client's read timeout, 3 seconds by default, and the URL's `read_timeout` parameter that changes it, as the timeout of the limit ERASE-I22 records. The dial and write timeouts, the pool wait, the retries, the two commands of the restore script, and a `read_timeout` that removes the deadline remain unstated.
