# Steps: 0187 Tenant deletion completeness

## Validation owed

None. The change needs no measurement before a step is trusted.

## Steps

The steps follow the recommended answers to the open decisions. They land after the steps of [0176](../0176-erasure-waits-for-terminal-pipeline/steps.md), which changed the Phase 2 predicate and have landed, and beside [0186](../0186-legal-hold-and-escrow/steps.md), which edits the same deletion controller and Phase 4 wiring.

### 0187.S1 Every phase resumes after an action error
- status: Planned
- aliases: [TD-1]
- lanes: [specification, code, documentation]
- depends-on: [0176.S1, 0186.S1]
- closes: [F-12.8.54]

TD-1 of `change.md`. First §12.8 **Idempotency and resumption.**. Then the pauses in `runPhase`, the removal of `PhaseFailed`, `fail`, and `Retry`, the startup check of the hosting process, and any migration of the job store, with the unit and `chaos` tests of "Tests". Then the multi-tenancy page and the erasure runbook. It depends on 0186.S1 because both edit `ReconcileTenant` and the Phase 4 entry. Under open decision O1 (b), the step keeps `failed` for a missing dependency and has no specification lane; §12.8 already states the resumption, so the step then lands as a direct fix. Waits on open decision O1.

### 0187.S2 Tenant state on token issuance, user creation, and request-driven writes
- status: Planned
- aliases: [TD-2]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.8.44, F-12.8.59]

TD-2 of `change.md`. First the Phase 1 row and **Lifecycle fence and drain.** of §12.8, the `TENANT_NOT_ACTIVE` row of the §15.1 error catalog, the token endpoint statements of §4.3 and §13.3, and §17.6 **Bootstrap seed mechanism.**. Then the tenant state reader of the Token Service and its refusal, the writers and bootstrap sections of `pkg/gateway/api/admin`, the admin-token provisioner, and the row lock in Phases 1 and 2, with the unit, `load_local`, and `security` tests of "Tests". Then the error catalog, the REST page, and the multi-tenancy and configuration pages. Waits on open decisions O2, O3, and O6.

[0149](../0149-tenant-scoping-identity/steps.md) adds user paths (0149.S4, and SCIM provisioning and sign-in in 0149.S6 to 0149.S8). Whichever of those steps and this step lands second applies the refusal to the other's writers; the order stays a sentence, because neither needs the other's result.

### 0187.S3 The tables that Phase 4 deletes
- status: Planned
- aliases: [TD-3]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.8.58]

TD-3 of `change.md`. First §12.8 **Storage backends in erasure scope:** and the Phase 4 row. Then the four tables in the `billing` and `tenant_definitions` erasers, the table map in `pkg/storage/erasure`, and the `information_schema` test, with the `integration` tests of "Tests". Then the security page. Waits on open decision O4.

### 0187.S4 The in-memory checkpoint metadata store
- status: Planned
- aliases: [TD-4]
- lanes: [code]
- depends-on: []
- closes: [F-12.8.35]

TD-4 of `change.md` under open decision O5, option (a): one `sessioncheckpointmeta` store on the gateway wiring, shared by the preStop barrier and `checkpointTenantErasers`, with the `integration` test of "Tests". §12.8 already requires Phase 4 to delete every store in the scope table, so the step edits no specification statement and can land as a direct fix. Under option (b), the step is cancelled, and a records step closes F-12.8.35 as declined with the §12.8 statement that the option names.
