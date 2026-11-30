---
id: SUSP-I2
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0122.S1
---

# An open call to a tool the client offers is not withdrawn when a suspension stops the turn

## Specification

Change 0146 (session lifecycle), revision 25, SL-3 "Pending questions and approvals (L28, L29)": "When a suspension stops a turn, the gateway withdraws every question and every tool-use approval of the session that is still pending (SLR-27)." SL-6 counts "A call to a tool that the session's client offers, while it is open, for up to `clientToolHoldSeconds`" as activity. Change 0122 (client tools), "CT-5 Open calls", keeps a call open until the client answers it or the gateway withdraws it, with the reasons `hold_expired`, `cancelled`, `interrupted`, `pod_lost`, and `closed` (0138 R22). Decision 14 of change 0175 holds a client-tool result addressed to a session under a paused ancestor.

## Evidence

- Neither 0146 nor 0122 names a suspension among the events that withdraw an open client-tool call, while SL-3 withdraws questions and approvals at the same point because the turn that raised them is cut.
- The first adversarial review of the redesign of 2026-11-28 (finding M7) raised it; it predates the redesign. Recorded by step 0175.S2 on 2026-11-28.

## Gap

A suspension cuts the turn that made the call, but the call stays open: the client sees a `tool_call` it may still answer, `clientToolHoldSeconds` may run out during the pause, and a result reaches a runtime whose turn no longer exists, either at the resume or as `toolResults` on the next message. The close rule's "an open call also means an open turn" no longer holds for a paused session.

## Suggested resolution

Withdraw every open client-tool call of a session when a suspension stops its turn, with a `tool_call_withdrawn` reason `suspended`, and name each withdrawn call in the resume notice, as SL-3 does for questions and approvals; a later result becomes a late result under CT-5. The alternative is to keep the call open with its hold clock stopped during the pause and deliver the held result at the resume. The owner decides; 0146 and 0122 both change. Open decision SL-Q17 of change 0146 holds the question with its options and its recommendation, (a), and states what each option changes in 0122 CT-5 and 0138 R22.

Settled on 2026-11-28 by the owner's answer "LS-12: ok go ahead" in chat to SL-Q17 of change 0146, option (a), recorded as L67 in 0146 revision 28: a suspension that stops a session's turn withdraws every open client-tool call of the session with the `tool_call_withdrawn` reason `suspended`, the resume notice names each, and a later result is a late result under CT-5 of change 0122 (CTR-11, revision 17). Decision 14 of change 0175 no longer holds a client-tool result, and 0138 R22 has no outcome `held`. Step 0122.S1 builds the withdrawal with the open calls, and the suspension of 0146.S1, on which it depends, calls it.
