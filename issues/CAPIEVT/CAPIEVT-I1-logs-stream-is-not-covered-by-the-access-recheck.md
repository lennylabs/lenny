---
id: CAPIEVT-I1
status: planned
kind: spec-defect
severity: low
requirements: []
change: 0138.S1
---

# The logs stream is left out of the open-stream access recheck

## Specification

[§15.1](../../spec/15_external-api-surface.md#151-rest-api) (REST API): `GET /v1/sessions/{id}/logs`, "Get session logs (paginated, streamable via SSE)".

[`0138-rest-only-client-api`, "RO-4 Authorization of adapter requests"](../../changes/0138-rest-only-client-api/change.md), **Streams [design].**: "An open event stream also re-evaluates its reader's access to the session every 60 seconds and closes with `stream_closed` when the reader may no longer read it (D8, F-10.2.37); the interval is a gateway setting, `gateway.streamAccessRecheckSeconds`, 60 by default". The same paragraph closes an event stream at its bearer's `exp` and at the revocation of its `jti`. D8 of that change records the owner's answer of 2026-11-01: "An attached stream re-evaluates access periodically, for example every 60 seconds, and closes on failure."

## Evidence

- `changes/0138-rest-only-client-api/change.md`: **Streams [design].**, the row for the event stream route under "Specification changes", the `integration` row of "Tests" for F-10.2.37, and the streaming page of "Documentation" name the event stream alone. Neither the recheck nor the close at `exp` and revocation names the logs stream. Checked on 2026-12-01.
- `pkg/gateway/streamproxy/logs.go`: `handleLogs` checks the session once through `LookupSession`, and `streamLogsSSE` then relays the session's events until the client disconnects, with no later access check. The logs stream carries the same session events as the event stream. Checked on 2026-12-01.
- `changes/0138-rest-only-client-api/steps.md`: 0138.S1 closes F-10.2.37 for the event stream. No change or issue names the logs stream, checked on 2026-12-01.
- Found by the 2026-12-01 check of the decision page's old-plan questions, question AB-11, which stated that "0138's close rule does not cover the logs stream at all, so under either answer the rule is extended to it".

## Gap

A reader whose access to a session is removed stops receiving its events on the event stream within `gateway.streamAccessRecheckSeconds`, and keeps receiving the same events on an open logs stream until it disconnects. The owner's answer in D8 covers an attached stream, and the design applies it to one of the two streams of a session.

## Suggested resolution

0138.S1 applies the close rule of **Streams [design].** to the SSE form of `GET /v1/sessions/{id}/logs`: the recheck every `gateway.streamAccessRecheckSeconds`, and the close at the bearer's `exp` and at the revocation of its `jti`, each with the final `stream_closed` frame. The step adds the logs stream to the `integration` test of F-10.2.37 and to the streaming page of the client guide.
