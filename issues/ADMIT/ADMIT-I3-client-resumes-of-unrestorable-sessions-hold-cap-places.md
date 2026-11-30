---
id: ADMIT-I3
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0146.S1
---

# A client that keeps resuming sessions whose restores fail holds their places under the caps without bound

## Specification

Change 0146 (session lifecycle), revision 29, "SL-10" **Caps**: "`CountsTowardConcurrencyCaps` and `countedStatePredicate` count every non-terminal state except `dormant`, and `suspended` and `blocked` without a pod reference." "SL-10" **Resume admission**: "A retry from `awaiting_client_action` runs the budget admission of 0170 "BG-6" alone, because the caps already count that state (L41)." "SL-10" **Timers**: `maxSessionAge` "pauses in `dormant`, `suspended`, `blocked`, `resume_pending`, `resuming`, and `awaiting_client_action`".

§7.3 "Retry and Resume", **Retry accounting.**: "No other entry into `resume_pending` advances it." **`awaiting_client_action` semantics:**, **Expiry:**: "This timer starts fresh on entry to `awaiting_client_action`". **Resume driver.**: "A claim that fails writes nothing to the session row. The session stays in `resume_pending`, the driver attempts again later, and step 3c bounds the wait." §11.1 "Admission and Fairness", **Concurrent-session count.**, counts a session "from its creation until it reaches a terminal state, except while it is `suspended`".

## Evidence

- Counterexample R9 of change 0175 (`changes/0175-session-lifecycle-model/change.md`, "Model results", "The run of `chain3_resume` under decision 20"): in `chain3_resume`, with a cap of 2, r and b wait for a pod in `resume_pending` and `awaiting_client_action` while the root's client resumes r each time its retries run out, so resume admission refuses the wake of the `dormant` session a for ever, and L6 (`HeldWakeWakes`) fails. TLC `v1.7.4`, 738,030 distinct states, 10 min 22 s, on the model at `74f8487fd`, 2026-11-29.
- The printed trace also needs two bounds the model leaves out (`maxAwaitingClientActionSeconds` on b and `maxResumeWindowSeconds`); the behavior in which the client resumes both sessions each round needs neither, and the sentences above allow it.
- Recorded on 2026-11-29.

## Gap

A session in `resume_pending` or `awaiting_client_action` holds a place under the concurrency caps without a pod. A resume from `awaiting_client_action` passes no check of the caps, advances no retry count, and gives the session a fresh `maxAwaitingClientActionSeconds` window, and `maxSessionAge` does not run in either state. A client that keeps resuming sessions whose restores fail, under pool exhaustion or a credential refusal that recurs on every attempt, holds their places for as long as it keeps resuming them, and each wake, return, and creation in the tenant that needs a place waits that long. 0146 "Limits", **A tree whose parent cannot recover waits.**, states a bound of `maxResumeWindowSeconds` plus `maxAwaitingClientActionSeconds` that holds only while no client resumes the session.

## Suggested resolution

Open decision O16 of change 0175 held the options: (a) a session in `awaiting_client_action` holds no place under the caps, and a resume from it passes resume admission with the caps (recommended); (b) the `maxAwaitingClientActionSeconds` clock runs across resumes until a restore commits; (c) 0146 "Limits" states the hold.

The owner chose (a) in chat on 2026-11-30 ("LS-17 and GS-26: go with your recommendation"), recorded as decision 22 of change 0175 and L69 of change 0146. Step 0146.S1 lands it and closes this issue.
