# Token rules model

`tokens.als` is an Alloy 6 model of the rules that issue, narrow, delegate, impersonate, and revoke bearer tokens. Change 0165 (`changes/archive/2026-11-23-0165-token-rules-model/`) built its first version against the rules of change 0164. On 2026-12-02 it was rewritten to the token rules of the end state of the decided designs, as "Validation owed" in `changes/0195-retire-lenny-ops/steps.md` asks ("The token model, rewritten to the end state"), and in the owner's words of that day: "i don't want to model the current model. scrap 0198 and let's move on to the next step".

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. The generated property tests in `tests/component/tokenproperties` (step 0165.S2) check the properties that §13.3 **Token rule properties.** states against the Token Service and its Postgres issued-token store.

## What the model covers

The model states these rules:

- The rules of §13.3 (Credential Flow) as built where no decided change alters them: the rules of change 0164 with the rotation edge of 0164 decision 10, the rules that change 0167 (`changes/archive/2026-11-23-0167-token-model-fixes/`) changed, and the fixes of change 0168 (`changes/archive/2026-11-24-0168-token-fixes/`) F1 (TOKX-I22), F2 (TOKX-I19), and FM-16. The scope grammar is that of §25.1 (**Scope value syntax.** and **Matching.**), and the full revoke is step 5 of §11.4.
- The playground mint is absent, because change 0196 removes it (`changes/0196-playground-out-of-core/change.md`, "WP-8 Formal models", "What leaves `tests/formal/tokens` (Alloy)").
- The deployment-wide `tokens_not_before` of change 0195 O25 (c) (`changes/0195-retire-lenny-ops/change.md`, "LR-6 proposed revision (O25 (c)): catch-up at startup", catch-up step 2).
- The scope rules for every caller of change 0195 O29 (`changes/0195-retire-lenny-ops/change.md`, "LR-11 Authentication of agent callers", "Scope rules for every caller"): the optional account ceiling `scopeCeiling`, the effective scope of a minted impersonation bearer, the Token Service's refusal of a token above the ceiling, and the refusal of an escalating role or ceiling write.

Rules that undecided changes would add, such as those of 0142 and 0149, join when those changes are decided.

| Predicate | Operation | Rule it encodes |
| :-- | :-- | :-- |
| `signIn` | An identity provider issues an ID token to a user, or the gateway mints a Lenny root outside `/v1/oauth/token`. | §13.3 **Client authentication on `/v1/oauth/token`.** (upstream OIDC ID token), §10.2 **Signing topology** |
| `exchange` | Self-rotation, narrowing or copying by the subject's own principal, and an exchange by another caller, on `POST /v1/oauth/token` without `actor_token`. | §13.3 **Scope narrowing enforcement.** rule (a), the claim table's `act` row (0167 TF-7), **Tenant-scope enforcement**, **Client authentication on `/v1/oauth/token`.** (different-caller rule, Lenny-issued subject), **Write-before-issue ordering.** step (1a) (revoked caller, 0167 TF-8; invalidated users, 0168 TF-4), **Token rotation and revocation**, **Lineage of derived tokens.** (rotation edge, 0164 decision 10); the ceiling refusal of 0195 O29 (2) |
| `childMint` | An `a2a_delegation` child mint with `actor_token`. | §13.3 parameter table (`actor_token`, `delegation_depth`, `act`), **Client authentication on `/v1/oauth/token`.** (actor is caller, strict narrowing, `scope_exceeds_actor`, 0167 TF-4), step (1a), **Lineage of derived tokens.**; 0195 O29 (2) |
| `revokeReq` | The recursive-revocation request. | §13.3 **Recursive-revocation request authorization.** (root without a row, 0167 TF-3; caller revoked by its own impersonation step accepted, 0168 F1; invalidated caller refused, 0168 TF-4), **Lineage of derived tokens.** and **Platform-admin impersonation.** rule 7 (impersonator link, 0167 TF-2 and 0168 TF-5) |
| `impersonate` | A platform-admin impersonation bearer. | §13.3 **Platform-admin impersonation.** rule 1 (expiry capped at the caller's, impersonator link, invalidated users refused); the route's scope check and the caller's effective scope, 0195 O29 (1) |
| `fullRevoke` | A full revoke of a user by an administrator. | §11.4 step 5 (lineage walk, 0167 TF-9; seed from child rows naming the user in `act_sub`, 0168 TF-3; the user's level, which step (1a) reads, FM-16), §13.3 **Platform-admin impersonation.** rule 6 |
| `use` | An authenticated client request at the gateway that exercises one tool. | 0195 O29 (1) and (2): the gateway intersects the token's scope with its account's ceiling, and the role limits a token |
| `tick` | The clock advances. | None. |
| `restore` | A restore of Postgres and the catch-up, as one step. | 0195 O25 (c): the restore rolls back token revocations, which are not journaled (sub-choice B9 (i)); catch-up step 2 sets `tokens_not_before` and waits until it plus the skew allowance has passed |
| `writeRow` | A caller writes an account's platform-managed role row with a role and a ceiling. | §15.1 `PUT /v1/admin/tenants/{id}/users/{userId}/role` (valid roles exclude `platform-admin`); 0195 O29 (2) and (3) |
| `deleteRow` | A caller deletes an account's platform-managed role row. | §15.1 `DELETE /v1/admin/tenants/{id}/users/{userId}/role` (the role reverts to the OIDC-derived role); 0195 O29 (3) |
| `leak` | A bearer token reaches another user. | None. A bearer token authorizes whoever presents it, so the model lets a token move between users. |

Each step of a trace is one operation or a stutter. A user who presents a token must hold it, and the token an operation issues is held by the user who presented the request.

## Abstraction choices

- **Scopes.** The closed taxonomy is reduced to two domains, `D1` and `D2`. The actions are `Read`, `Write`, and one specific tool name, `Scale`. The scope values are `tools:*` (`AllTools`), the two domain wildcards (`W1`, `W2`), the six exact values (`E1r` to `E2s`), and one value the canonical form refuses (`Bad`, such as `openid`). A token with no values carries no `scope` claim, which §25.1 reads as unrestricted. The model has no claim that is present and empty, because the auth chain reads an empty claim as absent. `auth[S]` is the set of tools a claim admits at the scope gates, and a claim that contains `Bad` admits none, because the gates refuse a claim that does not parse. `grantsV` is the value-level grant of rule (a), which `scopes.Set.Matches` computes. `strictSyn` is the strictly-narrower comparison as §13.3 defines it, and `strictSem` is strict narrowing by the tools the claims admit.
- **Roles and route tags.** A principal with no role is a `user`, which may use `E1r`, `E1w`, and `E2r`; `tenant-admin` adds `E1s` and `E2w`; `platform-admin` adds `E2s`. The modelled admin routes carry one tag each: a full revoke `E1s`, a role or ceiling write `E2w`, and the impersonation mint `E2s`. The other built-in and custom roles are left out. A platform-managed row replaces the token's `roles` claim, as §10.2 **Role assignment:** states, and the role route cannot assign `platform-admin`. `Config.rows` selects whether an existing row may name `platform-admin` (`RowsPA`, as a seeded row of the operator tenant would under 0149 TP5, which is not decided) or not (`RowsNoPA`, the rule as specified). A row write is confined to the caller's tenant; a `platform-admin` write to another tenant is left out.
- **Ceiling.** An account is a tenant and a `sub`. Its row's `scopeCeiling` is a set of canonical values, and a ceiling with no values is absent, by the same reading as the scope claim. `effAuth[t]` is the effective scope of 0195 O29, the token's scope intersected with the ceiling at the tool level; `authority[t]` adds the role. `meet` is the value-level intersection that a minted impersonation bearer carries. The Token Service's refusal of "a token above" the ceiling compares the issued token's scope with the ceiling of the issued token's own account.
- **Time and `tokens_not_before`.** Wall-clock time is an ordered set of instants (`Time`), in the way the expiry is an ordinal. Every issued token carries `iat`, the instant of its issue, and a root may carry none. `Clock.tnb` is `tokens_not_before`, absent until the first restore. The clock-skew allowance is one instant, so a verifier refuses a token whose `iat` is at or before the instant after `tokens_not_before`, and a token without `iat`, whether or not `tokens_not_before` is set. `Config.nbf` selects whether the rule covers Lenny-issued JWTs alone (`NbfLenny`), as catch-up step 2 lists the verifiers, or also upstream ID tokens (`NbfAll`). Expiry is still compared only between a token and its sources.
- **Restore.** `restore` stands for a restore of Postgres and the whole catch-up. It removes any subset of the revocations, which records the tokens whose revocation the restore rolled back (`Lost`). The journaled decisions, the user invalidation levels and the role and ceiling rows among them, are replayed, so the step leaves them unchanged. The `issued_tokens` rows written after the restore point are not removed, because every Lenny-issued token they describe was issued before the catch-up and the verifier refuses it. The re-mint of the bootstrap credential is left out; a token issued after the catch-up stands for it.
- **Tokens.** A token's attributes are static fields, fixed when an operation issues it: tenant, `sub`, scope, roles, `typ`, `caller_type`, `delegation_depth`, the `act` claim's `sub`, an expiry as an ordinal, `iat`, the `issued_tokens` columns `parent_jti` and `act_sub`, and the subject, actor, and caller tokens the issuing request presented. For an impersonation bearer the caller field is also the impersonator link (`impersonator_tenant_id` and `impersonator_jti`) and the start record of rule 1 (c). Every token carries a `jti` and an `exp`. `Rowless` tokens have no `issued_tokens` row: upstream ID tokens (`Upstream`) and Lenny roots the platform did not record. A revocation request that names a rowless root records its row, which the model shows as the token entering `Revoked`.
- **Roles of an issued token.** The text does not state the `roles` claim of a token an exchange issues, and the Token Service writes none. The model lets an exchange issue any subset of the subject's roles, and an impersonation bearer any roles.
- **Rotation.** An exchange is a rotation when the caller token is the subject token and the issued scope equals the subject's. Audience is not modelled and is taken as unchanged. `Config.rot` keeps the three lineages change 0165 compared; every command runs under `RotEdge`, the rule of 0164 decision 10.
- **Step record.** The operation of each step and its parameters are state (`Step.op`, `Step.pu`, `Step.pc`, and so on) rather than quantified variables, which keeps the translation small. Properties about one operation read the step record. `accepted` is the set of tokens the step's operation presents to a verifier.
- **Left out.** Audiences and the per-dialect lifetime caps, expiry checks against the clock, `authorized_tools`, `session_id`, credential-lease issuance (an internal exchange whose lineage is the narrowing lineage), the end of an impersonation session by `DELETE` or expiry, the lineage depth cap `auth.tokenLineageMaxDepth` (default 32, beyond the scope), the cascade's statement timeout, rate limits, the gateway's checks of a user's invalidation level, the bootstrap seed of role rows, and every concurrent ordering, which includes TOKX-I20 and the advisory-lock ordering of 0168 TF-6 and TF-7. `tests/formal/tokenconcurrency` models the concurrent orderings.

## Running it

The runner needs Docker and the `org.alloytools.alloy.dist.jar` of an Alloy 6 release. It runs Alloy in an `eclipse-temurin:21-jdk` container with no network, mounting the model directory read-only and the jar read-only. The runs of 2026-12-02 used Alloy 6.2.0, the latest release on that day, with `org.alloytools.alloy.dist.jar` from the GitHub release `v6.2.0` (21,062,377 bytes, SHA-256 `6b8c1cb5bc93bedfc7c61435c4e1ab6e688a242dc702a394628d9a9801edb78d`, the checksum change 0165 recorded).

```sh
tests/formal/tokens/run.sh <path-to-org.alloytools.alloy.dist.jar> <output-dir> [command-pattern]
```

The runner prints one line per command. For a `check`, `UNSAT` means no counterexample exists within the scope and `SAT` means Alloy found one, which `<output-dir>/solutions` holds as a trace. For a `run`, `SAT` means the scenario exists. The command pattern selects commands by name, for example `'P3_*'` or `'show_*'`. `ALLOY_NAME` names the container, so that a run can be stopped with `docker kill`.

The default solver is SAT4J, which runs on every platform. The native solvers ship for `linux/amd64` only; set `ALLOY_SOLVER=glucose ALLOY_PLATFORM=linux/amd64` to use glucose under emulation.

## Properties

| Assertion | Property | Rule |
| :-- | :-- | :-- |
| `P1_rule_a` | Each requested value is canonical and granted by the subject's scope. | §13.3 rule (a) |
| `P1_no_broader_than_subject` | No token is broader than its subject token, by the tools it admits. | §13.3 rule (a) |
| `P1_impersonation_no_broader_than_caller` | An impersonation bearer is no broader than the caller's token. | §13.3 **Platform-admin impersonation.** rule 1 (b) |
| `P1_no_broader_than_lineage_parent` | No token is broader than the token its `parent_jti` names. | §13.3 **Lineage of derived tokens.**, 0167 TF-4 |
| `P2_tenant_preserved` | A derived token has its subject's, caller's, and actor's tenant. | §13.3 **Tenant-scope enforcement** |
| `P2_cross_tenant_only_by_impersonation` | Only a platform-admin impersonation issues a token in another tenant. | §13.3 **Platform-admin impersonation.** |
| `P3_cascade_reaches_lineage`, `P3_nothing_outside_lineage`, `P3_rotation_revokes_only_its_subject` | A revocation request revokes its root and every lineage descendant, and nothing else but the impersonation rows that the lineage started; a rotation revokes only the token it replaces. | §13.3 **Lineage of derived tokens.**, **Token rule properties.** item 3 |
| `P3_derived_sm9` | A revocation request reaches every token derived by narrowing or child minting. | SM-9 |
| `P3_derived_through_rotation` | As above, with a rotation standing in for the token it replaced. | SM-7 read with SM-9 |
| `P3_derived_impersonation` | A revocation request reaches the impersonation bearers started with a token of the root's derivation. | §13.3 rule 7, 0167 TF-2 |
| `P3_every_lineage_root_revocable` | Every token with an accepted lineage descendant can be named as a revocation root. | §13.3 **Token rule properties.** item 3, 0167 TF-3 |
| `P4_revocation_authority` | A step revokes a token only for a user who holds a live administrator token, or a live token carrying the identity of the token, of one of its lineage ancestors, or of the lineage of an impersonation bearer's impersonator link. | SM-11, §11.4 |
| `P4_revoked_caller_cannot_revoke` | A revoked caller cannot revoke. | SM-11 |
| `P5_no_identity_escalation` | No operation gives a user a token of another identity that is broader than a token of that identity the user already held. | §13.3, SM-10 |
| `P5_actor_is_caller` | A child's actor token belongs to the caller. | SM-10 |
| `P7_child_depth_and_act`, `P7_exchange_keeps_depth_and_act`, `P7_depth_monotone_along_lineage`, `P7_depth_not_below_delegator`, `P7_delegated_token_names_actor` | A child's depth is its actor's plus one and its `act` names the actor; every other exchange keeps the subject's depth and `act`; depth never falls along the lineage nor below the token rule (b) compares with; a delegated token names its delegator. | §13.3 parameter table, claim table, rule (b) (0167 TF-6 and TF-7) |
| `P8_revoked_caller_cannot_mint` | A revoked token authenticates no mint. | §13.3 step (1a), 0167 TF-8 |
| `P8_invalidated_user_refused` | No exchange or child mint accepts a token of an invalidated user, no impersonation starts for or by one, and no revocation request accepts such a caller. | §13.3 step (1a), rule 1 (c), 0168 TF-4 (FM-16) |
| `P9_lifetime_bounded_by_subject_and_actor`, `P9_impersonation_bounded_by_caller`, `P9_lifetime_bounded_by_lineage_parent` | No token outlives the tokens it was issued from. | §13.3 **`exp` granularity and parent-expiry handling.**, rule 1 (b) |
| `P10_full_revoke_reaches_delegations` | After a full revoke of a user, no live token with a row in the tenant carries the user's identity, names the user in `act`, or descends from a token of the user; after one by a platform-admin, no impersonation bearer the user started is live. | §13.3 **Token rule properties.** item 10, §11.4 step 5, 0168 TF-3 |
| `P11_not_before_refused` | While `tokens_not_before` is set, no covered token issued at or before it is accepted. | 0195 O25 (c) step 2 |
| `P11_lost_revocation_not_accepted` | No token whose revocation a restore rolled back is accepted afterwards. | 0195 O25 (c) step 2, sub-choice B9 (i) |
| `P11_tnb_monotone` | `tokens_not_before` never moves back. | 0195 O25 (c) step 2 |
| `P12_use_within_ceiling` | A request exercises no tool outside its account's ceiling. | 0195 O29 (2) |
| `P12_issued_within_ceiling` | The Token Service issues no token above its account's ceiling. | 0195 O29 (2) |
| `P12_impersonation_within_caller_effective` | An impersonation bearer is no broader than the caller's effective scope. | 0195 O29 (1) |
| `P12_impersonation_within_impersonator_ceiling` | A request on an impersonation bearer exercises no tool outside the impersonating account's current ceiling, so a lowered ceiling takes effect on the next request. | 0195 O29 (1) and (2) |
| `P13_no_escalation_by_account_write` | A role row write or deletion gives the target account's tokens no tool that neither they nor the writer had. | 0195 O29 (3) |
| `P13_no_escalation_of_other_account` | As above, for a write or deletion of another account's row. | 0195 O29 (3) |
| `P13_own_ceiling_not_raised` | No caller raises or removes its own ceiling. | 0195 O29 (3) |
| `O3_revocation_reaches_successors` | Revoking a token revokes every token rotated or derived from it. | 0164 decision 10 |
| `O3_leak_holder_revokes_owner_successor` (run) | A user other than the owner, with no administrator token, revokes the successor the owner holds of a token the owner rotated away from. | 0164 decision 10, the behaviour it accepted |
| `O3_leak_holder_keeps_successor` (run) | A holder of a leaked token rotates it, the owner revokes the leaked token, and the holder's successor stays live. | 0164 decision 10 |
| `O4_revocation_bounded_by_holding` | A revocation request revokes only tokens the presenting user holds, their lineage descendants, and the impersonation rows they started. | 0164 open decision O4, option (a) |

The model keeps the properties whose counterexamples the owner decided, as the record, and their commands carry the prefix `X_`: `O3_revoking_replaced_token_spares_successor` (CX-2, 0164 decision 10), `O4_narrow_caller_revokes_only_narrower` (CX-13, 0164 decision 11), `P5_other_identity_strictly_narrower` and `P5_child_other_identity_strictly_narrower` (CX-7, 0167 decision 5), `P7_depth_not_below_subject` (CX-8 under its old reading, 0167 decision 6), and `P3_derived_child_subject` (CX-12, 0164 decision 8). They are not rerun.

## Commands

Every command runs under `RotEdge`. A command whose name ends in `_all` runs under `NbfAll`, one whose name ends in `_parow` runs under `RowsPA`, and every other command runs under `NbfLenny` and `RowsNoPA`. Each `check` command is named `<property>_edge`. The witnesses (`show_*` and `F_show_rowless_root_revoked`), the scenario runs, and the base checks use a scope of up to 3 users, 2 tenants, 6 tokens, 6 instants, and 6 operations (7 states, `1..7 steps`), with a 4-bit integer width for depth and expiry. `R_rotate_unrestricted_under_ceiling` is a `run` that asks whether an account with a ceiling can rotate a token whose scope is absent. The commands named `L_*` check properties at up to 4 users, 2 tenants, 8 tokens, 8 instants, and 8 operations (9 states); they are for a machine other than the shared workstation, because change 0165 recorded runs of 45 minutes and 48 hours for some of them.

## Results

The runs of 2026-12-02 and 2026-12-03 used Alloy 6.2.0 with SAT4J, in the container `run.sh` starts, on the shared workstation under its lock, one command at a time, with each command stopped at one hour. Each time below is the wall time of one command and includes about 5 seconds to start the container. Every command ran at the base scope under `RotEdge`, and under `NbfLenny` and `RowsNoPA` unless its name ends in `_all` (`NbfAll`) or `_parow` (`RowsPA`). The witnesses ran again on the final model, after the encoding of the child mint's actor bound was corrected to match `tokenexchange.checkActorCoversChild` and the `RowsPA` variant was added; the checks that ran before the correction found no counterexample, and the correction only removes behaviours, so their results stand. The first run of `P1_no_broader_than_lineage_parent_edge` found a counterexample that came from the uncorrected encoding, an actor whose scope does not parse, and the rerun holds.

| Command | Time | Result |
| :-- | --: | :-- |
| Every witness (`show_*`, `F_show_rowless_root_revoked`) except the next two rows | 5 s each | found |
| `show_impersonation_under_ceiling` | 5 s | impossible (see finding 1) |
| `show_impersonation_under_ceiling_parow` | 5 s | found |
| `R_rotate_unrestricted_under_ceiling` | 5 s | impossible (see finding 2) |
| `P1_rule_a_edge` | 25 s | holds |
| `P1_no_broader_than_subject_edge` | 21 s | holds |
| `P1_impersonation_no_broader_than_caller_edge` | 20 s | holds |
| `P1_impersonation_no_broader_than_caller_edge_parow` | 16 s | holds |
| `P1_no_broader_than_lineage_parent_edge` | 135 s | holds |
| `P2_tenant_preserved_edge` | 35 s | holds |
| `P2_cross_tenant_only_by_impersonation_edge` | 10 s | holds |
| `P3_cascade_reaches_lineage_edge` | 5 s | holds |
| `P3_nothing_outside_lineage_edge` | 5 s | holds |
| `P3_rotation_revokes_only_its_subject_edge` | 5 s | holds |
| `P3_derived_sm9_edge` | 66 s | holds |
| `P3_derived_through_rotation_edge` | 3,601 s | not finished: stopped at one hour |
| `P3_derived_impersonation_edge` | 537 s | holds |
| `P3_every_lineage_root_revocable_edge` | 547 s | holds |
| `P4_revocation_authority_edge` | 40 s | holds |
| `P4_revoked_caller_cannot_revoke_edge` | 10 s | holds |
| `P5_no_identity_escalation_edge` | 35 s | holds |
| `P5_actor_is_caller_edge` | 50 s | holds |
| `P7_child_depth_and_act_edge` | 75 s | holds |
| `P7_exchange_keeps_depth_and_act_edge` | 61 s | holds |
| `P7_depth_monotone_along_lineage_edge` | 85 s | holds |
| `P7_depth_not_below_delegator_edge` | 146 s | holds |
| `P7_delegated_token_names_actor_edge` | 20 s | holds |
| `P8_revoked_caller_cannot_mint_edge` | 5 s | holds |
| `P8_invalidated_user_refused_edge` | 35 s | holds |
| `P9_lifetime_bounded_by_subject_and_actor_edge` | 161 s | holds |
| `P9_impersonation_bounded_by_caller_edge` | 50 s | holds |
| `P9_lifetime_bounded_by_lineage_parent_edge` | 131 s | holds |
| `P10_full_revoke_reaches_delegations_edge` | 2,340 s | holds |
| `P11_not_before_refused_edge` | 5 s | holds |
| `P11_lost_revocation_not_accepted_edge` | 5 s | fails (finding 3) |
| `P11_lost_revocation_not_accepted_edge_all` | 10 s | holds |
| `P11_tnb_monotone_edge` | 5 s | holds |
| `P12_use_within_ceiling_edge` | 5 s | holds |
| `P12_use_within_ceiling_edge_parow` | 5 s | holds |
| `P12_issued_within_ceiling_edge` | 5 s | holds |
| `P12_impersonation_within_caller_effective_edge` | 10 s | holds |
| `P12_impersonation_within_caller_effective_edge_parow` | 15 s | holds |
| `P12_impersonation_within_impersonator_ceiling_edge` | 5 s | fails (finding 4) |
| `P13_no_escalation_by_account_write_edge` | 5 s | fails (finding 5) |
| `P13_no_escalation_of_other_account_edge` | 5 s | fails (finding 5) |
| `P13_no_escalation_of_other_account_edge_parow` | 5 s | fails (finding 5) |
| `P13_own_ceiling_not_raised_edge` | 5 s | holds |
| `O3_revocation_reaches_successors_edge` | 90 s | holds |
| `O4_revocation_bounded_by_holding_edge` | 5 s | holds |
| `O3_leak_holder_revokes_owner_successor_edge` (run) | 5 s | found, the behaviour 0164 decision 10 accepted |
| `O3_leak_holder_keeps_successor_edge` (run) | 5 s | impossible |

Not run: the `X_` commands, whose counterexamples the owner decided, and the `L_` commands, which are for another machine. `P3_derived_through_rotation_edge` did not finish within the hour; change 0165 recorded about 35 minutes for it on the smaller model, and it is listed for the owner's other machine with the `L_` commands.

### Findings

1. **A platform-admin account has no ceiling.** The ceiling is a field of the platform-managed role row, a row replaces the token's `roles` claim, and the role route of §15.1 does not accept `platform-admin`. A platform-admin therefore holds its role only through its token's claim and has no row, so no ceiling bounds it, and `show_impersonation_under_ceiling` is impossible. Under `RowsPA`, where a seeded row may name `platform-admin` as 0149 TP5 would, the scenario exists and the impersonation checks hold. It concerns 0195 O29 (2) and its dependency on 0149.
2. **An account with a ceiling cannot rotate an unrestricted token.** Under the reading that the Token Service refuses to issue a token whose scope is above the issued token's account ceiling, a request without `scope` on a subject whose scope is absent is refused unless the ceiling admits every tool, so such an account can neither rotate nor copy its token. The text does not say whether the Token Service refuses the request or issues the intersection, nor whose ceiling applies on an exchange by another caller or a child mint. It concerns 0195 O29 (2).
3. **A restore revives a revoked upstream ID token** (`P11_lost_revocation_not_accepted_edge`). alice in acme holds an upstream OIDC ID token U, which has no `issued_tokens` row. She sends a recursive-revocation request naming U, which records U's row as revoked. Postgres is restored to a point before that request, which rolls the row back, and the catch-up sets `tokens_not_before`. The gateway then accepts U again, because catch-up step 2 lists the verifiers of Lenny-issued JWTs and U is not one. Under `NbfAll`, where the comparison also covers upstream ID tokens, the check holds. It concerns 0195 O25 (c), catch-up step 2.
4. **An impersonation bearer escapes a lowered ceiling** (`P12_impersonation_within_impersonator_ceiling_edge`). carol, a platform-admin in acme with no row, impersonates a user in globex; the bearer carries her effective scope, which is unrestricted. carol then writes her own row with the ceiling `tools:me:scale` (a lowering, which O29 (3) permits). A request on the bearer then exercises `(D1, Write)`, outside carol's ceiling, because the gateway intersects the bearer with the target account's ceiling and not with the impersonator's, so "a lowered ceiling takes effect on the next request" does not hold for a bearer already minted. It concerns 0195 O29 (1) and (2).
5. **Deleting a row raises an account above the deleter's effective scope** (`P13_no_escalation_by_account_write_edge`, `P13_no_escalation_of_other_account_edge`). The `DELETE` route of §15.1 reverts an account to its OIDC-derived role, and O29 (3) forbids only removing one's own ceiling by deletion. In the first trace, bob's ID token claims `platform-admin` and his row downgrades him to `tenant-admin` with no ceiling; bob deletes his own row and regains `platform-admin` and the impersonation tool. In the second, carol's row downgrades her to `user`; bob, a platform-admin whose token carries only `tools:me:write`, deletes carol's row, and carol regains tools that bob's effective scope does not hold. The same path removes a ceiling another administrator set. The check also fails under `RowsPA`. It concerns 0195 O29 (3).
