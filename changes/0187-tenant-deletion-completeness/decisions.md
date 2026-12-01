# Decisions: 0187 Tenant deletion completeness

## Open decisions

Raised on 2026-11-30 when the change was created. Each entry states the question, the options, and a recommendation. The design text of `change.md` follows the recommendations.

- **O1. What happens to the failed state (F-12.8.54).** F-12.8.54 suggests pausing every phase on an action error and keeping `failed` for misconfiguration. Nothing in production calls `Retry`, so a failed job is never resumed.
  - (a) Every action error pauses in phase; every dependency that the phases call is checked when the hosting process starts, which refuses to start without one; `PhaseFailed`, `fail`, and `Retry` are removed. *Recommended*: a misconfiguration is caught before any job runs, and no job reaches a state that nothing leaves, which matches §12.8 **Idempotency and resumption.**
  - (b) Every action error pauses in phase, and `failed` stays for a missing dependency at run time, with `Retry` left uncalled. A job that fails on misconfiguration stays failed after the configuration is fixed, until someone edits its row.
  - (c) Option (b), and an admin route, `POST /v1/admin/tenants/{id}/deletion/retry` **[design]**, calls `Retry`. It adds a route and a permission for a state that (a) removes.

- **O2. How the token endpoint refuses a tenant that is not `active` (F-12.8.44).** `POST /v1/oauth/token` answers with OAuth error objects (`invalid_request`, `invalid_client`, `invalid_grant`), and the creation fence for sessions answers `403 TENANT_NOT_ACTIVE` in Lenny's error format.
  - (a) `400 invalid_grant`, with an `error_description` that names the tenant and its state. *Recommended*: it keeps the endpoint's OAuth error format, which OAuth clients parse, and `invalid_grant` is the error for a grant that the server will not honour.
  - (b) `403 TENANT_NOT_ACTIVE` in Lenny's error format, which names the condition with the code the other writers use, and departs from the endpoint's format.

- **O3. Which writers refuse in which states (F-12.8.44 and F-12.8.59).** §12.8's Phase 1 row refuses issuance and sign-up from `disabling`, and F-12.8.59 asks for writers keyed by a tenant to refuse `deleting` and `deleted`.
  - (a) Token issuance and user creation refuse every state other than `active`; the other request-driven writers refuse `deleting` and `deleted`; the deletion controller, the legal-hold clear and escrow paths, the audit writer, and the periodic writers are outside the rule. *Recommended*: it is the rule each finding states, a tenant admin can still correct the tenant's settings while Phase 1 runs, and the periodic writers are left to the erasure tombstone design (ERASE-I11 and ERASE-I18).
  - (b) Every request-driven writer refuses every state other than `active`. It is one rule, and it blocks settings changes during Phase 1.
  - (c) Option (a), and the periodic writers read the tenant state as well, as ERASE-I11 option (a) suggests. It takes ERASE-I11 into this change ahead of the erasure tombstone design, whose model covers those writers (O6).

- **O4. Where the unranked tables join the erasure scope (F-12.8.58).** `idempotency_keys` is already ranked; `usage_events`, `billing_correction_pending`, `runtime_capability_overrides`, and `delegation_policies` are not.
  - (a) `usage_events` and `billing_correction_pending` join the `billing` store and follow its §12.8 rule; `runtime_capability_overrides` and `delegation_policies` join `tenant_definitions`; a table map and an `integration` test over `information_schema` keep every later `tenant_id` table placed or exempted with a reason. *Recommended*: each table follows the store whose data it holds, and the test closes the cause of the finding as well as its instances.
  - (b) Each table becomes its own store with its own rank in `canonicalRank` and its own eraser. It is explicit, and it adds a rank and an eraser for each table.
  - (c) Option (a) without the `information_schema` test. A later table can be missed again.

- **O5. The in-memory checkpoint metadata store (F-12.8.35).** Proposal 0095 left it open as an accepted departure, bounded by a process restart.
  - (a) The gateway wiring holds one store that the preStop barrier and Phase 4 share. *Recommended*: the fix is a wiring change in one package, and it removes a departure that §12.8 does not state.
  - (b) Close F-12.8.35 as declined, and state in §12.8 that a gateway without Postgres keeps a deleted tenant's checkpoint metadata in memory until it restarts.

- **O6. The erasure tombstone model.** "Formal models first" in `.claude/rules/working-practices.md` binds a change that edits a rule that a model under `tests/formal/` describes. The model `tests/formal/erasuretombstones/` on the branch `model/erasure-tombstones`, which has not merged, checks the fences of the periodic writers against a tenant deletion for the proposal on erasure tombstones. This change's writer refusal of TD-2 covers request-driven writers, which that model does not describe.
  - (a) No model for this change; when the tombstone design is decided and its model merges, a change of the periodic writers, including option O3 (c), follows "Formal models first" there. *Recommended*: TD-2 is a read of the tenant row in the writer's own transaction, which the `load_local` interleavings test, and the model's rules are untouched.
  - (b) Extend the tombstone model with the request-driven writers and run it before step 0187.S2 is built. It ties this change to a proposal that has not been decided.

## Decisions

None yet.
