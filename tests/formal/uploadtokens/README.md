# Upload-token model

`UploadTokens.tla` is a TLA+ model of the client-chosen upload token of §7.1 **`uploadToken` format and security properties**, as step 0182.S1 of change 0182 (`changes/0182-client-chosen-upload-secret/`) builds it: the client chooses the token, which the model calls the secret, and sends its digest; the session row records the digest, the upload phase marker, and the expiry; every replica verifies a presented secret against the row; the `finalizing` to `ready` write sets the consumed mark; and a partial unique index refuses a second live session of one user with one digest. Change 0179 (`changes/0179-upload-token-model/`) builds the model. Step 0179.S1 modelled the shared signing keys of change 0177, and step 0179.S2 reduced the model to the properties that FV-2 of the v1 program keeps after decision 4 of change 0182. Change 0179's `change.md` records the results and the counterexamples.

The model is a design check. No tier of `lenny-test` runs it, and no Go test reads it. A change that edits a rule the model describes updates the model and reruns it, as decision 1 of change 0179 states.

## Sources the model was read against

| Source | Branch | Commit |
| :-- | :-- | :-- |
| §7.1 **`uploadToken` format and security properties** and §7.4 **Upload authorization:**, as step 0182.S1 edits them; §12.3 **Upload token columns.**; migration `0208_sessions_upload_phase`; `pkg/gateway/core/session/sessionserver` (`upload_seam.go`, `upload_digest.go`, `create.go`, `create_and_start.go`, `derive.go`, `replay.go`, `finalize_handler.go`); `pkg/gateway/uploadhandler/upload.go`; and `pkg/session/sessionstore` with its `pgstore` and `memstore` | `main` | `a20cf2e73` |
| §7.1 **Single-use invalidation:**, as step 0182.S2 of change 0182 restates it per session (decision 4 of change 0179); the code the row above names is unchanged by that step | `change/0182.S2-retire-restore-and-key-ring` | `1d6981745` |

Step 0182.S2 of change 0182 removed the ring of signing keys of the `upload-token` purpose that §7.1 described until then. No upload token was signed with those keys after step 0182.S1, and the verification read none of them, so the model never included the ring. Step 0182.S2 also restated §7.1 **Single-use invalidation:** so that single use holds per session (decision 4 of change 0179), which the properties below follow. A change that lands a different version of these rules compares it with the table above and edits the model where they differ.

## Plain TLA+

The module is plain TLA+ rather than PlusCal, as the earlier model of the signing keys was. Without a translation there is no committed translation to keep current, so `run.sh` has no translator step.

## What the model covers

### Time

`now` is a discrete clock that advances by one tick in `Tick`. Several steps can run at one instant, in any order. The lifetime, `maxCreatedStateTimeoutSeconds` (default 300 s), is the constant `Lifetime` in ticks; only its relation to the instants of the other steps matters, so the configurations use one or two ticks. The row's expiry is its creation instant plus the lifetime, and the verifier refuses a secret when now is after the expiry, as `checkUploadToken` compares them.

### Actions and the code

| Action | Code |
| :-- | :-- |
| `Create` | `POST /v1/sessions` (`create.go`), `POST /v1/environments/{name}/sessions`, `POST /v1/sessions/{id}/derive` (`derive.go`), and `POST /v1/sessions/{id}/replay` (`replay.go`): `requireUploadDigest`, then `openUploadPhase` (the client's digest, the expiry at the row's `CreatedAt` plus the lifetime, and the marker `secret`) on a row in `created`, and the insert. The insert fails on the partial unique index `idx_sessions_upload_token_digest_live` (`pgstore.Create` maps the violation to `ErrUploadDigestInUse`; `memstore.uploadDigestInUseLocked` holds the same rule under the store's mutex), and the route answers `400 VALIDATION_ERROR` with `details.reason` `digest_in_use`. Derive and replay never copy the source session's digest, so their new row is the same insert. |
| `CreateStart` | `POST /v1/sessions/start` and `lenny/create_and_start_session` (`create_and_start.go`): the row records the marker `none`, no digest, and the consumed mark at its creation instant (`consumeAtStart`). |
| `CreateChild` | A child that `lenny/delegate_task` creates, and any other session a pod creates: the row records the marker `none` (the column default, and `sessionstore.UploadPhaseOf` in both stores) and no digest. The model starts the row in `created` or in `running`, so that the marker alone refuses its secrets. |
| `Accepts` | The route's ownership check, then `verifyUploadTokenValue` (`upload_seam.go`): the row read, where a missing row or a failed read refuses, then `checkUploadToken`: the marker, the digest compare, the expiry, and the consumed mark. Every upload (`admitUpload` in `pkg/gateway/uploadhandler/upload.go`, through `GWSEAM-VerifyUploadToken`) and every finalize runs it. |
| `FinCheck`, `FinStart`, `FinReady` | `handleFinalize` (`finalize_handler.go`): the token check on a read of the row; the `created` to `finalizing` compare-and-swap inside `store.Update`, which re-checks the state on the locked row; and the `finalizing` to `ready` write, whose `transitionReady` sets `upload_token_consumed_at`. |
| `Terminate` | A terminate, a `DELETE`, the created-state watchdog, or the finalizing watchdog, each of which ends a session in `created` or `finalizing`. |
| `Cut`, `Heal` | A replica's link to Postgres: every read and write fails. |
| `Restart` | A process crash: the replica's in-flight finalize requests end, and the process starts again at the same instant. A replica holds no state of its own for the upload token. |

### Abstraction choices

- **Secrets and digests.** A secret is a model value, and its digest is the value itself, because SHA-256 is modelled as injective. A client that does not hold a secret cannot present it, as a signature was modelled as unforgeable before. Every secret is in the §7.1 format, so the format check is left out. The empty digest of a row with no upload phase is the model value `NoDigest`.
- **Presentations.** `Accepts` is a predicate over every user, session, and secret, so the properties about acceptance cover every request a holder of any secret can send, including another user's secret and a secret presented to a session with no upload phase. `FinCheck` lets any user present any secret.
- **Users and tenants.** The model has one tenant and several users. Two users may record the same digest, as §7.1 **Digest in use:** allows.
- **Atomic steps.** A create is one step, because the code makes no check of its own before the insert and relies on the index, which Postgres evaluates atomically with the insert under concurrent creates. The steps of a finalize are separate, so another replica's finalize, a terminate, or a tick can run between them. The token check and the compare-and-swap are separate steps in the code too: a finalize whose check passed at the expiry instant can commit `finalizing` after it. `FinalizingOnlyAfterValidCheck` states the bound that holds.
- **Session states.** A row reaches `created`, `finalizing`, `ready`, `running`, or `failed`. The states after `ready` are outside the index's predicate and outside the upload phase, so the model stops a finalized session at `ready`.

### Left out

- **The format check and the cryptography.** Every secret is well formed, and a digest identifies its secret.
- **The SQL.** Statements are atomic steps; the isolation level and row locks are not modelled. The finalize compare-and-swap is atomic, as `store.Update` makes it under `SELECT ... FOR UPDATE`. No `Update` writes `upload_phase`, and no code path changes a row's digest or expiry after its insert, so the model fixes them at creation.
- **Uploads.** An upload runs the same `Accepts` check as a finalize and changes no state the properties read; the upload channel, the staged content, and its close at finalize are outside the model.
- **Mid-session uploads**, which §7.4 authorizes by the caller's bearer, and the idempotent replay of a create, which returns the stored response and inserts no row.
- **The edge MCP tools.** `lenny/create_session` generates and keeps the secret as any other client does; the model's clients choose any secret.
- **Bounds.** Each configuration bounds the users, the secrets, the sessions, the link cuts (`MaxFaults`), the restarts, and the instants (`MaxTime`).

## Properties

TLC checks the invariants and the action property each configuration lists, and that no reachable state before the last instant is a deadlock.

P1 holds per session: a secret is consumed at most once on the session whose row records its digest, as §7.1 **Single-use invalidation:** states. The module also defines `SecretConsumedOncePerUser`, which states that no user consumes one secret on two sessions: no two finalizes that reached `ready` on sessions of one owner record one digest. No configuration checks it. It fails in `r2_digest` (counterexample R4), because a client that reuses a secret for a later session, against the duty of §7.1 **Format:**, has it accepted there once the earlier session has left `created` and `finalizing`, and decision 4 of change 0179 keeps that behaviour.

| Property | Formula | What it states |
| :-- | :-- | :-- |
| P1 | `FinalizeOnce` | A session's finalize reaches `ready` at most once, on any replica. |
| P1 | `ConsumedOnlyByFinalizeOrStart`, `ConsumedMarkKept` | The consumed mark is set only by a finalize that reached `ready` or by create-and-start, and once set it is never cleared. |
| P2 | `AcceptOnlyRecordedDigest` | A secret is accepted for a session only when the session's row records its digest, only for the session's owner, only at or before the row's expiry, and never once the row carries the consumed mark. |
| P2 | `FinalizingOnlyAfterValidCheck` | A row that a finalize moved to `finalizing` was admitted by a check of its own digest, by its owner, at or before its expiry. |
| P3 | `NoPhaseAcceptsNothing` | A session whose row records the marker `none` accepts no secret from any user. |
| P3 | `NoPhaseNeverFinalized` | No finalize moves a session whose row records the marker `none`. |
| P4 | `LiveDigestUnique` | Two sessions of one user in `created` or `finalizing` never record one digest. |

`AcceptOnlyRecordedDigest` and `NoPhaseAcceptsNothing` hold by the construction of the guard they restate; they pin the guard to the property it carries. `FinalizeOnce`, `FinalizingOnlyAfterValidCheck`, `NoPhaseNeverFinalized`, and `LiveDigestUnique` depend on the order of the steps of concurrent requests.

## Configurations

| Configuration | Replicas | Users | Secrets | Sessions | Lifetime | Last instant | Environment |
| :-- | --: | --: | --: | :-- | --: | --: | :-- |
| `r2_consumed.cfg` | 2 | 1 | 1 | s1 by `POST /v1/sessions`, finalized on both replicas; s2 by `POST /v1/sessions/start` | 2 | 4 | one Postgres cut; one restart |
| `r3_consumed.cfg` | 3 | 1 | 1 | s1, finalized on three replicas | 2 | 3 | none |
| `r2_digest.cfg` | 2 | 2 | 2 | s1, s2, and s3, each created by any user with any secret, under concurrent creates, finalizes, and terminates; creates on both replicas, finalizes on r1 | 2 | 1 | none |
| `r2_nophase.cfg` | 2 | 2 | 2 | s1 with an upload phase; s2 by `POST /v1/sessions/start`; s3 a delegated child in `created` or `running` | 2 | 3 | one Postgres cut |
| `r2_expiry.cfg` | 2 | 1 | 1 | s1, finalized on both replicas before, at, and after its expiry | 1 | 4 | one Postgres cut; one restart |

Replicas, users, and secrets are symmetric (`SYMMETRY Symmetry`). Every configuration lists every property of the table above.

## Running it

The runner needs the `tla2tools.jar` of TLC `v1.7.4`, from `https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar`, and Java 11 or later. It checks the jar's SHA-256 against `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88` and stops when it differs. It runs TLC on the host's Java: `TLC_JAVA` names the `java` binary, else `$JAVA_HOME/bin/java`, else `java` on the `PATH`. `TLC_DOCKER=1` runs TLC in an `eclipse-temurin:21-jdk` container with no network instead, with the model directory and the jar mounted read-only.

```sh
tests/formal/uploadtokens/run.sh <path-to-tla2tools.jar> <output-dir> <configuration> [property ...]
tests/formal/uploadtokens/run.sh <path-to-tla2tools.jar> <output-dir> all
```

With no property named, TLC checks every invariant and property the configuration lists; with properties named, it checks only those. `all` runs every configuration in turn. TLC stops at the first violation, so a run that finds one is repeated with the other checks named. `TLC_WORKERS` sets the worker count (default 8), `TLC_HEAP` the JVM heap (default 12g), `TLC_NODEADLOCK=1` turns off TLC's deadlock check, and with `TLC_DOCKER=1`, `TLC_DETACH=1` starts each container detached. On the host, the runner removes its work directory and the TLC state in it when the run ends, including a run stopped by INT or TERM, and it refuses to start when the volume holding the directory that `mktemp -d` makes has less than `TLC_MIN_FREE_GB` GiB free (default 100). The output directory receives the effective configuration, TLC's log, and a receipt with the TLC release, the jar's SHA-256, the checks, and the start and finish times.

The model belongs to no gate and is run ad hoc. On the owner's workstation, take the shared lock before a run and stop any run at one hour, as `.claude/rules/working-practices.md` states: create `scratchpad/gate.lock` with `mkdir` (retry until it succeeds), and remove it with `rmdir` afterwards.

## Results

Step 0182.S2 of change 0182 ran every configuration on 2026-11-29 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21, 8 workers, and a 12 GB heap per run, one run at a time under the workstation lock, against the module and the configurations committed in that step, from which `SecretConsumedOncePerUser` was removed. Every run explored the whole state space and found no violation.

| Configuration | Distinct states | Depth | Time | Violated |
| :-- | --: | --: | --: | :-- |
| `r2_consumed` | 42,054 | 17 | under 1 s | None |
| `r3_consumed` | 2,218 | 13 | under 1 s | None |
| `r2_digest` | 348,391 | 17 | 3 s | None |
| `r2_nophase` | 681,776 | 20 | 9 s | None |
| `r2_expiry` | 5,790 | 14 | under 1 s | None |

P1, per session, P2, P3, and P4 hold in every configuration.

### Earlier results

Step 0179.S2 ran every configuration on 2026-11-28 and 2026-11-29 with TLC `v1.7.4` (`tla2tools.jar` SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) on the host's Java 21, 8 workers, and a 12 GB heap per run, one run at a time under the workstation lock, against the module and the configurations committed in that step. Every run finished. The run of `r2_digest` with every listed check stopped at the violation of `SecretConsumedOncePerUser` after 15,282 distinct states; the run below repeated it with the other checks and explored the whole state space.

| Configuration | Distinct states | Depth | Time | Violated |
| :-- | --: | --: | --: | :-- |
| `r2_consumed` | 42,054 | 17 | under 1 s | None |
| `r3_consumed` | 2,218 | 13 | under 1 s | None |
| `r2_digest` | 348,391 | 17 | 3 s | `SecretConsumedOncePerUser` (R4, in the run with every check) |
| `r2_nophase` | 681,776 | 20 | 10 s | None |
| `r2_expiry` | 5,790 | 14 | under 1 s | None |

| Property | Result |
| :-- | :-- |
| P1 | `FinalizeOnce`, `ConsumedOnlyByFinalizeOrStart`, and `ConsumedMarkKept` hold: a session's token is consumed at most once, across replicas, concurrent finalizes, a Postgres cut, and a restart. `SecretConsumedOncePerUser` fails (R4): a user who reuses a secret for a later session has it accepted and consumed there once the earlier session has left `created` and `finalizing` (open decision O4 of change 0179, UPLOAD-I24). |
| P2 | Holds. A finalize whose check passed at the expiry instant can commit `finalizing` one instant later, because the compare-and-swap re-checks only the state; the check itself never passes after the expiry. |
| P3 | Holds, also for a delegated child whose row is in `created`. |
| P4 | Holds under concurrent creates, finalizes, and terminates. Two users record the same digest at once, as §7.1 allows. |

A first version of `r2_digest` let both replicas serve finalizes and ran to instant 2. Its run with every check but `SecretConsumedOncePerUser` was stopped by hand after 31 minutes at 157,924,860 distinct states with 73,220,543 on the queue, and that configuration is listed for a run on another machine. The committed `r2_digest` serves finalizes on r1 and runs to instant 1, and `r2_consumed` and `r3_consumed` check concurrent finalizes on several replicas.

Scratch checks of the same module, which are not committed, confirmed that the properties are not vacuous within these bounds: a finalize reaches `ready`; a finalize whose check passed is refused at the compare-and-swap because another finalize moved the row; a consumed token is refused; a restart ends a finalize in flight; a check passes at the expiry instant and its finalize reaches `finalizing` after the expiry; an expired token is refused; two users record one digest while both sessions are live; a user records the digest of an earlier session that a terminate ended; and a delegated child's row is in `created`.
