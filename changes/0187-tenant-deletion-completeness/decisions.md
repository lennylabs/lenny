# Decisions: 0187 Tenant deletion completeness

## Open decisions

None. O1 to O6 were raised on 2026-11-30 when the change was created, and the owner settled each as its recommended option the same day (decisions 1 to 6); they sit in "Settled open decisions O1 to O6".

## Decisions

1. **Every action error pauses in phase (2026-11-30).** The owner's words in chat: "0187: ok on all". O1 is settled as option (a): every action error of every phase pauses the job in its phase; the process that hosts the reconciler checks at startup that every dependency the phases call is wired and refuses to start without one; `PhaseFailed`, `fail`, and `Retry` are removed. TD-1 states the design, and 0187.S1 builds it.
2. **The token endpoint's refusal (2026-11-30).** The owner's words in chat: "0187: ok on all". O2 is settled as option (a): `POST /v1/oauth/token` refuses a grant for a tenant that is not `active` with `400 invalid_grant` and an `error_description` that names the tenant and its state. TD-2 states the design, and 0187.S2 builds it.
3. **Which writers refuse in which states (2026-11-30).** The owner's words in chat: "0187: ok on all". O3 is settled as option (a): token issuance and user creation refuse every state other than `active`; the other request-driven writers refuse `deleting` and `deleted`; the deletion controller, the legal-hold clear and escrow paths, the audit writer, and the periodic writers are outside the rule, and the periodic writers are left to the erasure tombstone design ([ERASE-I11](../../issues/ERASE/ERASE-I11-periodic-writers-after-tenant-deletion-phase-4.md) and [ERASE-I18](../../issues/ERASE/ERASE-I18-failopen-restore-after-tenant-deletion-phase-4.md)). TD-2 states the design, and 0187.S2 builds it.
4. **The tables that join the erasure scope (2026-11-30).** The owner's words in chat: "0187: ok on all". O4 is settled as option (a): `usage_events` and `billing_correction_pending` join the `billing` store, `runtime_capability_overrides` and `delegation_policies` join `tenant_definitions`, and a table map with an `integration` test over `information_schema` keeps every later `tenant_id` table placed or exempted with a reason. TD-3 states the design, and 0187.S3 builds it.
5. **One in-memory checkpoint metadata store (2026-11-30).** The owner's words in chat: "0187: ok on all". O5 is settled as option (a): the gateway wiring holds one `sessioncheckpointmeta` store that the preStop barrier and Phase 4 share. TD-4 states the design, and 0187.S4 builds it.
6. **No formal model for this change (2026-11-30).** The owner's words in chat: "0187: ok on all". O6 is settled as option (a): this change adds no model under `tests/formal/`; when the erasure tombstone design is decided and its model merges, a change of the periodic writers follows "Formal models first" there. No step of this change waits on a model.

### Settled open decisions O1 to O6

The owner settled O1 to O6 in chat on 2026-11-30 (decisions 1 to 6). Each entry keeps its options and its recommendation as a record and states the answer. The entries were raised on 2026-11-30 when the change was created.

- **O1. What happens to the failed state (F-12.8.54). Settled 2026-11-30: (a) (decision 1).** F-12.8.54 suggests pausing every phase on an action error and keeping `failed` for misconfiguration. Nothing in production calls `Retry`, so a failed job is never resumed.
  - (a) Every action error pauses in phase; every dependency that the phases call is checked when the hosting process starts, which refuses to start without one; `PhaseFailed`, `fail`, and `Retry` are removed. *Recommended*: a misconfiguration is caught before any job runs, and no job reaches a state that nothing leaves, which matches §12.8 **Idempotency and resumption.**
  - (b) Every action error pauses in phase, and `failed` stays for a missing dependency at run time, with `Retry` left uncalled. A job that fails on misconfiguration stays failed after the configuration is fixed, until someone edits its row.
  - (c) Option (b), and an admin route, `POST /v1/admin/tenants/{id}/deletion/retry` **[design]**, calls `Retry`. It adds a route and a permission for a state that (a) removes.
  - **Settled 2026-11-30: (a)** (decision 1), in the owner's words "0187: ok on all".

- **O2. How the token endpoint refuses a tenant that is not `active` (F-12.8.44). Settled 2026-11-30: (a) (decision 2).** `POST /v1/oauth/token` answers with OAuth error objects (`invalid_request`, `invalid_client`, `invalid_grant`), and the creation fence for sessions answers `403 TENANT_NOT_ACTIVE` in Lenny's error format.
  - (a) `400 invalid_grant`, with an `error_description` that names the tenant and its state. *Recommended*: it keeps the endpoint's OAuth error format, which OAuth clients parse, and `invalid_grant` is the error for a grant that the server will not honour.
  - (b) `403 TENANT_NOT_ACTIVE` in Lenny's error format, which names the condition with the code the other writers use, and departs from the endpoint's format.
  - **Settled 2026-11-30: (a)** (decision 2), in the owner's words "0187: ok on all".

- **O3. Which writers refuse in which states (F-12.8.44 and F-12.8.59). Settled 2026-11-30: (a) (decision 3).** §12.8's Phase 1 row refuses issuance and sign-up from `disabling`, and F-12.8.59 asks for writers keyed by a tenant to refuse `deleting` and `deleted`.
  - (a) Token issuance and user creation refuse every state other than `active`; the other request-driven writers refuse `deleting` and `deleted`; the deletion controller, the legal-hold clear and escrow paths, the audit writer, and the periodic writers are outside the rule. *Recommended*: it is the rule each finding states, a tenant admin can still correct the tenant's settings while Phase 1 runs, and the periodic writers are left to the erasure tombstone design (ERASE-I11 and ERASE-I18).
  - (b) Every request-driven writer refuses every state other than `active`. It is one rule, and it blocks settings changes during Phase 1.
  - (c) Option (a), and the periodic writers read the tenant state as well, as ERASE-I11 option (a) suggests. It takes ERASE-I11 into this change ahead of the erasure tombstone design, whose model covers those writers (O6).
  - **Settled 2026-11-30: (a)** (decision 3), in the owner's words "0187: ok on all".

- **O4. Where the unranked tables join the erasure scope (F-12.8.58). Settled 2026-11-30: (a) (decision 4).** `idempotency_keys` is already ranked; `usage_events`, `billing_correction_pending`, `runtime_capability_overrides`, and `delegation_policies` are not.
  - (a) `usage_events` and `billing_correction_pending` join the `billing` store and follow its §12.8 rule; `runtime_capability_overrides` and `delegation_policies` join `tenant_definitions`; a table map and an `integration` test over `information_schema` keep every later `tenant_id` table placed or exempted with a reason. *Recommended*: each table follows the store whose data it holds, and the test closes the cause of the finding as well as its instances.
  - (b) Each table becomes its own store with its own rank in `canonicalRank` and its own eraser. It is explicit, and it adds a rank and an eraser for each table.
  - (c) Option (a) without the `information_schema` test. A later table can be missed again.
  - **Settled 2026-11-30: (a)** (decision 4), in the owner's words "0187: ok on all".

- **O5. The in-memory checkpoint metadata store (F-12.8.35). Settled 2026-11-30: (a) (decision 5).** Proposal 0095 left it open as an accepted departure, bounded by a process restart.
  - (a) The gateway wiring holds one store that the preStop barrier and Phase 4 share. *Recommended*: the fix is a wiring change in one package, and it removes a departure that §12.8 does not state.
  - (b) Close F-12.8.35 as declined, and state in §12.8 that a gateway without Postgres keeps a deleted tenant's checkpoint metadata in memory until it restarts.
  - **Settled 2026-11-30: (a)** (decision 5), in the owner's words "0187: ok on all".

- **O6. The erasure tombstone model. Settled 2026-11-30: (a) (decision 6).** "Formal models first" in `.claude/rules/working-practices.md` binds a change that edits a rule that a model under `tests/formal/` describes. The model `tests/formal/erasuretombstones/` on the branch `model/erasure-tombstones`, which has not merged, checks the fences of the periodic writers against a tenant deletion for the proposal on erasure tombstones. This change's writer refusal of TD-2 covers request-driven writers, which that model does not describe.
  - (a) No model for this change; when the tombstone design is decided and its model merges, a change of the periodic writers, including option O3 (c), follows "Formal models first" there. *Recommended*: TD-2 is a read of the tenant row in the writer's own transaction, which the `load_local` interleavings test, and the model's rules are untouched.
  - (b) Extend the tombstone model with the request-driven writers and run it before step 0187.S2 is built. It ties this change to a proposal that has not been decided.
  - **Settled 2026-11-30: (a)** (decision 6), in the owner's words "0187: ok on all".
