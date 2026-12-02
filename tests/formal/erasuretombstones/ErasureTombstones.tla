-------------------------- MODULE ErasureTombstones --------------------------
(***************************************************************************)
(* A model of candidate B of the proposal "Erasure of quota and budget    *)
(* data: tombstones and one cleanup pass": a tombstone committed on the   *)
(* Postgres primary, a write filter on every gateway replica, a write     *)
(* deadline that Redis checks against TIME and Postgres against           *)
(* clock_timestamp(), and a leader cleanup pass whose qualifying run      *)
(* starts after the horizon t0 + D + 2m, waits for the Postgres writers   *)
(* that could have passed their check before it, deletes, and waits for   *)
(* Redis replication of its deletions. The constants select revision 2,   *)
(* 3, 4, or 4.1 of the proposal and the variants each revision's review   *)
(* asked about. README.md in this directory maps each action to the       *)
(* proposal and states each property and abstraction.                     *)
(*                                                                         *)
(* One subject is deleted: an erased user, a deleted budget, or a deleted *)
(* tenant (Kind). Every record in the model names that subject, and every *)
(* datum a writer holds was read or produced from the subject's data from *)
(* before the deletion; the returning user's new data (Fresh) is tracked  *)
(* only to check that the filter never drops it. The subject's Redis data *)
(* is two keys: "k", which the pass computes from the tombstone and the   *)
(* rows it reads, and "o", an orphan that only a scan of Redis finds.     *)
(*                                                                         *)
(* Time is a discrete clock, `now`, the true time. Every host reads it    *)
(* with a fixed offset: gOff[r] for gateway replica r, rOff for Redis,    *)
(* lOff for the leader that runs the cleanup pass, and pgOff for the      *)
(* current Postgres primary (0 until a failover makes the standby's       *)
(* offset sbOff the primary's). Every offset is within Skew of both       *)
(* Postgres hosts; Skew = M is the proposal's assumption, Skew > M breaks *)
(* it.                                                                     *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS
    Replicas,       \* gateway replicas; each runs one writer
    Kind,           \* "user", "budget", or "tenant"
    Keys,           \* the subject's Redis keys writers write: {"k"} or {"k", "o"}
    Inputs,         \* what a write's deadline and filter cover (README.md)
    Filter,         \* TRUE: the write filter applies
    Deadline,       \* TRUE: the store checks the write deadline
    ChargesUntil,   \* until when an in-memory charge naming the subject can be accumulated
    D,              \* the write deadline, in ticks
    M,              \* the clock margin m, in ticks
    Skew,           \* the largest clock offset a behavior uses
    HorizonTicks,   \* D + 2M in the proposal
    ListStamp,      \* "send": the list's time is stamped before the query; "recv": when the response arrives
    RunClock,       \* "primary": the run's start is read on the Postgres primary; "leader": on the leader's clock
    PgStatement,    \* how a Postgres write gets its transaction ID, its lock, and its check
    XminWait,       \* TRUE: the qualifying run waits for the Postgres writers before it
    RedisWait,      \* "wait": WAIT after the deletions; "regrace": delete again after a grace; "none"
    TombTime,       \* "created": t0 is created_at, the start of the tombstone's transaction; "effective": a time read after its commit
    MaxTombGap,     \* instants from the start of the tombstone's transaction to its commit and to effective_at
    Order,          \* how user erasure ends: "rev2", "rev3", or "nowait"
    StaleMode,      \* TRUE: a replica whose list is older than StaleAge makes no write (BE-7 (a))
    StaleAge,       \* budgets.tombstoneListMaxAgeSeconds, in ticks
    ReceiptWait,    \* revision 3's wait from the tombstone's deletion to the receipt: StaleAge + M (revision 4), StaleAge + 2M (revision 4.1)
    Orphans,        \* the orphan scan: "none", "run" (in every qualifying run and at its interval), "interval" (only at its interval)
    Fresh,          \* TRUE: the returning user writes after the receipt
    RetireNeedsRun, \* TRUE: a budget or tenant tombstone retires only after a qualifying run
    Backing,        \* "none"; "rows": a retired budget or tenant tombstone stays in the replicas' list (revision 4)
    Expire,         \* TRUE: a retained identifier expires after a scan that finds nothing (BE-15 (b), revision 4.1)
    AssumedLag,     \* the replication lag the expiry rule assumes, in ticks
    LagBound,       \* the replication lag that holds: 0, none; n >= 1, the replica applies each operation within n ticks
    CreatedAt,      \* BE-14 (d): "off"; "qualified": a hash's createdAt is compared with the qualifying run's
                    \* start once the run qualifies; "completed": only once the job has completed
    Retention,      \* budgets.tombstoneRetentionSeconds, in ticks
    T0Max,          \* the latest instant at which the tombstone's transaction starts
    MaxTime,        \* the last instant of a behavior
    MaxNet,         \* Redis commands in flight at once
    MaxLog,         \* operations in the Redis replication stream
    MaxRedisLoss,   \* losses of every Redis copy per behavior
    MaxRedisFailover, \* Redis failovers per behavior
    MaxPgFailover   \* Postgres failovers per behavior

ASSUME Kind \in {"user", "budget", "tenant"}
ASSUME Keys \in {{"k"}, {"k", "o"}}
ASSUME Inputs \in {"design", "reads", "filtered", "snapshot", "snapcharges"}
ASSUME Filter \in BOOLEAN /\ Deadline \in BOOLEAN /\ XminWait \in BOOLEAN
ASSUME ChargesUntil \in {"tombstone", "list", "gone"}
ASSUME ListStamp \in {"send", "recv"} /\ RunClock \in {"primary", "leader"}
ASSUME PgStatement \in {"atomic", "split", "xidfirst", "xidcheck"}
ASSUME RedisWait \in {"wait", "regrace", "none"}
ASSUME TombTime \in {"created", "effective"} /\ MaxTombGap >= 0
ASSUME Order \in {"rev2", "rev3", "nowait"}
ASSUME StaleMode \in BOOLEAN /\ StaleAge >= 1 /\ ReceiptWait >= 0
ASSUME Orphans \in {"none", "run", "interval"}
ASSUME Fresh \in BOOLEAN /\ RetireNeedsRun \in BOOLEAN
ASSUME Backing \in {"none", "rows"}
ASSUME Expire \in BOOLEAN /\ (Expire => Backing = "rows" /\ AssumedLag >= 1)
ASSUME LagBound >= 0
ASSUME CreatedAt \in {"off", "qualified", "completed"}
ASSUME D >= 1 /\ M >= 0 /\ Skew >= 0 /\ HorizonTicks >= 0
ASSUME T0Max >= 0 /\ MaxTime > T0Max /\ MaxNet >= 1 /\ MaxLog >= 2


\* A time later than every instant of a behavior: the deadline of a write
\* that carries no input with a time, or of a write when no deadline
\* applies, and t0 before effective_at is set.
Inf == 1000

\* The createdAt of a hash that existed before the behavior, and the value a
\* key, a row, or an operation holds when createdAt is not tracked
\* (CreatedAt = "off") or the key is absent.
NoC == -2

Abs(x) == IF x < 0 THEN -x ELSE x
Min(a, b) == IF a < b THEN a ELSE b
Max(a, b) == IF a > b THEN a ELSE b
Offsets == -Skew..Skew
Range(s) == {s[i] : i \in 1..Len(s)}

\* Revision 2's transaction wait captures the writers that hold a
\* transaction ID at the run's start; revision 3's waits for every older
\* writer that holds a lock (README.md).
Rev3Wait == PgStatement \in {"xidfirst", "xidcheck"}

VARIABLES
    now,
    \* clock offsets
    gOff, rOff, lOff, pgOff, sbOff,
    \* per replica: its tombstone list, the list's time (t), whether it
    \* names the subject by a live tombstone (n), and, under Backing =
    \* "rows", whether it names a budget or tenant tombstone of the subject,
    \* live or retired and not expired (b)
    lst,
    \* per replica: an in-memory charge (wd) and the time it contributes to a
    \* deadline (wst); under Inputs = "snapshot", data read from a store
    \* (wr), and, under CreatedAt # "off", the earliest createdAt of what it
    \* read (wc); and its Postgres transaction: "none", "xid" (it holds an
    \* ID and no lock), "checked" (its check passed and it has not written),
    \* "open" (it holds a lock and has written, not yet committed)
    wd, wst, wr, wc, wtx,
    \* the Redis commands in flight: [dl |-> deadline, key |-> key,
    \* c |-> the createdAt the write carries]
    net,
    \* Redis: the keys on the primary and on the replica, their createdAt
    \* fields (rpc, rrc), and the replication stream of
    \* <<op, key, time appended, createdAt>> operations
    rp, rr, rpc, rrc, rlog,
    \* Postgres: a committed row names the subject, and its createdAt
    pg, pgc,
    \* the tombstone ("none", "live", "retired", "expired": a retired budget
    \* or tenant tombstone whose identifier left the replicas' list); t0, its
    \* time on the primary's clock that the horizon counts from; the start
    \* of its transaction on the primary's clock (created_at) and in true
    \* time; and the primary's clock when user erasure deleted it
    tomb, t0, tcreated, tbegin, tdel,
    \* the job: "pre", "tx" (the tombstone's transaction is open),
    \* "sweeping", "retiring" (revision 3: the tombstone is deleted and the
    \* job waits for the replicas' lists), "done" (the receipt is written,
    \* or tenant deletion entered Phase 5)
    job,
    \* the cleanup pass: its phase, its start time, the writers it waits for,
    \* and when it deleted (for the grace of RedisWait = "regrace")
    run,
    \* a qualifying run has completed
    qualified,
    \* BE-14 (d): the start of the qualifying run, recorded on the job when
    \* it qualifies (Inf before); BE-15 (b): the primary's clock at the
    \* latest deletion of a key of the subject
    cut, lastDel,
    \* ghosts: a record named the subject at the receipt; the filter, or the
    \* createdAt rule, dropped a write of the returning user; "none",
    \* "pending" from a Redis failover until the next orphan scan, "scanned"
    \* after it; the returning user wrote into a hash restored from the past
    receiptResidue, freshFiltered, foScan, freshMixed,
    \* fault budgets
    lossLeft, rfoLeft, pfoLeft

clockVars == <<gOff, rOff, lOff, pgOff, sbOff>>
writerVars == <<lst, wd, wst, wr, wc, wtx>>
redisVars == <<rp, rr, rpc, rrc, rlog>>
storeVars == <<net, redisVars, pg, pgc>>
tombVars == <<tomb, t0, tcreated, tbegin, tdel>>
passVars == <<cut, lastDel>>
jobVars == <<tombVars, job, run, qualified, passVars>>
ghostVars == <<receiptResidue, freshFiltered, foScan, freshMixed>>
budgetVars == <<lossLeft, rfoLeft, pfoLeft>>
vars == <<now, clockVars, writerVars, storeVars, jobVars, ghostVars, budgetVars>>

IdleRun == [ph |-> "idle", s |-> 0, w |-> {}, d |-> 0]

LocalNow(r) == now + gOff[r]
PrimaryNow == now + pgOff
RedisNow == now + rOff
RunNow == IF RunClock = "primary" THEN PrimaryNow ELSE now + lOff

\* A record that names the subject, in any store.
AnyRecord == rp # {} \/ rr # {} \/ pg

\* The time an operation of the replication stream carries: the instant it
\* was appended, when LagBound bounds the replica's lag, and 0 otherwise.
OpT == IF LagBound >= 1 THEN now ELSE 0

\* The createdAt fields of absent keys are reset, so that only present keys
\* carry one.
Norm(f, s) == [k \in Keys |-> IF k \in s THEN f[k] ELSE NoC]

\* Consecutive operations of the same kind on the same key have the effect
\* of one; the first keeps its time.
AppendOp(s, op) ==
    IF s # <<>> /\ s[Len(s)][1] = op[1] /\ s[Len(s)][2] = op[2] THEN s ELSE Append(s, op)
AppendClears(s, ks) ==
    IF ks = {"k", "o"}
      THEN AppendOp(AppendOp(s, <<"clear", "k", OpT, NoC>>), <<"clear", "o", OpT, NoC>>)
    ELSE IF ks = {"k"} THEN AppendOp(s, <<"clear", "k", OpT, NoC>>)
    ELSE IF ks = {"o"} THEN AppendOp(s, <<"clear", "o", OpT, NoC>>)
    ELSE s

\* The primary's clock at a deletion of the subject's keys, kept under
\* Expire only.
DelAt == IF Expire THEN PrimaryNow ELSE 0

-----------------------------------------------------------------------------
(* BE-14 (d): the createdAt of a principal or per-user hash                *)
-----------------------------------------------------------------------------

\* The cutoff a reader, a Postgres statement, and the orphan scan compare a
\* createdAt with: the qualifying run's start once it is recorded
\* ("qualified"), or only once the job has completed ("completed").
CutNow == IF CreatedAt = "completed" /\ job # "done" THEN Inf ELSE cut

\* A hash or row of the erased user is a leftover when a cutoff is known
\* and its createdAt precedes the cutoff minus m.
Old(c) == Kind = "user" /\ CreatedAt # "off" /\ CutNow # Inf /\ c < CutNow - M

\* A key that a write creates takes the createdAt that the write carries,
\* a value read from a checkpoint row or another hash, or else Redis TIME
\* (HSETNX); a key that exists keeps its createdAt.
NewC(c) == IF CreatedAt = "off" THEN NoC ELSE Min(c, RedisNow)

SrcC(src) == IF src = "pg" THEN pgc ELSE rpc[src]

-----------------------------------------------------------------------------
(* Writers                                                                 *)
-----------------------------------------------------------------------------

\* The write filter drops the subject's part of a write when the list
\* names the subject, by a live tombstone or, under Backing = "rows", by a
\* retired budget or tenant tombstone.
Filtered(r) == Filter /\ (lst[r].n \/ lst[r].b)

\* Under Backing = "rows" (revision 4): a budget or tenant tombstone keeps
\* its identifier in the replicas' list after it retires, because a budget's
\* or tenant's rows are gone from the tombstone's commit on and neither
\* identifier is reused. A user tombstone is deleted at the end of the job,
\* because a user's ID can return: no row then tells a user's past
\* partition from the returning user's. Under Expire (BE-15 (b)), the
\* identifier leaves the list when the tombstone expires.
RowsGone == Backing = "rows" /\ Kind # "user" /\ tomb \in {"live", "retired"}

\* BE-7 (a): a replica whose list is older than StaleAge makes no write and
\* holds what it has.
Stale(r) == StaleMode /\ LocalNow(r) - lst[r].t > StaleAge

\* Under Inputs = "filtered" an input is filtered when it is obtained; under
\* "snapcharges" a charge is.
InputDropped(r, isCharge) ==
    (Inputs = "filtered" \/ (Inputs = "snapcharges" /\ isCharge)) /\ Filtered(r)

\* The time an input contributes to a deadline.
\*   "design" (revision 2): an in-memory charge's settle time; a read sets
\*     none.
\*   "reads": the time of every input.
\*   "filtered": as "reads", and no later than the time of the list the
\*     input was filtered with.
\*   "snapshot" (revision 3): an in-memory charge's settle time; a read is
\*     made after the unit's snapshot, whose time the deadline takes.
\*   "snapcharges": as "snapshot", and a charge is filtered when it is
\*     accumulated and carries the earlier of its settle time and the time
\*     of the snapshot current then.
\* A new charge replaces the one the writer held, which stands for a flush
\* of the older charge; a writer that keeps the older charge has the
\* earlier deadline, which a behavior without the new charge covers.
InputStamp(r, isCharge) ==
    CASE Inputs \in {"design", "snapshot"} ->
              IF isCharge THEN LocalNow(r) ELSE wst[r]
      [] Inputs = "snapcharges" ->
              IF isCharge THEN Min(LocalNow(r), lst[r].t) ELSE wst[r]
      [] Inputs = "reads"    -> IF isCharge THEN LocalNow(r) ELSE Min(wst[r], LocalNow(r))
      [] Inputs = "filtered" -> IF isCharge THEN Min(LocalNow(r), lst[r].t)
                                ELSE Min(wst[r], Min(LocalNow(r), lst[r].t))

\* The deadline: the earlier of the list's time and the inputs' times,
\* plus D.
WriteDeadline(r) == IF Deadline THEN Min(lst[r].t, wst[r]) + D ELSE Inf

HasData(r) == wd[r] \/ wr[r]

\* When a source can still produce a charge naming the subject.
\*   "tombstone": until the tombstone commits; for user erasure the drain
\*     and the pipeline wait give this.
\*   "list": until the replica's list names the subject; a replica keeps
\*     charging a deleted budget until its next refresh.
\*   "gone": until the subject is gone.
CanCharge(r) ==
    CASE ChargesUntil = "tombstone" -> tomb = "none"
      [] ChargesUntil = "list"      -> tomb \in {"none", "live"} /\ ~lst[r].n /\ ~lst[r].b
      [] ChargesUntil = "gone"      -> tomb \in {"none", "live"} /\ job \notin {"retiring", "done"}

\* A charge naming the subject is accumulated in memory.
Gen(r) ==
    /\ CanCharge(r)
    /\ ~InputDropped(r, TRUE)
    /\ wd' = [wd EXCEPT ![r] = TRUE]
    /\ wst' = [wst EXCEPT ![r] = InputStamp(r, TRUE)]
    /\ UNCHANGED <<now, clockVars, lst, wr, wc, wtx, storeVars, jobVars, ghostVars, budgetVars>>

\* The writer reads a record naming the subject from the Redis primary or
\* from Postgres: a checkpoint, a rebuild or restore, a void, a recovery, a
\* period close, or the leave finisher. Under CreatedAt # "off" (BE-14 (d)),
\* the reader treats a leftover of the erased user as absent, and a writer
\* whose Postgres statement has passed its check reads no more.
Read(r) ==
    /\ ~InputDropped(r, FALSE)
    /\ IF CreatedAt = "off"
         THEN /\ rp # {} \/ pg
              /\ UNCHANGED wc
         ELSE /\ wtx[r] \in {"none", "xid"}
              /\ \E src \in rp \cup (IF pg THEN {"pg"} ELSE {}) :
                    /\ ~Old(SrcC(src))
                    /\ wc' = [wc EXCEPT ![r] = Min(@, SrcC(src))]
    /\ IF Inputs \in {"snapshot", "snapcharges"}
         THEN /\ wr' = [wr EXCEPT ![r] = TRUE]
              /\ UNCHANGED <<wd, wst>>
         ELSE /\ wd' = [wd EXCEPT ![r] = TRUE]
              /\ wst' = [wst EXCEPT ![r] = InputStamp(r, FALSE)]
              /\ UNCHANGED wr
    /\ UNCHANGED <<now, clockVars, lst, wtx, storeVars, jobVars, ghostVars, budgetVars>>

\* The replica reads the live tombstones from the primary. It may refresh at
\* any instant or never, which covers every R and every Postgres outage.
\* Under Inputs = "snapshot" this starts a new unit of work, which reads its
\* inputs again.
Refresh(r) ==
    /\ \E t \in (IF ListStamp = "send" THEN {LocalNow(r)}
                 ELSE LocalNow(r)..(LocalNow(r) + 1)) :
          lst' = [lst EXCEPT ![r] = [t |-> t, n |-> tomb = "live", b |-> RowsGone]]
    /\ wr' = [wr EXCEPT ![r] = FALSE]
    /\ wc' = [wc EXCEPT ![r] = Inf]
    /\ UNCHANGED <<now, clockVars, wd, wst, wtx, storeVars, jobVars, ghostVars, budgetVars>>

\* The writer sends a Redis script that writes one of the subject's keys.
\* It runs in Redis at any later instant, also after the client's timeout
\* (Deliver). The writer keeps its data, so it can send again. A script
\* whose deadline Redis has already passed is not sent; Redis would refuse
\* it (a reduction of the state space).
SendRedis(r) ==
    /\ HasData(r)
    /\ ~Stale(r)
    /\ ~Filtered(r)
    /\ \E key \in Keys :
         LET m == [dl |-> WriteDeadline(r), key |-> key, c |-> wc[r]] IN
         /\ RedisNow <= m.dl
         /\ m \in net \/ Cardinality(net) < MaxNet
         /\ net' = net \cup {m}
    /\ UNCHANGED <<now, clockVars, writerVars, redisVars, pg, pgc, jobVars, ghostVars,
                   budgetVars>>

\* The script compares the deadline with TIME and writes only when it has
\* not passed; Redis replicates its effect.
Deliver ==
    \E m \in net :
       /\ net' = net \ {m}
       /\ IF RedisNow <= m.dl
            THEN LET c == IF m.key \in rp THEN rpc[m.key] ELSE NewC(m.c) IN
                 /\ rp' = rp \cup {m.key}
                 /\ rpc' = [rpc EXCEPT ![m.key] = c]
                 /\ rlog' = AppendOp(rlog, <<"set", m.key, OpT, c>>)
            ELSE UNCHANGED <<rp, rpc, rlog>>
       /\ UNCHANGED <<now, clockVars, writerVars, rr, rrc, pg, pgc, jobVars, ghostVars,
                      budgetVars>>

\* A Postgres write. "xidfirst" and "xidcheck": the helper first calls
\* pg_current_xact_id() (PgXid). Then the check against clock_timestamp():
\*   "atomic": the check, the row write, and the ID are one step.
\*   "split": the check passes, and the row write, which assigns the ID,
\*     follows in a later step.
\*   "xidfirst" (revision 3): the write statement takes its lock, checks,
\*     and writes in one step.
\*   "xidcheck": the check runs without a lock, and the locking write
\*     follows in a later step.
\* Under CreatedAt # "off", the same statement refuses a row whose createdAt
\* precedes the cutoff (BE-14 (d)).
PgXid(r) ==
    /\ PgStatement \in {"xidfirst", "xidcheck"}
    /\ wtx[r] = "none"
    /\ wtx' = [wtx EXCEPT ![r] = "xid"]
    /\ UNCHANGED <<now, clockVars, lst, wd, wst, wr, wc, storeVars, jobVars, ghostVars,
                   budgetVars>>

PgCheck(r) ==
    /\ HasData(r)
    /\ wtx[r] = (IF PgStatement \in {"atomic", "split"} THEN "none" ELSE "xid")
    /\ ~Stale(r)
    /\ ~Filtered(r)
    /\ PrimaryNow <= WriteDeadline(r)
    /\ ~Old(wc[r])
    /\ wtx' = [wtx EXCEPT ![r] =
                 IF PgStatement \in {"atomic", "xidfirst"} THEN "open" ELSE "checked"]
    /\ UNCHANGED <<now, clockVars, lst, wd, wst, wr, wc, storeVars, jobVars, ghostVars,
                   budgetVars>>

PgWrite(r) ==
    /\ wtx[r] = "checked"
    /\ wtx' = [wtx EXCEPT ![r] = "open"]
    /\ UNCHANGED <<now, clockVars, lst, wd, wst, wr, wc, storeVars, jobVars, ghostVars,
                   budgetVars>>

\* The transaction commits at any later instant; the commit checks nothing.
\* A transaction that ends leaves the run's wait set: a later transaction of
\* the same writer has a newer ID. A row copied from a hash or another row
\* carries its createdAt; any other row takes the commit's time.
PgCommit(r) ==
    /\ wtx[r] = "open"
    /\ pg' = TRUE
    /\ pgc' = IF CreatedAt = "off" THEN NoC
              ELSE LET x == IF wc[r] # Inf THEN wc[r] ELSE PrimaryNow
                   IN IF pg THEN Min(pgc, x) ELSE x
    /\ wtx' = [wtx EXCEPT ![r] = "none"]
    /\ run' = [run EXCEPT !.w = @ \ {r}]
    /\ UNCHANGED <<now, clockVars, lst, wd, wst, wr, wc, net, redisVars,
                   tombVars, job, qualified, passVars, ghostVars, budgetVars>>

PgAbort(r) ==
    /\ wtx[r] # "none"
    /\ wtx' = [wtx EXCEPT ![r] = "none"]
    /\ run' = [run EXCEPT !.w = @ \ {r}]
    /\ UNCHANGED <<now, clockVars, lst, wd, wst, wr, wc, storeVars,
                   tombVars, job, qualified, passVars, ghostVars, budgetVars>>

\* The returning user's charge is written after the receipt (revision 3
\* clears the restriction there). A replica in the stale mode holds it.
\* Only a live user tombstone names the returning user. The charge lands
\* in the user's partition key "k": when a key restored from the past holds
\* that partition, the charge adds to it (freshMixed); otherwise it creates
\* the partition, whose createdAt, under CreatedAt # "off", must not count
\* as a leftover.
WriteFresh(r) ==
    /\ Fresh /\ Kind = "user" /\ job = "done"
    /\ ~Stale(r)
    /\ freshFiltered' = (freshFiltered \/ (Filter /\ lst[r].n)
                           \/ ("k" \notin rp /\ Old(NewC(Inf))))
    /\ freshMixed' = (freshMixed \/ "k" \in rp)
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, jobVars, receiptResidue, foScan,
                   budgetVars>>

-----------------------------------------------------------------------------
(* Stores and faults                                                       *)
-----------------------------------------------------------------------------

Replicate ==
    /\ rlog # <<>>
    /\ LET op == Head(rlog) IN
         /\ rr' = IF op[1] = "set" THEN rr \cup {op[2]} ELSE rr \ {op[2]}
         /\ rrc' = [rrc EXCEPT ![op[2]] = IF op[1] = "set" THEN op[4] ELSE NoC]
    /\ rlog' = Tail(rlog)
    /\ UNCHANGED <<now, clockVars, writerVars, net, rp, rpc, pg, pgc, jobVars, ghostVars,
                   budgetVars>>

\* A run waiting in WAIT fails when the primary it wrote to is lost.
RunAfterRedisFault == IF run.ph = "waitr" THEN IdleRun ELSE run

RedisLoss ==
    /\ lossLeft > 0
    /\ lossLeft' = lossLeft - 1
    /\ rp' = {} /\ rr' = {} /\ rlog' = <<>>
    /\ rpc' = Norm(rpc, {}) /\ rrc' = Norm(rrc, {})
    /\ run' = RunAfterRedisFault
    /\ UNCHANGED <<now, clockVars, writerVars, net, pg, pgc, tombVars, job, qualified,
                   passVars, ghostVars, rfoLeft, pfoLeft>>

\* The replica is promoted with what it has applied; the rest of the
\* stream is lost, and a new replica copies the new primary in full.
RedisFailover ==
    /\ rfoLeft > 0
    /\ rfoLeft' = rfoLeft - 1
    /\ rp' = rr /\ rpc' = rrc /\ rlog' = <<>>
    /\ run' = RunAfterRedisFault
    /\ foScan' = "pending"
    /\ UNCHANGED <<now, clockVars, writerVars, net, rr, rrc, pg, pgc, tombVars, job,
                   qualified, passVars, receiptResidue, freshFiltered, freshMixed,
                   lossLeft, pfoLeft>>

\* The synchronous standby is promoted: committed rows and the tombstone
\* survive, every open transaction aborts, the primary's clock is the
\* standby's, a run that has not deleted fails, and an open tombstone
\* transaction aborts.
PgFailover ==
    /\ pfoLeft > 0
    /\ pfoLeft' = pfoLeft - 1
    /\ pgOff' = sbOff /\ sbOff' = pgOff
    /\ wtx' = [r \in Replicas |-> "none"]
    /\ run' = IF run.ph \in {"waitx", "del"} THEN IdleRun ELSE run
    /\ job' = IF job = "tx" THEN "pre" ELSE job
    /\ UNCHANGED <<now, gOff, rOff, lOff, lst, wd, wst, wr, wc, storeVars, tombVars,
                   qualified, passVars, ghostVars, lossLeft, rfoLeft>>

\* Time advances. Under LagBound, the replica applies each operation of the
\* stream within LagBound ticks of its append.
Tick ==
    /\ now < MaxTime
    /\ ~(job = "pre" /\ now >= T0Max)
    /\ ~((job = "tx" \/ (tomb = "live" /\ t0 = Inf)) /\ now >= tbegin + MaxTombGap)
    /\ LagBound >= 1 => \A i \in 1..Len(rlog) : rlog[i][3] + LagBound > now
    /\ now' = now + 1
    /\ UNCHANGED <<clockVars, writerVars, storeVars, jobVars, ghostVars, budgetVars>>

-----------------------------------------------------------------------------
(* The deletion, the cleanup pass, and the end of the job                  *)
-----------------------------------------------------------------------------

\* User erasure at the budget part of step 6, a budget deletion, or Phase 4
\* of tenant deletion opens the transaction that writes the tombstone.
BeginTombstone ==
    /\ job = "pre"
    /\ job' = "tx"
    /\ tcreated' = PrimaryNow
    /\ tbegin' = now
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, tomb, t0, tdel, run,
                   qualified, passVars, ghostVars, budgetVars>>

\* The transaction commits; a list read from this step on sees the
\* tombstone. With TombTime = "created", t0 is created_at (revision 2);
\* with "effective", SetEffective reads it later (revision 3). A budget
\* deletion (decision 94) and Phase 4 of tenant deletion delete the
\* subject's rows in this transaction and the Redis keys they can compute
\* right after it; user erasure's own deletions are left out (README.md).
CommitTombstone ==
    /\ job = "tx"
    /\ tomb' = "live"
    /\ t0' = IF TombTime = "created" THEN tcreated ELSE Inf
    /\ job' = "sweeping"
    /\ IF Kind = "user"
         THEN UNCHANGED <<rp, rpc, rlog, pg, pgc, lastDel>>
         ELSE /\ pg' = FALSE /\ pgc' = NoC
              /\ rp' = rp \ {"k"}
              /\ rpc' = Norm(rpc, rp \ {"k"})
              /\ rlog' = AppendClears(rlog, {"k"})
              /\ lastDel' = DelAt
    /\ UNCHANGED <<now, clockVars, writerVars, net, rr, rrc, tcreated, tbegin, tdel,
                   run, qualified, cut, ghostVars, budgetVars>>

\* Revision 3: a statement after the commit sets effective_at from the
\* primary's clock.
SetEffective ==
    /\ tomb = "live" /\ t0 = Inf
    /\ t0' = PrimaryNow
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, tomb, tcreated, tbegin,
                   tdel, job, run, qualified, passVars, ghostVars, budgetVars>>

\* A run starts. Revision 2 records the writers whose transactions hold an
\* ID. Revision 3 records X, after which every writer that already holds an
\* ID is older than X.
StartRun ==
    /\ run.ph = "idle"
    /\ tomb = "live"
    /\ run' = [ph |-> "waitx", s |-> RunNow, d |-> 0,
               w |-> IF ~XminWait THEN {}
                     ELSE IF Rev3Wait THEN {r \in Replicas : wtx[r] # "none"}
                     ELSE {r \in Replicas : wtx[r] = "open"}]
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, tombVars, job, qualified,
                   passVars, ghostVars, budgetVars>>

\* Revision 2: pg_snapshot_xmin has passed the recorded ID. Revision 3: no
\* older writer holds a lock on a budget table.
RunWaited ==
    /\ run.ph = "waitx"
    /\ IF Rev3Wait THEN \A r \in run.w : wtx[r] # "open" ELSE run.w = {}
    /\ run' = [run EXCEPT !.ph = "del"]
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, tombVars, job, qualified,
                   passVars, ghostVars, budgetVars>>

\* The keys the orphan scan deletes: a hash whose partition a live user or
\* tenant tombstone names, or whose budget has no row. For a deleted budget
\* or tenant that is every hash of the subject. For an erased user it is
\* every hash of the user while the user tombstone is live, and afterwards
\* the orphan "o", whose budget has no row, and, under CreatedAt # "off"
\* (BE-14 (d)), a hash whose createdAt precedes the cutoff: without it the
\* computed key "k" names a budget that still exists and a user ID that
\* can return.
OrphanKeys ==
    IF Kind = "user" /\ tomb # "live"
      THEN ({"o"} \cap Keys) \cup {k \in rp : Old(rpc[k])}
      ELSE Keys

\* The keys the run deletes: the computed key, and what the orphan scan
\* deletes when it runs in the qualifying run.
RunKeys == IF Orphans = "run" THEN ({"k"} \cup OrphanKeys) \cap Keys ELSE {"k"}

\* The orphan scan, here or at its interval, ends the window that a Redis
\* failover opened.
ScanDone == IF foScan = "pending" THEN "scanned" ELSE foScan

RunDelete ==
    /\ run.ph = "del"
    /\ pg' = FALSE /\ pgc' = NoC
    /\ rp' = rp \ RunKeys
    /\ rpc' = Norm(rpc, rp \ RunKeys)
    /\ rlog' = AppendClears(rlog, RunKeys)
    /\ lastDel' = DelAt
    /\ run' = [run EXCEPT !.ph = IF RedisWait = "regrace" THEN "grace" ELSE "waitr",
                          !.d = now]
    /\ foScan' = IF Orphans = "run" THEN ScanDone ELSE foScan
    /\ UNCHANGED <<now, clockVars, writerVars, net, rr, rrc, tombVars, job, qualified,
                   cut, receiptResidue, freshFiltered, freshMixed, budgetVars>>

\* BE-10 (a): without WAIT, the run deletes again after a grace.
RunRedelete ==
    /\ run.ph = "grace"
    /\ now > run.d
    /\ rp' = rp \ RunKeys
    /\ rpc' = Norm(rpc, rp \ RunKeys)
    /\ rlog' = AppendClears(rlog, RunKeys)
    /\ lastDel' = DelAt
    /\ run' = [run EXCEPT !.ph = "waitr"]
    /\ UNCHANGED <<now, clockVars, writerVars, net, rr, rrc, pg, pgc, tombVars, job,
                   qualified, cut, ghostVars, budgetVars>>

\* WAIT returns once the replica has applied the deletions. The run
\* qualifies when it started after the horizon, and under CreatedAt # "off"
\* the job records its start as the cutoff.
RunDone ==
    /\ run.ph = "waitr"
    /\ RedisWait = "wait" => \A i \in 1..Len(rlog) : rlog[i][1] # "clear"
    /\ LET q == t0 # Inf /\ run.s > t0 + HorizonTicks IN
         /\ qualified' = (qualified \/ q)
         /\ cut' = IF CreatedAt # "off" /\ q /\ cut = Inf THEN run.s ELSE cut
    /\ run' = IdleRun
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, tombVars, job, lastDel,
                   ghostVars, budgetVars>>

\* The orphan scan at its own interval: it deletes the orphan key. It runs
\* also when it finds nothing; such a run changes the state only when it
\* ends a failover's window.
OrphanScan ==
    /\ Orphans # "none"
    /\ rp \cap OrphanKeys # {} \/ foScan = "pending"
    /\ rp' = rp \ OrphanKeys
    /\ rpc' = Norm(rpc, rp \ OrphanKeys)
    /\ rlog' = AppendClears(rlog, rp \cap OrphanKeys)
    /\ lastDel' = IF rp \cap OrphanKeys # {} THEN DelAt ELSE lastDel
    /\ foScan' = ScanDone
    /\ UNCHANGED <<now, clockVars, writerVars, net, rr, rrc, pg, pgc, tombVars, job,
                   run, qualified, cut, receiptResidue, freshFiltered, freshMixed,
                   budgetVars>>

\* BE-15 (b): an orphan scan that finds no hash of the deleted budget or
\* tenant, and that starts at least the larger of the assumed replication
\* lag and D + 2m after the latest deletion of one, expires the retired
\* tombstone's identifier, which then leaves the replicas' lists.
ExpireScan ==
    /\ Expire /\ Kind # "user"
    /\ tomb = "retired"
    /\ rp \cap Keys = {}
    /\ PrimaryNow >= lastDel + Max(AssumedLag, HorizonTicks)
    /\ tomb' = "expired"
    /\ foScan' = ScanDone
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, t0, tcreated, tbegin, tdel,
                   job, run, qualified, passVars, receiptResidue, freshFiltered,
                   freshMixed, budgetVars>>

\* User erasure, revision 3: after a qualifying run and the verification,
\* the job deletes its tombstone.
RetireUser ==
    /\ Kind = "user" /\ Order # "rev2"
    /\ job = "sweeping" /\ qualified
    /\ tomb' = "retired"
    /\ tdel' = PrimaryNow
    /\ job' = "retiring"
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, t0, tcreated, tbegin, run,
                   qualified, passVars, ghostVars, budgetVars>>

\* The receipt. User erasure, revision 2: after a qualifying run, the job
\* writes its receipt, completes, and retires its tombstone in one step.
\* Revision 3: once every replica's list was read after the tombstone's
\* deletion (ReceiptWait: the stale-list age plus m in revision 4, plus 2m
\* in revision 4.1, which covers a Postgres failover whose new primary's
\* clock differs from the old one's); "nowait" skips that wait. Tenant
\* deletion enters Phase 5 after a qualifying run and keeps its tombstone.
\* No step verifies, so the properties are checked without relying on the
\* verification.
Complete ==
    /\ Kind # "budget"
    /\ IF Kind = "tenant" \/ Order = "rev2"
         THEN job = "sweeping" /\ qualified
         ELSE job = "retiring" /\ (Order = "rev3" => PrimaryNow >= tdel + ReceiptWait)
    /\ job' = "done"
    /\ receiptResidue' = AnyRecord
    /\ tomb' = IF Kind = "user" THEN "retired" ELSE tomb
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, t0, tcreated, tbegin, tdel,
                   run, qualified, passVars, freshFiltered, foScan, freshMixed, budgetVars>>

\* A budget or tenant tombstone retires after the retention.
RetireKept ==
    /\ Kind # "user"
    /\ tomb = "live" /\ t0 # Inf
    /\ PrimaryNow >= t0 + Retention
    /\ RetireNeedsRun => qualified
    /\ tomb' = "retired"
    /\ UNCHANGED <<now, clockVars, writerVars, storeVars, t0, tcreated, tbegin, tdel,
                   job, run, qualified, passVars, ghostVars, budgetVars>>

-----------------------------------------------------------------------------

Init ==
    /\ now = 0
    /\ pgOff = 0
    /\ sbOff \in (IF MaxPgFailover > 0 THEN Offsets ELSE {0})
    /\ gOff \in [Replicas -> Offsets]
    /\ rOff \in Offsets
    /\ lOff \in (IF RunClock = "leader" THEN Offsets ELSE {0})
    /\ \A r \in Replicas : Abs(gOff[r] - sbOff) <= Skew
    /\ Abs(rOff - sbOff) <= Skew
    /\ Abs(lOff - sbOff) <= Skew
    /\ lst = [r \in Replicas |-> [t |-> gOff[r], n |-> FALSE, b |-> FALSE]]
    /\ wd = [r \in Replicas |-> FALSE]
    /\ wst = [r \in Replicas |-> Inf]
    /\ wr = [r \in Replicas |-> FALSE]
    /\ wc = [r \in Replicas |-> Inf]
    /\ wtx = [r \in Replicas |-> "none"]
    /\ net = {}
    /\ rp = Keys /\ rr = Keys /\ rlog = <<>>
    /\ rpc = [k \in Keys |-> NoC] /\ rrc = [k \in Keys |-> NoC]
    /\ pg = TRUE /\ pgc = NoC
    /\ tomb = "none" /\ t0 = Inf /\ tcreated = 0 /\ tbegin = 0 /\ tdel = 0
    /\ job = "pre"
    /\ run = IdleRun
    /\ qualified = FALSE
    /\ cut = Inf /\ lastDel = 0
    /\ receiptResidue = FALSE /\ freshFiltered = FALSE /\ foScan = "none"
    /\ freshMixed = FALSE
    /\ lossLeft = MaxRedisLoss /\ rfoLeft = MaxRedisFailover /\ pfoLeft = MaxPgFailover

Next ==
    \/ Tick
    \/ \E r \in Replicas :
          \/ Gen(r) \/ Read(r) \/ Refresh(r) \/ SendRedis(r)
          \/ PgXid(r) \/ PgCheck(r) \/ PgWrite(r) \/ PgCommit(r) \/ PgAbort(r)
          \/ WriteFresh(r)
    \/ Deliver \/ Replicate
    \/ RedisLoss \/ RedisFailover \/ PgFailover
    \/ BeginTombstone \/ CommitTombstone \/ SetEffective
    \/ StartRun \/ RunWaited \/ RunDelete \/ RunRedelete \/ RunDone \/ OrphanScan
    \/ ExpireScan
    \/ RetireUser \/ Complete \/ RetireKept

Spec == Init /\ [][Next]_vars

\* Fairness for the liveness check: time advances to MaxTime, the job and
\* the pass take their steps, replication applies the stream, and every
\* Postgres transaction ends. Writers, deliveries, and faults get none.
Fairness ==
    /\ WF_vars(Tick)
    /\ WF_vars(BeginTombstone) /\ WF_vars(CommitTombstone) /\ WF_vars(SetEffective)
    /\ WF_vars(StartRun) /\ WF_vars(RunWaited) /\ WF_vars(RunDelete)
    /\ WF_vars(RunRedelete) /\ WF_vars(RunDone)
    /\ WF_vars(Replicate)
    /\ \A r \in Replicas : WF_vars(PgWrite(r) \/ PgCommit(r) \/ PgAbort(r))
    /\ WF_vars(RetireUser) /\ WF_vars(Complete) /\ WF_vars(RetireKept)

LiveSpec == Spec /\ Fairness

Symmetry == Permutations(Replicas)

\* Bounds the replication stream (README.md, "Bounds").
LogBound == Len(rlog) <= MaxLog

-----------------------------------------------------------------------------
(* Properties                                                              *)
-----------------------------------------------------------------------------

Stamps == -10..Inf

TypeOK ==
    /\ now \in 0..MaxTime
    /\ gOff \in [Replicas -> Offsets] /\ rOff \in Offsets /\ lOff \in Offsets
    /\ pgOff \in Offsets /\ sbOff \in Offsets
    /\ lst \in [Replicas -> [t : Stamps, n : BOOLEAN, b : BOOLEAN]]
    /\ wd \in [Replicas -> BOOLEAN] /\ wr \in [Replicas -> BOOLEAN]
    /\ wst \in [Replicas -> Stamps] /\ wc \in [Replicas -> Stamps]
    /\ wtx \in [Replicas -> {"none", "xid", "checked", "open"}]
    /\ net \subseteq [dl : Stamps, key : Keys, c : Stamps] /\ Cardinality(net) <= MaxNet
    /\ rp \subseteq Keys /\ rr \subseteq Keys /\ pg \in BOOLEAN
    /\ rpc \in [Keys -> Stamps] /\ rrc \in [Keys -> Stamps] /\ pgc \in Stamps
    /\ Range(rlog) \subseteq {"set", "clear"} \X Keys \X (0..MaxTime) \X Stamps
    /\ tomb \in {"none", "live", "retired", "expired"}
    /\ t0 \in Stamps /\ tcreated \in Stamps /\ tdel \in Stamps /\ tbegin \in 0..MaxTime
    /\ job \in {"pre", "tx", "sweeping", "retiring", "done"}
    /\ run.ph \in {"idle", "waitx", "del", "grace", "waitr"} /\ run.w \subseteq Replicas
    /\ qualified \in BOOLEAN
    /\ cut \in Stamps /\ lastDel \in Stamps
    /\ receiptResidue \in BOOLEAN /\ freshFiltered \in BOOLEAN /\ freshMixed \in BOOLEAN
    /\ foScan \in {"none", "pending", "scanned"}

\* S1: when user erasure writes its receipt (or tenant deletion enters
\* Phase 5), no Redis key, on the primary or the replica, and no committed
\* Postgres row names the subject.
ReceiptClean == ~receiptResidue

\* S2: after the receipt, no record names the subject. Every datum in the
\* model was read or produced from the subject's data before the deletion,
\* so a record after the receipt is a write of past data.
NoRecordAfterReceipt == job = "done" => ~AnyRecord

\* S3: once a qualifying run has completed, no record names the subject.
CleanAfterQualifyingRun == qualified => ~AnyRecord

\* S4: once the tombstone retires, no record names the subject.
CleanAfterRetire == tomb \in {"retired", "expired"} => ~AnyRecord

\* S5 (L7 of revision 3): the filter never drops a write of the returning
\* user, and under BE-14 (d) no partition the returning user creates counts
\* as a leftover.
FreshNeverFiltered == ~freshFiltered

\* S6 (BE-10, revision 4): S3 on a backend without WAIT. Without WAIT the
\* Redis replica can hold a deleted key until it applies the deletion, and
\* a failover that promotes it restores the key. Once a qualifying run has
\* completed, no key on the Redis primary and no committed Postgres row
\* names the subject, except between a Redis failover and the next orphan
\* scan.
CleanAfterFailoverScan == (qualified /\ foScan # "pending") => (rp = {} /\ ~pg)

\* The cost of BE-14 (d), checked to show it can occur: the returning
\* user's charge lands in a partition hash that a failover restored from
\* before the erasure, and the next orphan scan deletes it with that hash.
FreshNotMixed == ~freshMixed

\* The behavior reached its last instant while the job waits for a later
\* clock reading: no run can still start after the horizon, or revision 3's
\* wait for the replicas' lists has not passed. A bounded clock cannot
\* show more than that the job waits for nothing but the clock.
WaitsOnClock ==
    /\ now = MaxTime
    /\ \/ ~qualified /\ (t0 = Inf \/ PrimaryNow <= t0 + HorizonTicks)
       \/ job = "retiring" /\ PrimaryNow < tdel + ReceiptWait

\* L1: user erasure writes its receipt, tenant deletion reaches Phase 5,
\* and a budget tombstone gets a qualifying run, unless the behavior ends
\* while the job waits only for the clock.
JobCompletes ==
    IF Kind = "budget" THEN <>(qualified \/ WaitsOnClock)
    ELSE <>(job = "done" \/ WaitsOnClock)

=============================================================================
