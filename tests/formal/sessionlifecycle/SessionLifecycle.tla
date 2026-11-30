-------------------------- MODULE SessionLifecycle --------------------------
(***************************************************************************)
(* A model of the session state machine of change 0146 (session           *)
(* lifecycle), as its revision 25 states it: revision 24 with the rules    *)
(* that decision 1 of change 0175 moved into it from change 0166           *)
(* (delegation primitives), and the redesign under which a paused         *)
(* ancestor binds its whole subtree (step 0175.S2, decisions 4 to 15 of    *)
(* change 0175), with the fixes of the review of that step: the frozen     *)
(* clocks as a row field, the return state kept on a suspended row, the    *)
(* awaiting_client_action child event at the return, and the cascade's     *)
(* liveness over the sessions at the time of the end; and with revision    *)
(* 28, the owner's answers of 2026-11-28: a session under an ended         *)
(* ancestor is refused every step that keeps it working and is closed at   *)
(* its setup or restore commit (L61, L68, decisions 16 and 19 of 0175), a  *)
(* descendant with its own suspension_requested is blocked like the others *)
(* (L62), a recorded suspension_requested freezes the clocks (L63), and a  *)
(* leave is refused only for a blocked session paused from outside the     *)
(* leaving subtree (L66, decision 18 of 0175).  Change 0175                *)
(* builds it; README.md maps each action to the text and the code and      *)
(* states each property in plain words.                                    *)
(*                                                                         *)
(* One step is one guarded write of the gateway: a row write with its     *)
(* compare-and-set, or a call that the text says returns after its row    *)
(* writes.  The sessions form a tree through the parent link, which      *)
(* session.transfer and session.release change.  Time is not modelled:    *)
(* every timer is an event that may fire while its rule allows it.        *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets, Sequences, TLC

CONSTANTS
  Shape,          \* the planned tree: "chain2", "chain3", "fan3", or "chain4"
  None,           \* a model value: no session
  Causes,         \* suspension causes in play: a subset of {"client", "external_limit"}
  Cap,            \* the tenant concurrency cap over the counted states (SL-10)
  MaxPar,         \* maxParallelChildren of every grant
  MaxSuspend,     \* suspension calls and external-limit signals per behavior
  MaxPodLoss,     \* pod losses per behavior
  MaxLeave,       \* transfers and releases per behavior (maxLeaves)
  MaxKill,        \* force-terminates, tree terminates, and non-retryable failures per behavior
  MaxCrash,       \* suspensions that stop after step 1 of "SL-4" and that the sweep finishes
  AllowHandoff,   \* whether a root may release a child with handoff: true
  WakeOnExpired,  \* whether the parents' wakeOn holds the kind expired
  RootOpes,       \* the root's onParentEnd values in play: a nonempty subset of {"close_all", "let_finish"}
  WithExpiry,     \* whether the expiry timers of SL-10 fire (Expire); FALSE narrows a configuration to other concerns
  WithSessionAge, \* whether maxSessionAge may expire a running or idle session (AgeOut) when WithExpiry is FALSE
  WithAcaExpiry,  \* whether maxAwaitingClientActionSeconds may expire a session in awaiting_client_action whose clock runs (AcaOut) when WithExpiry is FALSE
  WithSuspendExpiry, \* whether maxSuspendedSessionSeconds may expire a suspended or blocked session (SuspendOut) when WithExpiry is FALSE
  TrackActor      \* whether the state records the actor of the last step, which OnlyRootClientLifts reads

(***************************************************************************)
(* The planned tree.  r is the root that the root's client creates; every  *)
(* other session is created by the runtime of its planned parent.          *)
(*   chain2: r -> a   chain3: r -> a -> b   fan3: r -> a, r -> b           *)
(*   chain4: r -> a -> b -> c                                              *)
(***************************************************************************)
S == CASE Shape = "chain4" -> {"r", "a", "b", "c"}
     []   Shape = "chain2" -> {"r", "a"}
     []   OTHER            -> {"r", "a", "b"}
Root0 == "r"
PlanParent ==
  CASE Shape = "chain2" -> ("a" :> "r")
  []   Shape = "chain3" -> ("a" :> "r") @@ ("b" :> "a")
  []   Shape = "fan3"   -> ("a" :> "r") @@ ("b" :> "r")
  []   Shape = "chain4" -> ("a" :> "r") @@ ("b" :> "a") @@ ("c" :> "b")

N == Cardinality(S)

(***************************************************************************)
(* States.  "absent" is a session that its parent has not created yet.    *)
(* "starting" stands for the setup states created to starting.            *)
(***************************************************************************)
Live       == {"running", "idle", "dormant"}
Paused     == {"suspended", "blocked"}
Recovering == {"resume_pending", "resuming"}
ACA        == "awaiting_client_action"
Terminal   == {"completed", "cancelled", "failed", "expired"}
States     == {"absent", "starting"} \cup Live \cup Paused \cup Recovering \cup {ACA} \cup Terminal

Term(x)    == x \in Terminal
Exists(x)  == x # "absent"
NonTerm(x) == Exists(x) /\ ~Term(x)

\* The states the concurrency caps count, and a paused session that holds its pod
\* (SLR-12, decision 9 of 0175, which settles SL-Q3 of 0146).  awaiting_client_action holds no
\* place (decision 22 of 0175, which settled O16 after counterexample R9).
CountedRow(r) == r.st \in {"starting", "running", "idle"} \cup Recovering
                 \/ (r.st \in Paused /\ r.pod)

(***************************************************************************)
(* A session row.  st: the state.  par: the parent link that the cascade,  *)
(* the tree suspension, and SLR-9 follow; a transferred session's link is *)
(* its root.  cip: the parent is the session's client (FALSE after a       *)
(* leave).  child: perChildMaxAge applies (FALSE for a root and after a    *)
(* release).  ope: onParentEnd.  cause: suspension_cause.  pa:             *)
(* paused_ancestor_id.  sreq: suspension_requested.  pod: holds a pod.     *)
(* lte: last_turn_end.  nt: resume_notice_due.  forced: the session ended  *)
(* by a force-terminate, a tree terminate, or while paused, or the cascade *)
(* of such an end closed it, so the cascade closes its non-terminal        *)
(* descendants at once (SLR-31, decision 7 of 0175).  ev: the inbox:       *)
(* "wake" holds a message that opens a turn or wakes the session,          *)
(* "nowake" one outside wakeOn, "rc" a message from the root's client      *)
(* that backlog resume has not acted on.  ret: the state a blocked session *)
(* returns to when its pause lifts (decision 15 of 0175): "dormant",       *)
(* "aca" for one that was in awaiting_client_action when the walk blocked *)
(* it, "aca_unreported" for one whose retries ran out under a paused       *)
(* ancestor, whose parent has not received the awaiting_client_action     *)
(* child event, or "none" for a resume through admission.  A suspended    *)
(* session keeps the ret it had as a blocked one.  frz: clock_frozen_since *)
(* is set, so perChildMaxAge and maxAwaitingClientActionSeconds stand     *)
(* still; it is written only at writes to this row (L50 as the review of   *)
(* step 0175.S2 restates it).  succ: successorSessionId.  ek and ed are    *)
(* ghost fields that no step reads: written at the session's terminal      *)
(* write, ek holds its non-terminal children then, and ed its non-terminal *)
(* descendants then when the end closes them at once (a force-terminate,   *)
(* a tree terminate, an end while paused, or an end under close_all).      *)
(* L1 and L2 read them.                                                    *)
(***************************************************************************)
AbsentRow(s) ==
  [st |-> "absent", par |-> None, cip |-> FALSE, child |-> FALSE, ope |-> "close_all",
   cause |-> "none", pa |-> None, sreq |-> "none", pod |-> FALSE,
   lte |-> "none", nt |-> "none", forced |-> FALSE, ev |-> {}, ret |-> "none",
   frz |-> FALSE, succ |-> None, ek |-> {}, ed |-> {}]

\* by: who took the last step: "rootclient", "backlog" (the gateway acting on a held message of
\* the root's client), "parent", "runtime", "gateway", "operator", or "tenantadmin", or
\* "untracked" when TrackActor is FALSE.
VARIABLES ss, n, by
vars == <<ss, n, by>>

\* The actor of a step, recorded only when TrackActor is set: OnlyRootClientLifts reads it, and
\* the liveness configurations, which do not list that property, leave it out of the state.
Actor(x) == IF TrackActor THEN x ELSE "untracked"

(***************************************************************************)
(* The tree, computed on any candidate value f of ss.                      *)
(***************************************************************************)
RECURSIVE AncIn(_, _, _)
\* The ancestors of s in f, nearest first.
AncIn(f, s, k) ==
  IF k = 0 \/ f[s].par = None THEN <<>> ELSE <<f[s].par>> \o AncIn(f, f[s].par, k - 1)

Range(q) == {q[i] : i \in 1..Len(q)}
IsAncIn(f, x, s) == x \in Range(AncIn(f, s, N))
TreeRootIn(f, s) == LET a == AncIn(f, s, N) IN IF a = <<>> THEN s ELSE a[Len(a)]

\* A session that pauses its descendants: "Nearest paused ancestor" in the terms of 0146.
\* Revision 25 drops ended_suspended, so a terminal session pauses nothing.
MarkIn(f, x) == f[x].st \in Paused \/ f[x].sreq # "none"

FirstIn(f, s, P(_)) ==
  LET a == AncIn(f, s, N)
      I == {i \in 1..Len(a) : P(a[i])}
  IN IF I = {} THEN None ELSE a[CHOOSE i \in I : \A j \in I : i <= j]

NPAIn(f, s) == LET P(x) == MarkIn(f, x) IN FirstIn(f, s, P)

IsAnc(x, s) == IsAncIn(ss, x, s)
NPA(s)      == NPAIn(ss, s)
TreeRoot(s) == TreeRootIn(ss, s)
Desc(s)     == {d \in S : IsAnc(s, d)}

CountCounted(f) == Cardinality({x \in S : CountedRow(f[x])})
\* A parent's parallelism: every non-terminal child (decision 13 of 0175, LS-6 (c)).
ParCount(f, p) ==
  Cardinality({c \in S : f[c].par = p /\ f[c].cip /\ NonTerm(f[c].st)})

\* Resume admission and creation admission: room under the cap for one more counted session.
Admit == CountCounted(ss) < Cap
\* Resume admission of a session: a paused session that holds its pod already counts.
AdmitRow(r) == r.pod \/ Admit

\* The close rule (SL-7, SLR-8).
CloseOutcome(r) == IF r.st # "running" /\ r.lte = "message" THEN "completed" ELSE "cancelled"

\* "Under an ended ancestor" (0146 "Terms", L61 and L68, decisions 16 and 19 of 0175): an ancestor on
\* the path that ended with closes_descendants or under close_all, whose cascade closes the session
\* at once; the children of a let_finish end keep the let_finish rules.  The gateway refuses such a
\* session a resume, a turn-opening message, every operation on another session, and a leave,
\* opens no turn in it, blocks and freezes nothing of it in a walk, and closes it at a setup or
\* restore commit.
ClosingAnc(s) == \E x \in S : IsAnc(x, s) /\ Term(ss[x].st) /\ (ss[x].forced \/ ss[x].ope = "close_all")
\* The same, with an ancestor that carries closes_descendants: the close at a commit passes the flag on.
ForcedAnc(s) == \E x \in S : IsAnc(x, s) /\ Term(ss[x].st) /\ ss[x].forced

(***************************************************************************)
(* The terminal transition of s to state t (SL-9 "Order"): the inbox      *)
(* closes and is drained, the pod is released, a session that ends while   *)
(* paused records the flag that closes its descendants at once (decision   *)
(* 7 of 0175, which retires ended_suspended and the re-pointing of SLR-28  *)
(* as revision 24 stated it), and, when notify is set, the parent receives *)
(* the ended child event of kind k.  The cascade to the children is the    *)
(* separate step Cascade.                                                  *)
(***************************************************************************)
\* force: the end closes the descendants at once whatever the row holds (a force-terminate, a
\* tree terminate, or a cascade of such an end).  The ghost fields ek and ed record the sessions
\* the end is to reach, which L1 and L2 read.
FinishWith(f, s, t, notify, k, force) ==
  LET nf   == f[s].forced \/ f[s].st \in Paused \/ f[s].sreq # "none" \/ force
      kids == {c \in S : f[c].par = s /\ NonTerm(f[c].st)}
      desc == IF nf \/ f[s].ope = "close_all"
              THEN {d \in S : IsAncIn(f, s, d) /\ NonTerm(f[d].st)} ELSE {}
  IN
  [x \in S |->
     \* A terminal row keeps only what later steps read: the state, the links, onParentEnd,
     \* forced, and the successor, and the ghost fields.
     IF x = s THEN [f[s] EXCEPT !.st = t, !.pod = FALSE, !.forced = nf,
                                !.ev = {}, !.cause = "none", !.ret = "none", !.frz = FALSE,
                                !.pa = None, !.sreq = "none", !.lte = "none", !.nt = "none",
                                !.ek = kids, !.ed = desc]
     ELSE IF notify /\ f[s].cip /\ x = f[s].par /\ ~Term(f[x].st)
       THEN [f[x] EXCEPT !.ev = @ \cup {k}]
     ELSE f[x]]

FinishIn(f, s, t, notify, k) == FinishWith(f, s, t, notify, k, FALSE)

\* A child event of kind k to the parent of s, when the parent is its client and not terminal.
NotifyIn(f, s, k) ==
  IF f[s].cip /\ f[s].par # None /\ ~Term(f[f[s].par].st)
  THEN [f EXCEPT ![f[s].par].ev = @ \cup {k}]
  ELSE f

ExpiryKind == IF WakeOnExpired THEN "wake" ELSE "nowake"

\* The state a blocked session records to return to (decision 15 of 0175).
RetOf(r) == IF r.st = "dormant" THEN "dormant"
            ELSE IF r.st = ACA THEN "aca"
            ELSE "none"
AcaRets == {"aca", "aca_unreported"}

\* The states the suspension walk moves to blocked, whatever the cause: every live state and
\* awaiting_client_action (decision 15 of 0175), a session that carries its own
\* suspension_requested included, which keeps the request (L62, SL-Q15 (a)).
BlockStates == Live \cup {ACA}
Blockable(r) == r.st \in BlockStates

(***************************************************************************)
(* The tree suspension of SL-4 "Steps", in one step: the call returns once *)
(* the root's row and every descendant row are written.  s is the          *)
(* suspension root and c the cause.  Each blocked descendant points to its *)
(* nearest paused ancestor after the step, top-down.  A running session   *)
(* has its turn cut (SL-3), and each records the state it returns to.  A   *)
(* suspended descendant keeps its suspension, and a setup or recovering    *)
(* descendant continues and lands blocked when it finishes.  Every         *)
(* non-terminal descendant has its clocks frozen (frz, step 5).  The      *)
(* suspension root's own row is r.  full = FALSE stops after step 1 (a     *)
(* coordinator crash, or a suspension whose descendant writes the backlog  *)
(* sweep makes one at a time, SLR-20).  The walk writes nothing on a     *)
(* session under an ended ancestor (L61).                                  *)
(***************************************************************************)
Cut(r) == IF r.st = "running" THEN [r EXCEPT !.lte = "cut", !.nt = "suspension"] ELSE r

SuspendIn(s, c, r, full) ==
  LET WillBlock(d) == full /\ IsAnc(s, d) /\ Blockable(ss[d]) /\ ~ClosingAnc(d)
      NewMark(x)   == x = s \/ (IsAnc(s, x) /\ (WillBlock(x) \/ MarkIn(ss, x)))
      PaOf(d)      == FirstIn(ss, d, NewMark)
  IN [x \in S |->
        IF x = s THEN r
        ELSE IF WillBlock(x)
          THEN [Cut(ss[x]) EXCEPT !.st = "blocked", !.pa = PaOf(x), !.ret = RetOf(ss[x]),
                                  !.frz = TRUE]
        ELSE IF full /\ IsAnc(s, x) /\ NonTerm(ss[x].st) /\ ~ClosingAnc(x)
          THEN [ss[x] EXCEPT !.frz = TRUE]
        ELSE ss[x]]

(***************************************************************************)
(* Init: the root's client has created the root, which waits in idle.     *)
(***************************************************************************)
Init ==
  /\ \E o \in RootOpes :
       ss = [s \in S |-> IF s = Root0
                         THEN [AbsentRow(s) EXCEPT !.st = "idle", !.ope = o, !.pod = TRUE]
                         ELSE AbsentRow(s)]
  /\ n = [susp |-> 0, pod |-> 0, leave |-> 0, kill |-> 0, crash |-> 0]
  /\ by = Actor("rootclient")

(***************************************************************************)
(* The runtime of a session, and the turn.                                 *)
(***************************************************************************)
\* session.create by the runtime of the planned parent, during a turn, by a parent with no
\* paused ancestor and not under an ended ancestor (DP-1, SL-10, SLR-13, SLR-34).
Create(c) ==
  /\ c # Root0
  /\ ss[c].st = "absent"
  /\ LET p == PlanParent[c] IN
     /\ ss[p].st = "running"
     /\ NPA(p) = None
     /\ ~ClosingAnc(p)
     /\ ParCount(ss, p) < MaxPar
     /\ Admit
     /\ \E o \in {ss[p].ope, "close_all"} :
          ss' = [ss EXCEPT ![c] = [AbsentRow(c) EXCEPT !.st = "starting", !.par = p,
                                     !.cip = TRUE, !.child = TRUE, !.ope = o]]
  /\ UNCHANGED n

\* The setup commits: running with the task, or blocked under the nearest paused ancestor with the task held (SL-2, SLR-4),
\* or, under an ended ancestor, closed at once by the close rule (L61, SLR-34).
StartCommit(c) ==
  /\ ss[c].st = "starting"
  /\ ss' = IF ClosingAnc(c)
           THEN FinishWith(ss, c, CloseOutcome(ss[c]), TRUE, "wake", ForcedAnc(c))
           ELSE [ss EXCEPT ![c] =
              IF NPA(c) # None
              THEN [@ EXCEPT !.st = "blocked", !.pa = NPA(c), !.pod = TRUE, !.ev = {"wake"},
                             !.frz = TRUE]
              ELSE [@ EXCEPT !.st = "running", !.pod = TRUE, !.frz = FALSE]]
  /\ UNCHANGED n

\* End-of-turn message (SL-2), and the end_of_turn child event.  A message that carries
\* error is left out: every rule the model reads treats last_turn_end = error as it treats
\* cut (the close rule records cancelled for both), so cut stands for both.
EndTurn(s) ==
  /\ ss[s].st = "running"
  /\ ss' = NotifyIn([ss EXCEPT ![s].st = "idle", ![s].lte = "message"], s, "wake")
  /\ UNCHANGED n

\* End-of-turn message with complete: true (SL-2), and the ended child event.
Complete(s) ==
  /\ ss[s].st = "running"
  /\ ss' = FinishIn([ss EXCEPT ![s].lte = "message"], s, "completed", TRUE, "wake")
  /\ UNCHANGED n

\* The runtime writes output on its own (SL-2); no turn opens under a paused ancestor (SLR-3) or under
\* an ended ancestor (SLR-34).
Output(s) ==
  /\ ss[s].st = "idle"
  /\ NPA(s) = None
  /\ ~ClosingAnc(s)
  /\ ss' = [ss EXCEPT ![s].st = "running", ![s].ev = {}]
  /\ UNCHANGED n

\* A delivery point (SLR-26): the resume notice first, then held messages, open a turn (SL-3),
\* when the write finds no paused ancestor and no ended ancestor.
Deliver(s) ==
  /\ ss[s].st = "idle"
  /\ NPA(s) = None
  /\ ~ClosingAnc(s)
  /\ "wake" \in ss[s].ev \/ ss[s].nt # "none"
  /\ ss' = [ss EXCEPT ![s].st = "running", ![s].ev = {}, ![s].nt = "none"]
  /\ UNCHANGED n

\* maxClientIdleSeconds (SL-6, SLR-9, SLR-17): idle with no running descendant, or running with the turn cut.
IdleClock(s) ==
  /\ \/ /\ ss[s].st = "idle"
        /\ \A d \in Desc(s) : ss[d].st # "running"
        /\ ss' = [ss EXCEPT ![s].st = "dormant", ![s].pod = FALSE]
     \/ /\ ss[s].st = "running"
        /\ ss' = NotifyIn([ss EXCEPT ![s].st = "dormant", ![s].pod = FALSE, ![s].lte = "cut"],
                         s, "wake")
  /\ UNCHANGED n

\* A message in wakeOn wakes a dormant session through resume admission (SL-5, SL-8), and the
\* tree resume wakes a dormant session left with no paused ancestor that holds one; no wake
\* happens under a paused ancestor.
WakeDormant(s) ==
  /\ ss[s].st = "dormant"
  /\ NPA(s) = None
  /\ ~ClosingAnc(s)
  /\ "wake" \in ss[s].ev
  /\ Admit
  /\ ss' = [ss EXCEPT ![s].st = "resume_pending"]
  /\ UNCHANGED n

(***************************************************************************)
(* Pods and recovery.                                                      *)
(***************************************************************************)
\* A retryable failure (SL-2, SLR-16): a live pod-holding session goes to resume_pending; a paused one keeps its state.
PodLoss(s) ==
  /\ n.pod < MaxPodLoss
  /\ \/ /\ ss[s].st = "running"
        /\ ss' = [ss EXCEPT ![s].st = "resume_pending", ![s].pod = FALSE, ![s].lte = "cut",
                            ![s].nt = "pod_loss"]
     \/ /\ ss[s].st = "idle"
        /\ ss' = [ss EXCEPT ![s].st = "resume_pending", ![s].pod = FALSE]
     \/ /\ ss[s].st \in Paused /\ ss[s].pod
        /\ ss' = [ss EXCEPT ![s].pod = FALSE]
  /\ n' = [n EXCEPT !.pod = @ + 1]

\* The end of the pod hold, or a suspension that cannot take hold (SL-3, SLR-18).
PodRelease(s) ==
  /\ ss[s].st \in Paused /\ ss[s].pod
  /\ ss' = [ss EXCEPT ![s].pod = FALSE]
  /\ UNCHANGED n

RestoreStart(s) ==
  /\ ss[s].st = "resume_pending"
  /\ ss' = [ss EXCEPT ![s].st = "resuming"]
  /\ UNCHANGED n

\* The restore commits (SL-2): closed at once by the close rule under an ended ancestor (L61), or
\* suspended with the requested cause, or blocked under the nearest paused ancestor, or idle.
\* A turn that a pod loss cut is reported to the parent as turn_lost once the restore commits in a live state (SL-3).
RestoreCommit(s) ==
  /\ ss[s].st = "resuming"
  /\ ss' = IF ClosingAnc(s)
           THEN FinishWith(ss, s, CloseOutcome(ss[s]), TRUE, "wake", ForcedAnc(s))
           ELSE IF ss[s].sreq # "none"
           THEN [ss EXCEPT ![s].st = "suspended", ![s].cause = ss[s].sreq, ![s].sreq = "none",
                           ![s].pod = TRUE, ![s].frz = TRUE]
           ELSE IF NPA(s) # None
           THEN [ss EXCEPT ![s].st = "blocked", ![s].pa = NPA(s), ![s].pod = TRUE, ![s].frz = TRUE]
           ELSE IF ss[s].nt = "pod_loss"
           THEN NotifyIn([ss EXCEPT ![s].st = "idle", ![s].pod = TRUE, ![s].frz = FALSE], s, "wake")
           ELSE [ss EXCEPT ![s].st = "idle", ![s].pod = TRUE, ![s].frz = FALSE]
  /\ UNCHANGED n

\* Retries run out (SL-2): awaiting_client_action, and its child event.  A session under a
\* paused ancestor lands blocked, returning to awaiting_client_action (decision 15 of 0175),
\* and sends no child event: the event goes to the parent at the return ("aca_unreported").
\* A session that carries its own suspension_requested lands blocked in the same way and keeps
\* the request (L62).  With no paused ancestor, a session that carries the request keeps its
\* clocks frozen (L63).
RetriesOut(s) ==
  /\ ss[s].st \in Recovering
  /\ ss' = IF NPA(s) # None
           THEN [ss EXCEPT ![s].st = "blocked", ![s].pa = NPA(s), ![s].ret = "aca_unreported",
                           ![s].frz = TRUE]
           ELSE NotifyIn([ss EXCEPT ![s].st = ACA, ![s].frz = (ss[s].sreq # "none")],
                         s, "wake")
  /\ UNCHANGED n

(***************************************************************************)
(* The root's client: the principal that owns every root of this model.    *)
(* It acts on any session through REST (SL-4 "Who suspends and who lifts"). *)
(* It may suspend, close, and cancel any session; it resumes and messages  *)
(* only a session with no paused ancestor and not under an ended          *)
(* ancestor, and is otherwise answered 409 ANCESTOR_PAUSED or 409          *)
(* INVALID_STATE_TRANSITION, which change nothing (decisions 4 and 16).    *)
(***************************************************************************)
\* The lift of a paused session returns it to its return state (decision 15 of 0175, and the
\* return state kept on a suspended row): dormant with no restore, awaiting_client_action, or
\* idle with a pod and resume_pending without one.  The lift ends the frozen interval, except for a
\* session that keeps its own suspension_requested, whose clocks stay frozen (L62, L63).  A
\* message of the root's client held for backlog resume ("rc") is delivered at the lift.
LiftTo(r, keepNotice) ==
  [r EXCEPT !.st = CASE r.ret = "dormant" -> "dormant"
                   []   r.ret \in AcaRets -> ACA
                   []   OTHER -> IF r.pod THEN "idle" ELSE "resume_pending",
            !.cause = "none", !.pa = None,
            !.ret = "none", !.frz = (r.sreq # "none"), !.nt = IF keepNotice THEN r.nt ELSE "none",
            !.ev = IF "rc" \in r.ev THEN (r.ev \ {"rc"}) \cup {"wake"} ELSE r.ev]

\* Resume admission of a lift: none for a return to dormant or to awaiting_client_action, which
\* hold no place (decision 22 of 0175), and the caps unless the session holds its pod otherwise
\* (L57, L60).
LiftAdmit(r) == IF r.ret = "dormant" \/ r.ret \in AcaRets THEN TRUE
                ELSE AdmitRow(r)

\* Resume admission of a lift by a message of the root's client: a session that returns to
\* awaiting_client_action moves on to resume_pending with the message, which passes resume
\* admission, the caps included (decision 22 of 0175), unless an external limit's request of its
\* own holds the message there.  A message that admission refuses changes nothing.
MsgLiftAdmit(r) == IF r.ret \in AcaRets /\ r.sreq # "external_limit" THEN Admit
                   ELSE LiftAdmit(r)

\* The lift of s in f, with the awaiting_client_action child event that a session whose retries
\* ran out under a paused ancestor sends at its return (SL-8).
LiftIn(f, s, keepNotice) ==
  LET g == [f EXCEPT ![s] = LiftTo(f[s], keepNotice)]
  IN IF f[s].ret = "aca_unreported" THEN NotifyIn(g, s, "wake") ELSE g

\* The lift of s by a message of the root's client: the message is then handled as a message to
\* the state it returns to, so a return to awaiting_client_action moves on to resume_pending,
\* as a message to that state does, and a return to dormant holds the message, which wakes it.
\* A session that returns to awaiting_client_action with an external limit's request of its own
\* holds the message there, as a message to that state does (L45, L62).
MsgLiftIn(f, s) ==
  LET r == LiftTo(f[s], FALSE)
  IN [f EXCEPT ![s] = IF f[s].ret \in AcaRets /\ f[s].sreq # "external_limit"
                      THEN [r EXCEPT !.st = "resume_pending", !.sreq = "none", !.frz = FALSE,
                                     !.ev = @ \cup {"wake"}]
                      ELSE [r EXCEPT !.ev = @ \cup {"wake"}]]

\* POST /v1/sessions/{id}/suspend (SL-4 "Routes" and "Steps").
RootSuspend(s) ==
  /\ "client" \in Causes
  /\ n.susp < MaxSuspend
  /\ \/ /\ ss[s].st \in Live \cup {"blocked"}
        /\ \E full \in IF n.crash < MaxCrash THEN {TRUE, FALSE} ELSE {TRUE} :
             /\ ss' = SuspendIn(s, "client",
                        [Cut(ss[s]) EXCEPT !.st = "suspended", !.cause = "client", !.pa = None,
                                            !.ret = IF ss[s].st = "blocked" THEN ss[s].ret ELSE "none",
                                            !.frz = TRUE], full)
             /\ n' = [n EXCEPT !.susp = @ + 1, !.crash = IF full THEN @ ELSE @ + 1]
     \/ /\ ss[s].par = None /\ ss[s].st \in Recovering \cup {ACA}
        /\ ss' = SuspendIn(s, "client", [ss[s] EXCEPT !.sreq = "client", !.frz = TRUE], TRUE)
        /\ n' = [n EXCEPT !.susp = @ + 1]
     \/ /\ ss[s].st = "suspended" /\ ss[s].cause = "external_limit"
        /\ ss' = [ss EXCEPT ![s].cause = "client"]
        /\ n' = [n EXCEPT !.susp = @ + 1]

\* POST /v1/sessions/{id}/resume (SL-2, SL-4): from suspended (an external limit with
\* acknowledgeExternalLimit: true), from blocked with no paused ancestor left, or from
\* awaiting_client_action through resume admission, the caps included, and otherwise refused with
\* 429 QUOTA_EXCEEDED, which changes nothing (decision 22 of 0175); or the requested suspension of
\* a recovering session is cleared.
RootResume(s) ==
  /\ NPA(s) = None
  /\ ~ClosingAnc(s)
  /\ \/ /\ ss[s].st \in Paused /\ LiftAdmit(ss[s])
        /\ ss' = LiftIn(ss, s, TRUE)
     \/ /\ ss[s].st = ACA /\ Admit
        /\ ss' = [ss EXCEPT ![s].st = "resume_pending", ![s].sreq = "none", ![s].frz = FALSE]
     \/ /\ ss[s].st \in Recovering /\ ss[s].sreq # "none"
        /\ ss' = [ss EXCEPT ![s].sreq = "none", ![s].frz = FALSE]
  /\ UNCHANGED n

\* A message from the root's client to s (SL-5 table, first column) that opens a turn.  A
\* message to a suspended session either lifts it at once or waits as "rc" for backlog resume.
RootMsg(s) ==
  /\ NPA(s) = None
  /\ ~ClosingAnc(s)
  /\ \/ /\ ss[s].st = "idle"
        /\ ss' = [ss EXCEPT ![s].st = "running", ![s].ev = {}]
     \/ /\ ss[s].st = "dormant" /\ Admit
        /\ ss' = [ss EXCEPT ![s].st = "resume_pending", ![s].ev = @ \cup {"wake"}]
     \/ /\ ss[s].st \in Paused /\ ss[s].cause # "external_limit" /\ MsgLiftAdmit(ss[s])
        /\ ss' = MsgLiftIn(ss, s)
     \/ /\ ss[s].st = "suspended" /\ ss[s].cause # "external_limit"
        /\ ss' = [ss EXCEPT ![s].ev = @ \cup {"rc"}]
     \/ /\ ss[s].st = ACA /\ ss[s].sreq # "external_limit" /\ Admit
        /\ ss' = [ss EXCEPT ![s].st = "resume_pending", ![s].sreq = "none", ![s].frz = FALSE,
                            ![s].ev = @ \cup {"wake"}]
     \* Held: an external limit, a recovering or starting session.  A message that resume
     \* admission refuses is answered 429 and changes nothing (SL-10).
     \/ /\ \/ ss[s].st = "suspended" /\ ss[s].cause = "external_limit"
           \/ ss[s].st = ACA /\ ss[s].sreq = "external_limit"
           \/ ss[s].st \in Recovering \cup {"starting"}
        /\ ss' = [ss EXCEPT ![s].ev = @ \cup {"wake"}]
  /\ UNCHANGED n

\* POST /v1/sessions/{id}/close by the root's client (SL-7), and the ended child event.
RootClose(s) ==
  /\ NonTerm(ss[s].st)
  /\ ss' = FinishIn(ss, s, CloseOutcome(ss[s]), TRUE, "wake")
  /\ UNCHANGED n

\* DELETE /v1/sessions/{id} (SL-7).
RootCancel(s) ==
  /\ NonTerm(ss[s].st)
  /\ ss' = FinishIn(ss, s, "cancelled", TRUE, "wake")
  /\ UNCHANGED n

(***************************************************************************)
(* The parent's platform operations (0166 "DP-1").  The parent's runtime   *)
(* calls them during a turn, so the parent is running, and a caller that   *)
(* has a paused ancestor or is under an ended ancestor acts on no other    *)
(* session (SLR-13, SLR-34, decisions 4 and 16 of 0175).                   *)
(***************************************************************************)
ParentOf(c) == /\ NonTerm(ss[c].st) /\ ss[c].cip /\ ss[c].par # None
               /\ ss[ss[c].par].st = "running" /\ NPA(ss[c].par) = None /\ ~ClosingAnc(ss[c].par)

\* session.send (SL-5 table, second column).
ParentSend(c) ==
  /\ ParentOf(c)
  /\ \/ /\ ss[c].st = "idle"
        /\ ss' = [ss EXCEPT ![c].st = "running", ![c].ev = {}]
     \/ /\ ss[c].st = "dormant" /\ Admit
        /\ ss' = [ss EXCEPT ![c].st = "resume_pending", ![c].ev = @ \cup {"wake"}]
     \* A message to a child in awaiting_client_action passes resume admission, and one that the
     \* caps refuse is answered 429 and changes nothing (decision 22 of 0175).
     \/ /\ ss[c].st = ACA /\ ss[c].sreq # "external_limit" /\ Admit
        /\ ss' = [ss EXCEPT ![c].st = "resume_pending", ![c].ev = @ \cup {"wake"}]
     \* Held: a paused, recovering, or starting child, a refused admission, an external limit.
     \/ /\ \/ ss[c].st \in Paused \cup Recovering \cup {"starting"}
           \/ ss[c].st = "dormant" /\ ~Admit
           \/ ss[c].st = ACA /\ ss[c].sreq = "external_limit"
        /\ ss' = [ss EXCEPT ![c].ev = @ \cup {"wake"}]
  /\ UNCHANGED n

\* session.close (SL-7): no child event for a child the parent closed itself.
ParentClose(c) ==
  /\ ParentOf(c)
  /\ ss' = FinishIn(ss, c, CloseOutcome(ss[c]), FALSE, "wake")
  /\ UNCHANGED n

(***************************************************************************)
(* Leaving the parent (0166 "Leaving the parent" in "DP-2"; 0146 SL-4 and   *)
(* SL-9).  A transfer re-links the session to its root with the root's     *)
(* client as its client; a release makes it a root.  Revision 25 refuses a *)
(* leave of a session that is paused or has a paused ancestor (decision 6  *)
(* of 0175), of a session whose parent link names a terminal        *)
(* session (decision 10), and while any session in the leaving subtree is  *)
(* blocked under a paused ancestor outside the leaving subtree (decision  *)
(* 11 as decision 18 narrows it), so a leave changes no paused_ancestor_id, *)
(* and of a session under an ended ancestor (decisions 16 and 19).        *)
(***************************************************************************)
TransferIn(c) == [ss EXCEPT ![c].par = TreeRoot(c), ![c].cip = FALSE]

ReleaseIn(c) == [ss EXCEPT ![c].par = None, ![c].cip = FALSE, ![c].child = FALSE]

LeaveOK(c) ==
  /\ n.leave < MaxLeave /\ NonTerm(ss[c].st) /\ ss[c].par # None
  /\ ~Term(ss[ss[c].par].st)
  /\ ss[c].st \notin Paused /\ NPA(c) = None
  /\ \A d \in Desc(c) : ss[d].st = "blocked" => ss[d].pa \in Desc(c) \cup {c}
  /\ ~ClosingAnc(c)

ParentTransfer(c) ==
  /\ LeaveOK(c) /\ ParentOf(c) /\ ss[c].par # TreeRoot(c)
  /\ ss' = TransferIn(c)
  /\ n' = [n EXCEPT !.leave = @ + 1]

RootTransfer(c) ==
  /\ LeaveOK(c) /\ ss[c].cip /\ ss[c].par # TreeRoot(c)
  /\ ss' = TransferIn(c)
  /\ n' = [n EXCEPT !.leave = @ + 1]

ParentRelease(c) ==
  /\ LeaveOK(c) /\ ParentOf(c)
  /\ ss' = ReleaseIn(c)
  /\ n' = [n EXCEPT !.leave = @ + 1]

RootRelease(c) ==
  /\ LeaveOK(c)
  /\ ss' = ReleaseIn(c)
  /\ n' = [n EXCEPT !.leave = @ + 1]

\* A root releases a child with handoff: true and ends completed with the successor (SL-7 "Hand-off", SLR-30).
Handoff(c) ==
  /\ AllowHandoff
  /\ LeaveOK(c) /\ ParentOf(c)
  /\ LET p == ss[c].par IN
     /\ ss[p].par = None
     /\ ss' = [FinishIn(ReleaseIn(c), p, "completed", FALSE, "wake") EXCEPT ![p].succ = c]
  /\ n' = [n EXCEPT !.leave = @ + 1]

(***************************************************************************)
(* The gateway and its timers.                                             *)
(***************************************************************************)
\* The session that paused_ancestor_id names enters a live state (SL-2, SLR-6), or it is a
\* terminal session that ended live, which the tree resume and backlog resume treat as lifted.
\* A terminal session that ended paused, or by a force-terminate or a tree terminate, closes
\* its descendants instead (decision 7 of 0175).
PaLifted(d) ==
  /\ ss[d].st = "blocked" /\ ss[d].pa # None
  /\ \/ ss[ss[d].pa].st \in Live
     \/ Term(ss[ss[d].pa].st) /\ ~ss[ss[d].pa].forced

Repoint(d) ==
  /\ PaLifted(d)
  /\ NPA(d) # None
  /\ ss' = [ss EXCEPT ![d].pa = NPA(d)]
  /\ UNCHANGED n

\* The tree resume: a blocked session with no paused ancestor left returns to the state it
\* recorded (dormant with no restore and no admission, awaiting_client_action through
\* admission, with its child event when the parent has not received one), or resumes through
\* resume admission (decision 15 of 0175).
AncestorLive(d) ==
  /\ PaLifted(d)
  /\ NPA(d) = None
  /\ ~ClosingAnc(d)
  /\ LiftAdmit(ss[d])
  /\ ss' = LiftIn(ss, d, TRUE)
  /\ UNCHANGED n

\* The tree resume's write of a session that the walk froze without pausing it (setup,
\* or recovering), when the write finds no paused ancestor: the frozen interval ends ("Frozen
\* clocks" in SL-10), unless the session carries its own suspension_requested, which keeps it (L63).
Unfreeze(d) ==
  /\ NonTerm(ss[d].st) /\ ss[d].st \notin Paused /\ ss[d].frz
  /\ ss[d].sreq = "none"
  /\ NPA(d) = None
  /\ ss' = [ss EXCEPT ![d].frz = FALSE]
  /\ UNCHANGED n

\* Backlog resume of a suspended session that holds a message from the root's client (SL-5
\* "Backlog resume"): only for a session with no paused ancestor and no ended ancestor, computed in
\* its write.
Backlog(s) ==
  /\ ss[s].st = "suspended" /\ ss[s].cause # "external_limit" /\ "rc" \in ss[s].ev
  /\ NPA(s) = None
  /\ ~ClosingAnc(s)
  /\ MsgLiftAdmit(ss[s])
  /\ ss' = MsgLiftIn(ss, s)
  /\ UNCHANGED n

\* The backlog sweep finishes a partial suspension (SL-4 "A partial suspension", SLR-20).
Sweep(d) ==
  /\ Blockable(ss[d]) /\ NPA(d) # None /\ ~ClosingAnc(d)
  /\ ss' = [ss EXCEPT ![d] = [Cut(@) EXCEPT !.st = "blocked", !.pa = NPA(d), !.ret = RetOf(ss[d]),
                                           !.frz = TRUE]]
  /\ UNCHANGED n

\* The sweep's repair of a missed freeze edge: a non-terminal session under a paused ancestor
\* that the walk left in its state and whose row lacks the frozen interval.  The time before
\* the repair, which the text counts as frozen from the suspension root's row, is not modelled.
SweepStamp(d) ==
  /\ NonTerm(ss[d].st) /\ ss[d].st \notin Paused /\ ~Blockable(ss[d]) /\ ~ss[d].frz
  /\ NPA(d) # None /\ ~ClosingAnc(d)
  /\ ss' = [ss EXCEPT ![d].frz = TRUE]
  /\ UNCHANGED n

\* An external limit (SL-2, SL-4 "External limit suspension", L42).  On a blocked session the
\* signal is a reporter's notice: a frame from a paused runtime changes no state (SLR-3).
ExtLimit(s) ==
  /\ "external_limit" \in Causes
  /\ n.susp < MaxSuspend
  /\ \/ /\ ss[s].st \in {"running", "idle"} \cup {"blocked"}
        /\ ss' = SuspendIn(s, "external_limit",
                   [Cut(ss[s]) EXCEPT !.st = "suspended", !.cause = "external_limit", !.pa = None,
                                       !.ret = IF ss[s].st = "blocked" THEN ss[s].ret ELSE "none",
                                       !.frz = TRUE], TRUE)
     \/ /\ ss[s].st = "dormant"
        /\ ss' = SuspendIn(s, "external_limit",
                   [ss[s] EXCEPT !.st = "suspended", !.cause = "external_limit", !.frz = TRUE], TRUE)
     \/ /\ ss[s].st \in Recovering \cup {ACA}
        /\ ss' = SuspendIn(s, "external_limit", [ss[s] EXCEPT !.sreq = "external_limit", !.frz = TRUE],
                           TRUE)
  /\ n' = [n EXCEPT !.susp = @ + 1]

\* The timers that end a session with expired (SL-10 "Timers"), each with its reason:
\*  "age": perChildMaxAge, frozen while the row records a frozen interval (frz);
\*  "aca": maxAwaitingClientActionSeconds, frozen in the same way;
\*  "other": maxSessionAge in running and idle, maxSuspendedSessionSeconds in dormant, the
\*  paused states, and a session that carries suspension_requested (L63), and the setup
\*  watchdogs.  maxResumeWindowSeconds is RetriesOut.
\* The ended event of an expiry follows the parent's wakeOn ("A child's age").
ExpireAllowed(s, why) ==
  CASE why = "age"   -> ss[s].child /\ ~ss[s].frz
  []   why = "aca"   -> ss[s].st = ACA /\ ~ss[s].frz
  []   why = "other" -> ss[s].st \in {"starting", "running", "idle", "dormant"} \cup Paused
                         \/ ss[s].sreq # "none"

Expire(s, why) ==
  /\ WithExpiry
  /\ NonTerm(ss[s].st) /\ ExpireAllowed(s, why)
  /\ ss' = FinishIn(ss, s, "expired", TRUE, ExpiryKind)
  /\ UNCHANGED n

\* maxSessionAge expires a running or idle session (SL-10 "Timers").  With WithSessionAge it is a step
\* of its own, which FairSpecWake makes weakly fair, so the live sessions that hold the cap's places
\* do not hold them for ever (decision 20 of 0175, which settled O15 after counterexample R8).
AgeOut(s) ==
  /\ WithSessionAge
  /\ ss[s].st \in {"running", "idle"}
  /\ ss' = FinishIn(ss, s, "expired", TRUE, ExpiryKind)
  /\ UNCHANGED n

\* maxAwaitingClientActionSeconds expires a session in awaiting_client_action whose clock runs (SL-10
\* "Timers").  With WithAcaExpiry it is a step of its own, which FairSpecWake makes weakly fair
\* (decision 22 of 0175, which settled O16 after counterexample R9).
AcaOut(s) ==
  /\ WithAcaExpiry
  /\ ss[s].st = ACA /\ ~ss[s].frz
  /\ ss' = FinishIn(ss, s, "expired", TRUE, ExpiryKind)
  /\ UNCHANGED n

\* maxSuspendedSessionSeconds expires a suspended or blocked session, with or without its pod (SL-10
\* "Timers").  With WithSuspendExpiry it is a step of its own, which FairSpecWake makes weakly fair, so
\* paused sessions that keep their pods do not hold the cap's places for ever (decision 23 of 0175,
\* which settled O18 after counterexample R10).  An end while paused closes the subtree (decision 7).
\* The timer also runs in dormant and while a session carries suspension_requested; the step leaves
\* those out, because a dormant session holds no place, and its own expiry would discharge L6 for
\* it without a wake, and a session that carries the request holds no place in
\* awaiting_client_action and leaves the recovering states by RetriesOut.
SuspendOut(s) ==
  /\ WithSuspendExpiry
  /\ ss[s].st \in Paused
  /\ ss' = FinishIn(ss, s, "expired", TRUE, ExpiryKind)
  /\ UNCHANGED n

\* A non-retryable failure (SL-2).
Fail(s) ==
  /\ n.kill < MaxKill /\ NonTerm(ss[s].st)
  /\ ss' = FinishIn(ss, s, "failed", TRUE, "wake")
  /\ n' = [n EXCEPT !.kill = @ + 1]

\* An operator's force-terminate (SL-9, SLR-31): failed, and every descendant closed at once.
ForceTerminate(s) ==
  /\ n.kill < MaxKill /\ NonTerm(ss[s].st)
  /\ ss' = FinishWith(ss, s, "failed", TRUE, "wake", TRUE)
  /\ n' = [n EXCEPT !.kill = @ + 1]

\* A tenant-admin's terminate-tree (SL-9, SLR-31): the root ends cancelled with the reason
\* TREE_TERMINATED (decision 8 of 0175), and on a root that already ended the route closes its
\* remaining descendants.
TreeTerminate(r) ==
  /\ n.kill < MaxKill /\ Exists(ss[r].st) /\ ss[r].par = None /\ ~ss[r].forced
  /\ ss' = IF Term(ss[r].st)
           THEN [ss EXCEPT ![r].forced = TRUE,
                           ![r].ed = {d \in S : IsAnc(r, d) /\ NonTerm(ss[d].st)}]
           ELSE FinishWith(ss, r, "cancelled", FALSE, "wake", TRUE)
  /\ n' = [n EXCEPT !.kill = @ + 1]

\* onParentEnd applied to one child of a terminal parent (SL-9 "onParentEnd"): close_all, or the
\* cascade of a session that ended by a force-terminate, a tree terminate, or while paused,
\* closes it at once and passes the flag down; let_finish closes a waiting or
\* awaiting_client_action child at once and lets the others finish.  An idle child with a resume
\* notice due is treated as the running child its notice resumes: the delivery point opens the
\* notice's turn, and the child finishes it (SL-9).
Cascade(c) ==
  /\ NonTerm(ss[c].st) /\ ss[c].par # None
  /\ LET p == ss[c].par IN
     /\ Term(ss[p].st)
     /\ \/ ss[p].forced \/ ss[p].ope = "close_all"
        \/ ss[c].st = "idle" /\ ss[c].nt = "none"
        \/ ss[c].st \in {"dormant", ACA}
     /\ ss' = FinishWith(ss, c, CloseOutcome(ss[c]), FALSE, "wake", ss[p].forced)
  /\ UNCHANGED n

\* cascadeTimeoutSeconds under let_finish (SL-9).  Its clock runs from the parent's end in
\* every state of the child; a child in awaiting_client_action is closed at once by Cascade.
CascadeTimeout(c) ==
  /\ NonTerm(ss[c].st) /\ ss[c].st # ACA /\ ss[c].par # None
  /\ LET p == ss[c].par IN Term(ss[p].st) /\ ~ss[p].forced /\ ss[p].ope = "let_finish"
  /\ ss' = FinishIn(ss, c, "expired", FALSE, "wake")
  /\ UNCHANGED n

\* Every session has ended: the behavior stutters.
Done == /\ \A s \in S : ~NonTerm(ss[s].st)
        /\ UNCHANGED vars

Why == {"age", "aca", "other"}

RuntimeStep(s) ==
  \/ Create(s) \/ EndTurn(s) \/ Complete(s) \/ Output(s)
RootClientStep(s) ==
  \/ RootSuspend(s) \/ RootResume(s) \/ RootMsg(s) \/ RootClose(s) \/ RootCancel(s)
  \/ RootTransfer(s) \/ RootRelease(s)
ParentStep(s) ==
  \/ ParentSend(s) \/ ParentClose(s) \/ ParentTransfer(s) \/ ParentRelease(s) \/ Handoff(s)
GatewayStep(s) ==
  \/ StartCommit(s) \/ Deliver(s) \/ IdleClock(s) \/ WakeDormant(s) \/ PodLoss(s)
  \/ PodRelease(s) \/ RestoreStart(s) \/ RestoreCommit(s) \/ RetriesOut(s) \/ Repoint(s)
  \/ AncestorLive(s) \/ Unfreeze(s) \/ Sweep(s) \/ SweepStamp(s) \/ ExtLimit(s)
  \/ (\E w \in Why : Expire(s, w)) \/ AgeOut(s) \/ AcaOut(s) \/ SuspendOut(s) \/ Fail(s)
  \/ Cascade(s) \/ CascadeTimeout(s)

Next ==
  \/ \E s \in S :
       \/ RuntimeStep(s) /\ by' = Actor("runtime")
       \/ RootClientStep(s) /\ by' = Actor("rootclient")
       \/ ParentStep(s) /\ by' = Actor("parent")
       \/ GatewayStep(s) /\ by' = Actor("gateway")
       \/ Backlog(s) /\ by' = Actor("backlog")
       \/ ForceTerminate(s) /\ by' = Actor("operator")
       \/ TreeTerminate(s) /\ by' = Actor("tenantadmin")
  \/ Done

Spec == Init /\ [][Next]_vars

\* The state as its successors see it, for the safety configurations: without the actor of
\* the last step, and with every terminal state written as one, because no step reads which
\* terminal state a session ended in.  Two states with the same view have the same
\* successors, and TLC checks the action properties on each step before it merges states.
\* HandoffSuccessor, the one invariant that reads a terminal state, holds on a row only when
\* the step that set succ wrote completed.  The ghost fields ek and ed, which no step reads and
\* only the liveness properties read, are left out as well.
View == <<[s \in S |-> IF Term(ss[s].st) THEN [ss[s] EXCEPT !.st = "ended", !.ek = {}, !.ed = {}]
                       ELSE ss[s]], n>>

\* The fairness the liveness properties assume.  The cascade timeout, the re-pointing, and the
\* sweep run once they stay enabled (weak fairness).  The cascade and the tree resume run once
\* they are enabled again and again (strong fairness): a child's state can move in and out of
\* the states a let_finish cascade closes, and other sessions take and free room under the cap.
FairSpec ==
  /\ Spec
  /\ \A s \in S : /\ SF_vars(Cascade(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(CascadeTimeout(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(Repoint(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(Sweep(s) /\ by' = Actor("gateway"))
                  /\ SF_vars(AncestorLive(s) /\ by' = Actor("gateway"))

\* FairSpec with strong fairness of backlog resume and of the wake of a dormant session, which
\* L6 needs, weak fairness of the tree resume's end of a frozen interval, which L7 needs, and weak
\* fairness of AgeOut, which stands for the bound maxSessionAge puts on the sessions that hold the
\* cap's places, so that L3 and L6 can rely on room returning (decision 20 of 0175).  Under
\* decision 22 of 0175 it also assumes weak fairness of RetriesOut, which stands for the bounds
\* that maxResumeWindowSeconds and the resuming watchdog put on resume_pending and resuming, and
\* of AcaOut, the expiry by maxAwaitingClientActionSeconds of a session whose clock runs.  Under
\* decision 23 of 0175 it also assumes weak fairness of SuspendOut, the expiry by
\* maxSuspendedSessionSeconds of a suspended or blocked session.
\* The configurations of the cascade use FairSpec, whose fewer fairness conditions keep TLC's
\* liveness check short.
FairSpecWake ==
  /\ FairSpec
  /\ \A s \in S : /\ SF_vars(Backlog(s) /\ by' = Actor("backlog"))
                  /\ SF_vars(WakeDormant(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(Unfreeze(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(AgeOut(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(RetriesOut(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(AcaOut(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(SuspendOut(s) /\ by' = Actor("gateway"))

(***************************************************************************)
(* The fairness of each liveness property (decision 21 of 0175, which     *)
(* settled O17).  Each formula keeps only the conditions of FairSpec or   *)
(* FairSpecWake that the property's argument uses, so a behavior of the   *)
(* full specification satisfies it, and a property that holds under it    *)
(* holds under the full one.  TLC's liveness check searches the behavior  *)
(* graph's components against every condition, so fewer conditions check  *)
(* faster.  README.md states the argument for each set.                   *)
(*                                                                         *)
(* NonRoot: the sessions other than the root the root's client created.   *)
(* That root never has a parent link, so it is never blocked and never    *)
(* has a cascade, and the conditions on its Cascade, CascadeTimeout,      *)
(* Repoint, and AncestorLive steps hold in every behavior.  Inner: the    *)
(* sessions that have a planned child, the only ones that can be a        *)
(* paused ancestor, because a transfer re-links a session to its root and *)
(* a release keeps a session's own children below it.                    *)
(***************************************************************************)
NonRoot == S \ {Root0}
Inner   == {PlanParent[c] : c \in NonRoot}

\* L1: under close_all or a force, the cascade of each child stays enabled until the child ends;
\* under let_finish the child is closed by the cascade in a waiting state or in
\* awaiting_client_action and by cascadeTimeoutSeconds in every other state, and a client that
\* resumes it from awaiting_client_action again and again needs the strong fairness of Cascade.
FairL1 ==
  /\ Spec
  /\ \A s \in NonRoot : /\ SF_vars(Cascade(s) /\ by' = Actor("gateway"))
                        /\ WF_vars(CascadeTimeout(s) /\ by' = Actor("gateway"))

\* L2: the cascade closes each recorded descendant at once, level by level; a session between
\* them that ends by another step under let_finish leaves its children to the let_finish cascade
\* and cascadeTimeoutSeconds, as for L1.
FairL2 ==
  /\ Spec
  /\ \A s \in NonRoot : /\ SF_vars(Cascade(s) /\ by' = Actor("gateway"))
                        /\ WF_vars(CascadeTimeout(s) /\ by' = Actor("gateway"))

\* L3: the re-pointing and the tree resume move a blocked session whose paused ancestor entered a
\* live state; that ancestor holds a place only while running or idle, which AgeOut ends, and an
\* ancestor that ended under close_all leaves the session to the cascade.
FairL3 ==
  /\ Spec
  /\ \A s \in NonRoot : /\ SF_vars(Cascade(s) /\ by' = Actor("gateway"))
                        /\ WF_vars(Repoint(s) /\ by' = Actor("gateway"))
                        /\ SF_vars(AncestorLive(s) /\ by' = Actor("gateway"))
  /\ \A s \in Inner : WF_vars(AgeOut(s) /\ by' = Actor("gateway"))

\* L5: under a close_all root, a paused ancestor that ended leaves the session under an ended
\* ancestor, and the cascade closes it and every session between them.
FairL5 ==
  /\ Spec
  /\ \A s \in NonRoot : SF_vars(Cascade(s) /\ by' = Actor("gateway"))

\* L6: a dormant session with no paused ancestor that holds a message in its wakeOn wakes once
\* resume admission has room, and the sessions that hold the cap's places free one: a running or
\* idle one by AgeOut, a recovering one by RetriesOut into awaiting_client_action, which holds no
\* place (decision 22 of 0175); under an ended ancestor the cascade closes it instead.  A
\* suspended session that holds its pod and a message of the root's client is lifted by
\* Backlog: the first run without it gave a trace that stutters while Backlog stays enabled.  A
\* paused session that keeps its pod holds a place until SuspendOut ends it (decision 23 of 0175,
\* after counterexample R10), which also ends the suspended session of that first trace, so the
\* set drops Backlog again: with it, the run of decision 23 stopped at one hour in the liveness check.
FairL6 ==
  /\ Spec
  /\ \A s \in S : /\ SF_vars(WakeDormant(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(AgeOut(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(RetriesOut(s) /\ by' = Actor("gateway"))
                  /\ WF_vars(SuspendOut(s) /\ by' = Actor("gateway"))
  /\ \A s \in NonRoot : SF_vars(Cascade(s) /\ by' = Actor("gateway"))

\* L7: Unfreeze(d) is enabled exactly while StampedFree(d) holds.
FairL7 ==
  /\ Spec
  /\ \A s \in S : WF_vars(Unfreeze(s) /\ by' = Actor("gateway"))

(***************************************************************************)
(* Properties.  README.md states each in plain words.                     *)
(***************************************************************************)
TypeOK ==
  /\ \A s \in S :
       /\ ss[s].st \in States
       /\ ss[s].par \in S \cup {None}
       /\ ss[s].pa \in S \cup {None}
       /\ ss[s].ope \in {"close_all", "let_finish"}
       /\ ss[s].cause \in {"none", "client", "external_limit"}
       /\ ss[s].sreq \in {"none", "client", "external_limit"}
       /\ ss[s].lte \in {"none", "message", "cut"}
       /\ ss[s].nt \in {"none", "suspension", "pod_loss"}
       /\ ss[s].ev \subseteq {"wake", "nowake", "rc"}
       /\ ss[s].ret \in {"none", "dormant", "aca", "aca_unreported"}
       /\ ss[s].frz \in BOOLEAN
       /\ ss[s].ek \subseteq S
       /\ ss[s].ed \subseteq S
  /\ n \in [susp : Nat, pod : Nat, leave : Nat, kill : Nat, crash : Nat]
  /\ by \in {"rootclient", "backlog", "parent", "runtime", "gateway", "operator", "tenantadmin",
             "untracked"}

\* P1. The parent links form a forest: no session is its own ancestor.
NoCycle == \A s \in S : ~IsAnc(s, s)

\* P2. A terminal state is never left (SL-1).
TerminalStays == [][\A s \in S : Term(ss[s].st) => ss'[s].st = ss[s].st]_vars

\* P3. Every change of state is a transition of the SL-2 table.
Moves ==
  {<<"absent", "starting">>,
   <<"starting", "running">>, <<"starting", "idle">>, <<"starting", "blocked">>,
   <<"running", "idle">>, <<"running", "completed">>, <<"running", "dormant">>,
   <<"running", "suspended">>, <<"running", "blocked">>, <<"running", "resume_pending">>,
   <<"idle", "running">>, <<"idle", "dormant">>, <<"idle", "suspended">>, <<"idle", "blocked">>,
   <<"idle", "resume_pending">>,
   <<"dormant", "resume_pending">>, <<"dormant", "suspended">>, <<"dormant", "blocked">>,
   <<"suspended", "idle">>, <<"suspended", "resume_pending">>,
   <<"blocked", "idle">>, <<"blocked", "resume_pending">>, <<"blocked", "suspended">>,
   <<"resume_pending", "resuming">>, <<"resume_pending", ACA>>,
   <<"resuming", "idle">>, <<"resuming", "suspended">>, <<"resuming", "blocked">>,
   <<"resuming", ACA>>, <<ACA, "resume_pending">>}
  \cup {<<"blocked", "dormant">>, <<"blocked", ACA>>, <<ACA, "blocked">>,
       <<"resume_pending", "blocked">>, <<"suspended", "dormant">>, <<"suspended", ACA>>}
  \cup {<<f, t>> : f \in States \ ({"absent"} \cup Terminal), t \in Terminal}
LegalMoves == [][\A s \in S : ss'[s].st # ss[s].st => <<ss[s].st, ss'[s].st>> \in Moves]_vars

\* P4. A blocked session points to one of its ancestors (SL-1 "Row fields").
BlockedUnderPausedAncestor ==
  \A s \in S : ss[s].st = "blocked" => ss[s].pa \in S /\ IsAnc(ss[s].pa, s)

\* P5. No session is live or in awaiting_client_action while it has a paused ancestor (SLR-4,
\* decisions 4 and 15 of 0175), one that carries its own suspension_requested included (L62),
\* except a session under an ended ancestor, which no walk blocks and the cascade closes (L61).
LiveUnderPausedExempt ==
  \A s \in S : Blockable(ss[s]) /\ ~ClosingAnc(s) => NPA(s) = None

\* P7. Only the root's client lifts a pause: a session leaves suspended or blocked for a
\* non-terminal state only by a step of the root's client, by backlog resume acting on the
\* root's client's message, or after the pause of the session's paused ancestor was lifted, by
\* the gateway's tree resume (SL-4, SLR-5).
OnlyRootClientLifts ==
  [][\A s \in S : ss[s].st \in Paused /\ ~(ss'[s].st \in Paused) /\ ~Term(ss'[s].st)
                  => \/ by' \in {"rootclient", "backlog"}
                     \/ ss[s].st = "blocked" /\ ss[s].pa # None /\ ~MarkIn(ss, ss[s].pa)]_vars

\* P8. A suspension cuts the open turn and records the resume notice (SL-3, SLR-3, SLR-7).
SuspensionCutsTurn ==
  [][\A s \in S : ss[s].st = "running" /\ ss'[s].st \in Paused
                  => ss'[s].lte = "cut" /\ ss'[s].nt = "suspension"]_vars

\* P9. An idle session keeps its pod while a descendant runs (SLR-9).
IdleKeepsPodForRunningDescendant ==
  [][\A s \in S : ss[s].st = "idle" /\ ss'[s].st = "dormant"
                  => \A d \in Desc(s) : ss[d].st # "running"]_vars

\* P10. The concurrency caps hold over the counted states and the paused sessions that hold a
\* pod (SLR-12, decision 9 of 0175).
CapsHold == CountCounted(ss) <= Cap

\* P11. A parent never has more non-terminal children than maxParallelChildren allows (SL-10
\* "A parent's parallelism", decision 13 of 0175).
ParallelismHolds == \A p \in S : ParCount(ss, p) <= MaxPar

\* P12. The close rule: a close records completed only for a session with no open turn whose
\* last turn ended with a message (SLR-8).
CloseRule ==
  [][\A s \in S : ss'[s].st = "completed" /\ ss[s].st # "completed" /\ ~Complete(s)
                  /\ ~(\E c \in S : Handoff(c) /\ ss[c].par = s)
                  => ss[s].st # "running" /\ ss[s].lte = "message"]_vars

\* P13. onParentEnd only narrows down the tree: a child of a close_all session is close_all (SLR-32).
OnParentEndOrder ==
  \A s \in S : ss[s].par # None /\ ss[ss[s].par].ope = "close_all" => ss[s].ope = "close_all"

\* P14. The frozen interval follows the row's state: a paused session's clocks are frozen, and so
\* are those of a session that carries suspension_requested (L63); a live or terminal session's are
\* not (SLR-21, L50 over the row).  The expiry steps read frz.
FrozenRowState ==
  \A s \in S : /\ (ss[s].st \in Paused => ss[s].frz)
               /\ (NonTerm(ss[s].st) /\ ss[s].sreq # "none" => ss[s].frz)
               /\ (ss[s].st \in Live => ~ss[s].frz)
               /\ (~NonTerm(ss[s].st) => ~ss[s].frz)

\* P20. Every non-terminal session under a paused ancestor has its clocks frozen, once the
\* suspension's walk has written its row (step 5 of SL-4).  A partial suspension leaves rows
\* unstamped until the sweep reaches them, so the configurations with MaxCrash leave it out.  A
\* session under an ended ancestor, which the walk leaves unwritten (L61), is exempt.
FrozenUnderPausedAncestor ==
  \A s \in S : NonTerm(ss[s].st) /\ NPA(s) # None /\ ~ClosingAnc(s) => ss[s].frz

\* P15. A terminal session's inbox is closed and empty (SLR-10).
InboxClosed == \A s \in S : Term(ss[s].st) => ss[s].ev = {}

\* P16. A handed-off root ended completed and names a session that is a root (SLR-30).
HandoffSuccessor ==
  \A s \in S : ss[s].succ # None => ss[s].st = "completed" /\ ss[ss[s].succ].par = None

\* P17. Only a running session with no paused ancestor and no ended ancestor creates a child or
\* acts on another session (SLR-13, SLR-34): a parent's operation changes a child only while the
\* parent runs, has no paused ancestor, and is not under an ended ancestor.
ParentActsOnlyWhenRunning ==
  [][\A c \in S : (Create(c) \/ ParentSend(c) \/ ParentClose(c) \/ ParentTransfer(c)
                   \/ ParentRelease(c))
                  => LET p == IF Create(c) THEN PlanParent[c] ELSE ss[c].par
                     IN ss[p].st = "running" /\ NPA(p) = None /\ ~ClosingAnc(p)]_vars

\* P18. No session moves to running while it has a paused ancestor (SLR-3, SLR-26 as revision 25
\* states them, decision 4 of 0175).
NoTurnUnderPausedAncestor ==
  [][\A s \in S : ss'[s].st = "running" /\ ss[s].st # "running" => NPAIn(ss', s) = None]_vars

\* P19. No step lifts a paused session under an ended ancestor, at any depth: the cascade closes
\* it (decisions 7 and 16 of 0175, SLR-34).  Revision 26 stated it over the parent alone.
NoLiftUnderClosingEnd ==
  [][\A s \in S : ss[s].st \in Paused /\ ~(ss'[s].st \in Paused) /\ ~Term(ss'[s].st)
                  => ~ClosingAnc(s)]_vars

\* P21. No session moves to running while an ancestor on its path has ended with the cascade
\* that closes it at once (closes_descendants, or close_all): the window that decision 16 of 0175
\* closes, at any depth (SLR-34).
NoTurnUnderClosingEnd ==
  [][\A s \in S : ss'[s].st = "running" /\ ss[s].st # "running" => ~ClosingAnc(s)]_vars

(***************************************************************************)
(* Liveness, under FairSpec.                                               *)
(***************************************************************************)
\* L1. Every session that was a non-terminal child of a session when that session ended ends
\* (SL-9, SLR-31), read from the ghost field ek written at the parent's terminal write.
ParentEndReachesChildren ==
  \A p, c \in S : (Term(ss[p].st) /\ c \in ss[p].ek) ~> Term(ss[c].st)

\* L2. Every session that was a non-terminal descendant of a session when that session ended by a
\* force-terminate, a tree terminate, or while paused, or ended under close_all, ends (SLR-31,
\* decision 7 of 0175), read from the ghost field ed.
ForceReachesDescendants ==
  \A p, d \in S : (Term(ss[p].st) /\ d \in ss[p].ed) ~> Term(ss[d].st)

\* L3. A session blocked under an ancestor that entered a live state, or that ended live,
\* leaves blocked, unless that ancestor pauses again (SLR-6).
TreeResumeReachesBlocked ==
  \A d \in S : PaLifted(d) ~> (ss[d].st # "blocked" \/ ~PaLifted(d))

\* L4. A live session under a paused ancestor that is not exempt is eventually paused (SLR-20).
UnsweptLive(d) == Blockable(ss[d]) /\ NPA(d) # None /\ ~ClosingAnc(d)
PartialSuspensionCompletes == \A d \in S : UnsweptLive(d) ~> ~UnsweptLive(d)

\* L5. A blocked session whose paused_ancestor_id names a terminal session leaves blocked
\* (P4b of revision 24, restated as liveness under decision 7 of 0175).
BlockedUnderEndedLeaves ==
  \A d \in S : (ss[d].st = "blocked" /\ ss[d].pa # None /\ Term(ss[ss[d].pa].st))
                 ~> ss[d].st # "blocked"

\* L7. A session the walk froze without pausing it has its frozen interval ended by the tree
\* resume once it has no paused ancestor ("Frozen clocks" in SL-10).
StampedFree(d) == NonTerm(ss[d].st) /\ ss[d].st \notin Paused /\ ss[d].frz /\ NPA(d) = None
                  /\ ss[d].sreq = "none"
StampedRowThaws == \A d \in S : StampedFree(d) ~> ~StampedFree(d)

\* L6. A dormant session with no paused ancestor that holds a message in its wakeOn wakes
\* (the tree resume's wake, decision 15 of 0175).
HeldWakeWakes ==
  \A d \in S : (ss[d].st = "dormant" /\ NPA(d) = None /\ "wake" \in ss[d].ev)
                 ~> ~(ss[d].st = "dormant" /\ NPA(d) = None /\ "wake" \in ss[d].ev)

=============================================================================
