# Token concurrency model

`TokenConcurrency.tla` is a TLA+ model of the token rules of the Token Service under concurrent requests. Change 0169 (`changes/archive/2026-11-23-0169-token-concurrency-model/`) builds it, and its `change.md` states the properties in plain words and records the results.

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it (change 0169, decision 6). The change that edits a rule the model describes reruns it. `tests/formal/tokens/` holds the Alloy model of change 0165, in which every operation is one atomic step; this model checks the orderings in which the statements of several requests interleave.

## What the model covers

The model describes each request as a PlusCal process. One label is one atomic step: a statement that reads or writes without locking, a lock step, or a commit. A reviewer checks the atomicity of the model by reading the labels beside the statements of the Go code. Postgres, the deadlock detector, and the event bus are TLA+ operators and processes in the same module (decision 3).

The constant `Variant` selects the rule set:

| Variant | Rules |
| :-- | :-- |
| `Main` | The code on `main` after change 0167 and step 0165.S2. |
| `TF` | The locking design of revision 4 of change 0168 (its decisions 1 to 12 and its sections TF-1 to TF-7), as the specification lane of 0168.S1 states it on branch `change/0168.S1-token-fixes`. The bound of TF-8, a depth cap and a statement timeout, is outside the model, which has no clock. |
| `I13Lock` | The same rules as `TF`. Change 0169 checked `I13Lock` as revision 3 of `TF` with the per-tenant audit advisory lock taken by the cascade and by `RevokeBySubject` (its decision 7). Revision 4 of change 0168 takes that lock in `TF` (its decision 9), so the two names select one rule set. |

### Processes

| Process | Labels | Code (`Main`) | Change under `TF` |
| :-- | :-- | :-- | :-- |
| Exchange: a self-rotation, a narrowing, an exchange by another caller, or a child mint | `XBegin` to `XCommit` | `RecordWithAudit`, `RecordWithRotationAudit`, `lockAndRecheck`, `recheckSources`, and `revokePrevious` in `pkg/storage/issuedtokenstore`; `exchangeSources` and `derivedLineage` in `pkg/tokenservice/tokenservice.go` | `XUser` and `XUserLock` read the user rows of the subject, the actor, and the caller under a share lock after step (1a) (TF-4). |
| Playground mint | `XBegin` to `XCommit` | `RecordWithSources`, called by `recordBearer` in `pkg/gateway/playground/token.go`, with the subject as the only source | None. TF-4 applies to `/v1/oauth/token`, and the playground mint is outside it. |
| Recursive-revocation request, impersonation step | `MSub` to `MImpCommit` (`Main`), `TOuter` to `TOuterCommit` (`TF`) | `revokeImpersonationsFrom`: `LineageSubtree` (the caller's row `FOR SHARE`, then the subtree read), then `RevokeImpersonationsByImpersonator` under `__all__` | One outer transaction in the request's tenant: the caller's row and user row under share locks, the subtree, the start records, the update of the request's own tenant's impersonation rows, and, for each other target tenant the start records name, the update of that tenant's rows under its context in the same transaction (`TTarget` to `TTargetLock`). A `40P01` abort retries the step up to `cascadeDeadlockAttempts` (3) times (TF-2, TF-5). |
| Recursive-revocation request, cascade | `Casc` to `CascCommit` | `RevokeLineage`: `checkCallerLive`, `ensureRoot`, and `cascadeFromRoot`, retried up to `cascadeDeadlockAttempts` (3) times on `40P01` | `CascCaller` accepts a caller in the step revoked set (TF-1); `CascUser` reads the caller's user row (TF-4); `CascAdv` takes the advisory lock before the caller check and the snapshot (TF-6). |
| Impersonation start | `IChk` to `IOuterCommit` | `checkCaller` in `pkg/credential/impersonation/service.go` (an unlocked read), then `RecordImpersonation`: the administrator's user row `FOR SHARE`, and a nested transaction in the target tenant that reads the target's user row `FOR SHARE` and inserts the bearer's row | `IOuterCb` reads the caller bearer's row under a share lock in the outer transaction, in place of `checkCaller`'s unlocked read, and refuses a revoked bearer or an impersonation row (TF-7). The outer transaction then reads the administrator's user row and writes the start record before the nested one opens (TF-5). |
| Impersonation end | `EBegin` to `ECommit` | `EndImpersonation` | None. |
| Full revoke | `FLevel` to `FActCommit` | The invalidation level's `UPDATE users`, committed first; then step 5, `RevokeBySubject` and `RevokeImpersonationsByActor` (`userTokenRevoker` in `cmd/lenny-gateway/user_revocation.go`) | The walk also starts from the child rows whose `act_sub` is the user (TF-3); `FSubAdv` takes the advisory lock before the snapshot (TF-6). |
| Deadlock detector and failures | `Det` | Postgres | None. |
| Event bus and replicas | `Bus` | `revocationPublisher` in `cmd/lenny-token-service/server.go`, the `Cache` of `pkg/credential/revocation`, and the 30-second rehydration in `cmd/lenny-gateway/billing_security_workers.go` | None. In the scenarios with a catch-up (below), a rehydration also reads `tokens_not_before`, the startup check loads it before a replica reports ready, and the running check takes a ready replica down while `catchup_in_progress` is set. |
| Catch-up leader | `CURecord` to `CUFinish` | None: the design of change 0195, "LR-6 proposed revision (O25 (c)): catch-up at startup", which no code builds yet | Not variant-specific. See "tokens_not_before" below. |

A request starts only when its client holds every token it presents: a token of the initial state, or a token an earlier request in the behavior was issued. A request whose tokens span tenants is refused, as tenant-scope enforcement refuses it, and the model does not check the role a revocation request needs, because each scenario presents only callers that the authorization accepts.

### Postgres

- **Statements.** A statement that reads without locking is one step and sees the committed rows and its own transaction's writes. An `UPDATE` takes its snapshot in one step and then handles its rows one per step: it takes the row's update lock, waiting while another transaction holds a conflicting lock, then re-reads the row's latest committed version and skips it when it no longer matches. It never reaches a row inserted after its snapshot. The rows are handled in any order. This is `READ COMMITTED`.
- **Locks.** Share locks (`FOR SHARE`) are compatible with each other; an update lock conflicts with both modes. A transaction's own locks never block it, so a transaction that holds a share lock on a row takes the update lock when no other transaction holds one. The advisory lock of §11.7 item 3 is an update lock on the tenant's name. Locks are released at commit or abort.
- **Commit and abort.** A commit makes the transaction's writes visible at once and publishes one event per revoked `jti` and replica. Once per behavior (`MaxAborts`), the detector process either fails the transaction a request is running, which stands for a failed statement, including a failed `COMMIT`, or aborts every open transaction, which stands for a primary failover. The request sees the failure at its next step and rolls back what it still holds open. The loss of an idle outer transaction's connection while its nested transaction runs is left out.
- **Deadlock detector.** When the lock waits form a cycle, the detector aborts one transaction of the cycle with `40P01`. The wait of an outer transaction for its nested transaction is an application wait, which the detector does not see. Under `TF` the impersonation start is the only request with a nested transaction.
- **Tenant contexts.** The model records the context of each transaction, and `StepWithoutAll` reads it. Each statement names its tenant in its condition, as the queries do, so row-level security changes no result.

### Abstraction choices

- **Tokens.** A token is its `issued_tokens` row: tenant, `sub`, `parent_jti`, `act_sub`, the impersonator link, and its revocation. Every token has a row. Scopes, audiences, claims, and expiry are the Alloy model's. The orderings of TOKX-I19, which needs an `actor_token` without a row, are outside this model.
- **Time.** The model has no clock. Expiry, the trailing hour of the rehydration read, the propagation latency target, the 5-second `statement_timeout` under which `auditstore.AcquireLockInTx` takes the advisory lock (`audit.lock.acquireTimeoutMs`), the statement timeout of the cascade and the full revoke's walk (TF-8), and timeouts are left out, so a wait that only a timeout ends is reported as a wait that does not end. A cascade that reaches its statement timeout revokes nothing, which the model's failure of a transaction covers.
- **Depth.** `issued_tokens` carries no depth in the model, and no exchange is refused for its depth (TF-8). The scenarios' chains are at most three links long.
- **Audit rows other than `token.exchanged`.** The rejection audit row, `token.revoked`, `admin.impersonation_started`, and `cross_tenant_read` are written outside the transactions the model describes, and are left out.
- **Revocation cache.** A replica's cache holds `jti` values. A rehydration is a read of every committed revoked row, then a swap that keeps the events delivered during the read, as `Cache.Rehydrate` does. It runs whenever the cache lacks a committed revocation, or, with a catch-up, whenever the replica's `tokens_not_before` differs from the committed one, which stands for the 30-second ticker. A restart empties the cache, and the replica validates nothing until its first rehydration.

### tokens_not_before

Change 0195, "LR-6 proposed revision (O25 (c)): catch-up at startup", catch-up step 2 and the **Fencing.** paragraph, defines a deployment-wide `tokens_not_before`, stored in Postgres, whose new value is the larger of the old and the new. Every verifier loads it before it reports ready and at every rehydration of its revocation cache (§13.3 **Authoritative durability for revocation.**), and refuses a token whose `iat` is at or before `tokens_not_before` plus the clock-skew allowance, and a token without `iat`. The catch-up sets it, waits until it plus the allowance has passed, and mints a new bootstrap admin credential. `steps.md` of change 0195, "Validation owed", asks this model to check it across replicas.

- **Scenarios.** `cache` runs a catch-up beside its cascade and rotation. The `tnb` scenarios have one request, a rotation of `L`, the two replicas, and a token `Z` without `iat`, and the request starts only after a ready replica, chosen freely, accepts every token it presents. A replica stands for any verifier: a gateway replica, the LLM Proxy subsystem, or a Token Service replica. `tnb_noload`, `tnb_fix`, and `tnb_skew` change one rule each, as the module's comment states.
- **Catch-up.** One leader runs one catch-up: step 1 sets `catchup_in_progress`, step 2 sets `tokens_not_before` from the leader's clock, waits, and mints the bootstrap credential in process with the same clock (§10.2 **Signing topology**), and step 8 clears `catchup_in_progress`. Steps 3 to 7 write no token and are left out. The fencing generation, a takeover by another leader, and a catch-up killed at a step are left to the `restorecatchup` model of change 0195, so the larger-of rule is exercised by one write.
- **Readiness.** A replica is ready once it has rehydrated and its startup check has found no catch-up in progress; the startup check loads `tokens_not_before` in the same read. While `catchup_in_progress` is set, a ready replica's running check may take it down at any step, and it restarts with an empty cache. The model does not bound the running check by time, so a replica may also stay ready through the whole catch-up, as one whose 30-second check does not fall inside a short catch-up does.
- **Time.** `now` is the true time, from 1. In the `tnb` scenarios each clock reads `now` plus an offset in `-ClockDrift..ClockDrift` (1), so two clocks differ by at most 2; the allowance is 2. The leader's offset is fixed for the behavior, and each mint by a Token Service replica draws its own. In `cache` every clock reads `now`. The initial tokens carry `iat` 1, the largest a clock gives at time 0. True time advances only at the catch-up's wait, in one step to the first time the leader's clock is past `tokens_not_before` plus the allowance; a mint at a time inside the wait would carry a smaller `iat`, so leaving those times out hides no violation of the properties below. A Token Service mint takes `iat` when it commits, which stands for the signature after the commit.
- **Bounds.** The `tnb` scenarios lose no event and restart no replica outside the running check; `cache` keeps its lost event and its restart.
- **Properties.** "Withdrawn" names the tokens issued at or before the commit of `tokens_not_before` and every held token without `iat`. Acceptance by a replica is a state predicate: the replica is ready, its cache lacks the token, and the `tokens_not_before` it loaded does not refuse it.

## Differences between the code and the text

- **G1. No fallback read on validation (resolved by change 0171).** Before change 0171, §13.3 **Authoritative durability for revocation.** said that correctness survived a lost event because every validation could fall back to `issued_tokens.revoked_at`, and **Token rotation and revocation — no grace period.** said that a replica read `revoked_at` from Postgres on a cache miss for a recently issued token. The gateway's auth middleware (`pkg/auth/authmw/auth.go`) reads only the in-memory cache and its staleness gate, which refuses every validation once the last successful rehydration is older than 90 seconds (`defaultMaxStaleness`), and makes no read of `issued_tokens`. A replica therefore accepts a revoked token until the event reaches it or its next rehydration, at most 30 seconds later while Postgres is reachable. Change 0171 states that bound in §13.3, adds the rehydration on an event-bus reconnect, and drops the fallback read, so the text, the code, and the model agree.
- **G2. No timeout on a row-lock wait.** The default `connectQuery` (`charts/lenny/values.yaml`) sets no `statement_timeout` or `lock_timeout`, and the Token Service's HTTP server sets no handler timeout (`cmd/lenny-token-service/surfaces.go`), so a row-lock wait that the deadlock detector does not break lasts until the request's context is cancelled. `auditstore.AcquireLockInTx` bounds only the advisory-lock acquisition.
- **G3. The rule 7 window and the unlocked caller check.** Rule 7 of **Platform-admin impersonation.** says that "an impersonation started from a token of the subtree after the impersonation step and before the cascade commits" escapes the request. `checkCaller` reads the caller's bearer without a lock, so an impersonation whose caller check runs before the cascade commits and whose record commits after it is also linked to a revoked bearer and stays live. The model reads "started" as the caller check, which places that ordering in the window.

## Configurations

Each configuration races the operations of one ordering of the Scope of change 0169. `free` lets each process choose any operation.

| Configuration | Processes | Ordering |
| :-- | :-- | :-- |
| `cascade_rotation.cfg` | 2 | The worked example of change 0169: alice revokes L with C while bob rotates L. |
| `cascade_issuance.cfg` | 3 | A cascade on L while bob rotates L, and a third request narrows L, mints a playground bearer from L, or mints a child with the rotated token as `actor_token`. |
| `rotation.cfg` | 3 | Two rotations of L and a child mint with L as `actor_token`, with one abort. |
| `cache.cfg` | 2 | A cascade and a rotation, with two replicas, one lost event, one restart, and a catch-up that sets `tokens_not_before`. |
| `tnb.cfg` | 1 | A rotation of `L`, verified at a ready replica, beside a catch-up, with two replicas and a token without `iat`. |
| `tnb_noload.cfg` | 1 | `tnb` with `tokens_not_before` loaded only at a rehydration. |
| `tnb_fix.cfg` | 1 | `tnb` with step (1a) of a mint reading `tokens_not_before` and the minted `iat` taken before that read, and with each replica keeping the larger of its value and the one a rehydration read. |
| `tnb_skew.cfg` | 1 | `tnb` with an allowance of 1, half the largest pairwise drift. |
| `mutual.cfg` | 3 | Two requests that revoke each other's caller token, and a self-revocation or a rotation of one caller. |
| `impersonation.cfg` | 3 | alice revokes her bearer A with D while impersonations start from A in globex and in acme, or A rotates. |
| `fullrevoke.cfg` | 3 | A full revoke of alice while bob narrows K, a child of alice's A, or mints a child with A as `actor_token`, and alice rotates A, mints a playground bearer from A, or starts an impersonation from A. |
| `nested_step.cfg` | 2 | Requests in acme and globex whose callers are impersonation bearers started from tokens of each other's subtrees. |
| `nested_start.cfg` | 3 | Impersonations from acme into globex and from globex into acme, and a full revoke of a user they read. |
| `f1_i20.cfg` | 2 | A request whose caller I is an impersonation bearer that the lineage of its root B started, and a revocation of I. |
| `free.cfg` | 2 | Each process chooses any operation over three initial tokens and the two the processes mint. |

The bounds are those of decision 5: 2 tenants, 2 users per tenant, at most 3 request processes, at most 6 tokens, 1 abort per behavior, and 3 cascade attempts. `nested_step` and `f1_i20` let a client retry a request once after a `500`. `cache` and the `tnb` scenarios have 2 replicas and one catch-up.

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4` (decision 4), from `https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar`, and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs, checks that the committed PlusCal translation is current, and runs TLC on the host's Java: `TLC_JAVA` names the `java` binary, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`. `TLC_DOCKER=1` runs the translator and TLC in an `eclipse-temurin:21-jdk` container with no network instead, with the model directory and the jar mounted read-only.

```sh
tests/formal/tokenconcurrency/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> <variant> [property ...]
```

With no property named, TLC checks every invariant and property the configuration lists; with properties named, it checks only those. TLC stops at the first violation, so a run that finds one is repeated without the violated property. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the JVM heap (default 12g), `TLC_NODEADLOCK=1` turns off TLC's deadlock check, and with `TLC_DOCKER=1`, `TLC_DETACH=1` starts the container detached. The model belongs to no gate and is run ad hoc; on the owner's workstation a run takes the shared lock and stops at one hour, as `.claude/rules/working-practices.md` states. On the host, the runner removes its work directory and the TLC state in it when the run ends, including a run stopped by INT or TERM, and it refuses to start when the volume holding the directory that `mktemp -d` makes has less than `TLC_MIN_FREE_GB` GiB free (default 100). The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, and the checks.

After an edit to the PlusCal algorithm, run the translator on the module and commit the result:

```sh
java -cp tla2tools.jar pcal.trans -nocfg TokenConcurrency.tla
```

## Properties

Each property of change 0169 ("Properties" in its `change.md`) is one or more invariants or temporal formulas of the module. TLC also checks that no reachable state is a deadlock, a state in which a request has not finished and no process can take a step. That check and `RequestsTerminate` together state the termination of C5 and C8. `C10` applies to `TF` only.

| Property | Invariant or formula | What it states |
| :-- | :-- | :-- |
| C1 | `CascadeComplete` | Once a cascade commits, every committed row of its root's subtree is revoked, then and in every later state. |
| C2 | `NoStaleSource`, `RotateOnce` | No mint commits from a source its step (1a) read saw revoked; a token is the replaced token of at most one committed rotation. Both hold by the construction of step (1a) under the advisory lock. |
| C3 | `IssuedOnlyAfterCommit`, `RowIffAudit`, `AdvisoryLockExclusive` | A token reaches a client only after its row commits, an exchange's row and its `token.exchanged` row commit together or not at all, and one transaction at a time holds a tenant's advisory lock. |
| C4 | `CacheOnlyCommitted`, `AcceptRevokedOnlyInFlight`, `RevocationReachesEveryReplica` | A cache holds only committed revocations; a running replica lacks a committed revocation only while its event is in flight or lost and no rehydration has read it; every committed revocation reaches every replica's cache, under weak fairness. |
| C5 | `AcceptedCallerLive`, `MutualRevokeOneWins`, `RequestsTerminate` | When a cascade commits, its caller is live or was revoked by the same request; two requests do not each revoke the other's caller; every request finishes. |
| C6 | `ImpersonationEndedOrInWindow` | When a cascade commits, every live impersonation row linked to a token of its subtree is in the accepted window of rule 7: its caller check ran before the cascade committed, and its row (`Main`) or its start record (`TF`) committed after the step's read. Under `TF` the caller check is the share read of TF-7, and the start record also committed before the cascade did, which is the window that rule 7 states at revision 4 of change 0168. `ImpersonationEndedOrInWindowExceptFailedStart` is the same property without a row whose impersonation start's first transaction failed, or whose start ended in an error, after its nested transaction committed. |
| C7 | `FullRevokeComplete` | Once step 5 of a full revoke of a user commits, no live row of the user's tenant carries the user's `sub` or `act_sub`, none descends from a row that carries the user's `sub`, and no live impersonation row names the user as administrator. |
| C8 | `NoUndetectedWait`, `NoSelfWait`, `RequestsTerminate` | The wait-for graph holds no cycle through an outer transaction's wait for its nested one, and no transaction waits for a lock its own outer or nested transaction holds. Under `TF` the impersonation start is the only request with a nested transaction. |
| C9 | `CallerAcceptedOnlyFromOwnStep`, `NoSessionEndedByRevokedCaller`, `F1RootRevoked`, `RetryCompletesStep` | A revoked caller is accepted only when the same request revoked it; no transaction of a step that ends a session commits while another request's revocation of the caller is committed; a request whose own step revokes its caller revokes its root; a failed step leaves no revocation by the request in its tenant. |
| C10 | `StepWithoutAll`, `NestedWritesOnlyNamedRows` | No transaction of a recursive-revocation request runs under `__all__`, and the step's updates under another tenant's context write only impersonation rows linked to the request's tenant and subtree in a tenant that a start record in the request's tenant names. |
| C11 | `TnbEnforcedAfterLoad`, `WithdrawnAcceptedOnlyInWindow`, `NoReadyDuringCatchup`, `BootstrapAccepted`, `NoWithdrawnLineage`, `WindowClosedAtFinish` | A replica that has loaded the committed `tokens_not_before` accepts no withdrawn token; a replica accepts a withdrawn token only while it has stayed ready since before `tokens_not_before` committed and has not installed a rehydration whose read followed the commit; no replica becomes ready while `catchup_in_progress` is set; `tokens_not_before` does not refuse the bootstrap credential; no token that `tokens_not_before` leaves valid was minted from a withdrawn token; once the catch-up finishes, no replica accepts a withdrawn token. Change 0195 states the first four; the last two are checks of what the design leaves open. |

## Results

Change 0169 ran every configuration under `Main`, under `TF` at revision 3 of change 0168, and under `I13Lock` on 2026-11-23. `change.md` of change 0169, "Model results", records those runs and the open decision each counterexample raised. `Main` reproduces the three ordering defects the reviews found by reading the code: TOKX-I13 in `cascade_rotation`, the worked example of change 0169, TOKX-I22 (F1) as `F1RootRevoked` in `f1_i20`, and TOKX-I20 as `NoSessionEndedByRevokedCaller` in `f1_i20` and `nested_step`.

Step 0168.S1 ran every configuration under `TF` at revision 4 of change 0168 on 2026-11-23, with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`), 2 workers per run, and the bounds above. Every run finished. The distinct states are those of the run that explored the whole state space.

| Configuration | Distinct states | Time | Violated |
| :-- | --: | --: | :-- |
| `cascade_rotation` | 1,203 | 2 s | None |
| `cascade_issuance` | 39,149 | 12 s | None |
| `rotation` | 5,641 | 4 s | None |
| `cache` | 110,964 | 1 min 43 s | None |
| `mutual` | 173,860 | 47 s | None |
| `impersonation` | 90,370 | 25 s | `ImpersonationEndedOrInWindow` (C6), a bearer row without a start record |
| `fullrevoke` | 134,411 | 35 s | None |
| `nested_step` | 75,776 | 16 s | None |
| `nested_start` | 63,004 | 19 s | None |
| `f1_i20` | 11,682 | 4 s | None |
| `free` | 294,958 | 46 s | `ImpersonationEndedOrInWindow` (C6), a bearer row without a start record |

| Property | `TF` at revision 4 |
| :-- | :-- |
| C1 | Holds |
| C2 | Holds |
| C3 | Holds |
| C4 | Holds |
| C5 | Holds |
| C6 | Holds as `ImpersonationEndedOrInWindowExceptFailedStart`. `ImpersonationEndedOrInWindow` fails on a bearer row whose start's first transaction failed after its nested transaction committed, which rule 1 (c) states (decision 10 of change 0168). |
| C7 | Holds |
| C8 | Holds |
| C9 | Holds |
| C10 | Holds |

In `impersonation` and `free`, the run that found the violation of `ImpersonationEndedOrInWindow` was repeated with every other check the configuration lists, and the state count above is that of the repeated run.

### tokens_not_before (change 0195, O25 (c))

On 2026-12-03 the configurations with replicas ran under `TF` with the catch-up of "tokens_not_before" above, with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`), 8 workers, and a 12 GB heap. A run that finds a violation stops there, and its state count is the count at that point. The checks that a counterexample below breaks were left out of the later runs of the same configuration.

| Configuration | Checks | Distinct states | Time | Violated |
| :-- | :-- | --: | --: | :-- |
| `tnb` | `NoWithdrawnLineage` | 15,119 | 1 s | `NoWithdrawnLineage` (T1) |
| `tnb` | `WindowClosedAtFinish` | 683 | 1 s | `WindowClosedAtFinish` (the window, below) |
| `tnb` | Every other check `tnb.cfg` lists, without `WithdrawnAcceptedOnlyInWindow` (T3) | 2,404,602 | 13 min 13 s | None |
| `tnb_noload` | As listed | 4,754 | 1 s | `WithdrawnAcceptedOnlyInWindow` (T2) |
| `tnb_skew` | As listed | 21,588 | 1 s | `TnbEnforcedAfterLoad` (T4) |
| `tnb_fix` | As listed, with the mint check only | 615,992 | 2 min 17 s | `WithdrawnAcceptedOnlyInWindow` (T3) |
| `tnb_fix` | As listed | 1,391,586 | 7 min 23 s | None |
| `cache` | As listed | 203,882 | 1 min 31 s | `WithdrawnAcceptedOnlyInWindow` (T3) |
| `cache` | As listed, without `WithdrawnAcceptedOnlyInWindow` | 5,012,785, 534,902 on the queue | 1 h, stopped | None before the stop; the run did not finish, so the liveness properties were not checked |

- **The window.** A replica that was ready when `tokens_not_before` committed accepts a withdrawn token until it installs a rehydration whose read followed the commit, or until its running check takes it down, whichever comes first. The catch-up's finish does not end the window: a replica whose running check does not fall inside the catch-up stays ready with the old value until its next rehydration, which §13.3 **Authoritative durability for revocation.** bounds at 30 seconds after the commit while rehydrations succeed and the staleness rule bounds at 90 seconds after the last successful one. No replica becomes ready during the catch-up (`NoReadyDuringCatchup` holds), and a replica that has loaded the value accepts no withdrawn token (`TnbEnforcedAfterLoad` holds with the allowance at the largest pairwise drift).
- **T1, a withdrawn token exchanged for a valid one.** A rotation of `L` passes verification at a replica, before the catch-up starts or at a replica inside the window; the catch-up sets `tokens_not_before` and waits; the rotation commits and the Token Service signs `N1` with an `iat` past `tokens_not_before` plus the allowance. `N1` stays valid after every replica has loaded the value, and its source was withdrawn. A request in flight across the wait is enough; the window is not needed. `tnb_fix` closes it: step (1a) reads `tokens_not_before` and refuses a source at or before it plus the allowance, and the minted token's `iat` is taken before that read.
- **T2, readiness with a value read before the commit.** A replica that the running check took down rehydrates during the catch-up, before `tokens_not_before` commits, and reports ready when the catch-up clears `catchup_in_progress`, still holding the old value. The startup check must load `tokens_not_before` in the read that finds no catch-up in progress, as `tnb` models it.
- **T3, a stale rehydration overwrites the loaded value.** A replica starts a rehydration read before `tokens_not_before` commits; its startup check then loads the new value and the replica reports ready; the swap of the older read then installs the old value. `tnb_fix` closes it: a replica keeps the larger of its value and the one a rehydration read.
- **T4, an allowance below the pairwise drift.** With an allowance of 1 and clocks up to 2 apart, a token minted before the commit by a Token Service clock ahead of the leader's carries an `iat` past `tokens_not_before` plus the allowance. The allowance must be at least the largest drift between the leader's clock and any minting clock.
