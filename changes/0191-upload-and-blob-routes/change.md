# Upload and blob routes

Status: `Draft`, revision 1, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

The upload routes and the blob read route were written for one gateway replica. Since changes [0177](../0177-shared-upload-token-keys/change.md) and [0182](../0182-client-chosen-upload-secret/change.md) moved the upload token's state onto the session row, every replica admits a session's uploads, while the upload handler still keeps the upload window's state in the memory of the replica that serves each request. The blob read route checks the tenant only, and the blob reference it reads has two written forms that disagree.

- **The blob route checks only the tenant (F-15.1.64, medium).** `GET /v1/blobs/{ref...}` registers with `seam.AccessTenant` in `Handler.RegisterRoutes` (`pkg/gateway/uploadhandler/handler.go`), and `handleBlob` (`pkg/gateway/uploadhandler/upload.go`) reads the blob through `blobstore.NewTenantScoped`, which refuses only a reference that names another tenant. The handler reads no session row and does not compare the caller with the owner of the session the reference names, so a caller of the same tenant reads another user's uploaded blobs by reference. [§15.1](../../spec/15_external-api-surface.md#151-rest-api) (the `GET /v1/blobs/{ref}` row) requires read access to the tenant and session in the reference and answers `403` when the caller lacks it, while [§10.2](../../spec/10_gateway-internals.md#102-authentication) **Session ownership.** answers a caller that may not read a session as if the session did not exist.
- **The blob reference has two forms (F-4.5.23, low).** [§28.5.3](../../spec/28_communication-channels.md#2853-intra-pod) **`LennyBlobURI` scheme.** states `lenny-blob://{tenant_id}/{session_id}/{part_id}`. The code emits `lenny-blob://{tenant_id}/{object_type}/{session_id}/{part_id}`, the form whose object-type segment §12.5 and §4.5 require of object keys, and `blobstore.ParseURI` (`pkg/blobstore/blobstore.go`) also accepts the three-segment form as a legacy input and stamps it `upload`.
- **Finalize severs uploads only on its own replica (F-7.4.22, low).** `handleFinalize` (`pkg/gateway/core/session/sessionserver/finalize_handler.go`) calls `GWSEAM-CloseUploads`, which `Handler.CloseUploads` serves by closing the abort signals of `uploadAbortRegistry` (`pkg/gateway/uploadhandler/upload_abort.go`) on the replica that ran finalize. An upload that another replica serves keeps streaming until the post-commit recheck in `finalizeUpload` (`upload.go`) reads the session row, finds it past `created`, deletes the staged blob, and answers `410 UPLOAD_CHANNEL_CLOSED`. When that read fails, the recheck admits the upload.
- **The upload limits are kept per replica (F-11.1.12 and T-11.1.7, low and medium).** `uploadLimiter` (`pkg/gateway/uploadhandler/upload_limits.go`) holds the per-session concurrency count, the global concurrency count, and the per-session byte total in process memory. `CloseUploads` drops the byte total on the replica that ran finalize only, so every other replica keeps its entry until it restarts (F-11.1.12). Each replica applies `gateway.uploadLimits.maxBytesPerSession` to the bytes it served, so a client that spreads a session's uploads over several replicas uploads up to that cap on each of them. The chart comments call `maxConcurrentGlobal` a per-replica cap, and [§11.1](../../spec/11_policy-and-controls.md#111-admission-and-fairness) states neither scope (T-11.1.7).

The owner approved this change on 2026-11-30, with the other new single-topic changes of the plan's retirement, in the words "D1-D9: ok if you think these don't belong in other existing changes" (decision 1).

## Scope

The change covers the upload routes (`POST /v1/sessions/{id}/upload` and `upload-archive`) and the blob read route (`GET /v1/blobs/{ref}`) on a gateway of several replicas: who may read a blob, the reference form the route accepts, what finalize does to an upload that another replica serves, and where the per-session upload limits are counted. It carries F-15.1.64, F-4.5.23, F-7.4.22, F-11.1.12, and T-11.1.7.

It leaves out:

- [UPLOAD-I20](../../issues/UPLOAD/UPLOAD-I20-edge-mcp-tools-keep-the-upload-token-on-one-replica.md), the edge MCP client tools that keep the upload token in one replica's memory. Step [0138.S6](../0138-rest-only-client-api/steps.md#steps) removes the client MCP tools ("RO-11" of [0138](../0138-rest-only-client-api/change.md)), so the issue closes there as obsolete, which the issue's own suggested resolution states.
- The download of output files, which "MD-18" and "MD-21" of [0135](../0135-message-delivery/change.md) serve through the same route. 0135's open decision O16 asks how such a download is authorized; this change states the route's rule for every reference, and open decision O2 asks how the two records relate.
- The mid-session upload route `upload-to-session`, which the gateway forwards to the holder replica and which [0153.S5](../0153-workspace-materialization/steps.md#steps) reshapes.
- The `ref` of a shared asset in §5 (`lenny-blob://tenant_acme/shared/models.tar.gz`), which [0147](../0147-tenant-derived-runtimes/change.md) owns with `sharedAssets`.
- The object-store backends and their delete paths, which another new change of the same retirement covers.

## Terms

| Term | Meaning |
| :-- | :-- |
| Blob reference | A `lenny-blob://` URI that names one stored object of a tenant. The upload routes return one as `uploadRef`, and `GET /v1/blobs/{ref}` reads it. |
| Object type | The segment of a blob reference and of an object key that names what the object holds, such as `upload` or `checkpoints` (`blobstore.ObjectType`). |
| Upload window | The time during which a session admits uploads through the upload routes: from creation until `FinalizeWorkspace` moves the session out of `created`. |
| Post-commit recheck | The read of the session row that `finalizeUpload` makes after the upload's bytes are stored, which refuses the upload when the session has left `created`. |
| Upload byte total | **[design]** The sum of the bytes of a session's accepted uploads, kept in the column `upload_bytes` of the session row under open decision O4, option (b). |

## Resource owners

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| Staged upload blob | `commitUploadBlob`, on the replica that serves the upload | `softDeleteStagedBlob` on every refusal after the store write (quota, hash, post-commit recheck, byte cap); otherwise kept for finalize, which consumes it, or the blob's TTL |
| Storage quota reservation | `reserveStorageQuota` before the store write | `AdjustStorage` on every refusal; reconciled to the bytes written on acceptance |
| Upload concurrency slot (per session and global) | `uploadLimiter.acquireSlot` on the serving replica | The release closure that `acquireSlot` returns, on every return path of `handleUpload` |
| Abort registration | `uploadAbortRegistry.register` on the serving replica | The release closure, on every return path; `closeSession` closes the signal on the replica that ran finalize |
| Upload byte total | Under O4 (b), the conditional update of UB-4 when an upload is accepted | The session row's deletion; under O4 (a), the in-memory entry, released by the sweep of UB-4 |

The gateway's upload handler owns each resource. The session core owns the session row.

## High-level design

The blob route authorizes a reference as the session's other subresources are authorized: it reads the session that the reference names through `GWSEAM-AuthorizeSession` and answers a caller that may not read it as if the blob did not exist. It serves only the object types that the specification hands to a client as a reference. The reference has one form, with the object-type segment, and the parser refuses the older form.

An upload on a replica that did not run finalize is refused by the post-commit recheck, which the specification states as the guard for that case and which refuses the upload when it cannot read the session row. The per-session byte cap is counted on the session row under the recommended answer to O4, so it holds whichever replicas serve the uploads, and the concurrency caps stay per replica, as the specification then states.

## Requirements

None by identifier. The pages that will hold these requirements, UPLOAD, GWUPLOAD, AUTHZ, QUOTA, CAPIFILE, and CHINTRA, are placeholders, so the step edits the numbered sections (§7.4, §10.2, §11.1, §15.1, and §28.5.3).

## Current state

On `main` at `e13b6d6d3`:

- `Handler.RegisterRoutes` registers `GET /v1/blobs/{ref...}` with `Access: seam.AccessTenant` and the three upload routes with `seam.AccessSessionManage`. Its doc comment states that the blob read "takes only the tenant check, since handleBlob compares the blob URI's tenant with the caller's".
- `handleBlob` parses the reference with `blobstore.ParseURI`, reads it through `blobstore.NewTenantScoped(callerTenant, h.blobs).Get`, answers `403 FORBIDDEN` for `ErrCrossTenant` and `404 RESOURCE_NOT_FOUND` for `ErrNotFound`, and serves any object type. The upload handler holds `seam.Sessions` (`Options.Sessions`), whose `AuthorizeSession` (`pkg/gateway/seam/core.go`) resolves read and manage access and reports a session the caller may not see as not found.
- The upload path mints `blobstore.URI{ObjectType: blobstore.ObjectTypeUpload, ...}` and returns its four-segment string as `uploadRef`. `ParseURI` accepts the four-segment form and the three-segment form. The only object type that the gateway hands to a client as a reference today is `upload`; the checkpoint, workspace, transcript, eviction, export, and session-log types are written and read by the gateway itself.
- `handleUpload` registers an abort signal with `h.aborts.register(row.ID)`, streams through `newAbortableReader`, and runs `finalizeUpload`, whose recheck calls `LookupSession` and proceeds when that call returns an error.
- `uploadLimiter.commitBytes` adds the upload's bytes to the in-memory `sessionBytes[sid]` under `maxBytesPerSession`; `closeSession` deletes the entry; `CloseUploads` is its only caller. The settings are `gateway.uploadLimits.maxConcurrentPerSession`, `maxConcurrentGlobal`, and `maxBytesPerSession` (flags `--upload-max-concurrent-per-session`, `--upload-max-concurrent-global`, and `--upload-max-bytes-per-session`), each 0 (unlimited) by default.
- No model under `tests/formal/` describes this route or these limits. The `uploadtokens` model describes when a session accepts an upload token and when finalize consumes it; this change does not change those rules, so "Formal models first" in `.claude/rules/working-practices.md` does not bind.

## Detailed design

### UB-1 Blob read authorization

`GET /v1/blobs/{ref}` keeps its route registration with a resolved tenant, because its path names no session. `handleBlob` then:

1. Parses the reference (UB-2) and refuses a malformed one with `400 VALIDATION_ERROR`, as today.
2. Answers `404 RESOURCE_NOT_FOUND` when the reference names another tenant, an object type outside the served set of open decision O3, or a session the caller may not read. The session check calls `GWSEAM-AuthorizeSession` with the reference's tenant and session and the read action, so the rules of §10.2 **Session ownership.** apply: the owner reads, and a principal whose role grants "Read other users' sessions (same tenant)" reads. A request with no principal subject receives `401 UNAUTHORIZED` from the same operation.
3. Reads the blob and answers `404 RESOURCE_NOT_FOUND` when it has expired or was never written.

Under open decision O1, option (a), every refusal in step 2 has the body of a missing blob, so the route reveals neither the existence of another tenant's or user's blob nor its session. The route registration comment and `GWSEAM`'s route table entry state that the handler applies the session read check itself.

### UB-2 One blob reference form

§28.5.3 **`LennyBlobURI` scheme.** states `lenny-blob://{tenant_id}/{object_type}/{session_id}/{part_id}?ttl={seconds}&enc=aes256gcm`, with a component row for `object_type` that names the §12.5 object types. The immutability statement keys the write-once rule on the four components. `blobstore.ParseURI` refuses the three-segment form with an error that names the expected form, and the code paths that still build a three-segment URI, if any, build the four-segment form. Lenny has no deployment outside the project, so the parser keeps no legacy input (`.claude/rules/design-principles.md`, "No compatibility machinery"). The §8 example `artifactRefs` value takes the four-segment form.

### UB-3 Finalize and uploads on other replicas

§7.4 **Upload authorization:** gains the rule for an upload in progress when finalize runs: finalize closes the upload streams that its own replica serves, and every upload, on any replica, is refused by the post-commit recheck when the session has left `created` by the time its bytes are stored. The refused upload's staged blob is deleted and its storage reservation released, and the client receives `410 UPLOAD_CHANNEL_CLOSED`. Under open decision O5, option (a), no signal crosses replicas, and the cost of an upload on another replica is the bytes it streams, at most the 64 MiB body ceiling (`UploadMaxBodyBytes`).

**[design]** The recheck fails closed: when its read of the session row fails, the upload is refused with `503 SERVICE_UNAVAILABLE`, the §15.1 code for a dependency that does not answer, and the staged blob and the reservation are released as on the other refusals.

### UB-4 Upload limits across replicas

Under open decision O4, option (b):

- The per-session byte cap is counted on the session row. A migration adds `upload_bytes BIGINT NOT NULL DEFAULT 0` **[design]** to `sessions`. In place of `commitBytes`, an accepted upload runs `UPDATE sessions SET upload_bytes = upload_bytes + $n WHERE tenant_id = $t AND id = $s AND upload_bytes + $n <= $cap RETURNING upload_bytes` in the session's tenant context; no row returned refuses the upload with `429 QUOTA_EXCEEDED`, deletes its staged blob, and releases its reservation. With `maxBytesPerSession` at 0 the update runs without the cap condition, or is skipped, which the step chooses by whether a reader needs the total. The early `Content-Length` check reads the column. The in-memory `sessionBytes` map and `uploadLimiter.closeSession` are removed, which ends F-11.1.12.
- The per-session and global concurrency caps stay in each replica's memory, because a shared counter needs a release on a replica's crash. §11.1 states that both caps apply per replica, so a session's concurrent uploads across a deployment are bounded by the cap times the number of replicas, and that the per-session byte cap and the tenant storage quota of §11.2 bound what is stored.

Under option (a), every cap stays per replica, §11.1 states so, and each replica drops a session's byte entry on a sweep that runs every 60 seconds **[design]** and removes the entries not written within `maxCreatedStateTimeoutSeconds`, the longest a session stays in `created`.

## Worked example

Alice creates a session and uploads two files through a load balancer that spreads requests over replicas A and B, with `gateway.uploadLimits.maxBytesPerSession` at 100 MiB.

1. A serves a 60 MiB upload. The update sets `upload_bytes` to 60 MiB, and the response carries `uploadRef` `lenny-blob://acme/upload/s1/p1?ttl=...`.
2. B serves a 50 MiB upload. The update finds 110 MiB above the cap, returns no row, and B answers `429 QUOTA_EXCEEDED`, deletes the staged blob, and releases the reservation. Today B would accept it, because B's own entry holds 0.
3. Bob, a user of the same tenant without "Read other users' sessions (same tenant)", sends `GET /v1/blobs/lenny-blob%3A%2F%2Facme%2Fupload%2Fs1%2Fp1...`. `AuthorizeSession` reports the session as not found, and B answers `404 RESOURCE_NOT_FOUND`. Today B serves the bytes.
4. Alice starts a third upload on B and, while it streams, sends `FinalizeWorkspace`, which A serves. A closes no stream on B. B stores the upload, the recheck reads the session in `finalizing`, and B answers `410 UPLOAD_CHANNEL_CLOSED` and deletes the blob.

## Limits, and alternatives rejected

Limits:

- An upload that another replica serves keeps streaming after finalize until its bytes are stored, up to the 64 MiB body ceiling, under O5 (a).
- The concurrency caps bound each replica, so a deployment admits up to the cap times its replica count.
- Under O4 (b), each accepted upload adds one conditional update of the session row, which the session's other writes do not contend with except at finalize.
- A reference that names a session the caller may read and an object type outside the served set answers `404`, which hides from the owner that the object exists.

Alternatives rejected:

- Granting a blob read to any principal of the tenant and documenting the references as capabilities. A reference appears in transcripts, logs, and webhooks, and §15.1 already promises a session check. Unguessable, expiring download URLs are 0135's option O16 (b) and 0138's signed URLs, which this change does not add.
- A Redis channel or a forwarded request that aborts an upload on every replica at finalize. It adds a mechanism whose only effect is to stop a stream earlier, while the recheck already keeps the result correct.
- Counting the concurrency caps in Redis or Postgres. A counter that a crashed replica leaves raised needs a lease and a sweep, which the per-replica cap does not.

## Specification and non-specification changes

### Specification

Step 0191.S1 writes the edits of the blob route (§15.1, §10.2, §28.5.3, §8, and the route table of the seam page), and step 0191.S2 the edits of the upload limits and finalize (§7.4, §11.1, the `sessions` columns, and the `CloseUploads` summary).

- §15.1, the `GET /v1/blobs/{ref}` row: the caller's read access to the session in the reference under §10.2 **Session ownership.**, the served object types, the `404` for every refusal under O1 (a), the `401` for a request with no principal subject, and the reference form of §28.5.3.
- §10.2 **Session ownership.** rule 6: the rules cover `GET /v1/blobs/{ref}` for the session the reference names.
- §28.5.3 **`LennyBlobURI` scheme.**: the four-segment form, the `object_type` component row, and the write-once key of **Immutability guarantee.**; §8's `artifactRefs` example.
- §7.4 **Upload authorization:**: the rule of UB-3 for an upload in progress at finalize, and the fail-closed recheck.
- §11.1 **Admission and Fairness**: the scope of each upload cap (UB-4), the settings `gateway.uploadLimits.*`, and the refusal codes.
- §12.3 or §12.2, wherever the `sessions` columns are listed: `upload_bytes` under O4 (b).
- `spec/interfaces/gateway-seams.md`, **Route registration**: the blob route's resolved-tenant check with the session read the handler applies through `GWSEAM-AuthorizeSession`, and the `CloseUploads` summary, which aborts the uploads of the calling replica only.

### Non-specification changes

- `pkg/gateway/uploadhandler`: `handleBlob` (UB-1), the served object types, the fail-closed recheck, the byte total of UB-4, the removal of `sessionBytes` and `uploadLimiter.closeSession`, and the route comment.
- `pkg/blobstore`: `ParseURI` without the three-segment form.
- `pkg/gateway/core/session/sessionserver`: the session read that serves the byte total, behind a seam operation of `pkg/gateway/seam` under decision 8 of [0117](../0117-gateway-package-layout/decisions.md) (the step names it, such as `GWSEAM-AddUploadBytes` **[design]**).
- `migrations/`: `upload_bytes` on `sessions`, with its rollback and test, under O4 (b).
- `charts/lenny/values.yaml`: the comments of `gateway.uploadLimits` state the scope of each cap.
- The served OpenAPI document (`pkg/api/openapi/openapi.json`): the blob route's responses.

## Documentation

- `docs/api/rest.md` (client): `GET /v1/blobs/{ref}` states who may read a blob, the served object types, the reference form, and that every refusal answers `404`; the upload routes state `410 UPLOAD_CHANNEL_CLOSED` for an upload in progress at finalize on any replica, and `429 QUOTA_EXCEEDED` for the session byte cap counted across replicas.
- `docs/client-guide/streaming.md` (client): resolving a `ref` needs read access to its session.
- `docs/operator-guide/configuration.md` (operator): `gateway.uploadLimits.maxConcurrentPerSession`, `maxConcurrentGlobal`, and `maxBytesPerSession`, each with its default (0, unlimited), its scope (per replica or per session across replicas), and its refusal code.
- `docs/reference/adapter-contract.md` (runtime author): the reference form, where it names one.
- No reader-facing behavior changes: GWSEAM. The seam operations keep their callers; the route table entry states where the session check runs.

## Tests

Each test carries a `// spec:` annotation for the numbered section it verifies, as `spec-annotations.md` states for a page that has not landed.

### Paths and faults

The change allocates and releases staged blobs, reservations, and slots, so the tests follow "Releases and terminal transitions" in `.claude/rules/test-coverage.md`.

| Path | Steps where a fault is injected | Expected state after the fault |
| :-- | :-- | :-- |
| Upload accepted | Store write; the byte-total update; the response write | No byte total without a stored blob; a refused update leaves no blob and no reservation |
| Upload refused by the byte cap | Before and after the blob delete | The reservation is released; the byte total is unchanged |
| Upload during finalize on another replica | Finalize between the store write and the recheck; the recheck's session read fails | `410` with no blob kept; `503` with no blob kept |
| Blob read | Session read fails; session deleted; blob expired | `503` or `404`, and no bytes served |

### Tiers

- **Unit** (`pkg/gateway/uploadhandler`, `pkg/blobstore`): `handleBlob` with the caller set of §10.2 (owner, reader role, other user, other tenant, no subject, served and unserved object types, malformed and three-segment references); the fail-closed recheck; the byte-total path with the store fake; `ParseURI` refusing the three-segment form.
- **Component** (`tests/component`, with Postgres): the conditional update under concurrent uploads of one session, which never exceeds the cap; the migration and its rollback.
- **Integration** (two gateway replicas on the compose stack): an upload on each replica summing past the cap is refused on the second (T-11.1.7); an upload on replica B during finalize on replica A is refused with `410` and its blob is absent (F-7.4.22); no per-session entry remains on either replica after finalize (F-11.1.12).
- **Security** (`tests/security`): bob reads alice's upload reference and receives `404` (F-15.1.64), and a reference of another tenant receives `404`.
- **Contract**: the served OpenAPI document declares the blob route's `401`, `404`, and `200`, and the bodies validate against it.
- **Leak checks**: after each case, no staged blob remains for a refused upload, the tenant's storage usage equals the stored uploads, and no concurrency slot or abort registration remains.
- **Docs**: the documentation gates of the docs tier on the edited pages.
