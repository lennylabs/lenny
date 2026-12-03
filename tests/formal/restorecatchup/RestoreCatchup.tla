--------------------------- MODULE RestoreCatchup ---------------------------
(***************************************************************************)
(* A model of the catch-up after a rewind of Postgres, option (c) of O25   *)
(* in change 0195 ("LR-6 proposed revision (O25 (c)): catch-up at          *)
(* startup").  README.md maps each action to the paragraph of the design   *)
(* it follows and each invariant to the property of "Formal models".      *)
(*                                                                         *)
(* One action is one atomic step: a Postgres transaction, a write to the  *)
(* journal bucket, a write outside Postgres (a credential mint or a patch  *)
(* of the lenny-admin-token Secret), or an environment event.  A catch-up  *)
(* transaction checks the fencing generation and writes in the same step,  *)
(* which is what SELECT ... FOR UPDATE on the journal_state row gives.     *)
(*                                                                         *)
(* Fixes selects the remedies of the counterexamples, each off under the   *)
(* design as written:                                                      *)
(*   "skip"  step 5 skips an entry when the database holds a row for the  *)
(*           same subject written later, by time written, in place of a   *)
(*           sequence number above R's;                                   *)
(*   "boot"  step 2 generates and records the credential identifier       *)
(*           before it mints, and patches the Secret with a               *)
(*           resourceVersion precondition;                                *)
(*   "late"  step 8 waits until every other replica's process has exited  *)
(*           or never served since step 1 and its own publisher is        *)
(*           empty, lists the journal again, and replays what it finds;   *)
(*   "serve" a decision transaction reads catchup_in_progress and rolls   *)
(*           back when it is set;                                         *)
(*   "hid"   the running check also remembers the identifiers of the      *)
(*           published rows at H and finds a rewind when one is absent.   *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets, TLC

CONSTANTS
  Replicas,       \* gateway replicas
  Subjects,       \* subjects of journaled decisions, one kind family
  PreDecisions,   \* decisions committed before the rewind
  PostDecisions,  \* further decisions committed after the rewind
  MaxKills,       \* process kills per behavior
  MaxTakeovers,   \* Lease takeovers per behavior
  MaxGens,        \* catch-up generations per behavior
  NextvalEarly,   \* TRUE: a decision takes its sequence number before it commits
  Fixes           \* subset of {"skip", "boot", "late", "serve", "hid"}

Fix(f) == f \in Fixes
NoRep == "none"

VARIABLES
  db,           \* the Postgres database: rows, subject state, sequence, revocations, journal_state
  backup,       \* the backup the rewind restores
  journal,      \* the journal bucket: a set of entries, create-only
  lease,        \* the replica the lenny-gateway-leader Lease names
  rp,           \* per-replica process state
  creds,        \* bootstrap admin credentials minted (outside Postgres)
  secret,       \* the credential the lenny-admin-token Secret holds
  secretVer,    \* the Secret's resourceVersion
  secretStale,  \* the last effective Secret patch came from a stale owner
  now,          \* ghost clock: commit order, write times, token iat
  nextId, nextGen, nextCred,
  decisions, kills, takeovers,
  backedUp, rewound, inc,  \* inc counts database incarnations (rewinds)
  caughtUp,     \* "done" once a catch-up finished, with "skip" or "override" when one finished wrongly
  servedFlag,   \* a decision committed while catchup_in_progress was set
  mismatch      \* a create-only write found a different object (JournalEntryMismatch)

vars == <<db, backup, journal, lease, rp, creds, secret, secretVer, secretStale,
          now, nextId, nextGen, nextCred, decisions, kills, takeovers,
          backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

-----------------------------------------------------------------------------
(* Records *)

\* A decision_outbox row: identifier, sequence number, subject, value, the
\* ghost commit time t, the time written wt (clock_timestamp() at insert),
\* the restore epoch, published_at, and the replay flag.
Row(id, seq, s, v, t, wt, ep, pub, flag) ==
  [id |-> id, seq |-> seq, subj |-> s, val |-> v, t |-> t, wt |-> wt,
   ep |-> ep, pub |-> pub, flag |-> flag]
\* An entry holds the row's fields, so its content follows from the row.
EntryOf(x) == [id |-> x.id, seq |-> x.seq, subj |-> x.subj, val |-> x.val,
               t |-> x.t, wt |-> x.wt, ep |-> x.ep]

NoInfl == [s |-> "", v |-> "", seq |-> 0, wt |-> 0, inc |-> 0]
\* A process after a start or restart: unready, no catch-up, no memory.
Fresh == [st |-> "starting", cu |-> "idle", gen |-> 0, cand |-> 0, rv |-> 0,
          pend |-> {}, H |-> 0, recent |-> {}, infl |-> NoInfl]

JS0 == [flag |-> FALSE, gen |-> 0, owner |-> NoRep, missing |-> {}, R |-> 0,
        epoch |-> 1, done |-> {}, boot |-> 0, tnb |-> 0]
DB0 == [rows |-> {}, val |-> [s \in Subjects |-> "clear"], seq |-> 1,
        revoked |-> {}, js |-> JS0]

-----------------------------------------------------------------------------
(* Operators *)

Max(S) == CHOOSE m \in S : \A n \in S : n <= m
RowIds(d) == {x.id : x \in d.rows}
MaxPubSeq(d) == LET P == {x.seq : x \in {y \in d.rows : y.pub}}
                IN IF P = {} THEN 0 ELSE Max(P)
\* The identifiers of the published rows at the highest sequence number.
TopIds(rows) ==
  LET P == {y \in rows : y.pub}
      m == IF P = {} THEN 0 ELSE Max({y.seq : y \in P})
  IN {y.id : y \in {z \in P : z.seq = m}}
\* What the running check remembers after a check: nothing under the design;
\* under "hid", the identifiers of the rows at H, so that a rewind whose lost
\* numbers a restored sequence issued again is still found.
Remember(rows) == IF Fix("hid") THEN TopIds(rows) ELSE {}
\* The entries the database holds no row for: the startup check's step 3.
Missing(d, j) == {e \in j : e.id \notin RowIds(d)}
\* The check sets published_at of a row whose entry it lists.
MarkListed(rows, j) ==
  {IF ~x.pub /\ \E e \in j : e.id = x.id THEN [x EXCEPT !.pub = TRUE] ELSE x : x \in rows}
SetPub(rows, id) == {IF x.id = id THEN [x EXCEPT !.pub = TRUE] ELSE x : x \in rows}
\* A create-only write: a taken name leaves the bucket unchanged.
JWrite(j, e) == IF \E x \in j : x.id = e.id THEN j ELSE j \cup {e}
JMismatch(j, e) == \E x \in j : x.id = e.id /\ x # e

\* The catch-up transaction of r holds the current generation.
Cur(r) == rp[r].gen # 0 /\ db.js.gen = rp[r].gen

ValidCreds == {c \in creds : c.iat > db.js.tnb /\ c.id \notin db.revoked}

\* The decision on s that should hold: the latest committed decision that
\* survives, in the journal or as an original row of the database.  A
\* decision committed and lost by the rewind before its entry was written is
\* lost with its data, which the design accepts.
Truth(s) ==
  LET D == {<<e.t, e.val>> : e \in {f \in journal : f.subj = s}}
           \cup {<<x.t, x.val>> : x \in {y \in db.rows : y.subj = s /\ y.flag = "none"}}
  IN IF D = {} THEN "clear" ELSE (CHOOSE d \in D : \A d2 \in D : d2[1] <= d[1])[2]

-----------------------------------------------------------------------------
Init ==
  /\ db = DB0
  /\ backup = DB0
  /\ journal = {}
  /\ lease = CHOOSE r \in Replicas : TRUE
  /\ rp = [r \in Replicas |-> [Fresh EXCEPT !.st = "ready"]]
  /\ creds = {[id |-> 1, iat |-> 1, stale |-> FALSE]}
  /\ secret = 1
  /\ secretVer = 1
  /\ secretStale = FALSE
  /\ now = 1
  /\ nextId = 1
  /\ nextGen = 1
  /\ nextCred = 2
  /\ decisions = 0
  /\ kills = 0
  /\ takeovers = 0
  /\ backedUp = FALSE
  /\ rewound = FALSE
  /\ inc = 0
  /\ caughtUp = {}
  /\ servedFlag = FALSE
  /\ mismatch = FALSE

-----------------------------------------------------------------------------
(* Environment *)

\* The deployer's backup tool takes the backup the restore later uses.
Backup ==
  /\ ~backedUp
  /\ backedUp' = TRUE
  /\ backup' = db
  /\ UNCHANGED <<db, journal, lease, rp, creds, secret, secretVer, secretStale,
                 now, nextId, nextGen, nextCred, decisions, kills, takeovers,
                 rewound, inc, caughtUp, servedFlag, mismatch>>

\* The restore, a failover that lost transactions, or a restore that keeps
\* the DSN: the database the replicas reach goes back to the backup, the
\* sequence with it.  Open transactions on the old database are lost.
Rewind ==
  /\ backedUp /\ ~rewound
  /\ rewound' = TRUE
  /\ db' = backup
  /\ inc' = inc + 1
  /\ UNCHANGED <<backup, journal, lease, rp, creds, secret, secretVer, secretStale,
                 now, nextId, nextGen, nextCred, decisions, kills, takeovers,
                 backedUp, caughtUp, servedFlag, mismatch>>

\* The Lease passes to r: an expiry while the holder pauses, or a holder
\* that stopped.  The old holder learns nothing; a Lease is not mutual
\* exclusion.
Takeover(r) ==
  /\ takeovers < MaxTakeovers
  /\ db.js.flag \/ \E q \in Replicas : rp[q].cu # "idle"
  /\ lease # r
  /\ lease' = r
  /\ takeovers' = takeovers + 1
  /\ UNCHANGED <<db, backup, journal, rp, creds, secret, secretVer, secretStale,
                 now, nextId, nextGen, nextCred, decisions, kills,
                 backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

\* A kill or crash of r's process during the catch-up, at any step;
\* Kubernetes restarts it.
Kill(r) ==
  /\ kills < MaxKills
  /\ rp[r].cu # "idle"
  /\ rp' = [rp EXCEPT ![r] = Fresh]
  /\ kills' = kills + 1
  /\ UNCHANGED <<db, backup, journal, lease, creds, secret, secretVer, secretStale,
                 now, nextId, nextGen, nextCred, decisions, takeovers,
                 backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

-----------------------------------------------------------------------------
(* Decisions and publishing ("The journal") *)

DecisionBound == IF rewound THEN PreDecisions + PostDecisions ELSE PreDecisions

DecideUnchanged ==
  UNCHANGED <<backup, journal, lease, creds, secret, secretVer, secretStale,
              nextGen, nextCred, kills, takeovers, backedUp, rewound, inc,
              caughtUp, mismatch>>

\* A route on a ready replica commits a journaled decision with its outbox
\* row in one transaction.  The sequence number is taken at commit.
Decide(r, s, v) ==
  /\ ~NextvalEarly
  /\ rp[r].st = "ready" /\ rp[r].cu = "idle"
  /\ decisions < DecisionBound
  /\ Fix("serve") => ~db.js.flag
  /\ LET x == Row(nextId, db.seq, s, v, now + 1, now + 1, db.js.epoch, FALSE, "none")
     IN /\ db' = [db EXCEPT !.rows = @ \cup {x}, !.val[s] = v, !.seq = @ + 1]
        /\ rp' = [rp EXCEPT ![r].pend = @ \cup {x}, ![r].recent = @ \cup {x.id}]
  /\ now' = now + 1
  /\ nextId' = nextId + 1
  /\ decisions' = decisions + 1
  /\ servedFlag' = (servedFlag \/ db.js.flag)
  /\ DecideUnchanged

\* With NextvalEarly, the transaction inserts its outbox row, taking the
\* sequence number and clock_timestamp(), before it takes the lock on the
\* subject's row; it commits later.
DecideBegin(r, s, v) ==
  /\ NextvalEarly
  /\ rp[r].st = "ready" /\ rp[r].cu = "idle" /\ rp[r].infl = NoInfl
  /\ decisions < DecisionBound
  /\ rp' = [rp EXCEPT ![r].infl = [s |-> s, v |-> v, seq |-> db.seq, wt |-> now + 1, inc |-> inc]]
  /\ db' = [db EXCEPT !.seq = @ + 1]
  /\ now' = now + 1
  /\ decisions' = decisions + 1
  /\ UNCHANGED <<nextId, servedFlag>>
  /\ DecideUnchanged

DecideCommit(r) ==
  LET i == rp[r].infl IN
  /\ NextvalEarly
  /\ i # NoInfl /\ i.inc = inc
  /\ Fix("serve") => ~db.js.flag
  /\ LET x == Row(nextId, i.seq, i.s, i.v, now + 1, i.wt, db.js.epoch, FALSE, "none")
     IN /\ db' = [db EXCEPT !.rows = @ \cup {x}, !.val[i.s] = i.v]
        /\ rp' = [rp EXCEPT ![r].pend = @ \cup {x}, ![r].recent = @ \cup {x.id},
                            ![r].infl = NoInfl]
  /\ now' = now + 1
  /\ nextId' = nextId + 1
  /\ servedFlag' = (servedFlag \/ db.js.flag)
  /\ UNCHANGED decisions
  /\ DecideUnchanged

\* A transaction open on the database the rewind replaced fails.
DecideAbort(r) ==
  /\ rp[r].infl # NoInfl /\ rp[r].infl.inc # inc
  /\ rp' = [rp EXCEPT ![r].infl = NoInfl]
  /\ UNCHANGED <<db, now, nextId, decisions, servedFlag>>
  /\ DecideUnchanged

\* The committing replica writes the entry after the commit, from the row it
\* holds in memory, and sets published_at.  Any process state publishes.
Publish(r, x) ==
  /\ x \in rp[r].pend
  /\ LET e == EntryOf(x) IN
       /\ journal' = JWrite(journal, e)
       /\ mismatch' = (mismatch \/ JMismatch(journal, e))
  /\ db' = [db EXCEPT !.rows = SetPub(@, x.id)]
  /\ rp' = [rp EXCEPT ![r].pend = @ \ {x}, ![r].recent = @ \cup {x.id}]
  /\ UNCHANGED <<backup, lease, creds, secret, secretVer, secretStale,
                 now, nextId, nextGen, nextCred, decisions, kills, takeovers,
                 backedUp, rewound, inc, caughtUp, servedFlag>>

\* The leader writes the entry of a row that stays unpublished.  The retry
\* loop is a leader sweep, so it waits while its replica is unready.
LeaderRetry(r) ==
  /\ lease = r /\ rp[r].st = "ready"
  /\ \E x \in db.rows :
       /\ ~x.pub
       /\ \A q \in Replicas : x.id \notin {y.id : y \in rp[q].pend}
       /\ journal' = JWrite(journal, EntryOf(x))
       /\ mismatch' = (mismatch \/ JMismatch(journal, EntryOf(x)))
       /\ db' = [db EXCEPT !.rows = SetPub(@, x.id)]
       /\ rp' = [rp EXCEPT ![r].recent = @ \cup {x.id}]
  /\ UNCHANGED <<backup, lease, creds, secret, secretVer, secretStale,
                 now, nextId, nextGen, nextCred, decisions, kills, takeovers,
                 backedUp, rewound, inc, caughtUp, servedFlag>>

-----------------------------------------------------------------------------
(* The checks *)

CheckUnchanged ==
  UNCHANGED <<backup, journal, lease, creds, secret, secretVer, secretStale,
              now, nextId, nextGen, nextCred, decisions, kills, takeovers,
              backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

\* "The running check": one query.  A set flag makes every replica but the
\* owner exit; a fall of H or a missing identifier sets the flag with no
\* list and exits.  Kubernetes restarts the process into the startup check.
RunningCheck(r) ==
  /\ rp[r].st = "ready" /\ rp[r].cu = "idle"
  /\ IF db.js.flag
       THEN /\ rp' = [rp EXCEPT ![r] = Fresh]
            /\ UNCHANGED db
       ELSE IF MaxPubSeq(db) < rp[r].H \/ \E id \in rp[r].recent : id \notin RowIds(db)
              THEN /\ db' = [db EXCEPT !.js.flag = TRUE]
                   /\ rp' = [rp EXCEPT ![r] = Fresh]
              ELSE /\ rp' = [rp EXCEPT ![r].H = MaxPubSeq(db), ![r].recent = Remember(db.rows)]
                   /\ rp' # rp
                   /\ UNCHANGED db
  /\ CheckUnchanged

\* "The startup check".  It fails while the flag is set.  A database that
\* lacks an entry has been rewound; the check then sets the flag, so that
\* the leader runs the catch-up (README, "Readings").
StartupCheck(r) ==
  /\ rp[r].st = "starting" /\ rp[r].cu = "idle"
  /\ ~db.js.flag
  /\ IF Missing(db, journal) = {}
       THEN LET rows2 == MarkListed(db.rows, journal)
                pub2 == LET P == {x.seq : x \in {y \in rows2 : y.pub}}
                        IN IF P = {} THEN 0 ELSE Max(P)
            IN /\ db' = [db EXCEPT !.rows = rows2]
               /\ rp' = [rp EXCEPT ![r].st = "ready", ![r].H = pub2, ![r].recent = Remember(rows2)]
       ELSE /\ db' = [db EXCEPT !.js.flag = TRUE]
            /\ UNCHANGED rp
  /\ CheckUnchanged

-----------------------------------------------------------------------------
(* The catch-up ("Catch-up", "Fencing", steps 1 to 8) *)

StepUnchanged ==
  UNCHANGED <<backup, journal, lease, creds, secret, secretVer, secretStale,
              now, nextId, nextGen, nextCred, decisions, kills, takeovers,
              backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

\* A transaction whose generation is no longer its own rolls back; the
\* replica drops the catch-up and its process restarts.
Abandon(r) ==
  /\ rp' = [rp EXCEPT ![r] = Fresh]
  /\ UNCHANGED db
  /\ StepUnchanged

Goto(r, l) == rp' = [rp EXCEPT ![r].cu = l]

\* The replica holding the Lease takes the catch-up: a new generation and
\* itself as owner.  A leader that takes over resumes the same catch-up.
Own(r) ==
  /\ lease = r /\ rp[r].cu = "idle"
  /\ db.js.flag
  /\ nextGen <= MaxGens
  /\ db' = [db EXCEPT !.js.gen = nextGen, !.js.owner = r]
  /\ rp' = [rp EXCEPT ![r].cu = "s1", ![r].gen = nextGen, ![r].st = "starting"]
  /\ nextGen' = nextGen + 1
  /\ UNCHANGED <<backup, journal, lease, creds, secret, secretVer, secretStale,
                 now, nextId, nextCred, decisions, kills, takeovers,
                 backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

\* Step 1, Record: the missing entries as the startup check computes them,
\* R read before published_at is set, the sequence set above the missing
\* entries, and the restore epoch incremented.
S1(r) ==
  /\ rp[r].cu = "s1"
  /\ IF ~Cur(r) THEN Abandon(r)
     ELSE IF "1" \in db.js.done
       THEN Goto(r, "s2a") /\ UNCHANGED db /\ StepUnchanged
       ELSE LET M == Missing(db, journal)
            IN /\ db' = [db EXCEPT !.js.missing = {e.id : e \in M},
                                   !.js.R = MaxPubSeq(db),
                                   !.js.done = @ \cup {"1"},
                                   !.js.epoch = @ + 1,
                                   !.seq = Max({db.seq} \cup {e.seq + 1 : e \in M}),
                                   !.rows = MarkListed(@, journal)]
               /\ Goto(r, "s2a")
               /\ StepUnchanged

\* Step 2, tokens_not_before.
S2a(r) ==
  /\ rp[r].cu = "s2a"
  /\ IF ~Cur(r) THEN Abandon(r)
     ELSE IF "2a" \in db.js.done
       THEN Goto(r, "s2b") /\ UNCHANGED db /\ StepUnchanged
       ELSE /\ db' = [db EXCEPT !.js.tnb = now + 1, !.js.done = @ \cup {"2a"}]
            /\ now' = now + 1
            /\ Goto(r, "s2b")
            /\ UNCHANGED <<backup, journal, lease, creds, secret, secretVer, secretStale,
                           nextId, nextGen, nextCred, decisions, kills, takeovers,
                           backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

\* Step 2, the bootstrap credential: revoke the credential an earlier
\* attempt recorded.  Under "boot" the identifier is generated and recorded
\* here, before the mint, and the Secret's resourceVersion is read.
S2b(r) ==
  /\ rp[r].cu = "s2b"
  /\ IF ~Cur(r) THEN Abandon(r)
     ELSE IF "2" \in db.js.done
       THEN Goto(r, "s5") /\ UNCHANGED db /\ StepUnchanged
     ELSE IF Fix("boot")
       THEN /\ db' = [db EXCEPT !.revoked = @ \cup ({db.js.boot} \ {0}), !.js.boot = nextCred]
            /\ rp' = [rp EXCEPT ![r].cand = nextCred, ![r].rv = secretVer, ![r].cu = "s2c"]
            /\ nextCred' = nextCred + 1
            /\ UNCHANGED <<backup, journal, lease, creds, secret, secretVer, secretStale,
                           now, nextId, nextGen, decisions, kills, takeovers,
                           backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>
       ELSE /\ db' = [db EXCEPT !.revoked = @ \cup ({db.js.boot} \ {0})]
            /\ rp' = [rp EXCEPT ![r].rv = secretVer, ![r].cu = "s2c"]
            /\ StepUnchanged

\* The mint, outside the fencing transaction.  Its iat is after
\* tokens_not_before plus the allowance, which the wait gives.
S2c(r) ==
  /\ rp[r].cu = "s2c"
  /\ LET c == IF Fix("boot") THEN rp[r].cand ELSE nextCred IN
       /\ creds' = creds \cup {[id |-> c, iat |-> now + 1, stale |-> ~Cur(r)]}
       /\ rp' = [rp EXCEPT ![r].cand = c,
                           ![r].cu = IF Fix("boot") THEN "s2e" ELSE "s2d"]
  /\ now' = now + 1
  /\ nextCred' = IF Fix("boot") THEN nextCred ELSE nextCred + 1
  /\ UNCHANGED <<db, backup, journal, lease, secret, secretVer, secretStale,
                 nextId, nextGen, decisions, kills, takeovers,
                 backedUp, rewound, inc, caughtUp, servedFlag, mismatch>>

\* The record of the minted identifier in journal_state, before the patch.
S2d(r) ==
  /\ rp[r].cu = "s2d"
  /\ IF ~Cur(r) THEN Abandon(r)
     ELSE /\ db' = [db EXCEPT !.js.boot = rp[r].cand]
          /\ Goto(r, "s2e")
          /\ StepUnchanged

\* The patch of the lenny-admin-token Secret, outside Postgres.
S2e(r) ==
  /\ rp[r].cu = "s2e"
  /\ IF Fix("boot") /\ secretVer # rp[r].rv
       THEN /\ Goto(r, "s2b")
            /\ UNCHANGED <<db, secret, secretVer, secretStale>>
       ELSE /\ secret' = rp[r].cand
            /\ secretVer' = secretVer + 1
            /\ secretStale' = ~Cur(r)
            /\ Goto(r, "s2f")
            /\ UNCHANGED db
  /\ UNCHANGED <<backup, journal, lease, creds, now, nextId, nextGen, nextCred,
                 decisions, kills, takeovers, backedUp, rewound, inc,
                 caughtUp, servedFlag, mismatch>>

S2f(r) ==
  /\ rp[r].cu = "s2f"
  /\ IF ~Cur(r) THEN Abandon(r)
     ELSE /\ db' = [db EXCEPT !.js.done = @ \cup {"2"}]
          /\ Goto(r, "s5")
          /\ StepUnchanged

\* Steps 3, 4, 6, and 7 are fenced transactions or repeatable effects that
\* touch no state of this model; README, "Abstractions".

\* Step 5, Replay: one transaction per entry, in the order of restore epoch
\* and sequence number, inserting the entry's row with its effects.
SkipEntry(e) ==
  IF Fix("skip")
    THEN \E x \in db.rows : x.subj = e.subj /\ x.flag # "skipped" /\ x.wt > e.wt
    ELSE \E x \in db.rows : x.subj = e.subj /\ x.flag = "none" /\ x.seq > db.js.R

S5(r) ==
  /\ rp[r].cu = "s5"
  /\ IF ~Cur(r) THEN Abandon(r)
     ELSE LET todo == {e \in journal : e.id \in db.js.missing /\ e.id \notin RowIds(db)}
          IN IF todo = {}
               THEN Goto(r, "s8") /\ UNCHANGED db /\ StepUnchanged
               ELSE LET e == CHOOSE e \in todo :
                               \A f \in todo : e.ep < f.ep \/ (e.ep = f.ep /\ e.seq <= f.seq)
                        sk == SkipEntry(e)
                        x == Row(e.id, e.seq, e.subj, e.val, e.t, e.wt, e.ep, TRUE,
                                 IF sk THEN "skipped" ELSE "replayed")
                    IN /\ db' = [db EXCEPT !.rows = @ \cup {x},
                                           !.val[e.subj] = IF sk THEN @ ELSE e.val]
                       /\ UNCHANGED rp
                       /\ StepUnchanged

\* Under "late", step 8 waits until no other replica can still publish an
\* entry of the database before the rewind, then lists the journal again.
LateGuard(r) ==
  \A q \in Replicas :
    /\ rp[q].pend = {}
    /\ q # r => (rp[q].st = "starting" /\ rp[q].cu = "idle")

Finish(r) ==
  /\ db' = [db EXCEPT !.js.flag = FALSE, !.js.missing = {}, !.js.done = {},
                      !.js.owner = NoRep, !.js.R = 0]
  /\ rp' = [rp EXCEPT ![r] = [@ EXCEPT !.st = "ready", !.cu = "idle", !.gen = 0,
                                       !.cand = 0, !.H = MaxPubSeq(db), !.recent = Remember(db.rows)]]
  /\ caughtUp' = caughtUp \cup {"done"}
                  \cup (IF Missing(db, journal) # {} THEN {"skip"} ELSE {})
                  \cup (IF \E s \in Subjects : db.val[s] # Truth(s) THEN {"override"} ELSE {})
  /\ UNCHANGED <<backup, journal, lease, creds, secret, secretVer, secretStale,
                 now, nextId, nextGen, nextCred, decisions, kills, takeovers,
                 backedUp, rewound, inc, servedFlag, mismatch>>

\* Step 8, Finish: clear the flag and report ready.
S8(r) ==
  /\ rp[r].cu = "s8"
  /\ IF ~Cur(r) THEN Abandon(r)
     ELSE IF ~Fix("late") THEN Finish(r)
     ELSE /\ LateGuard(r)
          /\ LET extra == Missing(db, journal) IN
               IF extra = {}
                 THEN Finish(r)
                 ELSE /\ db' = [db EXCEPT !.js.missing = @ \cup {e.id : e \in extra}]
                      /\ Goto(r, "s5")
                      /\ StepUnchanged

Step(r) == S1(r) \/ S2a(r) \/ S2b(r) \/ S2c(r) \/ S2d(r) \/ S2e(r) \/ S2f(r)
           \/ S5(r) \/ S8(r)

-----------------------------------------------------------------------------
Next ==
  \/ Backup \/ Rewind
  \/ \E r \in Replicas :
       \/ Takeover(r) \/ Kill(r)
       \/ \E s \in Subjects, v \in {"set", "clear"} : Decide(r, s, v) \/ DecideBegin(r, s, v)
       \/ DecideCommit(r) \/ DecideAbort(r)
       \/ \E x \in rp[r].pend : Publish(r, x)
       \/ LeaderRetry(r)
       \/ RunningCheck(r) \/ StartupCheck(r)
       \/ Own(r) \/ Step(r)

\* Fairness for the liveness property: every process step that is not an
\* environment event, a decision, or a kill eventually runs.
Fairness ==
  \A r \in Replicas :
    /\ WF_vars(Own(r) \/ Step(r))
    /\ WF_vars(RunningCheck(r))
    /\ WF_vars(StartupCheck(r))
    /\ WF_vars(\E x \in rp[r].pend : Publish(r, x))
    /\ WF_vars(LeaderRetry(r))
    /\ WF_vars(DecideCommit(r) \/ DecideAbort(r))

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Properties *)

TypeOK ==
  /\ lease \in Replicas
  /\ \A r \in Replicas : rp[r].st \in {"starting", "ready"}
  /\ db.js.flag \in BOOLEAN

\* No entry is applied twice: one row per identifier in the database.
AppliedOnce == \A x, y \in db.rows : x.id = y.id => x = y

Done == "done" \in caughtUp

\* No entry is skipped: no catch-up finishes while the journal holds an
\* entry the database holds no row for.
NoEntrySkipped == "skip" \notin caughtUp

\* No replayed entry overrides a newer decision, and no entry is dropped in
\* favour of an older one: when a catch-up finishes, each subject holds its
\* latest surviving decision.
NoNewerOverridden == "override" \notin caughtUp

\* Every entry eventually has its row, under fairness.
EntriesEventuallyApplied == <>[](Missing(db, journal) = {})

\* No component serves while catchup_in_progress is set.
NoServeWhileFlag == ~servedFlag

\* A stale owner's write never commits.  Every catch-up transaction checks
\* its generation in the step that writes, so the database part holds by
\* construction; this checks the writes outside Postgres once the catch-up
\* has finished.
StaleWriteNeverCommits ==
  (Done /\ ~db.js.flag) => (~secretStale /\ \A c \in ValidCreds : ~c.stale)

\* Exactly one bootstrap credential is valid when the catch-up finishes,
\* and the Secret holds it.
OneBootValid ==
  (Done /\ ~db.js.flag) =>
    /\ Cardinality(ValidCreds) = 1
    /\ \E c \in ValidCreds : c.id = secret

\* Lenny's own create-only writes never meet a different object.
NoMismatch == ~mismatch

\* The catch-up finishes and clears the flag.
CatchupFinishes == db.js.flag ~> ~db.js.flag
=============================================================================
