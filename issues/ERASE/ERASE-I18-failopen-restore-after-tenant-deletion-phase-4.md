---
id: ERASE-I18
status: open
kind: build-gap
severity: low
requirements: []
---

# The restore from another replica's fail-open accumulator can recreate a deleted tenant's Redis counters after Phase 4

## Specification

§12.8 **Tenant deletion lifecycle**, Phase 4: the tenant's data is deleted from every store, the quota counters included. §12.4 **Quota counter reconciliation after fail-open:** and §11.2: on Redis recovery and on `POST /v1/admin/quota/reconcile`, the gateway restores each counter by the MAX rule, folding in the in-memory fail-open accumulator. §12.8 *Periodic writers.* fences the per-user restore on the user's `processing_restricted` flag and completed erasure jobs.

## Evidence

- Found by the security review of step 0176.S5 on 2026-11-29.
- `cmd/lenny-gateway/quota_erasure_wiring.go`, `buildQuotaEraser`: Phase 4's `DeleteByTenant` on the `failopen_accumulator` backend clears only the accumulator of the replica that runs it.
- `pkg/quota/quotacheckpoint/service.go`, `Reconcile` with `AllTenants`, calls no `TenantExists`, and `reconcileNoCheckpointWindows` restores each window of `FailOpen.Snapshot`, the tenant rollup included.
- `pkg/quota/quotacheckpoint/pgstore/pgstore.go`, `RestoreUnlessFenced` (step 0176.S6 replaced `RestoreFenced`), reads the user's row and erasure jobs and no tenant state. Tenant deletion restricts no user, and Phase 4 deletes the tenant's `users` rows (ERASE-I11).
- Change 0170 replaces the restore with the rebuild after a Redis loss and the flush of fail-open sums, whose fences under its decision 87 (2026-11-29) read the user's row and erasure jobs and no tenant state, so the answer to this issue also applies to those writers (noted on 2026-11-29).

## Gap

A reconcile on a replica other than the one that ran Phase 4 restores the deleted tenant's per-user counters under the raw user ids, and its rollup counter, until the windows' TTLs expire, up to a month for a monthly period. No session lists the tenant afterwards, so the periodic checkpoint does not make the counters durable rows.

## Suggested resolution

The reconcile reads the tenant row `FOR SHARE` before it restores a tenant's windows and skips a tenant whose state is neither `active` nor `disabling`, as ERASE-I11 option (a) proposes for the periodic writers. ERASE-I11 and this issue are best settled together.
