---
id: ERASE-I23
status: open
kind: build-gap
severity: low
requirements: []
---

# The restore's row lock ends with its Postgres session while the Redis write goes on

## Specification

§12.8 **Lifecycle fence and drain.**, *Periodic writers.*, as step 0176.S6 writes it under decision 13 of change 0176: the restore writes a per-user window to Redis inside the transaction that holds the user's row under a shared lock, so the transaction that sets `processing_restricted` and the transaction that records the erasure job `completed` wait for a restore whose Redis write returns while its transaction holds the row.

## Evidence

- Found by the general and security reviews of step 0176.S6 on 2026-11-29.
- `pkg/quota/quotacheckpoint/pgstore/pgstore.go`, `RestoreUnlessFenced`, calls the restore inside `pgtenant.InTx` and sends nothing to Postgres until the commit.
- Postgres releases the transaction's locks when its backend ends: on a failover of the primary, on `pg_terminate_backend`, on an `idle_in_transaction_session_timeout`, and through PgBouncer on an `idle_transaction_timeout` or the termination of a PgBouncer pod (§12.3 treats PgBouncer as stateless and replaceable). The tree sets neither timeout, so the bound depends on the deployer's database configuration.
- The Redis client retries a command that fails on the network up to 3 times (go-redis v9.19.0 default, which `pkg/redisconn` does not change), so the write can be sent again after the backend ended.
- `pkg/quota/quotacheckpoint/service.go`, `restoreUserWindow`, detects the case only when the commit fails after the write, and logs it as `errFenceCommit`.

## Gap

A restore that reads the user unfenced, whose Postgres backend ends while its Redis write is in flight, no longer holds the user's row. The erasure job's start can commit, and the job's `QuotaStore` step can delete the user's counter, before the write reaches Redis, which then recreates `t:{tenant}:quota:tokens:{user}:{window}` under the raw user id until the window's TTL. This path needs no network delay past the client's timeout, which ERASE-I22 covers.

## Suggested resolution

Open decision O12 of change 0176 sets out the options: (a) state the condition as a limit in §12.8 with the limit EW-16 proposes for ERASE-I22; (b) a Redis-side per-user erasure marker that the restore script checks before it writes, which also closes ERASE-I22; (c) after a commit that fails following a successful write, read the fence again in a new transaction and delete the counter when the user is then fenced.
