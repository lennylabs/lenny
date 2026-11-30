---------------------------- MODULE UploadTokens ----------------------------
(***************************************************************************)
(* A model of the client-chosen upload token of section 7.1, as change    *)
(* 0182 builds it in step 0182.S1: the client chooses the secret and      *)
(* sends its digest, the session row records the digest, the upload phase *)
(* marker, and the expiry, the verifier reads the row on every replica,   *)
(* the finalizing -> ready write sets the consumed mark, and a partial    *)
(* unique index refuses a second live session of one user with one       *)
(* digest. Step 0179.S2 of change 0179 reduces the earlier model of the   *)
(* signing keys to this one; README.md in this directory maps each action *)
(* to the code and states each property in plain words.                  *)
(*                                                                         *)
(* Time is a discrete clock, `now`, that advances by one tick in `Tick`.   *)
(* Several steps can run at one instant, in any order. A read or write of *)
(* Postgres fails while the replica's link to Postgres is cut.            *)
(*                                                                         *)
(* A secret is a model value. Its SHA-256 digest is modelled as the value *)
(* itself: the digest is injective, and a client that does not hold a     *)
(* secret cannot present it.                                              *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS
    Replicas,         \* gateway replicas
    Users,            \* session owners of one tenant
    Secrets,          \* upload tokens a client can choose
    Sessions,         \* session ids
    StartSessions,    \* ids created by POST /v1/sessions/start
    ChildSessions,    \* ids created by lenny/delegate_task, or by a pod
    FinalizeReplicas, \* replicas that serve finalize requests
    Lifetime,         \* maxCreatedStateTimeoutSeconds, in ticks
    MaxTime,          \* last instant of a behavior
    MaxFaults,        \* cuts of a replica's link to Postgres per behavior
    MaxRestarts,      \* replica restarts per behavior
    NoTime,           \* model value: an unset instant
    NoRow,            \* model value: no session row, no record
    NoDigest          \* model value: the empty upload_token_digest

ASSUME Lifetime >= 1 /\ MaxTime >= 0
ASSUME StartSessions \subseteq Sessions /\ ChildSessions \subseteq Sessions
ASSUME StartSessions \cap ChildSessions = {}
ASSUME FinalizeReplicas \subseteq Replicas

\* The ids that POST /v1/sessions, the environment create, derive, and replay
\* create: each opens an upload phase with the client's digest.
PhaseSessions == Sessions \ (StartSessions \cup ChildSessions)

\* The states in which the partial unique index holds a row's digest.
LiveStates == {"created", "finalizing"}

VARIABLES
    now,
    \* the session rows
    row,
    \* per replica: the state of its link to Postgres
    fault,
    \* per replica and session: the finalize request in flight, and the check
    \* that admitted it (the instant, the presenting user, and the secret)
    finPc, finChk,
    \* per session: the check of the finalize request whose compare-and-swap
    \* moved the row to finalizing, and the finalizes that reached ready
    entered, finOK,
    \* every finalize that reached ready: the row's owner, its digest, and
    \* its session
    consumedLog,
    \* budgets
    faultsLeft, restartsLeft

sessVars == <<row, entered, finOK, consumedLog>>
reqVars == <<finPc, finChk>>
budgetVars == <<faultsLeft, restartsLeft>>
vars == <<now, sessVars, fault, reqVars, budgetVars>>

ReadOK(r) == fault[r] = "ok"

Init ==
    /\ now = 0
    /\ row = [s \in Sessions |-> NoRow]
    /\ fault = [r \in Replicas |-> "ok"]
    /\ finPc = [r \in Replicas |-> [s \in Sessions |-> "none"]]
    /\ finChk = [r \in Replicas |-> [s \in Sessions |-> NoRow]]
    /\ entered = [s \in Sessions |-> NoRow]
    /\ finOK = [s \in Sessions |-> 0]
    /\ consumedLog = {}
    /\ faultsLeft = MaxFaults
    /\ restartsLeft = MaxRestarts

(***************************************************************************)
(* The partial unique index idx_sessions_upload_token_digest_live of      *)
(* migration 0208, over (tenant_id, user_id, upload_token_digest) where   *)
(* the digest is not empty and the state is created or finalizing. The    *)
(* model has one tenant.                                                   *)
(***************************************************************************)
DigestInUse(u, x, st) ==
    /\ x # NoDigest
    /\ st \in LiveStates
    /\ \E s2 \in Sessions :
         /\ row[s2] # NoRow
         /\ row[s2].owner = u
         /\ row[s2].digest = x
         /\ row[s2].state \in LiveStates

(***************************************************************************)
(* Create: POST /v1/sessions, POST /v1/environments/{name}/sessions,      *)
(* derive, and replay. openUploadPhase records the client's digest, the   *)
(* expiry at the creation instant plus the lifetime, and the marker       *)
(* secret on the row before the insert, and the insert fails on the index *)
(* (ErrUploadDigestInUse, 400 digest_in_use), inserting nothing. Derive   *)
(* and replay never copy the source session's digest, so their new row is *)
(* the same insert.                                                        *)
(***************************************************************************)
Create(r, s, u, x) ==
    /\ s \in PhaseSessions
    /\ ReadOK(r)
    /\ row[s] = NoRow
    /\ ~DigestInUse(u, x, "created")
    /\ row' = [row EXCEPT ![s] =
                 [owner |-> u, state |-> "created", phase |-> "secret",
                  digest |-> x, exp |-> now + Lifetime, consumed |-> FALSE]]
    /\ UNCHANGED <<now, entered, finOK, consumedLog, fault, reqVars, budgetVars>>

\* POST /v1/sessions/start and lenny/create_and_start_session: the row has no
\* upload phase and no digest, and its creating write records the consumed
\* mark (consumeAtStart).
CreateStart(r, s, u) ==
    /\ s \in StartSessions
    /\ ReadOK(r)
    /\ row[s] = NoRow
    /\ row' = [row EXCEPT ![s] =
                 [owner |-> u, state |-> "running", phase |-> "none",
                  digest |-> NoDigest, exp |-> NoTime, consumed |-> TRUE]]
    /\ UNCHANGED <<now, entered, finOK, consumedLog, fault, reqVars, budgetVars>>

\* A child that lenny/delegate_task creates, and any other session a pod
\* creates: no upload phase, no digest, no expiry, and no consumed mark. The
\* model lets the row start in created as well as running, so that the
\* marker alone refuses its secrets.
CreateChild(r, s, u, st) ==
    /\ s \in ChildSessions
    /\ ReadOK(r)
    /\ row[s] = NoRow
    /\ row' = [row EXCEPT ![s] =
                 [owner |-> u, state |-> st, phase |-> "none",
                  digest |-> NoDigest, exp |-> NoTime, consumed |-> FALSE]]
    /\ UNCHANGED <<now, entered, finOK, consumedLog, fault, reqVars, budgetVars>>

(***************************************************************************)
(* The verification of an upload or a finalize by user u presenting       *)
(* secret x for session s, on replica r: the route's ownership check, the *)
(* row read (a missing row or a failed read refuses), then                *)
(* checkUploadToken: the marker, the digest compare, the expiry, and the  *)
(* consumed mark. The format check is outside the model: every secret is  *)
(* well formed.                                                            *)
(***************************************************************************)
Accepts(r, u, s, x) ==
    /\ ReadOK(r)
    /\ row[s] # NoRow
    /\ row[s].owner = u
    /\ row[s].phase = "secret"
    /\ row[s].digest = x
    /\ row[s].exp # NoTime /\ now <= row[s].exp
    /\ ~row[s].consumed

(***************************************************************************)
(* FinalizeWorkspace (handleFinalize). FinCheck is the token check that   *)
(* runs first, on a read of the row. FinStart is the created -> finalizing *)
(* compare-and-swap inside store.Update, which re-checks the state on the *)
(* locked row and nothing else. FinReady is the finalizing -> ready write *)
(* (transitionReady), which sets upload_token_consumed_at. The three steps *)
(* can be instants apart. Terminate stands for a terminate, a DELETE, the *)
(* created-state watchdog, and the finalizing watchdog.                    *)
(***************************************************************************)
FinCheck(r, s, u, x) ==
    /\ r \in FinalizeReplicas
    /\ finPc[r][s] = "none"
    /\ row[s] # NoRow
    /\ IF Accepts(r, u, s, x)
       THEN /\ finPc' = [finPc EXCEPT ![r][s] = "checked"]
            /\ finChk' = [finChk EXCEPT ![r][s] = [at |-> now, user |-> u, secret |-> x]]
       ELSE /\ finPc' = [finPc EXCEPT ![r][s] = "refused"]
            /\ UNCHANGED finChk
    /\ UNCHANGED <<now, sessVars, fault, budgetVars>>

FinStart(r, s) ==
    /\ finPc[r][s] = "checked"
    /\ ReadOK(r)
    /\ IF row[s].state = "created"
       THEN /\ row' = [row EXCEPT ![s].state = "finalizing"]
            /\ entered' = [entered EXCEPT ![s] = finChk[r][s]]
            /\ finPc' = [finPc EXCEPT ![r][s] = "finalizing"]
       ELSE /\ finPc' = [finPc EXCEPT ![r][s] = "refused"]
            /\ UNCHANGED <<row, entered>>
    /\ UNCHANGED <<now, finOK, consumedLog, fault, finChk, budgetVars>>

FinReady(r, s) ==
    /\ finPc[r][s] = "finalizing"
    /\ ReadOK(r)
    /\ IF row[s].state = "finalizing"
       THEN /\ row' = [row EXCEPT ![s].state = "ready", ![s].consumed = TRUE]
            /\ finOK' = [finOK EXCEPT ![s] = finOK[s] + 1]
            /\ consumedLog' = consumedLog \cup
                                {[owner |-> row[s].owner, digest |-> row[s].digest, session |-> s]}
            /\ finPc' = [finPc EXCEPT ![r][s] = "done"]
       ELSE /\ finPc' = [finPc EXCEPT ![r][s] = "refused"]
            /\ UNCHANGED <<row, finOK, consumedLog>>
    /\ UNCHANGED <<now, entered, fault, finChk, budgetVars>>

Terminate(s) ==
    /\ row[s] # NoRow
    /\ row[s].state \in LiveStates
    /\ row' = [row EXCEPT ![s].state = "failed"]
    /\ UNCHANGED <<now, entered, finOK, consumedLog, fault, reqVars, budgetVars>>

(***************************************************************************)
(* The environment: a cut of a replica's link to Postgres, its repair, and *)
(* a process crash, which ends the replica's in-flight finalize requests;  *)
(* a row left finalizing is ended by Terminate. The process starts again   *)
(* at the same instant, with no state of its own to load.                  *)
(***************************************************************************)
Cut(r) ==
    /\ faultsLeft > 0
    /\ fault[r] = "ok"
    /\ fault' = [fault EXCEPT ![r] = "pg"]
    /\ faultsLeft' = faultsLeft - 1
    /\ UNCHANGED <<now, sessVars, reqVars, restartsLeft>>

Heal(r) ==
    /\ fault[r] # "ok"
    /\ fault' = [fault EXCEPT ![r] = "ok"]
    /\ UNCHANGED <<now, sessVars, reqVars, budgetVars>>

Restart(r) ==
    /\ restartsLeft > 0
    /\ \E s \in Sessions : finPc[r][s] \in {"checked", "finalizing"}
    /\ restartsLeft' = restartsLeft - 1
    /\ finPc' = [finPc EXCEPT ![r] = [s \in Sessions |->
                    IF finPc[r][s] \in {"checked", "finalizing"} THEN "refused" ELSE finPc[r][s]]]
    /\ UNCHANGED <<now, sessVars, fault, finChk, faultsLeft>>

Tick ==
    /\ now < MaxTime
    /\ now' = now + 1
    /\ UNCHANGED <<sessVars, fault, reqVars, budgetVars>>

\* The end of the bounded behavior.
Done ==
    /\ now = MaxTime
    /\ UNCHANGED vars

Next ==
    \/ Tick
    \/ Done
    \/ \E r \in Replicas :
         \/ Cut(r) \/ Heal(r) \/ Restart(r)
         \/ \E s \in Sessions :
              \/ FinStart(r, s) \/ FinReady(r, s)
              \/ \E u \in Users :
                   \/ CreateStart(r, s, u)
                   \/ \E st \in {"created", "running"} : CreateChild(r, s, u, st)
                   \/ \E x \in Secrets : Create(r, s, u, x) \/ FinCheck(r, s, u, x)
    \/ \E s \in Sessions : Terminate(s)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
(***************************************************************************)
(* Properties. README.md states each one in plain words.                   *)
(***************************************************************************)
TypeOK ==
    /\ now \in 0..MaxTime
    /\ fault \in [Replicas -> {"ok", "pg"}]
    /\ \A s \in Sessions :
         row[s] # NoRow =>
           /\ row[s].owner \in Users
           /\ row[s].state \in {"created", "finalizing", "ready", "running", "failed"}
           /\ row[s].phase \in {"secret", "none"}
           /\ row[s].digest \in Secrets \cup {NoDigest}
           /\ row[s].consumed \in BOOLEAN
           /\ (row[s].phase = "secret") <=> (row[s].digest # NoDigest)

\* P1, per session (decision 4 of change 0179). A session's secret is
\* consumed at most once: a session's finalize reaches ready at most once,
\* the consumed mark is set only by a finalize that reached ready or by
\* create-and-start, and a set mark is never cleared.
FinalizeOnce == \A s \in Sessions : finOK[s] <= 1

ConsumedOnlyByFinalizeOrStart ==
    \A s \in Sessions :
        row[s] # NoRow /\ row[s].consumed => (s \in StartSessions \/ finOK[s] = 1)

ConsumedMarkKept ==
    [][\A s \in Sessions : row[s] # NoRow /\ row[s].consumed => row'[s].consumed]_vars

\* No user consumes one secret on two sessions. No configuration checks it:
\* section 7.1 states single use per session, and a client that reuses a
\* secret for a later session breaks the duty of Format (decision 4 of
\* change 0179, counterexample R4 in r2_digest).
SecretConsumedOncePerUser ==
    \A e1, e2 \in consumedLog :
        e1.owner = e2.owner /\ e1.digest = e2.digest => e1.session = e2.session

\* P2. A secret is accepted only for the session whose row records its
\* digest, only by the session's owner, only until the row's expiry, and
\* never after the row carries the consumed mark.
AcceptOnlyRecordedDigest ==
    \A r \in Replicas, u \in Users, s \in Sessions, x \in Secrets :
        Accepts(r, u, s, x) =>
            /\ row[s].digest = x
            /\ row[s].owner = u
            /\ now <= row[s].exp
            /\ ~row[s].consumed

\* P2, over the finalize steps. A row that a finalize moved to finalizing
\* was admitted by a check of its own digest, by its owner, at or before its
\* expiry.
FinalizingOnlyAfterValidCheck ==
    \A s \in Sessions :
        entered[s] # NoRow =>
            /\ entered[s].secret = row[s].digest
            /\ entered[s].user = row[s].owner
            /\ entered[s].at <= row[s].exp

\* P3. A session whose row records no upload phase accepts no secret, and
\* no finalize moves it.
NoPhaseAcceptsNothing ==
    \A r \in Replicas, u \in Users, s \in Sessions, x \in Secrets :
        row[s] # NoRow /\ row[s].phase = "none" => ~Accepts(r, u, s, x)

NoPhaseNeverFinalized ==
    \A s \in Sessions :
        row[s] # NoRow /\ row[s].phase = "none" => entered[s] = NoRow /\ finOK[s] = 0

\* P4. Two live sessions of one user never record one digest.
LiveDigestUnique ==
    \A s1, s2 \in Sessions :
        /\ s1 # s2
        /\ row[s1] # NoRow /\ row[s2] # NoRow
        /\ row[s1].state \in LiveStates /\ row[s2].state \in LiveStates
        /\ row[s1].owner = row[s2].owner
        /\ row[s1].digest # NoDigest
        => row[s1].digest # row[s2].digest

Symmetry == Permutations(Replicas) \cup Permutations(Users) \cup Permutations(Secrets)
=============================================================================
