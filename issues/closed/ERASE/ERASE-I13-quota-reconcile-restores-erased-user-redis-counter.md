---
id: ERASE-I13
status: closed
kind: build-gap
severity: low
requirements: []
change: 0176.S6
closed: fixed
closed-by: 0176.S6
---

# The quota reconcile can restore an erased user's Redis counter between the erasure's Redis and Postgres deletes

## Specification

§12.8 `DeleteByUser` dependency-ordered deletion sequence, the `QuotaStore` step: delete the user's rate-limit counters and budget tracking in Redis and Postgres. §11.2: on Redis recovery the gateway restores each counter by the MAX rule from the Postgres checkpoint.

## Evidence

- Found by the security review of step 0176.S3 on 2026-11-28.
- `cmd/lenny-gateway/quota_erasure_wiring.go`, `buildQuotaEraser`, orders the backends `redis_counter`, `postgres_checkpoint`, then `failopen_accumulator`.
- `pkg/quota/quotacheckpoint/service.go`, `Reconcile`, reads the checkpoint rows and calls `RestoreUserWindow` for each per-user row; `pkg/quota/quotacheckpoint/reconciler.go`, `tick`, runs it on a Redis recovery edge, and `POST /v1/admin/quota/reconcile` runs it on demand. Neither reads `processing_restricted`.
- §12.8 *Periodic writers.* names the periodic checkpoints and not the reconcile.

## Gap

A reconcile that reads the user's checkpoint row before the Postgres delete and restores the Redis key after the Redis delete recreates `t:{tenant}:quota:tokens:{user}:{window}` under the raw user id, and the key stays until its window's TTL expires. When the user id is active again more than one pipeline wait margin after the job completed, the periodic quota checkpoint reads the restored counter and writes a `token_usage_checkpoint` row that carries the usage from before the erasure, and nothing deletes that row (found by the security review of step 0176.S4 on 2026-11-29).

## Suggested resolution

Options: (a) the reconcile reads the user's marker on the primary `FOR SHARE` before each per-user restore and skips a restricted user, and, as step 0176.S4 does for the periodic checkpoint, also skips a user whose erasure job completed at or after the reconcile's start minus the pipeline wait margin, because a restore that commits after the job completed finds the marker clear (recommended, the same fence as the periodic checkpoint); (b) the quota eraser deletes the Postgres rows before the Redis counter and deletes the Redis counter again last; (c) name the reconcile under *Periodic writers.* and state the residue.

Step 0176.S5 (2026-11-29) fences every per-user restore of `Reconcile` on the user's marker and completed erasure jobs, read on the primary before the write, so a reconcile whose fence read follows the erasure's `Start` restores nothing for the user. What remains is the race in which the fence read precedes `Start` and the Redis write lands after the `QuotaStore` step, because the fence transaction commits before the write. Open decision O11 of change 0176 sets out the options; its recommendation, running each per-user restore inside the fence transaction, closes this issue.

The owner chose that option on 2026-11-29 as decision 13 of change 0176, and step 0176.S6 builds it.
