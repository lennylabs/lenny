---
id: CHREPLICA-I3
status: open
kind: spec-defect
severity: medium
requirements: []
---

# The off-holder matrix has no row for platform operations that address another session

## Specification

[§29.3](../../spec/29_communication-scenarios.md#293-interactive-message-send) (Interactive message send), the off-holder matrix: "A session-scoped route that no row names and that the store-only row does not cover is a condition this matrix does not state." **Forwarding.** rule 3 states how a forwarded platform tool call is authenticated: "A platform tool call reaches the serving replica over `LNK-GWCONTROL` with no client credential ([§28.5.3](../../spec/28_communication-channels.md#2853-intra-pod)), so its forward carries the calling session's identifier". The matrix's rows name client REST routes and the client MCP tool surface, and none names a platform tool call that a runtime makes against another session.

[`0188-coordination-generation-and-fences`, "GC-5 Gateway-side guards"](../../changes/0188-coordination-generation-and-fences/change.md), **Releases away from the holder.**, under decision 8: "a terminal write that reaches a replica other than the holder is forwarded to the holder over `CH-HOLDERFORWARD` in every state with a bound pod".

## Evidence

- `changes/0166-delegation-primitives/change.md`, "DP-1 Session grant", defines the platform operations a parent calls on a child, among them `session.send`, `session.interrupt`, `session.close`, `questions.answer`, and `session.set_limits`, each naming the target by `sessionId`. Neither 0166 nor [`0139-runtime-protocol`](../../changes/0139-runtime-protocol/change.md), which moves platform tool calls onto frames in 0139.S2, states whether the replica that serves such a call forwards it to the target's coordinating replica. `0138-rest-only-client-api` removes the client MCP rows of §29.3 (the "Scenarios" row under its "Specification" heading, and its row for §29.1, §29.3, and §29.4 among the specification sections it affects). Checked on 2026-12-01.
- GC-5 of 0188 covers the terminal write, so `session.close` and the cancel of a child forward to the holder in the target state. No change states a row for the operations that write no terminal state. Checked on 2026-12-01.
- `pkg/gateway/platformtools/mcptools/mcptools_register.go`: `lenny/send_message` and `lenny/cancel_session` forward to the holder through `forwardToolCall`, while `lenny/cancel_child` runs `cancelSubtree` on whichever replica receives the call. Checked on 2026-12-01.
- Found by the 2026-12-01 check of the decision page's old-plan questions, question AB-3, which asked which change adds a §29.3 row classifying each such operation as forwarded or served locally, with options 0139.S2, 0138.S6, or neither. The owner has not answered it.

## Gap

In the target state, a parent's call that addresses a child coordinated by another replica, such as `session.send`, `session.interrupt`, `questions.answer`, or `session.set_limits`, reaches the replica that holds the parent's `LNK-GWCONTROL` connection. The specification does not state whether that replica forwards the call to the child's coordinating replica or serves it from the stores, so a call that needs the child's pod control stream `CH-ATTACH` has no stated behaviour off the holder.

## Suggested resolution

Add a §29.3 row, or a row per operation, that classifies each platform operation addressing another session as forwarded to the target's coordinating replica or served from the stores, with the outcome when the forward is not delivered, and test each forwarded operation against a target coordinated by another replica. AB-3 recommended 0139.S2; 0166.S1, which lands the operations of DP-1 and writes their specification statement, is the other candidate. The step is the owner's choice.
