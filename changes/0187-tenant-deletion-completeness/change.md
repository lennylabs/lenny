# Tenant deletion completeness

Status: `Draft`, revision 2, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

Five open findings in `BUILD-GAPS.md` record ways in which tenant deletion, the phased `DeleteByTenant` lifecycle of [§12.8](../../spec/12_storage-architecture.md#128-compliance-interfaces) **Tenant deletion lifecycle.**, stops before it finishes or leaves a deleted tenant's data behind:

- **F-12.8.54 (medium).** The reconciler pauses Phases 2, 3, and 4 in phase on an action error, and marks the job failed on an action error in Phase 1, in Phase 3.5 (other than a legal-hold block or an unresolvable escrow region), in Phase 4a, in Phase 5, and in Phase 6. A failed job is terminal, and no production code path calls the reconciler's `Retry`, so a transient error stops the deletion for good. §12.8 **Idempotency and resumption.** states that the controller resumes from the last incomplete phase after a transient failure.
- **F-12.8.44 (medium).** Phase 1 does not refuse API-key issuance or user sign-ups for the tenant. The `POST /v1/oauth/token` handler mints tokens, including the playground mint, without reading the tenant's `TenantState`. Proposal 0095 narrowed the finding: from Phase 3 onward a token that names a deleted tenant is refused at use with `403 TENANT_NOT_FOUND`, so the gap is the Phase 1 refusal of issuance and sign-up while the tenant is not `active`.
- **F-12.8.59 (medium).** Writers that update a tenant's row, or create or update a row keyed by a tenant, read no tenant state, including the admin-API writers that act on a platform admin's requested `tenantId`. A write after Phase 4, or onto the tombstone, recreates erased rows or restores a field that the tombstone's keep list nulls, such as a fresh erasure salt.
- **F-12.8.58 (medium).** Tables that carry a `tenant_id` column are named by neither the §12.8 erasure scope table nor the reconciler's rank table, so the startup completeness check does not see them, and a deleted tenant's rows in them remain after Phase 4.
- **F-12.8.35 (low).** When the gateway runs without Postgres, the preStop barrier builds a private in-memory checkpoint metadata store that no tenant eraser reaches, so a deleted tenant's per-session checkpoint metadata stays in the replica's memory until the process restarts. Proposal 0095 left it open as an accepted departure.

The owner approved this change on 2026-11-30, in the words "D1-D9: ok if you think these don't belong in other existing changes", after the placement analysis of the M3 sequencing work proposed it as item D6. That analysis moved F-12.8.44 out of [0149.S4](../0149-tenant-scoping-identity/steps.md#steps), whose topic is user lifecycle, and F-12.8.59 out of [0150.S2](../0150-tenant-security-settings/steps.md#steps), whose topic is tenant security settings.

## Scope

The change covers tenant deletion from Phase 1 to its receipt: the phases' handling of an action error, the refusal of token issuance, user creation, and other request-driven writes for a tenant that is not `active` or is being deleted, the tables that Phase 4 deletes, and the in-memory store that no eraser reaches.

It leaves out:

- The legal hold during deletion and its escrow, which [0186](../0186-legal-hold-and-escrow/change.md) fixes in the same controller.
- The periodic billing and quota writers after Phase 4 ([ERASE-I11](../../issues/ERASE/ERASE-I11-periodic-writers-after-tenant-deletion-phase-4.md)) and the fail-open restore of Redis counters after Phase 4 ([ERASE-I18](../../issues/ERASE/ERASE-I18-failopen-restore-after-tenant-deletion-phase-4.md)). The proposal "Erasure of quota and budget data: tombstones and one cleanup pass", which is not in the repository, covers both; its TLA+ model sits on the branch `model/erasure-tombstones` under `tests/formal/erasuretombstones/`, which has not merged; under decision 6, this change adds no model, and a change of the periodic writers follows "Formal models first" once that model merges.
- The tenant deletion deadline, Phase 4a's key state, and the label of `lenny_tenant_deletion_duration_seconds`, which [0150](../0150-tenant-security-settings/change.md) changes.
- The Phase 2 predicate, which [0176](../0176-erasure-waits-for-terminal-pipeline/change.md) changed and whose steps have landed.
- The billing of escrowed bytes after Phase 4 ([0121.S6](../0121-billing-resource-attribution/steps.md#steps)), whose `store: escrow` events for a deleted tenant the refusal of TD-2 does not touch.

## Terms

| Term | Meaning |
| :-- | :-- |
| Tenant deletion job | The `tenantdeletion.Job` row that the reconciler (`pkg/controller/tenantdeletion`) advances through Phase 1 (soft-disable), Phase 2 (terminate sessions), Phase 3 (revoke credentials), Phase 3.5 (legal-hold segregation), Phase 4 (delete data), Phase 4a (destroy the T4 key), Phase 5 (clean CRDs), and Phase 6 (receipt). `completed` is terminal. Today `failed` is terminal as well, and TD-1 removes it (decision 1). |
| `TenantState` | The tenant's lifecycle state in §12.8: `active`, `disabling` (Phase 1), `deleting` (Phase 2 to Phase 6), and `deleted` (the tombstone). |
| Action error | An error returned by a phase's action, such as a store, the KMS, the Kubernetes API, or the audit sink failing, as opposed to a missing dependency of the reconciler. |
| Pause in phase | The reconciler's response to an action error under §12.8 **Idempotency and resumption.**: the job keeps its phase, records the error in `BlockedReason`, and the next pass runs the phase again (`Reconciler.pausePhase`). |
| Request-driven writer | **[design]** A handler that creates or updates a row keyed by a tenant because a client, an admin, or the bootstrap seed asked it to: the token endpoint, the admin API's tenant, user, role, credential-pool, environment, pool, runtime-access, and delegation-policy writers, the bootstrap seed's sections, and the admin-token provisioner. It excludes the deletion controller, the legal-hold clear and escrow paths, the audit writer, and the periodic writers. |
| Erasure scope table | The §12.8 table **Storage backends in erasure scope:** and the reconciler's `canonicalRank` map (`pkg/storage/erasure/order.go`), which together name every store that Phase 4 deletes and its order. |

## Resource owners

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| Tenant deletion job | `Reconciler.Start`, called by `DELETE /v1/admin/tenants/{id}` and the force-delete route | Phase 6, which writes `completed`, the only terminal state under decision 1; an action error pauses the job, and a missing dependency stops the hosting process at startup before any job runs |
| A deleted tenant's rows in a table that Phase 4 deletes | The tenant's writers before Phase 1 | Phase 4's eraser for the table's store |
| The in-memory checkpoint metadata store | The gateway wiring, once per process (TD-4) | The process exit; Phase 4's `checkpoint_meta` entry deletes a tenant's entries |

## High-level design

Every action error pauses the job in its phase, so a transient failure in any phase is retried on the next pass, as §12.8 already states. A missing dependency of the reconciler is a startup error of the process that hosts it, so the job never reaches a state that nothing resumes. A job that stays paused shows in `BlockedReason`, the reconciler's warning log, and `TenantDeletionOverdue`.

A tenant that is not `active` gets no new token and no new user, and a tenant in `deleting` or `deleted` gets no request-driven write. Each such writer reads the tenant's state in the transaction of its write and refuses with the code that the creation fence already uses for sessions, so a write cannot land after Phase 4 has read the tenant's rows and deleted them.

The tables that carry a `tenant_id` and that Phase 4 does not delete join the erasure scope table under the store they belong to, and a test reads the database's columns so a new table with a `tenant_id` fails until it is ranked or exempted with a reason.

The in-memory checkpoint metadata store moves onto the gateway wiring, so the preStop barrier and Phase 4 use the same instance.

## Requirements

None by identifier. §12.8, §15.1, and §17.6 are numbered sections, and the pages that will hold their requirements (ERASE, TENANT, and ADMTEN) are placeholders.

## Current state

On `main` at `e13b6d6d3`:

- **Phases and action errors.** `Reconciler.ReconcileTenant` (`pkg/controller/tenantdeletion/controller.go`) pauses the job on `ErrBlockedByLegalHold`, `ErrEscrowRegionUnresolvable`, `errSessionsNotDrained`, and `errPhaseRetryable`, and calls `fail` on any other error. `runPhase` wraps errors in `errPhaseRetryable` only in Phases 3 and 4; Phase 1 (`Disabler.SoftDisableTenant`), Phase 3.5's escrow errors, Phase 4a (`KMS.DestroyForTenant`), Phase 5 (`Cleaner.CleanTenantCRDs`), and Phase 6 (`Receipts.WriteReceipt`) return their errors unwrapped. A missing `Terminator`, `Eraser`, or `Receipts` is a runtime error of its phase that fails the job. `fail` writes `PhaseFailed`, which `ReconcileTenant` never leaves, and its doc comment states that no production code path calls `Retry`.
- **Token issuance and users.** `pkg/tokenservice/tokenservice.go` reads no tenant state and imports no tenant store; it answers with OAuth errors (`invalid_request`, `invalid_client`, `invalid_grant`). `handleCreateUser` (`pkg/gateway/api/admin/users.go`) reads no tenant state. The creation fence for sessions (`pkg/session/sessionstore/creation_fence.go`) refuses a tenant for which `tenantstore.Tenant.AcceptsNewWork` is false with `TENANT_NOT_ACTIVE`, which §15.1 defines for session creation only.
- **Other writers.** `handleRotateErasureSalt` (`pkg/gateway/api/admin/erasure_salt.go`) refuses only a deleted tombstone, with `409 TENANT_DELETED`. `handleUpdateTenant` (`pkg/gateway/api/admin/tenants.go`), the user writers, the credential-pool writers, and the environment writers read no state. The bootstrap seed's `tenants` section (`upsertTenants`, `pkg/gateway/api/admin/bootstrap.go`) already refuses a tenant in `deleting` or `deleted` with a `SEED_VALIDATION` entry, which `TestUpsertTenantsRefusesDeletingAndDeletedTenants_spec_17_6` pins; its other sections (`upsertUsers`, `upsertCredentialPools`, `upsertRuntimes`, and in `bootstrap_resources.go` `upsertPools`, `upsertDelegationPolicies`, and `upsertEnvironments`) and the admin-token provisioner (`pkg/gateway/api/admin/admin_token.go`) read no state.
- **Scope tables.** `canonicalRank` names `idempotency_records` for `idempotency_keys`, which change 0178 added, so that table of F-12.8.58 is covered. `usage_events` (migration `0034`), `billing_correction_pending` (`0104`), `runtime_capability_overrides` (`0154`), and `delegation_policies` (`0027`, tenant-scoped by `0054`) carry a `tenant_id` and are named neither in `canonicalRank` nor in `cmd/lenny-gateway/tenant_erasers.go`. `erasure.ValidateTenantOrder` and `checkComplete` compare the wired eraser names with `canonicalRank` only, so a table outside the map is not seen.
- **Memory mode.** The mode without Postgres still exists. `checkpointTenantErasers` (`cmd/lenny-gateway/tenant_erasers.go`) wires the `checkpoint_meta` eraser only when `w.pgPool` is set, and the preStop barrier wiring builds `sessioncheckpointmeta.NewMemoryStore(nil)` in place (`cmd/lenny-gateway/httpsurface.go`), which no eraser reaches.

## Detailed design

### TD-1 Every phase resumes after an action error

Under decision 1, which settled open decision O1 as option (a):

- `runPhase` returns every action error of every phase as a pause: Phase 1, Phase 3.5's escrow and enumeration errors other than the two that already pause, Phase 4a, Phase 5, and Phase 6 join Phases 2, 3, and 4. Phase 4a keeps its rule that a failed key cleanup is recorded in the receipt and does not block the later phases; only its transport error pauses.
- The process that hosts the reconciler checks at startup that every dependency the phases call is wired (`Disabler`, `Terminator`, `LegalHolds`, `Eraser`, `Receipts`, and, where the deployment needs them, `Escrow`, `KMS`, and `Cleaner`) **[design]**, and refuses to start without one. The runtime checks of a missing dependency in `runPhase` stay as a defence and pause rather than fail.
- `PhaseFailed` and `Retry` are removed **[design]**: no path writes the state, and no path reads it. The job row's `Failure` field and the receipt's failure text go with them.
- A paused phase records the error in `BlockedReason` and logs a warning naming the tenant and the phase, as today. The tenant deletion deadline and `TenantDeletionOverdue` bound how long a pause goes unnoticed.

### TD-2 Tenant state on token issuance, user creation, and request-driven writes

Under decisions 2 and 3, which settled open decisions O2 and O3 as options (a):

- **Token issuance.** `POST /v1/oauth/token` reads the state of the tenant that the issued token would name, and refuses any grant, the playground mint included, when `AcceptsNewWork` is false, with `400 invalid_grant` and an `error_description` that names the tenant and its state **[design]**. The Token Service gains a read-only tenant state reader **[design]**.
- **User creation.** Every path that creates a user row, `handleCreateUser`, the bootstrap seed's `users` section, and the user paths that [0149](../0149-tenant-scoping-identity/change.md) adds (SCIM provisioning and sign-in), refuses a tenant that is not `active` with `403 TENANT_NOT_ACTIVE`, `details.tenantId`, and `details.state`.
- **Other request-driven writers.** Each request-driven writer refuses a tenant in `deleting` or `deleted` with `403 TENANT_NOT_ACTIVE`, and the bootstrap seed records a `SEED_VALIDATION` entry for the section's row, as its `tenants` section does. `handleRotateErasureSalt` keeps `409 TENANT_DELETED` for the tombstone and refuses `deleting` with `TENANT_NOT_ACTIVE` **[design]**.
- **Read in the write's transaction.** Each writer reads the tenant row `FOR SHARE` in the transaction that writes, and Phase 1 and Phase 2 write the state under the row lock **[design]**, so a write either commits before the state changes or sees the new state. A writer on a store outside the tenant's Postgres, such as Redis, reads the state before its write and relies on Phase 4's deletion of that store, which runs after the state is `deleting`.
- §15.1 extends the description of `TENANT_NOT_ACTIVE` to these writers. §17.6 **Bootstrap seed mechanism.** gains the refusal of every section's row for a tenant in `deleting` or `deleted`.

### TD-3 The tables that Phase 4 deletes

Under decision 4, which settled open decision O4 as option (a):

- `usage_events` and `billing_correction_pending` join the erasure scope table under the `billing` store (`EventStore` (billing)), and Phase 4 deletes them with it, by the rule that §12.8 states for that store.
- `runtime_capability_overrides` and `delegation_policies` join it under the `tenant_definitions` store, and Phase 4 deletes them with the other definitions.
- `pkg/storage/erasure` gains a map from each table that carries a `tenant_id` to its store, or to an exemption with a reason **[design]**. An `integration` test reads `information_schema.columns` on the migrated database and fails when a table with a `tenant_id` column is in neither, so a table added later fails the gate until it is placed.
- The step checks the tables that the changes of the v1 program add as they land; a member change that adds a tenant-keyed table names its store in its own text.

### TD-4 The in-memory checkpoint metadata store

Under decision 5, which settled open decision O5 as option (a), the gateway wiring holds one `sessioncheckpointmeta` store: the Postgres store when `w.pgPool` is set, and otherwise one in-memory store that the preStop barrier and `checkpointTenantErasers` share. Phase 4's `checkpoint_meta` entry then deletes a tenant's entries in either mode.

## Worked example

A platform admin deletes tenant `acme`. Phase 1 moves `acme` to `disabling`; a client's `POST /v1/oauth/token` for an `acme` user is refused with `400 invalid_grant`, and an admin's `POST` of a new `acme` user with `403 TENANT_NOT_ACTIVE`. Phase 2 drains and moves the tenant to `deleting`; a bootstrap run that names an `acme` credential pool records a `SEED_VALIDATION` entry and writes nothing. Phase 4 deletes `acme`'s rows, including its `usage_events` and `delegation_policies`. Phase 5's call to the Kubernetes API times out; the job stays in Phase 5 with the error in `BlockedReason`, and the next pass completes it. Phase 6 writes the receipt.

## Limits, and alternatives rejected

- **Periodic writers.** The refusal covers request-driven writers. The periodic billing and quota writers can still write after Phase 4 until the erasure tombstone design is decided (ERASE-I11 and ERASE-I18).
- **A pause that never clears.** An action error that is not transient, such as a revoked credential of the controller, keeps the job paused until an operator fixes the cause. The deadline alert reports it; the job does not fail.
- **Tokens issued before Phase 1.** A token issued before the state changed stays valid until Phase 3 revokes it, as §12.8 states.
- **Rejected: an admin retry endpoint for failed jobs.** It keeps a state that only a person can leave, which §12.8's resumption rule does not need (O1 (c), not taken under decision 1).

## Specification and non-specification changes

### Specification

The build steps edit these statements; this records step edits no `spec/` file.

| Section | Statement | Step |
| :-- | :-- | :-- |
| §12.8 **Idempotency and resumption.** | Every action error pauses the job in its phase; a missing dependency is a startup error; no job fails. | 0187.S1 |
| §12.8 **Tenant deletion lifecycle.**, the Phase 1 row | The refusal of token issuance and user creation, with their codes. | 0187.S2 |
| §12.8 **Lifecycle fence and drain.** | The refusal of request-driven writes in `deleting` and `deleted`, and the read of the state in the write's transaction. | 0187.S2 |
| [§15.1 REST API](../../spec/15_external-api-surface.md#151-rest-api) **Error code catalog**, and the canonical token endpoint of [§4.3 Token Service](../../spec/04_system-components.md#43-token-service) and [§13.3 Credential Flow](../../spec/13_security-model.md#133-credential-flow) | `TENANT_NOT_ACTIVE` names the writers of TD-2; the token endpoint's `invalid_grant` refusal for a tenant that is not `active`. | 0187.S2 |
| [§17.6 Packaging and Installation](../../spec/17_deployment-topology.md#176-packaging-and-installation) **Bootstrap seed mechanism.** | The refusal of every section's row for a tenant in `deleting` or `deleted`, and of the admin-token provisioner. | 0187.S2 |
| §12.8 **Storage backends in erasure scope:** and the Phase 4 row | The tables of TD-3 under their stores, and the rule that every tenant-keyed table is placed or exempted. | 0187.S3 |

F-12.8.35's fix (TD-4) changes no statement: §12.8 Phase 4 already deletes every store in the scope table. The build steps search `spec/` for `failed`, `Retry`, `TENANT_NOT_ACTIVE`, `sign-up`, and the scope table's rows, and edit every statement that the decided design contradicts.

### Non-specification changes

- `pkg/controller/tenantdeletion`: TD-1's pauses, the removal of `PhaseFailed`, `fail`, and `Retry`, and the job's fields; `cmd/lenny-gateway` and any other host: the startup check of TD-1.
- `migrations/`: the removal of the job's `failed` phase value and its failure column, if the job store persists them.
- `pkg/tokenservice` and `cmd/lenny-token-service`: the tenant state reader and the refusal.
- `pkg/gateway/api/admin`: the users, tenants, credential-pool, environment, pool, runtime-access, delegation-policy, role, erasure-salt, and admin-token writers, and the bootstrap seed sections.
- `pkg/storage/erasure` and `cmd/lenny-gateway/tenant_erasers.go`: the tables and the table map of TD-3.
- `cmd/lenny-gateway/httpsurface.go`, `tenant_erasers.go`, and `wiring_fields.go`: the shared store of TD-4.

## Documentation

| Page | Reader | What changes |
| :-- | :-- | :-- |
| `docs/operator-guide/multi-tenancy.md` | Operator | The phases' pause on an error, where `BlockedReason` and the log show it, the startup refusal for a missing dependency, and the writes refused in each state. |
| `docs/runbooks/erasure-job-failed.md` | Operator | A paused tenant deletion and how to clear its cause; no failed state to retry. |
| `docs/reference/error-catalog.md` and `docs/api/rest.md` | Client and operator | `TENANT_NOT_ACTIVE` on the writers of TD-2, and the token endpoint's `invalid_grant` refusal. |
| `docs/operator-guide/configuration.md` | Operator | The bootstrap seed's refusal for a tenant being deleted. |
| `docs/operator-guide/security.md` | Operator | The tables that tenant deletion removes, and the gate that keeps the list complete. |

## Tests

The change writes the tenant deletion job's terminal state and every phase transition, so its tests follow "Releases and terminal transitions" in `.claude/rules/test-coverage.md`: a table of every path that reaches a phase change or `completed`, a fault injected at each step, randomized interleavings under `-race`, cases with two gateway replicas, and a check after each case that no job is left in a state no pass resumes and no tenant-keyed row of the deleted tenant remains.

| Tier | Test | Verifies |
| :-- | :-- | :-- |
| `unit` | A table over every phase and every action that can fail: each error pauses the job in phase, the next pass resumes it, and Phase 4a's failed key cleanup is recorded and does not pause. | TD-1 |
| `unit` | The startup check refuses each missing dependency. | TD-1 |
| `unit` | The token endpoint refuses each grant for each state other than `active`; each writer of TD-2 refuses `deleting` and `deleted`, and the user paths refuse `disabling`; each bootstrap section records a `SEED_VALIDATION` entry. | TD-2 |
| `integration` | A tenant deletion on the compose stack with rows in each table of TD-3: none remains after Phase 4; the `information_schema` check fails on a table with a `tenant_id` and no store. | TD-3 |
| `integration` | The gateway without Postgres: a deleted tenant's checkpoint metadata is gone from the barrier's store after Phase 4. | TD-4 |
| `load_local` | Writers of TD-2 racing Phase 1 and Phase 2 across two gateway replicas under `-race`: every write either commits before the state change and is deleted by Phase 4, or is refused. | TD-2 |
| `chaos` | A fault injected in each phase's dependency (Postgres, the KMS, the Kubernetes API, the audit sink), and the controller restarted in each phase: every job reaches `completed` once the fault clears. | TD-1 |
| `security` | A platform admin's write naming a deleted tenant's `tenantId` is refused, and the erasure salt of a deleted tenant cannot be rotated. | TD-2 |
| `docs` | The runbook names no failed state and no retry command. | Documentation |

"Formal models first" in `.claude/rules/working-practices.md` binds no step of this change today: no merged model under `tests/formal/` covers tenant deletion. The model on the branch `model/erasure-tombstones` covers the fences of the periodic writers for tenant deletion, which this change leaves out; under decision 6, this change adds no model.
