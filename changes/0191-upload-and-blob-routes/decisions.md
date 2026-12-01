# Decisions: 0191 Upload and blob routes

## Open decisions

Raised on 2026-11-30 when the change was created. Each entry states the question, the options, and a recommendation. The design text of `change.md` follows the recommendations and names the edits each other option would make.

- **O1. What a caller that may not read a blob receives.** §15.1 answers `403` when the caller lacks access to the owning session, and §10.2 **Session ownership.** answers a caller that may not read a session exactly as a missing session (F-15.1.64).
  - (a) `404 RESOURCE_NOT_FOUND` for a reference of another tenant, of a session the caller may not read, or of an object type the route does not serve, with the body of a missing blob, and the §15.1 row restated to match. *Recommended*: the blob belongs to a session, and the session's other subresources already answer `404` under **Session ownership.**, so the route reveals no blob, session, or tenant the caller may not see.
  - (b) `403 FORBIDDEN` for a reference of another tenant or of a session the caller may not read, as §15.1 states today, and `404` for a missing blob. A caller learns that the reference names an existing session it may not read.

- **O2. How this change relates to open decision O16 of 0135.** "MD-18" and "MD-21" of [0135](../0135-message-delivery/change.md) serve output files through the same route, and O16 of [0135's decisions](../0135-message-delivery/decisions.md) asks how such a download is authorized, recommending read access to the owning session and `404` (option (a)).
  - (a) This change states the route's rule for every reference in step 0191.S1. O16 (a) is read as that rule, and 0135.S4 adds the object type of an output file to the served set of O3 and lands after 0191.S1. *Recommended*: one rule for one route, written once; 0135.S4 then has no authorization of its own to build.
  - (b) This change authorizes upload references only, and 0135.S4 authorizes output-file references under O16. The route then carries two checks that the two changes keep in agreement.

- **O3. Which object types the route serves.** The route serves every object type today, and the gateway hands only `upload` references to clients. The other types hold checkpoints, workspaces, transcripts, eviction context, exports, and session logs, which the gateway writes and reads itself.
  - (a) The route serves the object types that the specification hands to a client as a reference, today `upload`; a change that hands out another type, such as 0135 for output files, adds it to the §15.1 row. Any other type answers as a missing blob. *Recommended*: a client has no specified use for the platform's internal objects, and an allow-list keeps a new internal type from becoming readable by default.
  - (b) The route serves every object type under the session check of UB-1. The owner of a session can then read its checkpoints and eviction context by building a reference.

- **O4. Where the per-session byte cap is counted (F-11.1.12, T-11.1.7).**
  - (a) In each replica's memory, as today, with §11.1 stating that the cap applies per replica and a sweep that drops a session's entry once it can no longer upload. The cap then bounds each replica, and a client reaches the cap times the replica count.
  - (b) On the session row: a column `upload_bytes` **[design]** that a conditional update raises when an upload is accepted, refusing the upload when the result would pass the cap; the concurrency caps stay per replica. *Recommended*: the cap holds across replicas with one write per accepted upload on a row the upload path already reads, the in-memory entry of F-11.1.12 leaves, and the column is deleted with the session.
  - (c) In Redis, with a counter per session and an expiry. It adds a store and a failure mode for a cap that Postgres can hold.

- **O5. What finalize does to an upload that another replica serves (F-7.4.22).**
  - (a) Nothing beyond its own replica: §7.4 states that the post-commit recheck refuses every upload whose session has left `created` when its bytes are stored, and the recheck fails closed. *Recommended*: the result is correct on every replica today, and the cost is the bytes of one stream, at most the 64 MiB body ceiling; no mechanism is added.
  - (b) A cross-replica abort: finalize publishes the session on a Redis channel, and each replica closes that session's streams. It ends a peer's stream sooner and adds a channel, its subscription on every replica, and its failure handling.
  - (c) The serving replica re-reads the session row during the stream, such as after every 8 MiB **[design]**, and aborts when the session has left `created`. It bounds the wasted bytes with one read per interval and no new channel.

- **O6. Whether this group is a change of its own or the UPLOAD area's step in M3.** The reassessment of the remediation plan offered either.
  - (a) A change of its own, whose steps the M3 sequencing step places in the milestone of the UPLOAD area. *Recommended*: O1, O4, and O5 are design questions that the area's specification step, which writes the pages at the target state under the program's decision 1, needs settled before it writes them, and one topic in one change is the rule of `.claude/rules/working-practices.md`.
  - (b) No change: the findings are filed as UPLOAD issues, the questions go to the UPLOAD area change when M3 creates it, and this folder is cancelled.

## Decisions

1. **The change is created.** The owner approved the new single-topic changes of the plan's retirement, of which this is item D7, in the words "D1-D9: ok if you think these don't belong in other existing changes" (owner's answer of 2026-11-30). The placement check found no unfinished change whose topic covers the blob route or the upload state kept per replica: [0153](../0153-workspace-materialization/change.md) does not touch `GET /v1/blobs` or the upload limits, and [0135](../0135-message-delivery/change.md) covers only the output files it adds (O2). UPLOAD-I20 was left out, because step 0138.S6 removes the tools it concerns.
