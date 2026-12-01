# Steps: 0166 Delegation as session primitives

## Validation owed

- The review of SL-12 of 0146 against a parent and a child that recover at the same time ran on 2026-11-23 and was not clean. Decision 15 adopts its fixes as the recovery rules that SL-12 takes on ("DP-7").
- A count of the §8 settings that the reference runtimes of §26 use today, which confirms that the settings "DP-6" moves to the extension have no user in the core. 0166.S3 waits on it.
- A check, for each reference harness of §26, that it shows its model a child's question with the tools to answer or forward it. 0166.S3 waits on it.
- A check, for each reference harness of §26, that it refreshes its MCP tool list when the bridge's `client` server changes its tools mid-session. 0122's step that builds the blocking interface waits on it, and 0166.S3's parent tools with it.
- The open decisions that applying "DP-7" raised in other changes on 2026-11-23 are all settled: O22, O23 (i), and O23 (ii) of 0122, O18 and O19 of 0126, O26 of 0135, D13 and D14 of 0139, and decisions 43 and 44 of 0149. O33 of this change, who may set `maxDepth: 0`, is settled as decisions 50 and 51.

## Steps

The owner settled every decision of `decisions.md` on 2026-11-22, 2026-11-23, and 2026-11-24, decisions 1 to 59. Under decision 35 the rules that "DP-7" lists belong to other changes, and they become steps of those changes when the owner turns to them. Each step below depends on those steps where it needs them. 0126 is not cancelled: 0126.S1 is cut back to deciding whether a session holds a grant (decision 39), and 0166.S1 depends on it. 0166.S2 also depends on 0170.S1 of [`0170-budgets`](../0170-budgets/change.md), which adds budget objects.

### 0166.S1 Session grant and parent link
- status: Planned
- aliases: [DP-1, DP-2]
- lanes: [specification, code, documentation]
- depends-on: [0126.S1, 0141.S1, 0146.S1, 0149.S3, 0149.S10, 0142.S2 (part), 0142.S6 (part), 0139.S2 (part), 0138.S1 (part)]
- closes: [F-8.2.32]

The session grant with its security and resource caveats and the content caveat that every session carries (decision 45), the root grant inputs and the resolution of every caveat with a runtime's defaults and ceilings (decision 40), the audit events of DPR-11, the platform operations of decision 3 with idempotency keys, tags, `lineage`, and `session.self`, and `parentSessionId` with the lineage, principal, environment, root `labels` (decision 44), bindings, egress, placement, and `onParentEnd` as a caveat that follow from it, including the tree terminate, whose ordering and effect SL-9 of 0146 states since decision 1 of 0175 and this step still builds, and leaving the parent: `session.transfer` and `session.release` with the `leave`, `leaveMaxDepth`, and `maxLeaves` caveats and the rules of a leave (decisions 32, 33, 46, and 54). It depends on 0126.S1 for whether a session holds a grant, on 0141.S1 for the post-chain point where the checks run, on 0146.S1 for the states a session with a parent shares, on 0149.S3 for the session's stored environment, on 0149.S10 for a client's `maxDepth: 0`, on the part of 0142.S2 that adds the security record's delegation fields, on the part of 0142.S6 that adds SO-5a's rules, on the part of 0139.S2 that adds the platform tool server and its listing attribute, and on the part of 0138.S1 that adds the REST surface this step's leave routes extend. The end of a root that releases a child with `handoff: true` lands in 0146.S4 "Hand-off and leaving a parent", which depends on this step. Under decisions 4, 6, 8, 10, and 11 of [`0175-session-lifecycle-model`](../0175-session-lifecycle-model/decisions.md#decisions), its operations refuse a caller that is paused or under a paused ancestor, and the tree terminate route ends its root `cancelled` with `TREE_TERMINATED` and answers `200` with the count on an ended root. This step also lands the refusals of a leave of SLR-33 of 0146 (L51, L54, and L55) in `session.transfer`, `session.release`, and the root's client's routes `POST /v1/sessions/{id}/transfer` and `POST /v1/sessions/{id}/release` of R21 of [`0138-rest-only-client-api`](../0138-rest-only-client-api/change.md), which this step builds: `409 SESSION_PAUSED` for a session that is itself paused, and retryably with `details.blockedSessions` for one whose subtree holds a `blocked` session paused from outside it (decision 18 of 0175), `409 ANCESTOR_PAUSED` for a session that has a nearest paused ancestor, ahead of `429 LEAVE_LIMIT_REACHED`, `409 INVALID_STATE_TRANSITION` for a session whose parent link names a terminal session, and `409 INVALID_STATE_TRANSITION` for a session under an ended ancestor, ahead of the pause refusals (decision 16 of 0175, SLR-34 of 0146); its operations refuse a caller under an ended ancestor with the same code. It writes their specification statement in the section that holds the operations and in the precondition rows of the routes, and their `unit`, `integration`, and `security` tests, so `main` never carries a leave without its checks. The states these checks read land in 0146.S1, on which this step depends. 0146.S4 lands the lifecycle text of "Sessions that left their parent" in SL-4 and SL-9, the reach of a tree suspension, a cascade, a force-terminate, and a tree terminate over a session that left, and the hand-off. The refusal under an ended ancestor counts an ancestor that carries `closes_descendants` or ended under `close_all` (decision 19 of 0175). Under decision 17 of 0175 (L64 of 0146) this step's code is written after the configuration `chain4_leave_partial` of the model of 0175 has run on the owner's workstation with no violation, or after the owner settles each counterexample it finds.

Under the carry-over of the remediation plan (owner's approval of 2026-11-30), the step also closes F-8.2.32, because every child's grant resolves `perChildMaxAge` ("Findings carried from the remediation plan" under DP-6).

### 0166.S2 Budget caps
- status: Planned
- aliases: [DP-3]
- lanes: [specification, code, documentation]
- depends-on: [0166.S1, 0170.S1]
- closes: [F-8.3.9, ERASE-I29, F-8.10.29, F-8.3.8, F-8.3.10, F-8.3.11, F-8.6.28, F-11.2.35, F-11.2.36, F-11.3.47, F-11.4.18 (part)]

The count of a tree at its root's session budget and a cap on every key of every child, which sets nothing aside (decision 57, 0170 decision 70), with `session.set_limits` and its raise of a child's age (decision 13), the default cap from `defaultDelegationFraction`, what `session.transfer` and `session.release` do to a tree's counters, the root client's `PATCH` of a descendant's caps (0170 decisions 52 and 70), `gateway.delegation.sessionBudget` with its levels, its strictest value in effect, the limits it requires, and `SESSION_BUDGET_REQUIRED` (decisions 52 and 53), lease extension for the resource caveats, and the parallelism count, which counts every non-terminal child, with the refusal that names the count and the counter of `budget_reserve.lua` that is decremented only at a child's terminal transition and its leave (decision 13 of 0175), with the §16.1 row of `lenny_delegation_parallel_children_high_watermark` and the rebuild of the counters after a Redis recovery (§11.2 **Crash Recovery for Delegation Budget Counters:** and §12.4 **Delegation budget counter reconciliation on Redis recovery:**) from the tree's non-terminal session rows rather than its live pods. The raise of a child's age, the age that stops under a pause (decision 5 of 0175), and the parallelism count are rules that "A child's age" and "A parent's parallelism" in SL-10 of 0146 state since decision 1 of 0175, and this step still builds them. It removes the tree budget of §8.3 and `maxTokenBudget`, and with them the TTL of the tree's keys: `delegation.budgetKeyTTLSeconds`, `BUDGET_KEYS_EXPIRED`, `GWSEAM-RearmBudget`, and `GWSEAM-HandleBudgetKeysExpired` (0170 decision 43, 0146 L36), which no other step removes. It closes F-8.3.9: a child's charges count at the root as they settle, so nothing returns when a child ends and no wait for its reservations remains. 0166.S1 lands `session.transfer` and `session.release` with no budget to move, and this step adds what each does to a tree's counters. Under decision 60, it removes the tree budget's token key, `{root_session_id}:dlg:tokens`, from step 16 of `DeleteByUser` in §12.8, from the §12.4 key table, and from the tree-wide keys of §8.3, with the §8.3 paragraph that reads the key as the tree's sentinel and the §16.1 and §16.5 rows of `lenny_delegation_budget_keys_expired_total` and `DelegationBudgetKeysExpired`, and closes ERASE-I29.

Under the carry-over and the record corrections of the remediation plan (owner's approval of 2026-11-30), the step also closes F-8.10.29, F-8.3.8, F-8.3.10, F-8.3.11, F-11.2.35, F-11.2.36, F-11.3.47, and the budget half of F-11.4.18 as obsolete with the tree budget, and F-8.6.28 with the subtree scope of an extension denial ("Findings carried from the remediation plan" under DP-6).

### 0166.S3 Reference extension and parent controls
- status: Planned
- aliases: [DP-4, DP-5, DP-8]
- lanes: [specification, code, documentation]
- depends-on: [0166.S1, 0166.S2, 0135.S5 (part), 0146.S2 (part), 0122.S1 (part), 0139.S2, 0153.S5 (part)]

`wakeOn` (decisions 17 and 25), `events.peek` (decision 10), `questions: forward`, `session.messages` as the parent's binding of the client's read, `session.interrupt`, `tools.result` with the parent's switches and the fenced default (decisions 23 and 31), the tolerant reading of DPR-12 with `capabilities.childEvents`, and the session tool set in the runtime SDKs and the reference MCP bridge over the operations of 0166.S1: the `sessions` library with its relay (decision 30) and `ToolSet`, the reference tools, `--session-tools`, and `--session-defaults`. The part that waits on 0135.S5 is the child events and the rendering rule, the part that waits on 0146.S2 is SL-12's resends, the part that waits on 0122.S1 is the client-tool interface parent tools use, and the part that waits on 0153.S5 is the mid-session overlay that `materialize` uses.

### 0166.S4 Removal of built-in delegation
- status: Planned
- aliases: [DP-6, DP-7]
- lanes: [specification, code, documentation]
- depends-on: [0166.S3]
- closes: [F-8.5.26, F-8.2.33, F-7.2.45]

The removal of the gateway-hosted delegation tools, the virtual child interface, and the settings "DP-6" drops, with successor pointers in §8 and the removals in the chart, the error catalog, and the observability catalogs.

Under the record corrections of the remediation plan (owner's approval of 2026-11-30), the step also closes F-8.5.26, F-8.2.33, and F-7.2.45 as obsolete with `lenny/delegate_task` and its materializer ("Findings carried from the remediation plan" under DP-6).
