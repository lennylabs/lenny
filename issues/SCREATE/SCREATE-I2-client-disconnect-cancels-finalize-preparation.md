---
id: SCREATE-I2
status: open
kind: spec-defect
severity: medium
requirements: []
---

# A client that disconnects from `/finalize` cancels the workspace preparation and fails the session

## Specification

[§6.2](../../spec/06_warm-pod-model.md#62-pod-state-machine) (Pod State Machine), the `finalizing` row of the `maxSessionAge` table: "a dedicated `maxFinalizingTimeoutSeconds` wall-clock watchdog (default: 600s) starts when the session enters `finalizing`", and "`maxFinalizingTimeoutSeconds` is the outer bound covering both workspace materialization and setup commands".

[§7.1](../../spec/07_session-lifecycle.md#71-normal-flow) (Normal Flow), steps 11 to 13, run the preparation at finalize. The specification does not state whether that preparation depends on the client's connection, and no bound on it other than the watchdog and the setup-command timeout is stated.

## Evidence

- `pkg/gateway/core/session/sessionserver/finalize_handler.go`: after the row is written `finalizing`, `handleFinalize` calls `s.prepareAtFinalize(r.Context(), updated, plan)`, so the upload streaming, `FinalizeWorkspace`, `RunSetup`, and `AssignCredentials` run under the client's HTTP request context with no server-side deadline. Checked on 2026-12-01.
- `pkg/gateway/core/session/sessionserver/start.go`: `launchContext` bounds a slot launch with `launchBound()`, but the finalize path does not use it. `pkg/gateway/core/session/sessionserver/session_terminal.go`: `failFinalizing` detaches with `context.WithoutCancel`, so a cancelled preparation is written `failed`. Checked on 2026-12-01.
- `changes/0127-egress-and-git/decisions.md`, open decision 69, lists the §7.1 **Bind bounds.** paragraph "in its pod-side form with its deadlines" and "the defect filings" among the items of the rewrite of draft proposal 0111 that no member change states. The review log of that draft on the branch `draft/0111-warm-workspace` records that `/finalize` runs the binder on the bare request context. No issue records the defect, checked on 2026-12-01.
- Found by the 2026-12-01 check of the decision page's old-plan questions, question AB-23, whose option (a) asked for this defect to be filed under SCREATE.

## Gap

A client whose connection drops while `/finalize` prepares the workspace, for example through a proxy idle timeout during a long clone or setup command, cancels the preparation. The session is written `failed` and its uploaded workspace is lost, although the gateway had committed the session to `finalizing` and the watchdog would have bounded the work. The specification states the outer bound but not whether the client's connection also bounds the work, so the code's behaviour is not checked against any stated rule.

## Suggested resolution

State in §7.1 that the finalize preparation runs on a context detached from the client's connection and bounded by a gateway deadline, as the **Bind bounds.** paragraph that open decision 69 of 0127 places will state, and state what a client that disconnects observes and how it learns the outcome. Then run `prepareAtFinalize` under that detached, bounded context, and add a test in which the client disconnects during preparation and the session still reaches `ready`. Which step carries the fix follows from the owner's answer to open decision 69 of 0127.
