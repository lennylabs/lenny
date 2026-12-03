---------------------------- MODULE ErasureCatchup ----------------------------
(***************************************************************************)
(* A model of the budget data of an erased user across the restore         *)
(* catch-up of change 0195, option (c) of O25 ("LR-6 proposed revision    *)
(* (O25 (c)): catch-up at startup"), against the design of change 0170 as *)
(* written: the fences of "BG-9" **User erasure.** (BGR-15 to BGR-18) and  *)
(* the counter rebuild of **A Redis loss.**, with no Redis tombstone.      *)
(* README.md in this directory states why this module is separate from    *)
(* ErasureTombstones.tla, maps each action to its source, and states each *)
(* property and abstraction.                                               *)
(*                                                                         *)
(* Postgres has been restored to a time T before the erasure of user u     *)
(* completed, and the journal holds the erasure's entry, which the         *)
(* restored database lacks. Redis was not restored: it holds what it held  *)
(* when Lenny stopped, after the original erasure deleted u's counters.    *)
(* The restored database holds u's pre-erasure checkpoint. Two partitions *)
(* are modelled: "u", a partition that names the erased user, whose        *)
(* content is a set of tags ("old": data from before the erasure; "fresh": *)
(* spend of the returning user after the erasure), and "v", a partition    *)
(* of a user who is not erased, whose counter is a number.                 *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS
    Leftover,           \* Redis holds a leftover of u from before the erasure when Lenny stops
    Fresh,              \* Redis holds spend of the returning user u when Lenny stops
    RestoredRestricted, \* the restored database holds u's row with processing_restricted set
    SkipErased,         \* catch-up step 4 leaves out a partition naming a user whose erasure entry is missing
    ReplayRedis,        \* the replayed erasure deletes u's Redis counters (step 6)
    ReplayJobRow,       \* the replayed erasure leaves a completed erasure job row of u in the database
    CatchupWait,        \* the catch-up waits for the Redis replica to apply its deletion of u before it goes on
    Atomic,             \* the larger-of is computed inside Redis, in the script that writes the counter
    LateDelivery,       \* a Redis command can reach Redis after the step that sent it went on
    OldPods,            \* writers that a skipped step 1 leaves running charge v during the catch-up
    MaxSpend,           \* the largest spend of v in a behavior
    MaxNet,             \* Redis commands in flight at once
    MaxLog,             \* operations in the Redis replication stream
    MaxRedisLoss,       \* losses of every Redis copy per behavior
    MaxRedisFailover    \* Redis failovers per behavior

ASSUME Leftover \in BOOLEAN /\ Fresh \in BOOLEAN /\ RestoredRestricted \in BOOLEAN
ASSUME SkipErased \in BOOLEAN /\ ReplayRedis \in BOOLEAN /\ ReplayJobRow \in BOOLEAN
ASSUME CatchupWait \in BOOLEAN /\ Atomic \in BOOLEAN /\ LateDelivery \in BOOLEAN
ASSUME OldPods \in BOOLEAN
ASSUME MaxSpend >= 2 /\ MaxNet >= 1 /\ MaxLog >= 1

Parts == {"u", "v"}
Tags == {"old", "fresh"}
Max(a, b) == IF a > b THEN a ELSE b

\* The restored checkpoint of v, written at T, and the spend Redis holds
\* for v when Lenny stops: one unit was spent after T.
CheckpointAtT == 1
SpendAtStop == 2

VARIABLES
    \* the catch-up: "s4" (step 4, Redis), "s6" (steps 5 and 6, the replay),
    \* "waitr" (waiting for the replica), "s8" (step 8), "done"; and the
    \* partitions step 4 has handled
    cu, s4,
    \* Redis: u's key and v's counter on the primary and on the replica, and
    \* the replication stream of [p, s, n] operations, each carrying the
    \* value the key takes
    ru, rru, rv, rrv, rlog,
    \* the Redis commands in flight: [p, op ("max" or "set"), s, n, post],
    \* post: sent after the catch-up finished
    net,
    \* Postgres: u's checkpoint and durable records (tags), v's checkpoint,
    \* u's processing_restricted flag, and a completed erasure job of u
    pgu, pgv, restricted, jobRow,
    \* the spend of v that Lenny accepted
    spentV,
    \* ghosts: a datum of u from before the erasure was in a store when the
    \* catch-up finished; a step deleted or overwrote fresh spend of u; a
    \* writer after the catch-up wrote u's data from before the erasure; a
    \* Redis fault lost spend of v
    residue, freshLost, fenceLeak, vLossy,
    \* fault budgets
    lossLeft, rfoLeft

redisVars == <<ru, rru, rv, rrv, rlog>>
pgVars == <<pgu, pgv, restricted, jobRow>>
ghostVars == <<residue, freshLost, fenceLeak, vLossy>>
vars == <<cu, s4, redisVars, net, pgVars, spentV, ghostVars, lossLeft, rfoLeft>>

Op(p, s, n) == [p |-> p, s |-> s, n |-> n]

\* BGR-15: the rebuild after a Redis loss writes nothing of a partition that
\* names a user whose processing is restricted, or whose erasure job
\* completed at or after the start of the partition's open period minus the
\* margin. The period in which the erasure completed is open throughout a
\* behavior, so a completed job row fences the rebuild.
RebuildFenced == restricted \/ jobRow

\* The periodic checkpoint's fence compares the job's completion with the
\* pass start minus the margin; the replayed erasure completed long before
\* any pass after the catch-up, so only the flag fences it.
CheckpointFenced == restricted

\* The command a rebuild sends for a partition, from what it reads now. With
\* Atomic the script takes the larger of the counter and the value it
\* carries; without, it writes the larger of the values the rebuild read,
\* as the MAX rule of §12.4 writes its result.
RebuildCmd(p, post) ==
    IF p = "u"
      THEN IF Atomic THEN [p |-> "u", op |-> "max", s |-> pgu, n |-> 0, post |-> post]
           ELSE [p |-> "u", op |-> "set", s |-> ru \cup pgu, n |-> 0, post |-> post]
      ELSE IF Atomic THEN [p |-> "v", op |-> "max", s |-> {}, n |-> pgv, post |-> post]
           ELSE [p |-> "v", op |-> "set", s |-> {}, n |-> Max(rv, pgv), post |-> post]

Send(m) ==
    /\ m \in net \/ Cardinality(net) < MaxNet
    /\ net' = net \cup {m}

\* Without LateDelivery, a step waits for the replies to the commands it
\* sent before the catch-up goes on.
Settled == LateDelivery \/ net = {}

-----------------------------------------------------------------------------
(* The catch-up                                                            *)
-----------------------------------------------------------------------------

\* Step 4: each counter is rebuilt as the larger of the Redis value and the
\* restored checkpoint ("Redis after a rewind"), under the fence of BGR-15,
\* which reads the restored database. Under SkipErased the catch-up, which
\* recorded the missing entries in step 1, leaves u out.
Step4(p) ==
    /\ cu = "s4" /\ p \notin s4
    /\ s4' = s4 \cup {p}
    /\ IF p = "u" /\ (SkipErased \/ RebuildFenced)
         THEN UNCHANGED net
         ELSE Send(RebuildCmd(p, FALSE))
    /\ cu' = IF s4' = Parts THEN "s6" ELSE cu
    /\ UNCHANGED <<redisVars, pgVars, spentV, ghostVars, lossLeft, rfoLeft>>

\* Steps 5 and 6: the replayed erasure deletes u's budget rows (BGR-16) and,
\* under ReplayRedis, u's Redis counters on the primary. The completion
\* clears the flag; under ReplayJobRow it leaves a completed job row.
Replay ==
    /\ cu = "s6" /\ Settled
    /\ pgu' = {}
    /\ restricted' = FALSE
    /\ jobRow' = ReplayJobRow
    /\ IF ReplayRedis
         THEN /\ ru' = {}
              /\ rlog' = Append(rlog, Op("u", {}, 0))
              /\ freshLost' = (freshLost \/ "fresh" \in ru)
         ELSE UNCHANGED <<ru, rlog, freshLost>>
    /\ cu' = IF CatchupWait /\ ReplayRedis THEN "waitr" ELSE "s8"
    /\ UNCHANGED <<s4, rru, rv, rrv, net, pgv, spentV, residue, fenceLeak, vLossy,
                   lossLeft, rfoLeft>>

\* WAIT returns once the replica has applied the deletion.
WaitDone ==
    /\ cu = "waitr"
    /\ \A i \in 1..Len(rlog) : rlog[i].p # "u"
    /\ cu' = "s8"
    /\ UNCHANGED <<s4, redisVars, net, pgVars, spentV, ghostVars, lossLeft, rfoLeft>>

\* Step 8: the counters that depend on the replay are rebuilt, under the
\* fence, and the catch-up finishes. S1 is recorded here.
Finish ==
    /\ cu = "s8" /\ Settled
    /\ IF RebuildFenced THEN UNCHANGED net ELSE Send(RebuildCmd("u", FALSE))
    /\ cu' = "done"
    /\ residue' = ("old" \in ru \cup rru \cup pgu)
    /\ UNCHANGED <<s4, redisVars, pgVars, spentV, freshLost, fenceLeak, vLossy,
                   lossLeft, rfoLeft>>

-----------------------------------------------------------------------------
(* Redis                                                                   *)
-----------------------------------------------------------------------------

\* A command runs on the primary, which replicates its effect.
Deliver ==
    \E m \in net :
       /\ net' = net \ {m}
       /\ IF m.p = "u"
            THEN LET new == IF m.op = "max" THEN ru \cup m.s ELSE m.s IN
                 /\ ru' = new
                 /\ rlog' = Append(rlog, Op("u", new, 0))
                 /\ freshLost' = (freshLost \/ "fresh" \in ru \ new)
                 /\ UNCHANGED rv
            ELSE LET new == IF m.op = "max" THEN Max(rv, m.n) ELSE m.n IN
                 /\ rv' = new
                 /\ rlog' = Append(rlog, Op("v", {}, new))
                 /\ UNCHANGED <<ru, freshLost>>
       /\ UNCHANGED <<cu, s4, rru, rrv, pgVars, spentV, residue, fenceLeak, vLossy,
                      lossLeft, rfoLeft>>

Replicate ==
    /\ rlog # <<>>
    /\ LET op == Head(rlog) IN
         IF op.p = "u" THEN rru' = op.s /\ UNCHANGED rrv
         ELSE rrv' = op.n /\ UNCHANGED rru
    /\ rlog' = Tail(rlog)
    /\ UNCHANGED <<cu, s4, ru, rv, net, pgVars, spentV, ghostVars, lossLeft, rfoLeft>>

\* A WAIT in progress fails with the primary it waited on, and the replay's
\* Redis deletion runs again.
CuAfterRedisFault == IF cu = "waitr" THEN "s6" ELSE cu

RedisLoss ==
    /\ lossLeft > 0
    /\ lossLeft' = lossLeft - 1
    /\ ru' = {} /\ rru' = {} /\ rv' = 0 /\ rrv' = 0 /\ rlog' = <<>>
    /\ vLossy' = (vLossy \/ spentV > 0)
    /\ cu' = CuAfterRedisFault
    /\ UNCHANGED <<s4, net, pgVars, spentV, residue, freshLost, fenceLeak, rfoLeft>>

\* The replica is promoted with what it has applied.
RedisFailover ==
    /\ rfoLeft > 0
    /\ rfoLeft' = rfoLeft - 1
    /\ ru' = rru /\ rv' = rrv /\ rlog' = <<>>
    /\ vLossy' = (vLossy \/ rrv < rv)
    /\ cu' = CuAfterRedisFault
    /\ UNCHANGED <<s4, rru, rrv, net, pgVars, spentV, residue, freshLost, fenceLeak,
                   lossLeft>>

-----------------------------------------------------------------------------
(* Writers                                                                 *)
-----------------------------------------------------------------------------

\* A charge to v: after the catch-up, or during it from a writer that a
\* skipped step 1 left running.
ChargeV ==
    /\ cu = "done" \/ OldPods
    /\ spentV < MaxSpend
    /\ rv' = rv + 1
    /\ rlog' = Append(rlog, Op("v", {}, rv + 1))
    /\ spentV' = spentV + 1
    /\ UNCHANGED <<cu, s4, ru, rru, rrv, net, pgVars, ghostVars, lossLeft, rfoLeft>>

\* The periodic checkpoint after the catch-up copies u's counter into
\* Postgres unless its fence holds.
CheckpointU ==
    /\ cu = "done"
    /\ ~CheckpointFenced
    /\ ru # pgu
    /\ pgu' = ru
    /\ fenceLeak' = (fenceLeak \/ "old" \in ru \ pgu)
    /\ UNCHANGED <<cu, s4, redisVars, net, pgv, restricted, jobRow, spentV, residue,
                   freshLost, vLossy, lossLeft, rfoLeft>>

\* The rebuild of u's counter after the catch-up, after a Redis loss or on
\* a reconcile, under its fence.
RebuildU ==
    /\ cu = "done"
    /\ ~RebuildFenced
    /\ LET m == RebuildCmd("u", TRUE) IN
         /\ Send(m)
         /\ fenceLeak' = (fenceLeak \/ (m.op = "max" /\ "old" \in m.s \ ru)
                                    \/ (m.op = "set" /\ "old" \in m.s \ ru))
    /\ UNCHANGED <<cu, s4, redisVars, pgVars, spentV, residue, freshLost, vLossy,
                   lossLeft, rfoLeft>>

-----------------------------------------------------------------------------

U0 == (IF Leftover THEN {"old"} ELSE {}) \cup (IF Fresh THEN {"fresh"} ELSE {})

Init ==
    /\ cu = "s4" /\ s4 = {}
    /\ ru = U0 /\ rru = U0
    /\ rv = SpendAtStop /\ rrv = SpendAtStop /\ rlog = <<>>
    /\ net = {}
    /\ pgu = {"old"} /\ pgv = CheckpointAtT
    /\ restricted = RestoredRestricted /\ jobRow = FALSE
    /\ spentV = SpendAtStop
    /\ residue = FALSE /\ freshLost = FALSE /\ fenceLeak = FALSE /\ vLossy = FALSE
    /\ lossLeft = MaxRedisLoss /\ rfoLeft = MaxRedisFailover

Next ==
    \/ \E p \in Parts : Step4(p)
    \/ Replay \/ WaitDone \/ Finish
    \/ Deliver \/ Replicate \/ RedisLoss \/ RedisFailover
    \/ ChargeV \/ CheckpointU \/ RebuildU

Spec == Init /\ [][Next]_vars

\* Fairness for the liveness check: the catch-up takes its steps, Redis runs
\* the commands in flight, and replication applies the stream.
Fairness ==
    /\ \A p \in Parts : WF_vars(Step4(p))
    /\ WF_vars(Replay) /\ WF_vars(WaitDone) /\ WF_vars(Finish)
    /\ WF_vars(Deliver) /\ WF_vars(Replicate)

LiveSpec == Spec /\ Fairness

\* Bounds the replication stream (README.md, "Bounds").
LogBound == Len(rlog) <= MaxLog

-----------------------------------------------------------------------------
(* Properties                                                              *)
-----------------------------------------------------------------------------

TypeOK ==
    /\ cu \in {"s4", "s6", "waitr", "s8", "done"} /\ s4 \subseteq Parts
    /\ ru \subseteq Tags /\ rru \subseteq Tags
    /\ rv \in 0..MaxSpend /\ rrv \in 0..MaxSpend
    /\ \A i \in 1..Len(rlog) : rlog[i].p \in Parts /\ rlog[i].s \subseteq Tags
    /\ \A m \in net : m.p \in Parts /\ m.op \in {"max", "set"} /\ m.s \subseteq Tags
    /\ Cardinality(net) <= MaxNet
    /\ pgu \subseteq Tags /\ pgv \in 0..MaxSpend
    /\ restricted \in BOOLEAN /\ jobRow \in BOOLEAN /\ spentV \in 0..MaxSpend
    /\ residue \in BOOLEAN /\ freshLost \in BOOLEAN /\ fenceLeak \in BOOLEAN
    /\ vLossy \in BOOLEAN

\* C1: when the catch-up finishes, no datum of u from before the erasure is
\* in the Redis primary, the Redis replica, or Postgres.
CatchupClean == ~residue

\* C2: after the catch-up, no datum of u from before the erasure is in any
\* store, and none is in flight to Redis.
CleanAfterCatchup ==
    cu = "done" => /\ "old" \notin ru \cup rru \cup pgu
                   /\ \A m \in net : "old" \notin m.s

\* C3: the fences of BGR-15 refuse every write after the catch-up of u's
\* data from before the erasure: no periodic checkpoint and no rebuild
\* writes it.
FenceHolds == ~fenceLeak

\* C4: the rebuild loses no spend of v: unless a Redis fault lost some, the
\* counter is at least the spend Lenny accepted.
NoSpendLost == ~vLossy => rv >= spentV

\* C5 (a cost, checked to show whether it occurs): no step of the catch-up
\* deletes or overwrites the returning user's spend.
FreshKept == ~freshLost

\* L1: the catch-up finishes.
CatchupFinishes == <>(cu = "done")

=============================================================================
