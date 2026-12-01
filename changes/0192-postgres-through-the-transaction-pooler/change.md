# Postgres through the transaction-mode pooler

Status: `Draft`, revision 1, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

[§12.3](../../spec/12_storage-architecture.md#123-postgres-ha-requirements) **Connection pooling:** requires a connection pooler in front of Postgres in transaction mode (`pool_mode = transaction`), because the tenant context is set per transaction. Under transaction pooling a client's statements outside one transaction may run on different server connections, so state that lives on a server session, such as a session-level advisory lock or a `LISTEN` registration, does not hold. The tree still relies on such state in the places below, and the operator procedures for the pooler do not work against the chart's PgBouncer.

- **The admin credential rotation lock (F-12.3.25, medium).** `issuedtokenstore.Store.WithSubjectLock` (`pkg/storage/issuedtokenstore/issuedtokenstore.go`) acquires a pooled connection, runs `SELECT pg_advisory_lock(hashtext('admintoken:' || $1))` as one autocommit statement, runs the rotation, and releases with `pg_advisory_unlock` in a second autocommit statement. Behind the transaction-mode pooler the lock and the unlock can reach different server connections, so the lock can stay held on a server connection and block every later rotation of the subject, and each waiter holds a pooled connection. [§13.3](../../spec/13_security-model.md#133-credential-flow) **Per-subject serialization.** states the lock as session-scoped, held on a single pinned connection. The erasure salt lock had the same defect, and F-12.8.40 fixed it with a transaction-scoped lock on a dedicated connection (`pkg/storage/erasurejob/saltlockpg`).
- **The deny-list fallback listens through the pooler (F-12.3.28, medium).** The gateway wires `pgnotify.New(w.pgPool)` as the Postgres fallback of the credential deny-list propagator (`cmd/lenny-gateway/revocation.go`). `Bus.listenOnce` (`pkg/storage/pgnotify/pgnotify.go`) opens its `LISTEN` connection from the pool's connection configuration, which names the pooler, so the pooler returns the server connection to its pool when the `LISTEN` statement's transaction ends and no notification reaches the replica. [§4.9](../../spec/04_system-components.md#49-credential-leasing-service) states the fallback as "Redis pub/sub with Postgres `LISTEN/NOTIFY`", and [§10.3](../../spec/10_gateway-internals.md#103-mtls-pki) **Certificate revocation:** states the same fallback for the certificate deny list. The chart reaches Postgres directly from the gateway only when `postgres.gatewayEgressCIDR` is set, which no answer file sets.
- **The PgBouncer runbooks (F-17.7.14, medium).** The §17.7 entries **Postgres failover** and **PgBouncer pool saturation**, and the runbooks `docs/runbooks/pgbouncer-saturation.md` and `docs/runbooks/postgres-failover.md`, connect with `psql -h <pgbouncer-host> -p 6432 -U pgbouncer pgbouncer`. The chart's PgBouncer listens only on 5432 (`charts/lenny/templates/pgbouncer-deployment.yaml` fails to render on another port), its auth file holds only the `DATABASE_URL` user, and that user is appended to `stats_users`, so no `pgbouncer` user exists and no user holds `admin_users` for the `SET` and `RELOAD` commands the runbooks run. The saturation runbook sets `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn`, which are not chart values, and the failover runbook edits the Secret `lenny-system/postgres-credentials`, while the chart keeps the DSN in `lenny-datastore-conn`. Filed as [RUNBOOK-I2](../../issues/RUNBOOK/RUNBOOK-I2-pgbouncer-runbooks-name-an-admin-user-and-port-the-chart-does-not-configure.md).

Changes [0127](../0127-egress-and-git/change.md) and [0148](../0148-tenant-outbound-connector/change.md) already poll the session store for this reason ("`LISTEN`/`NOTIFY` is unavailable through the pooler"), and §12.6 **`PostgresPodRegistry` implementation guidance.** recommends `LISTEN/NOTIFY` with polling as its fallback.

The owner approved this change on 2026-11-30, with the other new single-topic changes of the plan's retirement, in the words "D1-D9: ok if you think these don't belong in other existing changes" (decision 1).

## Scope

The change covers the Postgres features that need a server session, and which a transaction-mode pooler therefore breaks: the per-subject lock of the admin credential rotation, the deny-list fallback's notifications, the §12.6 guidance for a Postgres pod registry, a static guard that keeps such features out of production code, and the operator procedures that inspect and resize the chart's PgBouncer. It carries F-12.3.25, F-12.3.28, and F-17.7.14 (RUNBOOK-I2), and the part of [RUNBOOK-I1](../../issues/RUNBOOK/RUNBOOK-I1-runbooks-run-psql-inside-the-distroless-gateway-pod.md) that concerns `docs/runbooks/postgres-failover.md`, whose `psql` commands this change rewrites.

It leaves out:

- §12.3's write-IOPS estimate (F-12.3.26) and its RPO wording (F-12.3.27), which concern sizing and durability rather than the pooler and stay findings for the PG area's triage in M3.
- The other runbooks of RUNBOOK-I1, which run `psql` inside the distroless gateway container.
- Which credential kinds the deny list carries after [0133](../0133-llm-upstreams-and-cost-budgets/change.md) removes its LLM rows and [0127](../0127-egress-and-git/change.md) moves repository credentials to the Token Service. This change replaces the fallback's transport; open decision O2 states what happens when no publisher remains.

## Terms

| Term | Meaning |
| :-- | :-- |
| Transaction-mode pooler | The connection pooler that §12.3 requires: PgBouncer with `pool_mode = transaction` in a self-managed deployment, or the provider's proxy in a managed one. It assigns a server connection to a client for one transaction. |
| Session-level state | State that Postgres keeps on a server connection beyond one transaction: a lock taken with `pg_advisory_lock`, a `LISTEN` registration, a `SET` without `LOCAL`, and a prepared statement. |
| Dedicated lock connection | A connection opened with the pool's configuration outside the pool, which holds one transaction for the life of a lock, as `saltlockpg` does. Through the pooler the transaction keeps one server connection. |
| Deny-list event | **[design]** A row of the table `credential_denylist_events` that a replica writes for a revocation under open decision O2, option (c), and that every replica reads by its increasing `id`. |
| Admin console | PgBouncer's virtual database `pgbouncer`, which accepts `SHOW` commands from a `stats_users` entry and `SET`, `RELOAD`, `PAUSE`, and the other control commands from an `admin_users` entry. |

## Resource owners

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| Dedicated lock connection and its transaction | `WithSubjectLock`, before it waits for the lock | The commit or rollback at the end of `WithSubjectLock`, and the connection's close, on every return path, on a context detached from the caller's cancellation |
| Per-subject advisory lock | `pg_advisory_xact_lock` inside that transaction | The end of the transaction, or the server's end of the connection when the client disappears |
| Deny-list event row | The publishing replica's insert (O2 (c)) | The same insert statement, which deletes the rows older than the retention of TP-2 |
| Poll cursor | Each replica's poll loop, in memory | The replica's exit |

The gateway owns each resource. Postgres releases the advisory lock itself when the transaction or the server connection ends.

## High-level design

Lenny's components use no session-level state through the pooler. A lock that spans several statements is a transaction-scoped advisory lock held in one transaction on a dedicated connection, so the transaction keeps one server connection through the pooler and the lock ends with it. The admin credential rotation takes its per-subject lock that way, as the erasure salt lock already does.

The deny-list fallback stops using `LISTEN`. Under the recommended answer to O2, a replica that publishes a revocation also inserts it into a small Postgres table, and every replica reads the rows it has not seen once a second through the pooler, so a revocation reaches every replica within a second while Redis is down, and a replica that was disconnected reads what it missed. The §12.6 guidance for a Postgres pod registry states polling.

A static check fails on `pg_advisory_lock`, `pg_advisory_unlock`, and `LISTEN` in production code, so the pattern does not return. The PgBouncer runbooks inspect the pooler as the user the chart admits, on the port it listens on, from a client pod, and change its pool sizes through chart values.

## Requirements

None by identifier. The pages that will hold these requirements, PG, STORPG, RUNBOOK, CREDAREA, and AUTHN, are placeholders, so the steps edit the numbered sections (§4.9, §10.3, §12.3, §12.6, §13.3, and §17.7).

## Current state

On `main` at `e13b6d6d3`:

- `WithSubjectLock` is called by `admintoken` (`pkg/gateway/api/admintoken/admintoken.go`) for the bootstrap admin credential rotation and through `adminIssuedTokens` in `cmd/lenny-gateway/user_revocation.go`. It holds the pooled connection for the whole rotation, which interleaves a Kubernetes Secret read-modify-write with several store transactions on other pool connections. Its doc comment cites §13.3 and states why the lock spans more than one transaction.
- `saltlockpg.Lock.WithSaltLock` opens a connection with `pgx.ConnectConfig` from a copy of the pool's configuration, begins a transaction, takes `pg_advisory_xact_lock`, runs the function, commits, and closes the connection, with a cancel-request context watcher.
- `pgnotify.Bus.Publish` runs `NOTIFY` through the pool, which the pooler delivers at commit, and `Bus.Subscribe` reconnects `listenOnce` on a dropped connection. `propagator.Fallback` (`pkg/credential/denylist/propagator/propagator.go`) is the interface the propagator drives, with `PGChannel` `lenny_credential_denylist`. No other production code runs `LISTEN`, `pg_advisory_lock`, or `pg_advisory_unlock`.
- The chart sets `pgbouncer.poolMode: "transaction"` and renders `pool_mode`, `listen_port`, and the `*` database entry into `pgbouncer.ini` (`charts/lenny/templates/pgbouncer-config.yaml`). It sets no `default_pool_size` or `max_client_conn`, so PgBouncer's own defaults apply, and the Deployment carries no checksum of the ConfigMap, so a changed `pgbouncer.ini` does not restart the pods.
- No model under `tests/formal/` describes the admin credential rotation or the deny-list propagation. `tokenconcurrency` describes the Token Service's exchange, rotation, and revocation transactions in `pkg/storage/issuedtokenstore`, and does not include `WithSubjectLock` or the admin credential Secret, so "Formal models first" does not bind.

## Detailed design

### TP-1 Locks that span several statements

`WithSubjectLock` follows `saltlockpg`: it opens a dedicated lock connection with the pool's configuration, begins a transaction, runs `SELECT pg_advisory_xact_lock(hashtext('admintoken:' || $1))`, runs the rotation, which keeps using other pool connections for its store transactions, and commits. Every return path rolls back an open transaction and closes the connection on a context detached from the caller's cancellation, and a context that ends during the wait cancels the wait through the cancel-request watcher. A waiter holds no pooled connection. Open decision O1 settles the mechanism.

The lock transaction stays open for the length of the rotation, which includes the Kubernetes Secret patch. Postgres's `idle_in_transaction_session_timeout` and PgBouncer's `idle_transaction_timeout`, when an operator sets them, end the transaction and release the lock early; the step reads the chart's and the answer files' values, and §12.3 states that each must exceed the longest rotation, with the bound the step measures.

§12.3 **Connection pooling:** gains the rule of the high-level design: no component uses session-level state through the pooler, and a lock that spans several statements is a transaction-scoped advisory lock on a dedicated lock connection.

### TP-2 The deny-list fallback

Under open decision O2, option (c):

- A migration adds `credential_denylist_events (id BIGSERIAL PRIMARY KEY, payload JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now())` **[design]**. The table holds no tenant data beyond the revoked key that the payload names, as the `NOTIFY` payload does today, and its access rule is the one the step finds for the credential tables.
- `Fallback.Publish` inserts the payload and, in the same statement, deletes the rows older than the retention, 24 hours **[design]**, longer than any deny-list entry's lifetime.
- `Fallback.Subscribe` reads `SELECT id, payload FROM credential_denylist_events WHERE id > $cursor ORDER BY id` once a second **[design]** through the pool and delivers each payload in order. A replica starts its cursor at the largest `id` when it starts, because a starting replica rebuilds its deny list from the durable store, and keeps its cursor across a dropped connection, so it reads what it missed. A sequence value that a rolled-back insert skipped leaves no gap that a later row can fill, because the reader takes every row above its cursor.
- `pkg/storage/pgnotify` is removed, and §4.9 **Emergency Credential Revocation** step 3, the `POST /v1/credentials/{credential_ref}/revoke` row of §4.9, and §10.3 **Certificate revocation:** state the polled table as the fallback, with its interval. The step reads whether the certificate deny list builds a Postgres fallback and, when it does, moves it onto the same table.

§12.6 **`PostgresPodRegistry` implementation guidance.** states polling of `agent_pod_state` as the mechanism, in place of `LISTEN/NOTIFY`, because the pooler that §12.3 requires carries no notification.

### TP-3 A static guard

**[design]** A test in `tests/static/lint` fails on a string literal in a non-test file under `pkg/` or `cmd/` that holds `pg_advisory_lock(`, `pg_advisory_unlock(`, `pg_advisory_lock_shared(`, or a statement that starts with `LISTEN`, and names the file and the rule of §12.3. The transaction-scoped functions (`pg_advisory_xact_lock` and `pg_advisory_xact_lock_shared`) are allowed. The check carries no register: the tree has no other site, and a site that needs session-level state reaches Postgres through a path §12.3 names. Open decision O4 asks whether to add it. A branch that adds it touches `tests/static/`, so it takes the review of `.claude/rules/git-workflow.md`, "Review changes to the merge gate".

### TP-4 The PgBouncer runbooks

- The §17.7 entries and both runbooks inspect the pooler with `SHOW POOLS`, `SHOW CONFIG`, and `SHOW STATS` on port 5432 as the `DATABASE_URL` user that the chart appends to `stats_users`, from a short-lived client pod (`kubectl run --rm -i ... --image=postgres:<version> -- psql`) whose DSN is read from the `lenny-datastore-conn` Secret, the form RUNBOOK-I1 suggests. The DSN key and host the step reads from `charts/lenny/templates/datastore-secret.yaml`.
- Under open decision O3, option (a), no user holds `admin_users`: the failover runbook replaces `RELOAD` with `kubectl rollout restart deployment/lenny-pgbouncer -n lenny-system`, and the saturation runbook replaces the runtime `SET default_pool_size` with the chart values below.
- The chart gains `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn` **[design]** (names the runbook already uses), rendered as `default_pool_size` and `max_client_conn`, with defaults equal to PgBouncer's own (20 and 100, which the step confirms against the image's PgBouncer release), and the PgBouncer Deployment gains a checksum annotation of its ConfigMap, so a `helm upgrade` that changes them restarts the pods one at a time under the existing PodDisruptionBudget. Open decision O5 settles the values.
- The failover runbook and its §17.7 entry name the Secret `lenny-datastore-conn` in place of `postgres-credentials`.

## Worked example

Replica A of the gateway revokes a credential while Redis is down, under O2 (c).

1. The Redis publish fails. A inserts the payload into `credential_denylist_events`, which receives `id` 9041, and the same statement deletes rows older than 24 hours.
2. Replica B read up to `id` 9040 at its last poll. Within a second it reads 9041 and adds the key to its deny list. Today B's `LISTEN` connection, which reached the pooler, receives nothing.
3. Replica C lost its Postgres connection for ten seconds. When it reconnects, it reads every row above its cursor, 9041 among them.

Two operators rotate the bootstrap admin credential at once. Each rotation opens a dedicated lock connection and waits in `pg_advisory_xact_lock`; the second proceeds when the first commits, whichever pooler server connection each transaction holds. Today the first rotation's `pg_advisory_unlock` can run on another server connection, return false, and leave the lock held.

## Limits, and alternatives rejected

Limits:

- A revocation published to Postgres reaches the other replicas within the poll interval, one second, while Redis is down. Each replica runs one indexed query a second, whether or not Redis is up.
- A lock transaction that an idle-in-transaction timeout ends releases the lock while the rotation continues, which TP-1 bounds by stating the timeouts.
- Under O3 (a), an operator changes the pool size by a chart upgrade that restarts PgBouncer, which drops the clients of each pod as it restarts; the runtime `SET` without a restart is not available.
- A managed provider's proxy keeps its own limits on session state, which this change neither inspects nor configures.

Alternatives rejected:

- Keeping `LISTEN` behind a pooler that §12.3 requires to run in transaction mode, with no route for the listener (today's state).
- Dropping the Postgres fallback and relying on Redis alone, which leaves revocations unpropagated during a Redis outage that §4.9 covers.

## Specification and non-specification changes

### Specification

- §12.3 **Connection pooling:**: the rule on session-level state through the pooler, the dedicated lock connection, and the idle-in-transaction timeouts (step 0192.S1).
- §13.3 **Per-subject serialization.**: the transaction-scoped lock on a dedicated lock connection, in place of the session-scoped lock on a pinned connection (0192.S1).
- §4.9 **Emergency Credential Revocation** step 3 and the `POST /v1/credentials/{credential_ref}/revoke` row: the fallback under O2 (0192.S2).
- §10.3 **Certificate revocation:**: the same fallback (0192.S2).
- §12.6 **`PostgresPodRegistry` implementation guidance.**: polling (0192.S2).
- The table `credential_denylist_events` where §12 lists the Postgres tables, under O2 (c) (0192.S2).
- §17.7 **Postgres failover** and **PgBouncer pool saturation**: the port, the user, the client pod, the Secret, the restart in place of `RELOAD`, and the chart values (0192.S3).
- §17.9 or the chart values reference, wherever `pgbouncer.*` values are listed: `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn` (0192.S3).

### Non-specification changes

- `pkg/storage/issuedtokenstore`: `WithSubjectLock` on a dedicated lock connection.
- `pkg/storage/pgnotify` removed; a polled fallback that implements `propagator.Fallback`, in a package the step names under the layout rule of [0117](../0117-gateway-package-layout/change.md); `cmd/lenny-gateway/revocation.go` wires it.
- `migrations/`: `credential_denylist_events` with its rollback and test, under O2 (c).
- `tests/static/lint`: the guard of TP-3, under O4 (a).
- `charts/lenny`: `pgbouncer.defaultPoolSize`, `pgbouncer.maxClientConn`, their rendering into `pgbouncer.ini`, the ConfigMap checksum on the Deployment, and their Helm unit tests.

## Documentation

- `docs/runbooks/pgbouncer-saturation.md` and `docs/runbooks/postgres-failover.md` (operator): the commands of TP-4.
- `docs/runbooks/credential-revocation.md` and `docs/runbooks/deny-list-under-redis-outage.md` (operator): the fallback's transport and its one-second interval while Redis is down.
- `docs/operator-guide/configuration.md` (operator): `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn` with their defaults, and the idle-in-transaction timeouts the admin credential rotation needs.
- `docs/operator-guide/installation.md` (operator): a managed proxy in front of Postgres needs no route for `LISTEN`, and the requirement on idle-in-transaction timeouts.
- No reader-facing behavior changes: AUTHN. The admin credential rotation keeps its endpoints and results.

## Tests

Each test carries a `// spec:` annotation for the numbered section it verifies, as `spec-annotations.md` states for a page that has not landed.

### Paths and faults

| Path | Steps where a fault is injected | Expected state after the fault |
| :-- | :-- | :-- |
| Rotation lock | Connection open; begin; the wait (context cancelled); the rotation returns an error; commit; the connection dropped by the server | No lock held after any return; a second rotation proceeds |
| Deny-list publish | Redis publish fails; the insert fails; the insert succeeds and the caller's context ends | The local deny list holds the key; the error reaches the caller when both transports fail |
| Deny-list poll | The query fails; the connection drops; rows inserted while disconnected | Every row above the cursor is delivered once and in order after the next successful poll |

### Tiers

- **Unit**: the guard of TP-3 on fixtures; the poll loop with a fake store (order, cursor across failures, no duplicate delivery).
- **Component** (`tests/component`, with Postgres behind the chart's PgBouncer image in transaction mode, as `tests/component/pgbouncerchart` runs it): two concurrent `WithSubjectLock` calls serialize, a cancelled waiter leaves no lock, and `pg_locks` holds no advisory lock of the key afterwards (F-12.3.25); a revocation inserted by one fallback reaches a second fallback's subscriber through the pooler within two poll intervals, and a subscriber that was disconnected receives it after it reconnects (F-12.3.28); the migration and its rollback.
- **Chart** (Helm unit tests): `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn` render into `pgbouncer.ini`; the checksum annotation changes with the ConfigMap.
- **Integration** (two gateway replicas on the compose stack, Redis stopped): a revocation on one replica refuses the credential on the other.
- **Docs**: the runbook commands parse, and the documentation gates of the docs tier on the edited pages. The commands' run against a deployed PgBouncer is validation owed in `steps.md`.
