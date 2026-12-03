/*
 * Token rules of the Token Service and its neighbours, as an Alloy 6 model.
 *
 * The model states the token rules of the end state of the decided designs,
 * as "Validation owed" in changes/0195-retire-lenny-ops/steps.md asks:
 *
 * - the rules of section 13.3 (Credential Flow) as built where no decided
 *   change alters them, which are the rules of change 0164 with its rotation
 *   edge (decision 10), the rules change 0167 changed, and the fixes of
 *   change 0168 (F1, TOKX-I20 where a sequential model can state it, F2,
 *   and FM-16), with the scope grammar of section 25.1, the impersonation
 *   rules, and step 5 of the full revoke in section 11.4;
 * - without the playground mint, which change 0196 removes (WP-8);
 * - with the deployment-wide tokens_not_before of change 0195 O25 (c),
 *   catch-up step 2;
 * - with the scope rules for every caller of change 0195 O29 (LR-11): the
 *   optional account ceiling, the effective scope of a minted impersonation
 *   bearer, and the refusal of an escalating role or ceiling write.
 *
 * README.md in this directory maps each predicate to the rule it encodes
 * and each assertion to the property it checks.
 *
 * Time is a sequence of states (Alloy 6 temporal mode). Each step is one
 * operation or a stutter. Token attributes are static fields: a token atom
 * exists in every state, and its attributes are fixed when an operation
 * issues it. Wall-clock time, which the issued-at comparison needs, is a
 * separate ordered set of instants (Time).
 */
module tokens

open util/ordering[Time] as TO

/* ------------------------------------------------------------------ */
/* Identities, tenants, roles, and token metadata                      */
/* ------------------------------------------------------------------ */

/* An instant of the wall clock, as an ordinal. */
sig Time {}

/* A tenant holds the platform-managed rows of its accounts (section 10.2
 * Role assignment:, extended by 0195 O29 with scopeCeiling) and the user
 * invalidation levels of section 11.4. An account is a (tenant, sub) pair. */
sig Tenant {
  var inval: set User,                 /* a hard disable or a full revoke */
  var row: set User,                   /* accounts with a platform-managed row */
  var rowRole: User -> lone Role,      /* the row's role; none is `user` */
  var rowCeil: User -> Value           /* the row's scopeCeiling; none is absent */
}

/* A user is an identity, the `sub` of a token. A user may hold tokens of
 * other users (a leaked token, a token derived from another user's token). */
sig User {
  var holds: set Token
}

abstract sig Role {}
one sig TenantAdmin, PlatformAdmin extends Role {}

abstract sig Typ {}
/* UserBearer is user_bearer; Other stands for service_token and
 * session_capability; A2A is a2a_delegation. */
one sig UserBearer, Other, A2A extends Typ {}

abstract sig CType {}
one sig Human, Agent extends CType {}

/* How a token was issued. Root is a token no modelled exchange issued: an
 * upstream OIDC ID token, or a Lenny token the gateway minted outside
 * /v1/oauth/token (the bootstrap admin credential, a service-account
 * credential). */
abstract sig Kind {}
one sig Root, Rotation, Narrow, Child, Imperson extends Kind {}

/* ------------------------------------------------------------------ */
/* Scope grammar (section 25.1)                                        */
/* ------------------------------------------------------------------ */

/* The closed taxonomy, reduced to two domains. */
abstract sig Domain {}
one sig D1, D2 extends Domain {}

/* Read and Write are the generic actions; Scale is a specific tool name. */
abstract sig Action {}
one sig Read, Write, Scale extends Action {}

/* Scope values: tools:*, tools:<d>:*, tools:<d>:<a>, and one value the
 * canonical form refuses (such as the raw OAuth value `openid`). */
abstract sig Value {}
one sig AllTools, Bad extends Value {}
abstract sig Wild extends Value { wd: one Domain }
abstract sig Exact extends Value { ed: one Domain, ea: one Action }
one sig W1, W2 extends Wild {}
one sig E1r, E1w, E1s, E2r, E2w, E2s extends Exact {}

fact valueTable {
  W1.wd = D1 and W2.wd = D2
  E1r.ed = D1 and E1r.ea = Read
  E1w.ed = D1 and E1w.ea = Write
  E1s.ed = D1 and E1s.ea = Scale
  E2r.ed = D2 and E2r.ea = Read
  E2w.ed = D2 and E2w.ea = Write
  E2s.ed = D2 and E2s.ea = Scale
}

/* The tools a scope claim admits at the scope gates (section 25.1
 * Matching.). An absent claim (no values) and tools:* admit every tool. A
 * claim with a value the canonical form refuses admits none, because the
 * gates refuse a claim that does not parse. The same reading applies to a
 * scopeCeiling, which is absent when it has no values. */
fun auth[S: set Value]: Domain -> Action {
  (no S) => Domain -> Action
  else (Bad in S) => (none -> none)
  else (AllTools in S) => Domain -> Action
  else ((S & Wild).wd -> Action) + { d: Domain, a: Action | some e: S & Exact | e.ed = d and e.ea = a }
}

/* A claim S grants a requested value v (section 13.3 rule (a) with section
 * 25.1 Matching.): v is canonical, and S is absent, or S parses and contains
 * tools:*, v itself, or the wildcard of v's domain. A requested domain
 * wildcard is granted only by itself or tools:*. */
pred grantsV[S: set Value, v: Value] {
  v != Bad
  (no S) or (Bad not in S and (AllTools in S or v in S
     or (v in Exact and v.ed in (S & Wild).wd)))
}

pred grantsAll[S, R: set Value] { all v: R | grantsV[S, v] }

/* The subject's scope as the strictly-narrower comparison reads it: an absent
 * claim counts as tools:*, and tools:* counts as every domain wildcard. */
fun expandEff[S: set Value]: set Value {
  let e = ((no S) => AllTools else S) |
    (e - AllTools) + ((AllTools in e) => Wild else none)
}

/* Strictly narrower, as section 13.3 Client authentication on
 * /v1/oauth/token. defines it: a non-empty request the subject grants that
 * does not grant every value of the subject's expanded scope. */
pred strictSyn[R, S: set Value] {
  some R
  Bad not in R
  grantsAll[S, R]
  not grantsAll[R, expandEff[S]]
}

/* Strictly narrower by the tools the two claims admit. */
pred strictSem[R, S: set Value] {
  auth[R] in auth[S]
  not (auth[S] in auth[R])
}

/* The value-level intersection of a token's scope with a ceiling, the
 * effective scope a minted bearer carries (0195 O29): an absent side counts
 * as unrestricted, and otherwise the values of each side that the other
 * grants, as scopes.Set.Intersect computes. */
fun meet[S, A: set Value]: set Value {
  (no A) => S
  else (no S) => A
  else ({ g: S | grantsV[A, g] } + { g: A | grantsV[S, g] })
}

/* The tools each role permits, reduced. A principal with no role is a
 * `user`. The route tags of the modelled admin operations are three tools:
 * a full revoke is (D1, Scale), a role or ceiling write is (D2, Write), and
 * the impersonation mint is (D2, Scale), which only platform-admin holds. */
fun userTools: Domain -> Action { D1 -> (Read + Write) + D2 -> Read }
fun taTools: Domain -> Action { D1 -> Action + D2 -> (Read + Write) }
fun roleTools[R: set Role]: Domain -> Action {
  (PlatformAdmin in R) => Domain -> Action
  else (TenantAdmin in R) => taTools
  else userTools
}

/* ------------------------------------------------------------------ */
/* Tokens                                                              */
/* ------------------------------------------------------------------ */

sig Token {
  tenant: one Tenant,
  sub: one User,
  scope: set Value,          /* no values: the claim is absent */
  roles: set Role,           /* the roles claim */
  typ: one Typ,
  ctype: lone CType,         /* an upstream ID token may carry none */
  depth: one Int,            /* delegation_depth */
  act: lone User,            /* the sub of the act claim */
  exp: one Int,              /* expiry, as an ordinal */
  iat: lone Time,            /* issued-at; a root may carry none */
  kind: one Kind,
  /* the issued_tokens row */
  parent: lone Token,        /* parent_jti */
  actSub: lone User,         /* act_sub */
  /* the tokens the issuing request presented; for an impersonation bearer,
   * caller is also the impersonator link (impersonator_tenant_id and
   * impersonator_jti) */
  subj: lone Token,          /* subject_token */
  actor: lone Token,         /* actor_token */
  caller: lone Token         /* the Authorization bearer */
}

/* Tokens with no issued_tokens row: upstream ID tokens, and Lenny roots the
 * platform did not record. A revocation request records a row for such a
 * root, which the model shows as the token entering Revoked. */
sig Rowless in Token {}

/* Upstream OIDC ID tokens, which the identity provider signs. Every other
 * token is a Lenny-issued JWT. */
sig Upstream in Token {}

fun IMP: set Token { kind.Imperson }

fact staticShape {
  all t: Token | t.depth >= 0 and t.exp >= 0
  /* roots */
  all t: kind.Root {
    no t.parent and no t.actSub and no t.act
    t.depth = 0
    no t.subj and no t.actor and no t.caller
    t.typ in UserBearer + Other
  }
  /* every token an operation issues carries iat */
  all t: Token - kind.Root | some t.iat
  Rowless in kind.Root
  Upstream in Rowless
  /* lineage never forms a cycle */
  no t: Token | t in t.^parent
}

/* ------------------------------------------------------------------ */
/* State                                                               */
/* ------------------------------------------------------------------ */

var sig Issued in Token {}
var sig Revoked in Token {}
/* Tokens whose revocation a restore rolled back. */
var sig Lost in Token {}

/* The wall clock and the deployment-wide tokens_not_before. */
one sig Clock {
  var now: one Time,
  var tnb: lone Time
}

/* tokens_not_before covers Lenny-issued JWTs (NbfLenny), as 0195 O25 (c)
 * step 2 lists the verifiers, or also upstream ID tokens (NbfAll). */
abstract sig NbfMode {}
one sig NbfLenny, NbfAll extends NbfMode {}

/* The lineage a rotation records. 0164 decision 10 chose RotEdge, the rule
 * as built; RotCut and RotInherit are the variants change 0165 compared. */
abstract sig RotMode {}
one sig RotCut, RotInherit, RotEdge extends RotMode {}

/* A platform-managed row may name tenant-admin alone (RowsNoPA), as the
 * role route of section 15.1 allows, or also platform-admin (RowsPA), as a
 * seeded row of the operator tenant would under 0149 TP5, which is not
 * decided. Under RowsNoPA a platform-admin account has no row, so it has no
 * ceiling. */
abstract sig RowMode {}
one sig RowsNoPA, RowsPA extends RowMode {}

one sig Config { rot: one RotMode, nbf: one NbfMode, rows: one RowMode }

fact accountShape {
  always all n: Tenant {
    n.rowRole in n.row -> (TenantAdmin + ((Config.rows = RowsPA) => PlatformAdmin else none))
    n.rowCeil in n.row -> (Value - Bad)
  }
}

fact init {
  Issued in kind.Root
  no Revoked
  no Lost
  no inval
  no Clock.tnb
  all t: Issued | some t.iat implies TO/lte[t.iat, Clock.now]
  holds = { u: User, t: Token | t in Issued and t.sub = u }
}

pred live[t: Token] { t in Issued and t not in Revoked }

pred fresh[i: Token] { i not in Issued and Issued' = Issued + i }

/* The account's row and its ceiling, read in the current state. */
fun rolesOf[t: Token]: set Role {
  (t.sub in t.tenant.row) => t.sub.(t.tenant.rowRole) else t.roles
}
fun ceilOf[t: Token]: set Value { t.sub.(t.tenant.rowCeil) }

/* The effective scope (0195 O29): the token's scope intersected with its
 * account's ceiling, an absent claim and an absent ceiling counting as
 * unrestricted. authority adds the role. */
fun effAuth[t: Token]: Domain -> Action { auth[t.scope] & auth[ceilOf[t]] }
fun authority[t: Token]: Domain -> Action { roleTools[rolesOf[t]] & effAuth[t] }

/* tokens_not_before (0195 O25 (c) step 2): a covered token is refused when
 * it carries no iat, or its iat is at or before tokens_not_before plus the
 * clock-skew allowance, which is one instant. */
pred covered[t: Token] { Config.nbf = NbfAll and Config.rows = RowsNoPA or t not in Upstream }
pred nbfOK[t: Token] {
  covered[t] implies (some t.iat and (no Clock.tnb or TO/gt[t.iat, Clock.tnb.TO/next]))
}

/* A verifier accepts the token: it is not revoked and passes
 * tokens_not_before. */
pred ok[t: Token] { live[t] and nbfOK[t] }

/* The gateway also refuses a bearer whose scope claim does not parse. */
pred gwOK[t: Token] { ok[t] and Bad not in t.scope }

/* The user of the token's account carries no invalidation level (FM-16). */
pred notInval[t: Token] { t.sub not in t.tenant.inval }

/* The caller token of a request on /v1/oauth/token: verified, live (step
 * (1a), change 0167 TF-8), and its user not invalidated (0168 TF-4). */
pred tsCaller[c: Token] { ok[c] and notInval[c] }

pred acctSame { inval' = inval and row' = row and rowRole' = rowRole and rowCeil' = rowCeil }
pred clockSame { Clock.now' = Clock.now and Clock.tnb' = Clock.tnb }

/* ------------------------------------------------------------------ */
/* Operations                                                          */
/* ------------------------------------------------------------------ */

/* An identity provider issues an ID token to a user, or the gateway mints
 * a Lenny root outside /v1/oauth/token. */
pred signIn[u: User, t: Token] {
  t.kind = Root and t.sub = u and t.iat = Clock.now
  fresh[t]
  Revoked' = Revoked and Lost' = Lost
  holds' = holds + u -> t
  acctSame and clockSame
}

/* The caller's identity differs from the subject's (section 13.3 Client
 * authentication on /v1/oauth/token.): another sub, or another caller_type
 * when both tokens carry one. */
pred differentCaller[c, s: Token] {
  c.sub != s.sub or (some c.ctype and some s.ctype and c.ctype != s.ctype)
}

/* Rule (a): a request without scope receives the subject's scope; a request
 * with scope names canonical values the subject grants. The issued scope
 * stands for the requested scope. */
pred scopeRule[s, i: Token] {
  i.scope = s.scope
  or (some i.scope and Bad not in i.scope and grantsAll[s.scope, i.scope])
}

/* The Token Service refuses to issue a token above its account's ceiling
 * (0195 O29 (2)). The account is the issued token's (tenant, sub). */
pred withinCeiling[i: Token] { auth[i.scope] in auth[ceilOf[i]] }

/* A subject or actor token of a mint: live and verified, not an
 * impersonation bearer (step (1a)), and its user not invalidated. */
pred mintSource[t: Token] { live[t] and nbfOK[t] and t not in IMP and notInval[t] }

/* An exchange without an actor_token: self-rotation, narrowing or copying by
 * the subject's own principal, or an exchange by another caller. The
 * subject is a Lenny-issued token, the issued token copies the subject's
 * act claim (0167 TF-7), and a rotation is detected as tokenservice does:
 * the caller token is the subject token and the issued scope equals the
 * subject's (audience is not modelled and taken as unchanged). */
pred exchange[u: User, c, s, i: Token] {
  c + s in u.holds
  tsCaller[c]
  mintSource[s] and s not in Upstream
  c.tenant = s.tenant
  fresh[i]
  i.tenant = s.tenant and i.sub = s.sub and i.ctype = s.ctype
  i.typ = s.typ and i.depth = s.depth and i.act = s.act
  i.roles in s.roles
  i.exp =< s.exp and i.iat = Clock.now
  i.subj = s and no i.actor and i.caller = c
  i not in Rowless
  scopeRule[s, i]
  withinCeiling[i]
  differentCaller[c, s] implies strictSyn[i.scope, s.scope]
  (c = s and i.scope = s.scope) => {
    /* a rotation revokes the token it replaces, when it has a row */
    i.kind = Rotation
    rotationLineage[s, i]
    Revoked' = Revoked + (s - Rowless)
  } else {
    /* every other exchange records the subject as parent */
    i.kind = Narrow and i.parent = s and no i.actSub
    Revoked' = Revoked
  }
  Lost' = Lost
  holds' = holds + u -> i
  acctSame and clockSame
}

/* The lineage a rotation records, in each variant:
 * - RotCut, decision 7 of 0164 as first written: no parent and no act_sub.
 * - RotInherit, 0164.S1 revision 3: the replaced token's own parent_jti and
 *   act_sub.
 * - RotEdge, 0164 decision 10, the rule as built: the replaced token is the
 *   parent, and act_sub is null. */
pred rotationLineage[s, i: Token] {
  Config.rot = RotCut implies (no i.parent and no i.actSub)
  Config.rot = RotInherit implies (i.parent = s.parent and i.actSub = s.actSub)
  Config.rot = RotEdge implies (i.parent = s and no i.actSub)
}

/* An a2a_delegation child mint: subject_token plus actor_token. The actor's
 * sub equals the caller's, a subject whose sub differs from the actor's is
 * narrowed strictly, and the actor's scope grants the child's scope (0167
 * TF-4), where a child with no scope value is granted only by an actor whose
 * scope grants tools:*, as tokenexchange.checkActorCoversChild decides, so an
 * actor scope that does not parse grants none. */
pred childMint[u: User, c, s, a, i: Token] {
  c + s + a in u.holds
  tsCaller[c]
  mintSource[s] and s not in Upstream
  mintSource[a]
  a.sub = c.sub
  c.tenant = s.tenant and a.tenant = s.tenant
  fresh[i]
  i.tenant = s.tenant and i.sub = s.sub and i.ctype = s.ctype
  i.typ = A2A and i.depth = plus[a.depth, 1] and i.act = a.sub
  i.roles in s.roles
  i.exp =< s.exp and i.exp =< a.exp and i.iat = Clock.now
  i.subj = s and i.actor = a and i.caller = c
  i not in Rowless
  scopeRule[s, i]
  grantsAll[a.scope, i.scope]
  (no i.scope) implies grantsV[a.scope, AllTools]
  withinCeiling[i]
  s.sub != a.sub implies strictSyn[i.scope, s.scope]
  i.kind = Child and i.parent = a and i.actSub = a.sub
  Revoked' = Revoked and Lost' = Lost
  holds' = holds + u -> i
  acctSame and clockSame
}

/* The active impersonation rows whose impersonator link names one of the
 * tokens d (section 13.3 Platform-admin impersonation. rule 7). */
fun linkedImp[d: set Token]: set Token { { t: Issued & IMP | t.caller in d } }

/* A revocation request accepts its subject_token: issued and verified as a
 * caller token, with or without an issued_tokens row (0167 TF-3). */
pred subjectAccepted[s: Token] { s in Issued and nbfOK[s] }

/* The recursive-revocation request. The caller is the subject's own user or
 * holds an administrator role, its token is live, and its user is not
 * invalidated (0168 TF-4); a revoked root still cascades, and a root
 * without a row is recorded and cascades (0167 TF-3). The impersonation
 * step revokes the impersonation rows that the root's lineage started
 * (0167 TF-2, 0168 TF-5). The caller is checked before the step, so a
 * caller that the step revokes is accepted (0168 F1). */
pred revokeReq[u: User, c, s: Token] {
  c + s in u.holds
  tsCaller[c]
  c.tenant = s.tenant
  c.sub = s.sub or some rolesOf[c]
  subjectAccepted[s]
  Issued' = Issued
  let d = s.*~parent & Issued | Revoked' = Revoked + d + linkedImp[d]
  Lost' = Lost
  holds' = holds
  acctSame and clockSame
}

/* Platform-admin impersonation (section 13.3 Platform-admin impersonation.
 * rule 1). The caller passes the gateway's scope check for the route (0195
 * O29 (1)); neither the caller's user nor the target's is invalidated (rule
 * 1 (c)); the bearer expires with the caller's bearer and its row names the
 * caller's bearer (0167 TF-2); and it carries the caller's effective scope
 * (0195 O29 (1)). The target's tenant, sub, and roles are the request's. */
pred impersonate[u: User, c, i: Token] {
  c in u.holds
  gwOK[c] and c not in IMP
  PlatformAdmin in rolesOf[c]
  (D2 -> Scale) in effAuth[c]
  notInval[c]
  fresh[i]
  notInval[i]
  i.kind = Imperson and i.scope = meet[c.scope, ceilOf[c]]
  i.typ = UserBearer and i.ctype = Human and i.depth = 0 and no i.act
  no i.parent and i.actSub = c.sub
  i.caller = c and no i.subj and no i.actor
  i.exp =< c.exp and i.iat = Clock.now
  i not in Rowless
  Revoked' = Revoked and Lost' = Lost
  holds' = holds + u -> i
  acctSame and clockSame
}

/* A full revoke of user x in the caller's tenant (section 11.4 step 5): it
 * records the user's level, seeds its walk with the user's rows and the
 * child rows that name the user in act_sub (0168 TF-3), revokes every row
 * of the seeds' lineage (0167 TF-9), and, for a platform-admin caller, the
 * impersonation bearers x started. A token without a row is not revoked. */
pred fullRevoke[u: User, c: Token, x: User] {
  c in u.holds
  gwOK[c]
  some rolesOf[c]
  (D1 -> Scale) in effAuth[c]
  Issued' = Issued
  let n = c.tenant,
      seeds = { t: Issued - (Rowless - Revoked) | t.tenant = n and (t.sub = x or (t.actSub = x and some t.parent)) } {
    inval' = inval + n -> x
    Revoked' = Revoked
      + ((seeds.*~parent & Issued) - (Rowless - Revoked))
      + ((PlatformAdmin in rolesOf[c]) => { t: Issued & IMP | t.actSub = x } else none)
  }
  row' = row and rowRole' = rowRole and rowCeil' = rowCeil
  Lost' = Lost
  holds' = holds
  clockSame
}

/* A bearer token reaches another user. */
pred leak[u, v: User, t: Token] {
  t in u.holds and u != v and t not in v.holds
  Issued' = Issued and Revoked' = Revoked and Lost' = Lost
  holds' = holds + v -> t
  acctSame and clockSame
}

/* An authenticated client request at the gateway that exercises one tool:
 * the gateway intersects the token's scope with its account's ceiling and
 * applies the role (0195 O29 (1) and (2)). */
pred use[u: User, c: Token, d: Domain, a: Action] {
  c in u.holds
  gwOK[c]
  d -> a in authority[c]
  Issued' = Issued and Revoked' = Revoked and Lost' = Lost
  holds' = holds
  acctSame and clockSame
}

/* The clock advances. */
pred tick {
  some Clock.now.TO/next
  Clock.now' = Clock.now.TO/next and Clock.tnb' = Clock.tnb
  Issued' = Issued and Revoked' = Revoked and Lost' = Lost and holds' = holds
  acctSame
}

/* A restore of Postgres and the catch-up of 0195 O25 (c), as one step. The
 * restore rolls back any token revocations committed after the restore
 * point, which are not journaled (sub-choice B9 (i)). The journaled
 * decisions (user invalidation, role removal, and ceiling lowering) are
 * replayed, so the accounts are unchanged. Step 2 sets tokens_not_before to
 * the larger of its value and the catch-up's time, and the catch-up waits
 * until tokens_not_before plus the allowance has passed before anything
 * serves. */
pred restore {
  some Clock.now.TO/next.TO/next
  Revoked' in Revoked
  Lost' = Lost + (Revoked - Revoked')
  Clock.tnb' = ((no Clock.tnb or TO/lt[Clock.tnb, Clock.now]) => Clock.now else Clock.tnb)
  Clock.now' = Clock.now.TO/next.TO/next
  Issued' = Issued and holds' = holds
  acctSame
}

/* A caller writes the platform-managed row of account (c.tenant, x) with
 * role R (none is `user`) and ceiling C (none is absent). The route needs
 * tenant-admin or platform-admin and its scope tag; a row cannot assign
 * platform-admin (section 15.1); the row grants no more than the caller's
 * effective scope; and the caller cannot raise or remove its own ceiling
 * (0195 O29 (3)). */
pred writeRow[u: User, c: Token, x: User, R: set Role, C: set Value] {
  c in u.holds
  gwOK[c]
  some rolesOf[c]
  (D2 -> Write) in effAuth[c]
  R in TenantAdmin
  Bad not in C
  (roleTools[R] & auth[C]) in effAuth[c]
  x = c.sub implies auth[C] in auth[ceilOf[c]]
  let n = c.tenant {
    row' = row + n -> x
    rowRole' = rowRole - (n -> x -> Role) + (n -> x -> R)
    rowCeil' = rowCeil - (n -> x -> Value) + (n -> x -> C)
  }
  inval' = inval
  Issued' = Issued and Revoked' = Revoked and Lost' = Lost and holds' = holds
  clockSame
}

/* A caller deletes the platform-managed row of account (c.tenant, x), so
 * the account's roles revert to its tokens' roles claims (section 15.1).
 * The caller cannot remove its own ceiling by deleting its row (0195 O29
 * (3)); the text states no other condition. */
pred deleteRow[u: User, c: Token, x: User] {
  c in u.holds
  gwOK[c]
  some rolesOf[c]
  (D2 -> Write) in effAuth[c]
  x in c.tenant.row
  x = c.sub implies no ceilOf[c]
  let n = c.tenant {
    row' = row - n -> x
    rowRole' = rowRole - (n -> x -> Role)
    rowCeil' = rowCeil - (n -> x -> Value)
  }
  inval' = inval
  Issued' = Issued and Revoked' = Revoked and Lost' = Lost and holds' = holds
  clockSame
}

pred skip {
  Issued' = Issued and Revoked' = Revoked and Lost' = Lost and holds' = holds
  acctSame and clockSame
}

/* The operation each step performs and its parameters. Naming the
 * parameters as state, rather than quantifying over them, keeps the
 * translation small; the parameters an operation does not use are free. */
abstract sig Op {}
one sig OpSkip, OpSignIn, OpExchange, OpChild, OpRevoke, OpImperson, OpFull,
  OpLeak, OpUse, OpTick, OpRestore, OpWrite, OpDelete extends Op {}

one sig Step {
  var op: one Op,
  var pu, pv: one User,
  var pc, ps, pa, pi: one Token,
  var pr: set Role,
  var pceil: set Value,
  var pd: one Domain,
  var pact: one Action
}

fact traces {
  always {
    let u = Step.pu, v = Step.pv, c = Step.pc, s = Step.ps, a = Step.pa, i = Step.pi {
      Step.op = OpSkip implies skip
      Step.op = OpSignIn implies signIn[u, i]
      Step.op = OpExchange implies exchange[u, c, s, i]
      Step.op = OpChild implies childMint[u, c, s, a, i]
      Step.op = OpRevoke implies revokeReq[u, c, s]
      Step.op = OpImperson implies impersonate[u, c, i]
      Step.op = OpFull implies fullRevoke[u, c, v]
      Step.op = OpLeak implies leak[u, v, i]
      Step.op = OpUse implies use[u, c, Step.pd, Step.pact]
      Step.op = OpTick implies tick
      Step.op = OpRestore implies restore
      Step.op = OpWrite implies writeRow[u, c, v, Step.pr, Step.pceil]
      Step.op = OpDelete implies deleteRow[u, c, v]
    }
  }
}

/* The tokens a step's operation accepts as a credential: every token a
 * request presents to a verifier. */
fun accepted: set Token {
  (Step.op in OpUse + OpImperson + OpFull + OpWrite + OpDelete) => Step.pc
  else (Step.op in OpExchange + OpRevoke) => Step.pc + Step.ps
  else (Step.op = OpChild) => Step.pc + Step.ps + Step.pa
  else none
}

/* ------------------------------------------------------------------ */
/* Derivation used by the lineage properties                           */
/* ------------------------------------------------------------------ */

/* The non-rotation token a chain of rotations replaces. */
fun base[i: Token]: Token {
  i.*{ r: Token, x: Token | r.kind = Rotation and x = r.subj } & (Token - kind.Rotation)
}

/* Edges from a source token to the token issued from it. */
fun eNarrow: Token -> Token { { x, i: Issued | i.kind = Narrow and x = i.subj } }
fun eChildActor: Token -> Token { { x, i: Issued | i.kind = Child and x = i.actor } }
fun eChildSubject: Token -> Token { { x, i: Issued | i.kind = Child and x = i.subj } }
fun eImperson: Token -> Token { { x, i: Issued | i.kind = Imperson and x = i.caller } }

/* Derivation with rotation cutting the lineage (SM-9 as decided). */
fun cut[E: Token -> Token]: Token -> Token { E }

/* Derivation with a rotation standing in for the token it replaced. */
fun inherit[E: Token -> Token]: Token -> Token {
  E + { x, i: Issued | i.kind = Rotation and x -> base[i] in E }
}

/* ------------------------------------------------------------------ */
/* Properties                                                          */
/* ------------------------------------------------------------------ */

/* P1 Narrowing. */
pred P1_rule_a {
  always all i: Issued - kind.(Root + Imperson) |
    i.scope = i.subj.scope or grantsAll[i.subj.scope, i.scope]
}
pred P1_no_broader_than_subject {
  always all i: Issued - kind.(Root + Imperson) | auth[i.scope] in auth[i.subj.scope]
}
pred P1_impersonation_no_broader_than_caller {
  always all i: Issued & IMP | auth[i.scope] in auth[i.caller.scope]
}
pred P1_no_broader_than_lineage_parent {
  always all i: Issued | some i.parent implies auth[i.scope] in auth[i.parent.scope]
}

/* P2 Tenant. */
pred P2_tenant_preserved {
  always all i: Issued - kind.(Root + Imperson) |
    i.tenant = i.subj.tenant and i.tenant = i.caller.tenant
    and (some i.actor implies i.actor.tenant = i.tenant)
}
pred P2_cross_tenant_only_by_impersonation {
  always all i: Issued & IMP | PlatformAdmin in i.caller.roles and i.actSub = i.caller.sub
}

/* P3 Revocation reach. */
pred P3_cascade_reaches_lineage {
  always (Step.op = OpRevoke implies (Step.ps.*~parent & Issued) in Revoked')
}
pred P3_nothing_outside_lineage {
  always (Step.op = OpRevoke implies
    (Revoked' - Revoked) in Step.ps.*~parent + linkedImp[Step.ps.*~parent])
}
pred P3_rotation_revokes_only_its_subject {
  always ((Step.op = OpExchange and Step.pi.kind = Rotation) implies (Revoked' - Revoked) in Step.ps)
}
pred P3_derived_sm9 {
  always (Step.op = OpRevoke implies
    (Step.ps.^(cut[eNarrow + eChildActor]) & Issued) in Revoked')
}
pred P3_derived_through_rotation {
  always (Step.op = OpRevoke implies
    (Step.ps.^(inherit[eNarrow + eChildActor]) & Issued) in Revoked')
}
/* CX-12, settled by 0164 decision 8; kept, not rerun. */
pred P3_derived_child_subject {
  always (Step.op = OpRevoke implies
    (Step.ps.^(cut[eNarrow + eChildActor + eChildSubject]) & Issued) in Revoked')
}
pred P3_derived_impersonation {
  always (Step.op = OpRevoke implies
    (Step.ps.^(cut[eNarrow + eChildActor + eImperson]) & Issued) in Revoked')
}
/* Every token with an accepted lineage descendant can be named as the
 * subject_token of a revocation request (section 13.3 Token rule
 * properties. item 3, with 0167 TF-3). */
pred P3_every_lineage_root_revocable {
  always all t: Issued | (some d: t.^~parent & Issued | ok[d]) implies subjectAccepted[t]
}

/* P4 Who may revoke. */
/* The presenting user u may revoke t: u holds a live administrator token, or
 * a live token carrying the identity of t, of one of t's lineage ancestors,
 * or, for an impersonation bearer, of its impersonator link's lineage. */
pred mayRevoke[u: User, t: Token] {
  (some h: u.holds | live[h] and some rolesOf[h])
  or (some h: u.holds, x: t.*parent + (t & IMP).caller.*parent |
        live[h] and x.sub = h.sub and x.tenant = h.tenant)
}
pred P4_revocation_authority {
  always all t: Revoked' - Revoked | mayRevoke[Step.pu, t]
}
pred P4_revoked_caller_cannot_revoke {
  always (Step.op = OpRevoke implies live[Step.pc])
}

/* P5 Identity. CX-7 (the first two) is settled by 0167 decision 5; kept,
 * not rerun. */
pred P5_other_identity_strictly_narrower {
  always ((Step.op = OpExchange and differentCaller[Step.pc, Step.ps]) implies
    strictSem[Step.pi.scope, Step.ps.scope])
}
pred P5_child_other_identity_strictly_narrower {
  always ((Step.op = OpChild and Step.ps.sub != Step.pa.sub) implies
    strictSem[Step.pi.scope, Step.ps.scope])
}
pred P5_no_identity_escalation {
  always all i: Issued' - Issued |
    (i.sub != Step.pu and i.kind != Imperson) implies
      some t: Step.pu.holds | t.sub = i.sub and t.tenant = i.tenant and auth[i.scope] in auth[t.scope]
}
pred P5_actor_is_caller {
  always all i: Issued & kind.Child | i.actor.sub = i.caller.sub
}

/* P7 Delegation depth and act. */
pred P7_child_depth_and_act {
  always all i: Issued & kind.Child | i.depth = plus[i.actor.depth, 1] and i.act = i.actor.sub
}
pred P7_exchange_keeps_depth_and_act {
  always all i: Issued & kind.(Rotation + Narrow) | i.depth = i.subj.depth and i.act = i.subj.act
}
pred P7_depth_monotone_along_lineage {
  always all i: Issued | some i.parent implies i.depth >= i.parent.depth
}
/* CX-8 under its old reading; kept, not rerun. */
pred P7_depth_not_below_subject {
  always all i: Issued - kind.(Root + Imperson) | i.depth >= i.subj.depth
}
/* Rule (b) as 0167 TF-6 states it: a child is compared with its actor, and
 * every other exchange with its subject. */
pred P7_depth_not_below_delegator {
  always all i: Issued - kind.(Root + Imperson) |
    (i.kind = Child implies i.depth > i.actor.depth)
    and (i.kind != Child implies i.depth >= i.subj.depth)
}
pred P7_delegated_token_names_actor {
  always all i: Issued | i.depth > 0 implies some i.act
}

/* P8 Revoked tokens and invalidated users. */
pred P8_revoked_caller_cannot_mint {
  always all i: Issued' - Issued | i.kind != Root implies i.caller not in Revoked
}
pred P8_invalidated_user_refused {
  always {
    all i: Issued' - Issued | i.kind in Rotation + Narrow + Child implies
      (all t: i.subj + i.actor + i.caller | notInval[t])
    all i: Issued' - Issued | i.kind = Imperson implies (notInval[i.caller] and notInval[i])
    Step.op = OpRevoke implies notInval[Step.pc]
  }
}

/* P9 Lifetime. */
pred P9_lifetime_bounded_by_subject_and_actor {
  always all i: Issued - kind.(Root + Imperson) |
    i.exp =< i.subj.exp and (some i.actor implies i.exp =< i.actor.exp)
}
pred P9_impersonation_bounded_by_caller {
  always all i: Issued & IMP | i.exp =< i.caller.exp
}
pred P9_lifetime_bounded_by_lineage_parent {
  always all i: Issued | some i.parent implies i.exp =< i.parent.exp
}

/* P10 Full revoke (section 13.3 Token rule properties. item 10). */
pred P10_full_revoke_reaches_delegations {
  always (Step.op = OpFull implies {
    no t: Issued' - Revoked' - Rowless | t.tenant = Step.pc.tenant and
      (t.sub = Step.pv or t.act = Step.pv or (some a: t.^parent | a.sub = Step.pv))
    (PlatformAdmin in rolesOf[Step.pc]) implies
      no t: (Issued' - Revoked') & IMP | t.actSub = Step.pv
  })
}

/* P11 tokens_not_before (0195 O25 (c) step 2). */
/* No covered token issued at or before tokens_not_before is accepted while
 * it is set. */
pred P11_not_before_refused {
  always all t: accepted | (covered[t] and some Clock.tnb) implies
    (some t.iat and TO/gt[t.iat, Clock.tnb])
}
/* No token whose revocation a restore rolled back is accepted afterwards. */
pred P11_lost_revocation_not_accepted {
  always no accepted & Lost
}
/* tokens_not_before never moves back once set. */
pred P11_tnb_monotone {
  always (some Clock.tnb implies (some Clock.tnb' and TO/lte[Clock.tnb, Clock.tnb']))
}

/* P12 Effective scope (0195 O29 (1) and (2)). */
/* A request exercises no tool outside its account's ceiling. */
pred P12_use_within_ceiling {
  always (Step.op = OpUse implies (Step.pd -> Step.pact) in auth[ceilOf[Step.pc]])
}
/* The Token Service issues no token above its account's ceiling. */
pred P12_issued_within_ceiling {
  always all i: Issued' - Issued | i.kind in Rotation + Narrow + Child implies
    auth[i.scope] in auth[ceilOf[i]]
}
/* An impersonation bearer is no broader than the caller's effective scope
 * when it is minted. */
pred P12_impersonation_within_caller_effective {
  always (Step.op = OpImperson implies auth[Step.pi.scope] in effAuth[Step.pc])
}
/* A request on an impersonation bearer exercises no tool outside the
 * current ceiling of the impersonating account, so a lowered ceiling takes
 * effect on the next request. */
pred P12_impersonation_within_impersonator_ceiling {
  always ((Step.op = OpUse and Step.pc in IMP) implies
    (Step.pd -> Step.pact) in auth[ceilOf[Step.pc.caller]])
}

/* P13 Account management (0195 O29 (3)). */
/* A row write or deletion gives the tokens of the target account no tool
 * that neither they nor the writer had. */
pred P13_no_escalation_by_account_write {
  always ((Step.op in OpWrite + OpDelete) implies
    all t: Issued | (t.tenant = Step.pc.tenant and t.sub = Step.pv) implies
      (authority[t])' in authority[t] + authority[Step.pc])
}
/* As above, for a write or deletion of another account's row. */
pred P13_no_escalation_of_other_account {
  always ((Step.op in OpWrite + OpDelete and Step.pv != Step.pc.sub) implies
    all t: Issued | (t.tenant = Step.pc.tenant and t.sub = Step.pv) implies
      (authority[t])' in authority[t] + authority[Step.pc])
}
/* No caller raises or removes its own ceiling. */
pred P13_own_ceiling_not_raised {
  always ((Step.op in OpWrite + OpDelete and Step.pv = Step.pc.sub) implies
    let n = Step.pc.tenant, x = Step.pv |
      auth[x.(n.rowCeil')] in auth[x.(n.rowCeil)])
}

/* 0164 open decisions O3 and O4. */

/* Successor edges: a rotation's replaced token to the token it issued. */
fun succ: Token -> Token { { x, r: Issued | r.kind = Rotation and x = r.subj } }

/* CX-2, accepted by 0164 decision 10 under RotEdge; kept, not rerun. */
pred O3_revoking_replaced_token_spares_successor {
  always (Step.op = OpRevoke implies no (Step.ps.succ & (Revoked' - Revoked)))
}
pred O3_revocation_reaches_successors {
  always (Step.op = OpRevoke implies (Step.ps.^(~parent + succ) & Issued) in Revoked')
}
pred O3_leak_holder_revokes_owner_successor {
  eventually (Step.op = OpRevoke and some r: Issued & kind.Rotation |
    r.subj = Step.ps and r in Revoked' - Revoked and r not in Step.pu.holds
    and r in r.sub.holds and Step.pu != r.sub
    and (no h: Step.pu.holds | live[h] and some rolesOf[h]))
}
pred O3_leak_holder_keeps_successor {
  eventually (Step.op = OpRevoke and some r: Issued & kind.Rotation |
    r.subj = Step.ps and Step.pu = r.subj.sub and r.subj in Step.pu.holds
    and r not in Step.pu.holds and r not in Revoked')
}
/* CX-13, settled by 0164 decision 11; kept, not rerun. */
pred O4_narrow_caller_revokes_only_narrower {
  always (Step.op = OpRevoke and no rolesOf[Step.pc] implies
    (all t: Revoked' - Revoked | auth[t.scope] in auth[Step.pc.scope]))
}
pred O4_revocation_bounded_by_holding {
  always (Step.op = OpRevoke implies
    (Revoked' - Revoked) in (Step.pu.holds).*~parent + linkedImp[(Step.pu.holds).*~parent])
}

/* ------------------------------------------------------------------ */
/* Commands                                                            */
/* ------------------------------------------------------------------ */

/* Every command runs under RotEdge, the rotation rule as built. Unless its
 * name ends in _all, it runs under NbfLenny, the reading of 0195 O25 (c)
 * step 2 in which tokens_not_before covers Lenny-issued JWTs, and unless it
 * ends in _parow, under RowsNoPA, the role rows as specified. The base scope
 * is up to 3 users, 2 tenants, 6 tokens, 6 instants, and 6 operations (7
 * states), with a 4-bit integer width for depth and expiry. */

/* Witnesses: each operation can happen, so no property holds vacuously. */
run show_sign_in { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually Step.op = OpSignIn }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_rotation { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpExchange and Step.pi.kind = Rotation) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_narrowing { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpExchange and Step.pi.kind = Narrow and some Step.pi.scope and no Step.ps.scope) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_other_caller { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpExchange and differentCaller[Step.pc, Step.ps]) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_child_mint { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually Step.op = OpChild }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_child_other_subject { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpChild and Step.ps.sub != Step.pa.sub) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_revocation_cascade { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpRevoke and some (Step.ps.~parent & Issued - Revoked)) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_admin_revocation { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpRevoke and Step.pc.sub != Step.ps.sub) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run F_show_rowless_root_revoked { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpRevoke and Step.ps in Rowless and some (Step.ps.~parent & Issued - Revoked)) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_impersonation { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpImperson and Step.pi.tenant != Step.pc.tenant) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_impersonation_under_ceiling { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpImperson and some ceilOf[Step.pc] and Step.pi.scope != Step.pc.scope) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_impersonation_ended_by_link { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpRevoke and some (linkedImp[Step.ps.*~parent] - Revoked)) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_full_revoke { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpFull and some (Revoked' - Revoked)) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_full_revoke_by_act_sub { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpFull and some t: Revoked' - Revoked | t.sub != Step.pv and t.actSub = Step.pv) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_leak { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually Step.op = OpLeak }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_use_under_ceiling { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpUse and some ceilOf[Step.pc]) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_restore { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpRestore and some Lost' and eventually (Step.op = OpUse and Step.pc not in Upstream)) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_write_ceiling { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpWrite and Step.pv != Step.pc.sub and some Step.pceil) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run show_delete_row { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually Step.op = OpDelete }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
/* Whether an account whose ceiling does not admit every tool can rotate a
 * token whose scope is absent; under the reading that the Token Service
 * refuses a token above the ceiling, the scenario is impossible. */
run R_rotate_unrestricted_under_ceiling { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and eventually (Step.op = OpExchange and Step.pi.kind = Rotation and no Step.ps.scope and not (Domain -> Action in auth[ceilOf[Step.ps]])) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps

/* Checks at the base scope under RotEdge. */
check P1_rule_a_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_rule_a } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P1_no_broader_than_subject_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_no_broader_than_subject } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P1_impersonation_no_broader_than_caller_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_impersonation_no_broader_than_caller } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P1_no_broader_than_lineage_parent_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_no_broader_than_lineage_parent } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P2_tenant_preserved_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P2_tenant_preserved } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P2_cross_tenant_only_by_impersonation_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P2_cross_tenant_only_by_impersonation } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P3_cascade_reaches_lineage_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_cascade_reaches_lineage } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P3_nothing_outside_lineage_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_nothing_outside_lineage } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P3_rotation_revokes_only_its_subject_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_rotation_revokes_only_its_subject } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P3_derived_sm9_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_derived_sm9 } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P3_derived_through_rotation_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_derived_through_rotation } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P3_derived_impersonation_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_derived_impersonation } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P3_every_lineage_root_revocable_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_every_lineage_root_revocable } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P4_revocation_authority_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P4_revocation_authority } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P4_revoked_caller_cannot_revoke_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P4_revoked_caller_cannot_revoke } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P5_no_identity_escalation_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P5_no_identity_escalation } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P5_actor_is_caller_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P5_actor_is_caller } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P7_child_depth_and_act_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_child_depth_and_act } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P7_exchange_keeps_depth_and_act_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_exchange_keeps_depth_and_act } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P7_depth_monotone_along_lineage_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_depth_monotone_along_lineage } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P7_depth_not_below_delegator_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_depth_not_below_delegator } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P7_delegated_token_names_actor_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_delegated_token_names_actor } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P8_revoked_caller_cannot_mint_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P8_revoked_caller_cannot_mint } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P8_invalidated_user_refused_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P8_invalidated_user_refused } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P9_lifetime_bounded_by_subject_and_actor_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P9_lifetime_bounded_by_subject_and_actor } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P9_impersonation_bounded_by_caller_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P9_impersonation_bounded_by_caller } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P9_lifetime_bounded_by_lineage_parent_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P9_lifetime_bounded_by_lineage_parent } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P10_full_revoke_reaches_delegations_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P10_full_revoke_reaches_delegations } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P11_not_before_refused_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P11_not_before_refused } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P11_lost_revocation_not_accepted_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P11_lost_revocation_not_accepted } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P11_lost_revocation_not_accepted_edge_all { Config.rot = RotEdge and Config.nbf = NbfAll and Config.rows = RowsNoPA implies P11_lost_revocation_not_accepted } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P11_tnb_monotone_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P11_tnb_monotone } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P12_use_within_ceiling_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P12_use_within_ceiling } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P12_issued_within_ceiling_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P12_issued_within_ceiling } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P12_impersonation_within_caller_effective_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P12_impersonation_within_caller_effective } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P12_impersonation_within_impersonator_ceiling_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P12_impersonation_within_impersonator_ceiling } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P13_no_escalation_by_account_write_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P13_no_escalation_by_account_write } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P13_no_escalation_of_other_account_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P13_no_escalation_of_other_account } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P13_own_ceiling_not_raised_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P13_own_ceiling_not_raised } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check O3_revocation_reaches_successors_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies O3_revocation_reaches_successors } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check O4_revocation_bounded_by_holding_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies O4_revocation_bounded_by_holding } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run O3_leak_holder_revokes_owner_successor_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and O3_leak_holder_revokes_owner_successor } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
run O3_leak_holder_keeps_successor_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA and O3_leak_holder_keeps_successor } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps

/* Under RowsPA, where a platform-admin account may have a row and so a
 * ceiling. */
run show_impersonation_under_ceiling_parow { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsPA and eventually (Step.op = OpImperson and some ceilOf[Step.pc] and Step.pi.scope != Step.pc.scope) }
  for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P1_impersonation_no_broader_than_caller_edge_parow { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsPA implies P1_impersonation_no_broader_than_caller } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P12_impersonation_within_caller_effective_edge_parow { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsPA implies P12_impersonation_within_caller_effective } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P12_use_within_ceiling_edge_parow { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsPA implies P12_use_within_ceiling } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check P13_no_escalation_of_other_account_edge_parow { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsPA implies P13_no_escalation_of_other_account } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps

/* Checks whose counterexamples the owner decided (0196 WP-8). They stay in
 * the model as the record, and are not rerun: CX-2 (0164 decision 10),
 * CX-13 (0164 decision 11), CX-7 (0167 decision 5), CX-8 under its old
 * reading (0167 decision 6), and CX-12 (0164 decision 8). */
check X_O3_revoking_replaced_token_spares_successor_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies O3_revoking_replaced_token_spares_successor } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check X_O4_narrow_caller_revokes_only_narrower_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies O4_narrow_caller_revokes_only_narrower } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check X_P5_other_identity_strictly_narrower_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P5_other_identity_strictly_narrower } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check X_P5_child_other_identity_strictly_narrower_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P5_child_other_identity_strictly_narrower } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check X_P7_depth_not_below_subject_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_depth_not_below_subject } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps
check X_P3_derived_child_subject_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_derived_child_subject } for 3 User, 2 Tenant, 6 Token, 6 Time, 4 Int, 1..7 steps

/* Larger scope, for the owner's other machine: up to 4 users, 2 tenants, 8
 * tokens, 8 instants, and 8 operations (9 states). Change 0165 recorded runs
 * of 45 minutes and 48 hours for some of these. */
check L_P1_rule_a_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_rule_a } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P1_no_broader_than_subject_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_no_broader_than_subject } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P1_impersonation_no_broader_than_caller_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_impersonation_no_broader_than_caller } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P1_no_broader_than_lineage_parent_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P1_no_broader_than_lineage_parent } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P2_tenant_preserved_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P2_tenant_preserved } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P2_cross_tenant_only_by_impersonation_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P2_cross_tenant_only_by_impersonation } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P3_cascade_reaches_lineage_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_cascade_reaches_lineage } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P3_nothing_outside_lineage_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P3_nothing_outside_lineage } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P4_revocation_authority_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P4_revocation_authority } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P4_revoked_caller_cannot_revoke_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P4_revoked_caller_cannot_revoke } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P5_no_identity_escalation_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P5_no_identity_escalation } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P5_actor_is_caller_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P5_actor_is_caller } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P7_child_depth_and_act_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_child_depth_and_act } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P7_depth_monotone_along_lineage_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P7_depth_monotone_along_lineage } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P9_lifetime_bounded_by_subject_and_actor_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P9_lifetime_bounded_by_subject_and_actor } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P9_lifetime_bounded_by_lineage_parent_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P9_lifetime_bounded_by_lineage_parent } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P11_lost_revocation_not_accepted_edge_all { Config.rot = RotEdge and Config.nbf = NbfAll and Config.rows = RowsNoPA implies P11_lost_revocation_not_accepted } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
check L_P12_impersonation_within_caller_effective_edge { Config.rot = RotEdge and Config.nbf = NbfLenny and Config.rows = RowsNoPA implies P12_impersonation_within_caller_effective } for 4 User, 2 Tenant, 8 Token, 8 Time, 4 Int, 1..9 steps
