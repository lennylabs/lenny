---
id: ERASE-I11
status: open
kind: build-gap
severity: medium
requirements: []
---

# The periodic billing and quota checkpoints can write a deleted tenant's rows after Phase 4

## Specification

§12.8 **Tenant deletion lifecycle.**, Phase 4: the controller executes `DeleteByTenant` on every store in the erasure scope table, the `QuotaStore` and the `EventStore` (billing) included. §12.8 **Lifecycle fence and drain.**, *Periodic writers.*: the fence on the periodic quota checkpoint reads the user's `processing_restricted` marker, and the periodic `token_usage.checkpoint` event carries no `user_id`. Neither statement covers a tenant whose `TenantState` is `deleting`.

## Evidence

- Found while building step 0176.S3 on 2026-11-28.
- `cmd/lenny-gateway/worker_seams.go`, `tenantsLister.ListTenants`, lists tenants with `tenantstore.ListFilter{}`, which keeps a tenant in `disabling` or `deleting`. `billingSessionLister.ListActiveSessions` and `pkg/quota/quotacheckpoint/adapters.go`, `SessionSubjectLister.ListActiveSubjects`, then list each tenant's sessions with `sessionstore.ListFilter{}`, which reads a replica, and keep every row that is not terminal.
- `pkg/quota/quotacheckpoint/pgstore/pgstore.go`, `WriteUnlessRestricted`, reads the user marker and no tenant marker, and writes the per-tenant rollup row unconditionally.
- `pkg/billing/billingcheckpoint/billingcheckpoint.go`, `Checkpoint`, appends through `billingfanout.Emitter`, whose slow appends go to the failover tiers and are flushed later.
- The completed-erasure check of the periodic quota checkpoint (step 0176.S4) serializes with the job's completion through the lock on the user row, so it holds only for a user with a registry row; a Phase 4 deletion of the tenant's `users` rows leaves the per-user rows of a pass in progress unfenced (found by the reviews of step 0176.S4 on 2026-11-29).
- Change 0170 replaces the periodic quota checkpoint with the `budget_checkpoints` writer, whose fences under its decision 87 (2026-11-29) read the user's row and erasure jobs and no tenant state, so the answer to this issue also applies to that writer (noted on 2026-11-29).

## Gap

A pass that lists a session from a replica that has not yet replayed the Phase 2 drain, or that reads a counter before Phase 4 and writes after it, writes a `token_usage_checkpoint` row (the per-tenant rollup, or a per-user row of a user with no restriction) or a `token_usage.checkpoint` billing event for the tenant after Phase 4 deleted that store. The tenant row is a tombstone, so the foreign key admits the write, and nothing deletes the row afterwards. Tenant deletion restricts no user, and Phase 4 deletes the tenant's `users` rows (`pkg/tenancy/userstore/pgstore`, `DeleteByTenant`), so the fence finds no registry row and writes per-user rows keyed to raw user ids as well as the rollup. The tenant's data, its users' ids included, outlives its deletion receipt. The window is the replica lag at the end of Phase 2 plus the time between a pass's read and its write.

## Suggested resolution

Decide whether the periodic writers read the tenant marker as well: (a) the quota write transaction reads the tenant row `FOR SHARE` and skips every row of a tenant whose `TenantState` is not `active` or `disabling`, and the tenant lister of both loops leaves out tenants in `deleting` or `deleted` (recommended, the same fence as the creation fence's tenant rule); (b) Phase 4 deletes the tenant's quota checkpoint rows and billing events again after a wait of one checkpoint interval; (c) accept the residue and state it in §12.8.
