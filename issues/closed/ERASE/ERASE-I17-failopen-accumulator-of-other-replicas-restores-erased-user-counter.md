---
id: ERASE-I17
status: closed
kind: build-gap
severity: medium
requirements: []
change: 0176.S5
closed: fixed
closed-by: 0176.S5
---

# The fail-open accumulator of another replica can restore an erased user's Redis counter after the erasure completed

## Specification

§12.8 `DeleteByUser` dependency-ordered deletion sequence, the `QuotaStore` step: delete the user's rate-limit counters and budget tracking. §12.4 source (2) and §11.2: on Redis recovery, and on `POST /v1/admin/quota/reconcile`, the gateway restores each counter by the MAX rule, folding in the in-memory fail-open accumulator.

## Evidence

- Found by the security review of step 0176.S4 on 2026-11-29.
- `pkg/gateway/meteringproxy/metering/recorder.go`, the token recording path, calls `r.failopenAccum.Record(tenantID, userID, ...)` for every proxied response on every replica, outside the `in_memory_reconciled` mode.
- `cmd/lenny-gateway/quota_erasure_wiring.go`, `buildQuotaEraser`, erases only the accumulator of the replica that runs the erasure job (`failopen_accumulator` backend over the local `w.quotaFailOpenAccum`).
- `pkg/quota/quotacheckpoint/service.go`, `reconcileNoCheckpointWindows`, restores every per-user window of `FailOpen.Snapshot` through `RestoreUserWindow`, and reads neither `processing_restricted` nor the user's erasure jobs.
- `cmd/lenny-gateway/reconciler_workers.go` starts the quota checkpoint reconciler on every replica.
- ERASE-I4 records the same per-replica pattern for the billing buffer and the semantic cache; ERASE-I13 records the race between the eraser's own Redis and Postgres deletes.

## Gap

When the erased user's sessions were served on a replica other than the one that runs the erasure job, that replica's accumulator still holds the user's window. A Redis-recovery edge, or an operator reconcile that lands on that replica, after the receipt recreates `t:{tenant}:quota:tokens:{user}:{window}` under the raw user id, and the key stays until its window's TTL expires. When the user id is active again more than one pipeline wait margin after the job completed, the periodic quota checkpoint reads that counter and writes a `token_usage_checkpoint` row keyed to the raw user id, which nothing deletes.

## Suggested resolution

Options: (a) the reconcile reads the user's marker and completed erasure jobs on the primary before each per-user restore, as the periodic checkpoint's write transaction does, and skips a user whose processing is restricted or whose erasure job completed at or after the start of the accumulated window (recommended, because it reuses the fence of step 0176.S4 and needs no cross-replica protocol); (b) fan the accumulator's `DeleteByUser` out to every replica with an acknowledgement the erasure job waits on before it verifies, as ERASE-I4 suggests for the billing buffer; (c) state the residue in §12.8 *Periodic writers.*

Decision 12 of change 0176, the owner's answer to O10 in chat on 2026-11-29 ("EW-11: ok"), chose (a). Step 0176.S5 builds it.
