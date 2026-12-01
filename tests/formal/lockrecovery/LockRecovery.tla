---------------------------- MODULE LockRecovery ----------------------------
(***************************************************************************)
(* The lenny-ops remediation lock tiers of section 25.4 across an outage  *)
(* of Postgres (Tier 1), Redis (Tier 2), or both, and the recovery that   *)
(* brings them back together. One lock scope, a few agents that acquire,  *)
(* extend, and release locks through any lenny-ops replica, both stores   *)
(* with outages, a Redis failover that loses unreplicated writes, replica *)
(* restarts, cut-off replicas, bounded clock offsets, and the recovery    *)
(* machinery of the design that the constant Design selects:              *)
(*                                                                         *)
(*   "today"  the code on main at e71525278: Postgres first on every call, *)
(*            a leader pass on a timer, copies left in Redis.              *)
(*   "d0184"  change 0184 revision 1, LT-1 to LT-5: the recovery state in  *)
(*            Postgres, the gated Tier 1 operations, the pass run by any   *)
(*            replica, the bounded commit, and the epoch raise.            *)
(*   "drain"  the simplified design of the analysis: Tier 2 locks are not *)
(*            copied into Postgres; a Tier 1 acquisition reads the scope   *)
(*            key in Redis; a drain deadline in Postgres bounds how long   *)
(*            a Tier 2 lock can live after a recovery; a sweep resolves    *)
(*            the scopes held in both stores.                              *)
(*                                                                         *)
(* The other constants switch one safeguard each, so that a configuration  *)
(* can show that the safeguard is needed. README.md states what each       *)
(* configuration checks and the results.                                   *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS
    Design,         \* "today", "d0184", or "drain"
    Replicas,       \* the lenny-ops replicas (model values)
    Agents,         \* the agents that take locks (model values)
    NoRep,          \* a model value that names no replica
    MaxTTL,         \* ops.locks.maxTTLSeconds, in ticks; every lock asks for it
    Margin,         \* the margin added to the recovery bound (open decision O4)
    MaxTime,        \* the last instant
    Skew,           \* each store's clock is off true time by -Skew..Skew
    Late,           \* FALSE: a Tier 2 acquire script runs while its replica
                    \* still cannot reach Postgres; TRUE: it may run up to
                    \* InFlight ticks after the replica's Postgres attempt
                    \* failed, also after Postgres recovered
    InFlight,
    MaxPgOut, MaxRedisOut, MaxFailover, MaxCrash, MaxCut,
    MaxIds,         \* the number of lock IDs the agents may be granted
    StartDown,      \* a restarted replica starts as if it had seen Postgres fail
    MarkOn,         \* a replica that saw Postgres fail marks the recovery
    MarkWait,       \* a Tier 1 acquisition that cannot read Redis waits until
                    \* every replica that reaches Postgres has marked: one
                    \* period of the mark loop, given that the loop of each
                    \* observer that reaches Postgres writes within a period
    \* d0184 switches
    O1,             \* "d": recovery state and a read of R; "state": state only;
                    \* "R": a read of R only
    O3,             \* "latest" or "first": which observation sets robs
    CopyRel,        \* a copied lock keeps its remaining TTL (TRUE) or its
                    \* absolute Redis-clock expiry (FALSE, as written)
    FixHandled,     \* the pass never copies again a lock ID it has copied
    FixMerge,       \* a Redis record with a Postgres row of the same ID moves
                    \* the row's expiry to the later of the two
    FixAtomicRaise, \* the epoch raise runs inside the acquire script, so no
                    \* pass can read the raised epoch without the lock
    FixOwedAny,     \* a Redis epoch above the Postgres epoch owes a pass in
                    \* every recovery state, "owed" included
    \* drain switches
    ScopeCheck,     \* a Tier 1 acquisition reads the scope key in Redis
    Window,         \* Tier 1 refuses while Redis is unreadable and the drain
                    \* deadline has not passed
    Cap,            \* a Tier 2 extension while Postgres answers ends by the
                    \* drain deadline
    LoserCheck,     \* a lock operation served from Redis while Postgres
                    \* answers refuses a recorded loser, and resolves a lock
                    \* whose scope Postgres holds under another ID
    Bounded,        \* the drain deadline is the bound of decision 2; FALSE: Tier 1
                    \* waits for Redis without bound (LOPSSVC-I2 option 1)
    CloseEarly,     \* the sweep ends the drain window when Redis holds no lock
    CloseMargin     \* ... only once Margin ticks have passed since the last mark

VARIABLES
    now, pgOff, rOff,             \* true time; each store's clock offset
    pgUp, rUp, cut,               \* store availability; replicas cut off from Postgres
    pg, rd,                       \* the Postgres row and the Redis record on the scope
    repRd, repR,                  \* what the Redis replica holds, for a failover
    P, R,                         \* ops_lock_epoch.current and ops:{lock}:epoch
    rs, robs,                     \* d0184: recovery_state and recovery_observed_at
    t2u,                          \* drain: the drain deadline, on the Postgres clock
    losers,                       \* ops_lock_conflicts: lock IDs that lost a resolution
    handled,                      \* d0184 with FixHandled: lock IDs a pass copied
    pgDown, raised, knownP, pend, pass,   \* replica memory
    hold, req, nextId,            \* agents: the lock each believes it holds; a Tier 2
                                  \* acquire script in flight; the next lock ID
    nPg, nR, nFo, nCrash, nCut,   \* fault counters
    released, blind, tainted,     \* ghosts for the properties
    lostRel, loserServed, spurious, lowEpoch

env == <<now, pgOff, rOff, pgUp, rUp, cut, nPg, nR, nFo, nCrash, nCut>>
ghosts == <<released, blind, tainted, lostRel, loserServed, spurious, lowEpoch>>
vars == <<env, pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
          pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>

Ids == 1..MaxIds
NoLock == [id |-> 0, exp |-> 0, ep |-> 0]
NoHold == [id |-> 0, bend |-> 0]
NoReq == [on |-> FALSE, r |-> NoRep, until |-> 0]
IdlePass == [ph |-> "idle", sl |-> NoLock, sR |-> 0, sT |-> 0, rm |-> {}, cp |-> 0]
Closed == -10

Max(a, b) == IF a > b THEN a ELSE b
Min(a, b) == IF a < b THEN a ELSE b

PgNow == now + pgOff          \* Postgres now()
RNow == now + rOff            \* Redis TIME
PgOK(r) == pgUp /\ r \notin cut

\* d0184: a pass is owed (LT-2).
Owed == \/ rs = "pending"
        \/ (rs = "none" \/ FixOwedAny) /\ O1 \in {"d", "R"} /\ rUp /\ R > P

\* A Tier 1 operation may run on replica r: Postgres answers, and under the
\* designs that mark a recovery the replica has marked it first (LT-1 puts the
\* mark in the same transaction as the operation).
T1Ready(r) == PgOK(r) /\ (Design = "today" \/ ~MarkOn \/ ~pgDown[r])

\* Every replica that reaches Postgres and saw it fail has marked the recovery.
\* Without marks there is nothing to wait for.
MarksDone == ~MarkOn \/ \A r \in Replicas : PgOK(r) => ~pgDown[r]

\* The other agents' locks at the moment a Tier 2 lock is granted. Tier 2
\* cannot see them, so an overlap with them is the documented outage split
\* brain that the resolution rule settles.
BlindPairs(i, a) == {<<i, hold[b].id>> : b \in {x \in Agents \ {a} : hold[x].id # 0}}

ClearPgDown(r) == IF Design = "today" \/ ~MarkOn
                  THEN [pgDown EXCEPT ![r] = FALSE] ELSE pgDown

-----------------------------------------------------------------------------
Init ==
    /\ now = 0
    /\ pgOff \in -Skew..Skew
    /\ rOff \in -Skew..Skew
    /\ pgUp = TRUE /\ rUp = TRUE /\ cut = {}
    /\ pg = NoLock /\ rd = NoLock /\ repRd = NoLock /\ repR = 0
    /\ P = 0 /\ R = 0
    /\ rs = "none" /\ robs = 0 /\ t2u = Closed
    /\ losers = {} /\ handled = {}
    /\ pgDown = [r \in Replicas |-> FALSE]
    /\ raised = [r \in Replicas |-> FALSE]
    /\ knownP = [r \in Replicas |-> 0]
    /\ pend = [r \in Replicas |-> {}]
    /\ pass = [r \in Replicas |-> IdlePass]
    /\ hold = [a \in Agents |-> NoHold]
    /\ req = [a \in Agents |-> NoReq]
    /\ nextId = 1
    /\ nPg = 0 /\ nR = 0 /\ nFo = 0 /\ nCrash = 0 /\ nCut = 0
    /\ released = {} /\ blind = {} /\ tainted = {}
    /\ lostRel = FALSE /\ loserServed = FALSE /\ spurious = FALSE /\ lowEpoch = FALSE

-----------------------------------------------------------------------------
(* Time. A lock whose expiry its store's clock has reached is gone, an     *)
(* agent stops acting on a lock once its own TTL has run out in true time, *)
(* and a Tier 2 acquire script that has not run by its deadline never runs. *)
Tick ==
    /\ now < MaxTime
    /\ now' = now + 1
    /\ pg' = IF pg.id # 0 /\ pg.exp > now' + pgOff THEN pg ELSE NoLock
    /\ rd' = IF rd.id # 0 /\ rd.exp > now' + rOff THEN rd ELSE NoLock
    /\ repRd' = IF repRd.id # 0 /\ repRd.exp > now' + rOff THEN repRd ELSE NoLock
    /\ hold' = [a \in Agents |-> IF hold[a].bend > now' THEN hold[a] ELSE NoHold]
    /\ req' = [a \in Agents |-> IF req[a].on /\ req[a].until >= now' THEN req[a] ELSE NoReq]
    /\ UNCHANGED <<pgOff, rOff, pgUp, rUp, cut, nPg, nR, nFo, nCrash, nCut,
                   repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, pass, nextId, ghosts>>

-----------------------------------------------------------------------------
(* Faults.                                                                 *)
PgFail == /\ pgUp /\ nPg < MaxPgOut
          /\ pgUp' = FALSE /\ nPg' = nPg + 1
          /\ UNCHANGED <<now, pgOff, rOff, rUp, cut, nR, nFo, nCrash, nCut,
                         pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                         pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>
PgRecover == /\ ~pgUp /\ pgUp' = TRUE
             /\ UNCHANGED <<now, pgOff, rOff, rUp, cut, nPg, nR, nFo, nCrash, nCut,
                            pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                            pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>
RFail == /\ rUp /\ nR < MaxRedisOut
         /\ rUp' = FALSE /\ nR' = nR + 1
         /\ UNCHANGED <<now, pgOff, rOff, pgUp, cut, nPg, nFo, nCrash, nCut,
                        pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                        pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>
RRecover == /\ ~rUp /\ rUp' = TRUE
            /\ UNCHANGED <<now, pgOff, rOff, pgUp, cut, nPg, nR, nFo, nCrash, nCut,
                           pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                           pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>
\* The Redis replica applies the stream up to now.
Replicate == /\ rUp /\ MaxFailover > 0 /\ <<repRd, repR>> # <<rd, R>>
             /\ repRd' = rd /\ repR' = R
             /\ UNCHANGED <<env, pg, rd, P, R, rs, robs, t2u, losers, handled,
                            pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>
\* Sentinel promotes the replica: every write it had not applied is lost. A
\* lock whose record the failover lost or brought back is outside Redis's own
\* consistency guarantee (25.4 Consistency Model), so the properties excuse it.
Failover == /\ rUp /\ nFo < MaxFailover /\ <<repRd, repR>> # <<rd, R>>
            /\ rd' = repRd /\ R' = repR /\ nFo' = nFo + 1
            /\ tainted' = tainted \cup ({rd.id, repRd.id} \ {0})
            /\ UNCHANGED <<now, pgOff, rOff, pgUp, rUp, cut, nPg, nR, nCrash, nCut,
                           pg, repRd, repR, P, rs, robs, t2u, losers, handled,
                           pgDown, raised, knownP, pend, pass, hold, req, nextId,
                           released, blind, lostRel, loserServed, spurious, lowEpoch>>
\* A replica loses its connection to Postgres while other replicas keep it.
CutOff(r) == /\ nCut < MaxCut /\ r \notin cut
             /\ cut' = cut \cup {r} /\ nCut' = nCut + 1
             /\ UNCHANGED <<now, pgOff, rOff, pgUp, rUp, nPg, nR, nFo, nCrash,
                            pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                            pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>
Reconnect(r) == /\ r \in cut /\ cut' = cut \ {r}
                /\ UNCHANGED <<now, pgOff, rOff, pgUp, rUp, nPg, nR, nFo, nCrash, nCut,
                               pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                               pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>
\* A replica stops and starts again with empty memory. A Tier 2 script it
\* sent before it stopped can still run.
Crash(r) == /\ nCrash < MaxCrash /\ nCrash' = nCrash + 1
            /\ pgDown' = [pgDown EXCEPT ![r] = StartDown]
            /\ raised' = [raised EXCEPT ![r] = FALSE]
            /\ knownP' = [knownP EXCEPT ![r] = 0]
            /\ pend' = [pend EXCEPT ![r] = {}]
            /\ pass' = [pass EXCEPT ![r] = IdlePass]
            /\ UNCHANGED <<now, pgOff, rOff, pgUp, rUp, cut, nPg, nR, nFo, nCut,
                           pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                           hold, req, nextId, ghosts>>

-----------------------------------------------------------------------------
(* A replica's Postgres statement fails. Under "today" this is              *)
(* onPostgresUnavailable: the first observation raises the Redis epoch once *)
(* and does not retry a raise that fails (LOPSSVC-I5).                      *)
ObservePgDown(r) ==
    /\ ~PgOK(r) /\ ~pgDown[r]
    /\ pgDown' = [pgDown EXCEPT ![r] = TRUE]
    /\ raised' = [raised EXCEPT ![r] = FALSE]
    /\ R' = IF Design = "today" /\ rUp THEN R + 1 ELSE R
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, rs, robs, t2u, losers, handled,
                   knownP, pend, pass, hold, req, nextId, ghosts>>

(* LT-1 (d0184): the first Postgres statement after the outage marks the    *)
(* recovery pending.                                                        *)
Mark0184(r) ==
    /\ Design = "d0184" /\ MarkOn /\ PgOK(r) /\ pgDown[r]
    /\ rs' = "pending"
    /\ robs' = CASE O3 = "latest" -> IF rs = "pending" THEN Max(robs, PgNow) ELSE PgNow
                 [] O3 = "first"  -> IF rs = "pending" THEN robs ELSE PgNow
    /\ pgDown' = [pgDown EXCEPT ![r] = FALSE]
    /\ raised' = [raised EXCEPT ![r] = FALSE]
    /\ knownP' = [knownP EXCEPT ![r] = P]
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, t2u, losers, handled,
                   pend, pass, hold, req, nextId, ghosts>>

(* drain: the first Postgres statement after the outage moves the drain     *)
(* deadline to at least the longest TTL a Tier 2 lock can carry, plus the   *)
(* margin, from now on the Postgres clock.                                  *)
MarkDrain(r) ==
    /\ Design = "drain" /\ MarkOn /\ PgOK(r) /\ pgDown[r]
    /\ t2u' = IF Bounded THEN Max(t2u, PgNow + MaxTTL + Margin) ELSE MaxTime + 100
    /\ pgDown' = [pgDown EXCEPT ![r] = FALSE]
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, rs, robs, losers, handled,
                   raised, knownP, pend, pass, hold, req, nextId, ghosts>>

Mark(r) == Mark0184(r) \/ MarkDrain(r)

-----------------------------------------------------------------------------
(* Tier 2 acquisition: the replica's Postgres attempt has failed. Under     *)
(* d0184 it raises the Redis epoch first (LT-5); the acquire script then    *)
(* runs in Redis, possibly later (InFlight).                                *)
T2Start(a, r) ==
    /\ hold[a].id = 0 /\ ~req[a].on /\ nextId <= MaxIds
    /\ ~PgOK(r) /\ pgDown[r] /\ rUp
    /\ IF Design = "d0184" /\ ~FixAtomicRaise /\ ~raised[r]
       THEN /\ R' = Max(R, knownP[r]) + 1
            /\ raised' = [raised EXCEPT ![r] = TRUE]
       ELSE UNCHANGED <<R, raised>>
    /\ req' = [req EXCEPT ![a] = [on |-> TRUE, r |-> r, until |-> now + InFlight]]
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, rs, robs, t2u, losers, handled,
                   pgDown, knownP, pend, pass, hold, nextId, ghosts>>

T2Land(a) ==
    /\ req[a].on /\ rUp /\ now <= req[a].until
    /\ Late \/ ~PgOK(req[a].r)
    /\ rd.id # 0 \/ nextId <= MaxIds
    /\ req' = [req EXCEPT ![a] = NoReq]
    /\ IF rd.id # 0
       THEN \* 409: the scope key exists
            /\ lostRel' = (lostRel \/ (rd.id \in released /\ rd.id \notin tainted))
            /\ UNCHANGED <<R, rd, hold, nextId, blind, lowEpoch>>
       ELSE LET R1 == IF Design = "d0184" /\ FixAtomicRaise
                      THEN Max(R, knownP[req[a].r]) + 1 ELSE R IN
            /\ R' = R1
            /\ rd' = [id |-> nextId, exp |-> RNow + MaxTTL, ep |-> R1]
            /\ hold' = [hold EXCEPT ![a] = [id |-> nextId, bend |-> now + MaxTTL]]
            /\ blind' = blind \cup BlindPairs(nextId, a)
            /\ lowEpoch' = (lowEpoch \/ (Design = "d0184" /\ R1 <= P))
            /\ nextId' = nextId + 1
            /\ UNCHANGED lostRel
    /\ UNCHANGED <<env, pg, repRd, repR, P, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, pass,
                   released, tainted, loserServed, spurious>>

(* Tier 2 extension and release while the replica cannot reach Postgres:   *)
(* every design serves them from Redis, which cannot read the conflict     *)
(* table.                                                                   *)
T2Extend(a, r) ==
    /\ hold[a].id # 0 /\ ~PgOK(r) /\ pgDown[r] /\ rUp
    /\ IF rd.id = hold[a].id
       THEN /\ rd' = [rd EXCEPT !.exp = RNow + MaxTTL]
            /\ hold' = [hold EXCEPT ![a].bend = now + MaxTTL]
       ELSE /\ hold' = [hold EXCEPT ![a] = NoHold]
            /\ UNCHANGED rd
    /\ UNCHANGED <<env, pg, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, pass, req, nextId, ghosts>>

T2Release(a, r) ==
    /\ hold[a].id # 0 /\ ~PgOK(r) /\ pgDown[r] /\ rUp
    /\ hold' = [hold EXCEPT ![a] = NoHold]
    /\ IF rd.id = hold[a].id
       THEN /\ rd' = NoLock
            /\ released' = released \cup {hold[a].id}
       ELSE UNCHANGED <<rd, released>>
    /\ UNCHANGED <<env, pg, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, pass, req, nextId,
                   blind, tainted, lostRel, loserServed, spurious, lowEpoch>>

-----------------------------------------------------------------------------
(* Tier 1 acquisition granted in Postgres.                                  *)
DrainAcqToPG ==
    \/ rUp /\ (~ScopeCheck \/ rd.id = 0 \/ (LoserCheck /\ rd.id \in losers))
    \/ ~rUp /\ (MarkWait => MarksDone) /\ (~Window \/ PgNow >= t2u)

T1Acquire(a, r) ==
    /\ hold[a].id = 0 /\ ~req[a].on /\ nextId <= MaxIds
    /\ T1Ready(r)
    /\ pg.id = 0
    /\ CASE Design = "today" -> TRUE
         [] Design = "d0184" -> ~Owed /\ (rUp \/ ~MarkWait \/ MarksDone)
         [] Design = "drain" -> DrainAcqToPG
    /\ pg' = [id |-> nextId, exp |-> PgNow + MaxTTL,
              ep |-> IF Design = "d0184" THEN P ELSE 0]
    /\ hold' = [hold EXCEPT ![a] = [id |-> nextId, bend |-> now + MaxTTL]]
    /\ nextId' = nextId + 1
    /\ pgDown' = ClearPgDown(r)
    /\ knownP' = IF Design = "d0184" THEN [knownP EXCEPT ![r] = P] ELSE knownP
    /\ UNCHANGED <<env, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   raised, pend, pass, req, ghosts>>

(* A Tier 1 acquisition refused because a store holds the scope under a    *)
(* released lock ID: the release was lost. Other refusals change nothing.  *)
T1AcqBlockedByReleased(a, r) ==
    /\ hold[a].id = 0 /\ ~req[a].on /\ ~lostRel
    /\ T1Ready(r)
    /\ \/ pg.id \in released /\ pg.id \notin tainted
          /\ (Design # "d0184" \/ ~Owed)
       \/ Design = "drain" /\ ScopeCheck /\ rUp /\ rd.id \in released
          /\ rd.id \notin tainted /\ ~(LoserCheck /\ rd.id \in losers)
    /\ lostRel' = TRUE
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, pass, hold, req, nextId,
                   released, blind, tainted, loserServed, spurious, lowEpoch>>

(* drain: a Tier 1 acquisition finds a live lock on the scope in Redis and  *)
(* answers 409. When no drain window is open, it opens one, because a Tier  *)
(* 2 lock exists that no mark covers.                                       *)
T1AcqHeldInRedis(a, r) ==
    /\ Design = "drain" /\ ScopeCheck
    /\ hold[a].id = 0 /\ ~req[a].on
    /\ T1Ready(r) /\ rUp /\ rd.id # 0 /\ ~(LoserCheck /\ rd.id \in losers)
    /\ PgNow >= t2u
    /\ t2u' = PgNow + MaxTTL + Margin
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, rs, robs, losers, handled,
                   pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>

-----------------------------------------------------------------------------
(* Tier 1 extension: the agent's lock is extended, or the agent learns that *)
(* it no longer holds it (404, or 409 with splitBrain).                     *)
DrainNewT2u == IF PgNow >= t2u THEN PgNow + MaxTTL + Margin ELSE t2u
DrainGrant == IF Cap THEN Min(MaxTTL, DrainNewT2u - PgNow) ELSE MaxTTL

T1Extend(a, r) ==
    LET i == hold[a].id IN
    /\ i # 0 /\ T1Ready(r)
    /\ CASE Design = "today" ->
              IF pg.id = i
              THEN /\ pg' = [pg EXCEPT !.exp = PgNow + MaxTTL]
                   /\ hold' = [hold EXCEPT ![a].bend = now + MaxTTL]
                   /\ UNCHANGED <<rd, t2u, losers, loserServed>>
              ELSE IF rUp /\ rd.id = i
              THEN /\ rd' = [rd EXCEPT !.exp = RNow + MaxTTL]
                   /\ hold' = [hold EXCEPT ![a].bend = now + MaxTTL]
                   /\ loserServed' = (loserServed \/ i \in losers)
                   /\ UNCHANGED <<pg, t2u, losers>>
              ELSE /\ hold' = [hold EXCEPT ![a] = NoHold]
                   /\ UNCHANGED <<pg, rd, t2u, losers, loserServed>>
         [] Design = "d0184" ->
              /\ ~Owed \/ ~rUp
              /\ IF pg.id = i
                 THEN /\ pg' = [pg EXCEPT !.exp = PgNow + MaxTTL]
                      /\ hold' = [hold EXCEPT ![a].bend = now + MaxTTL]
                 ELSE /\ hold' = [hold EXCEPT ![a] = NoHold]
                      /\ UNCHANGED pg
              /\ UNCHANGED <<rd, t2u, losers, loserServed>>
         [] Design = "drain" ->
              IF pg.id = i
              THEN /\ pg' = [pg EXCEPT !.exp = PgNow + MaxTTL]
                   /\ hold' = [hold EXCEPT ![a].bend = now + MaxTTL]
                   /\ UNCHANGED <<rd, t2u, losers, loserServed>>
              ELSE IF LoserCheck /\ i \in losers
              THEN /\ hold' = [hold EXCEPT ![a] = NoHold]
                   /\ UNCHANGED <<pg, rd, t2u, losers, loserServed>>
              ELSE IF rUp /\ rd.id = i
              THEN IF LoserCheck /\ pg.id # 0
                   THEN \* the scope is held in Postgres under another ID:
                        \* resolve it now, Postgres wins
                        /\ losers' = losers \cup {i}
                        /\ rd' = NoLock
                        /\ hold' = [hold EXCEPT ![a] = NoHold]
                        /\ UNCHANGED <<pg, t2u, loserServed>>
                   ELSE /\ DrainGrant > 0
                        /\ t2u' = DrainNewT2u
                        /\ rd' = [rd EXCEPT !.exp = RNow + DrainGrant]
                        /\ hold' = [hold EXCEPT ![a].bend = now + DrainGrant]
                        /\ loserServed' = (loserServed \/ i \in losers)
                        /\ UNCHANGED <<pg, losers>>
              ELSE /\ rUp     \* Redis unreadable: 503, nothing learned
                   /\ hold' = [hold EXCEPT ![a] = NoHold]
                   /\ UNCHANGED <<pg, rd, t2u, losers, loserServed>>
    /\ knownP' = IF Design = "d0184" THEN [knownP EXCEPT ![r] = P] ELSE knownP
    /\ UNCHANGED <<env, repRd, repR, P, R, rs, robs, handled,
                   pgDown, raised, pend, pass, req, nextId,
                   released, blind, tainted, lostRel, spurious, lowEpoch>>

T1Release(a, r) ==
    LET i == hold[a].id IN
    /\ i # 0 /\ T1Ready(r)
    /\ hold' = [hold EXCEPT ![a] = NoHold]
    /\ CASE Design = "today" ->
              IF pg.id = i
              THEN /\ pg' = NoLock /\ released' = released \cup {i}
                   /\ UNCHANGED <<rd, losers>>
              ELSE IF rUp /\ rd.id = i
              THEN /\ rd' = NoLock /\ released' = released \cup {i}
                   /\ UNCHANGED <<pg, losers>>
              ELSE UNCHANGED <<pg, rd, losers, released>>
         [] Design = "d0184" ->
              /\ ~Owed \/ ~rUp
              /\ IF pg.id = i
                 THEN /\ pg' = NoLock /\ released' = released \cup {i}
                 ELSE UNCHANGED <<pg, released>>
              /\ UNCHANGED <<rd, losers>>
         [] Design = "drain" ->
              IF pg.id = i
              THEN /\ pg' = NoLock /\ released' = released \cup {i}
                   /\ UNCHANGED <<rd, losers>>
              ELSE IF LoserCheck /\ i \in losers
              THEN UNCHANGED <<pg, rd, losers, released>>
              ELSE IF rUp /\ rd.id = i
              THEN IF LoserCheck /\ pg.id # 0
                   THEN /\ losers' = losers \cup {i} /\ rd' = NoLock
                        /\ UNCHANGED <<pg, released>>
                   ELSE /\ rd' = NoLock /\ released' = released \cup {i}
                        /\ UNCHANGED <<pg, losers>>
              ELSE /\ rUp
                   /\ UNCHANGED <<pg, rd, losers, released>>
    /\ UNCHANGED <<env, repRd, repR, P, R, rs, robs, t2u, handled,
                   pgDown, raised, knownP, pend, pass, req, nextId,
                   blind, tainted, lostRel, loserServed, spurious, lowEpoch>>

-----------------------------------------------------------------------------
(* The reconciliation pass of "today" and "d0184": read Redis, then one     *)
(* Postgres transaction under the advisory lock, then the Redis writes.     *)
PassWanted(r) ==
    CASE Design = "today" -> TRUE
      [] Design = "d0184" -> rs \in {"pending", "owed"} \/ R > P
      [] OTHER -> FALSE

PassRead(r) ==
    /\ Design \in {"today", "d0184"}
    /\ pass[r].ph = "idle" /\ rUp /\ PgOK(r) /\ PassWanted(r)
    /\ LET rd1 == IF Design = "today" /\ rd.id \in pend[r] THEN NoLock ELSE rd IN
       /\ rd' = rd1
       /\ pass' = [pass EXCEPT ![r] = [ph |-> "read", sl |-> rd1, sR |-> R,
                                       sT |-> RNow, rm |-> {}, cp |-> 0]]
    /\ pend' = [pend EXCEPT ![r] = {}]
    /\ UNCHANGED <<env, pg, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, hold, req, nextId, ghosts>>

CopyExp(s) == IF CopyRel THEN PgNow + (s.sl.exp - s.sT) ELSE s.sl.exp

PassCommitToday(r) ==
    LET s == pass[r]
        L == s.sl
        P1 == Max(P, s.sR) IN
    /\ Design = "today" /\ s.ph = "read" /\ PgOK(r)
    /\ P' = P1
    /\ pgDown' = [pgDown EXCEPT ![r] = FALSE]
    /\ IF L.id = 0
       THEN /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1]]
            /\ UNCHANGED <<pg, losers, lostRel, spurious>>
       ELSE IF pg.id = 0
       THEN \* the scope has no Postgres row: copy, and leave the copy in Redis
            /\ pg' = IF CopyExp(s) > PgNow THEN [id |-> L.id, exp |-> CopyExp(s), ep |-> P1]
                     ELSE NoLock
            /\ lostRel' = (lostRel \/ (L.id \in released /\ L.id \notin tainted
                                       /\ CopyExp(s) > PgNow))
            /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1]]
            /\ UNCHANGED <<losers, spurious>>
       ELSE IF L.exp <= RNow
       THEN \* the Redis lock expired: Postgres wins, the loser was not active
            /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1]]
            /\ UNCHANGED <<pg, losers, lostRel, spurious>>
       ELSE \* both live, IDs not compared: Postgres wins, the Redis lock is removed
            /\ losers' = losers \cup {L.id}
            /\ spurious' = (spurious \/ L.id = pg.id)
            /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1, !.rm = {L.id}]]
            /\ UNCHANGED <<pg, lostRel>>
    /\ UNCHANGED <<env, rd, repRd, repR, R, rs, robs, t2u, handled,
                   raised, knownP, pend, hold, req, nextId,
                   released, blind, tainted, loserServed, lowEpoch>>

PassCommit0184(r) ==
    LET s == pass[r]
        L == s.sl
        P1 == Max(P, s.sR) IN
    /\ Design = "d0184" /\ s.ph = "read" /\ PgOK(r)
    /\ IF rs = "none" /\ s.sR <= P
       THEN \* another pass has committed
            /\ pass' = [pass EXCEPT ![r] = IdlePass]
            /\ UNCHANGED <<pg, P, rs, losers, handled, lostRel>>
       ELSE /\ P' = P1
            /\ rs' = "owed"
            /\ IF L.id = 0
               THEN /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1]]
                    /\ UNCHANGED <<pg, losers, handled, lostRel>>
               ELSE IF pg.id = L.id
               THEN \* step 3: the copy of an earlier pass
                    /\ pg' = IF FixMerge THEN [pg EXCEPT !.exp = Max(pg.exp, CopyExp(s))] ELSE pg
                    /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1, !.rm = {L.id}]]
                    /\ UNCHANGED <<losers, handled, lostRel>>
               ELSE IF L.id \in losers \/ (FixHandled /\ L.id \in handled)
               THEN \* step 4: a recorded loser; FixHandled: a lock already copied
                    /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1, !.rm = {L.id}]]
                    /\ UNCHANGED <<pg, losers, handled, lostRel>>
               ELSE IF pg.id = 0
               THEN \* step 5: copy, stamped with the new P, and remove from Redis
                    /\ pg' = IF CopyExp(s) > PgNow THEN [id |-> L.id, exp |-> CopyExp(s), ep |-> P1]
                             ELSE NoLock
                    /\ handled' = handled \cup {L.id}
                    /\ lostRel' = (lostRel \/ (L.id \in released /\ L.id \notin tainted
                                               /\ CopyExp(s) > PgNow))
                    /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1, !.rm = {L.id}]]
                    /\ UNCHANGED losers
               ELSE \* step 6: both held; Postgres wins while both live
                    /\ losers' = IF L.exp > RNow THEN losers \cup {L.id} ELSE losers
                    /\ pass' = [pass EXCEPT ![r] = [s EXCEPT !.ph = "commit", !.cp = P1, !.rm = {L.id}]]
                    /\ UNCHANGED <<pg, handled, lostRel>>
    /\ UNCHANGED <<env, rd, repRd, repR, R, robs, t2u,
                   pgDown, raised, knownP, pend, hold, req, nextId,
                   released, blind, tainted, loserServed, spurious, lowEpoch>>

PassCommit(r) == PassCommitToday(r) \/ PassCommit0184(r)

\* The pass's transaction cannot run: the replica lost Postgres after the read.
PassAbort(r) ==
    /\ Design \in {"today", "d0184"} /\ pass[r].ph = "read" /\ ~PgOK(r)
    /\ pass' = [pass EXCEPT ![r] = IdlePass]
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, hold, req, nextId, ghosts>>

\* After the commit: the removals by ID, the epoch mirror, and under d0184 the
\* return to "none", guarded by the state and the P the pass committed.
PassRemove(r) ==
    /\ Design \in {"today", "d0184"} /\ pass[r].ph = "commit" /\ rUp
    /\ rd' = IF rd.id \in pass[r].rm THEN NoLock ELSE rd
    /\ R' = Max(R, pass[r].cp)
    /\ rs' = IF Design = "d0184" /\ rs = "owed" /\ P = pass[r].cp /\ PgOK(r)
             THEN "none" ELSE rs
    /\ pass' = [pass EXCEPT ![r] = IdlePass]
    /\ UNCHANGED <<env, pg, repRd, repR, P, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, hold, req, nextId, ghosts>>

\* Redis does not answer after the commit. "today" keeps the failed removals in
\* the replica's memory (pendingRemovals); d0184 keeps the state "owed".
PassRemoveFails(r) ==
    /\ Design \in {"today", "d0184"} /\ pass[r].ph = "commit" /\ ~rUp
    /\ pend' = IF Design = "today" THEN [pend EXCEPT ![r] = pend[r] \cup pass[r].rm] ELSE pend
    /\ pass' = [pass EXCEPT ![r] = IdlePass]
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, hold, req, nextId, ghosts>>

(* LT-4 (d0184): the bounded commit.                                        *)
BoundedCommit(r) ==
    /\ Design = "d0184" /\ PgOK(r) /\ ~rUp
    /\ rs = "pending" /\ PgNow >= robs + MaxTTL + Margin
    /\ P' = P + 1 /\ rs' = "owed"
    /\ UNCHANGED <<env, pg, rd, repRd, repR, R, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>

(* LT-3 (d0184): the leader's loop mirrors P to Redis when it reads R < P.  *)
Mirror(r) ==
    /\ Design = "d0184" /\ PgOK(r) /\ rUp /\ rs = "none" /\ R < P
    /\ R' = P
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, pass, hold, req, nextId, ghosts>>

-----------------------------------------------------------------------------
(* drain: the sweep. It records a Redis lock whose scope Postgres holds     *)
(* under another ID as the loser, and removes recorded losers from Redis.   *)
(* With CloseEarly it ends the drain window once Redis holds no lock.       *)
SweepCommit(r) ==
    /\ Design = "drain" /\ pass[r].ph = "idle" /\ PgOK(r) /\ rUp
    /\ \/ /\ rd.id # 0 /\ pg.id # 0 /\ pg.id # rd.id /\ rd.id \notin losers
          /\ losers' = losers \cup {rd.id}
          /\ pass' = [pass EXCEPT ![r] = [IdlePass EXCEPT !.ph = "commit", !.rm = {rd.id}]]
          /\ UNCHANGED t2u
       \/ /\ rd.id # 0 /\ rd.id \in losers
          /\ pass' = [pass EXCEPT ![r] = [IdlePass EXCEPT !.ph = "commit", !.rm = {rd.id}]]
          /\ UNCHANGED <<losers, t2u>>
       \/ /\ CloseEarly /\ rd.id = 0 /\ PgNow < t2u
          /\ ~CloseMargin \/ PgNow > t2u - MaxTTL
          /\ t2u' = Closed
          /\ UNCHANGED <<losers, pass>>
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, rs, robs, handled,
                   pgDown, raised, knownP, pend, hold, req, nextId, ghosts>>

SweepRemove(r) ==
    /\ Design = "drain" /\ pass[r].ph = "commit" /\ rUp
    /\ rd' = IF rd.id \in pass[r].rm THEN NoLock ELSE rd
    /\ pass' = [pass EXCEPT ![r] = IdlePass]
    /\ UNCHANGED <<env, pg, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, hold, req, nextId, ghosts>>

SweepRemoveFails(r) ==
    /\ Design = "drain" /\ pass[r].ph = "commit" /\ ~rUp
    /\ pass' = [pass EXCEPT ![r] = IdlePass]
    /\ UNCHANGED <<env, pg, rd, repRd, repR, P, R, rs, robs, t2u, losers, handled,
                   pgDown, raised, knownP, pend, hold, req, nextId, ghosts>>

-----------------------------------------------------------------------------
Next ==
    \/ Tick \/ PgFail \/ PgRecover \/ RFail \/ RRecover \/ Replicate \/ Failover
    \/ \E r \in Replicas :
          \/ CutOff(r) \/ Reconnect(r) \/ Crash(r) \/ ObservePgDown(r) \/ Mark(r)
          \/ PassRead(r) \/ PassCommit(r) \/ PassAbort(r) \/ PassRemove(r)
          \/ PassRemoveFails(r) \/ BoundedCommit(r) \/ Mirror(r)
          \/ SweepCommit(r) \/ SweepRemove(r) \/ SweepRemoveFails(r)
    \/ \E a \in Agents :
          \/ T2Land(a)
          \/ \E r \in Replicas :
                \/ T2Start(a, r) \/ T2Extend(a, r) \/ T2Release(a, r)
                \/ T1Acquire(a, r) \/ T1AcqBlockedByReleased(a, r)
                \/ T1AcqHeldInRedis(a, r) \/ T1Extend(a, r) \/ T1Release(a, r)

Spec == Init /\ [][Next]_vars

\* The recovery steps that a live system keeps taking: time, the marks, the
\* passes, the bounded commit, the mirror, and the sweep. Agents and faults
\* have no fairness.
Fairness ==
    /\ WF_vars(Tick)
    /\ \A r \in Replicas :
          /\ WF_vars(Mark(r)) /\ WF_vars(PassRead(r)) /\ WF_vars(PassCommit(r))
          /\ WF_vars(PassAbort(r)) /\ WF_vars(PassRemove(r)) /\ WF_vars(PassRemoveFails(r))
          /\ WF_vars(BoundedCommit(r)) /\ WF_vars(Mirror(r))
          /\ WF_vars(SweepCommit(r)) /\ WF_vars(SweepRemove(r)) /\ WF_vars(SweepRemoveFails(r))

LiveSpec == Spec /\ Fairness

-----------------------------------------------------------------------------
(* Properties.                                                              *)
LockRec == [id : 0..MaxIds, exp : Int, ep : Nat]
TypeOK ==
    /\ now \in 0..MaxTime
    /\ pg \in LockRec /\ rd \in LockRec /\ repRd \in LockRec
    /\ P \in Nat /\ R \in Nat
    /\ rs \in {"none", "pending", "owed"}
    /\ losers \subseteq Ids /\ handled \subseteq Ids
    /\ hold \in [Agents -> [id : 0..MaxIds, bend : Int]]
    /\ nextId \in 1..(MaxIds + 1)

\* Two agents act on locks of the one scope at once only when the overlap is
\* the documented outage split brain (a Tier 2 lock granted while the other
\* lock was held: Tier 2 cannot see Postgres), a lock that a resolution has
\* recorded as the loser (its holder learns it on its next call), or a lock
\* that a Redis failover lost or brought back.
Excused(i, j) ==
    \/ <<i, j>> \in blind \/ <<j, i>> \in blind
    \/ i \in losers \/ j \in losers
    \/ i \in tainted \/ j \in tainted
Mutex ==
    \A a, b \in Agents :
        (a # b /\ hold[a].id # 0 /\ hold[b].id # 0) => Excused(hold[a].id, hold[b].id)

\* No released lock comes back: no Postgres row holds a released lock ID, and
\* no acquisition is refused because of one.
NoLostRelease == /\ ~lostRel
                 /\ (pg.id \in released => pg.id \in tainted)

\* A lock recorded as the loser of a resolution is not extended while Postgres
\* answers.
LoserNotServed == ~loserServed

\* A pass never records a conflict between a lock and its own copy (LOPSSVC-I4).
NoSpuriousConflict == ~spurious

\* LT-5's claim: every Tier 2 lock carries an epoch above the Postgres epoch.
RaiseAboveP == ~lowEpoch

\* The Postgres epoch never decreases.
EpochMonotonic == [][P' >= P]_vars

\* Liveness. Once Postgres stays reachable from every replica, Tier 1 serves
\* acquisitions again, unless the behavior ends at MaxTime while the wait is
\* only for the clock.
StableUp == pgUp /\ cut = {}
GateOpen ==
    CASE Design = "today" -> TRUE
      [] Design = "d0184" -> ~Owed
      [] Design = "drain" -> rUp \/ PgNow >= t2u \/ ~Window
WaitsOnClock ==
    /\ now = MaxTime /\ ~rUp
    /\ CASE Design = "d0184" -> rs = "pending" /\ PgNow < robs + MaxTTL + Margin
         [] Design = "drain" -> PgNow < t2u /\ t2u <= PgNow + MaxTTL + Margin
         [] OTHER -> FALSE
WaitEnds == <>[]StableUp => <>[](GateOpen \/ WaitsOnClock)

\* Once both stores stay reachable, the recovery finishes: under d0184 the
\* state returns to "none"; under drain no recorded loser and no unresolved
\* scope held in both stores remains in Redis.
Settled ==
    CASE Design = "today" -> TRUE
      [] Design = "d0184" -> rs = "none"
      [] Design = "drain" -> ~(rd.id # 0 /\ (rd.id \in losers \/ (pg.id # 0 /\ pg.id # rd.id)))
RecoveryFinishes == <>[](StableUp /\ rUp) => <>[]Settled

Symmetry == Permutations(Agents) \cup Permutations(Replicas)
=============================================================================
