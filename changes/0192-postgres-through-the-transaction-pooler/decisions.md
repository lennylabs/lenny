# Decisions: 0192 Postgres through the transaction-mode pooler

## Open decisions

Raised on 2026-11-30 when the change was created. Each entry states the question, the options, and a recommendation. The design text of `change.md` follows the recommendations and names the edits each other option would make.

- **O1. How the admin credential rotation serializes per subject (F-12.3.25).** The rotation interleaves a Kubernetes Secret read-modify-write with several Postgres transactions, so its lock spans more than one transaction.
  - (a) A transaction-scoped advisory lock (`pg_advisory_xact_lock`) held in one transaction on a dedicated lock connection for the whole rotation, as `saltlockpg` does for the erasure salt lock (TP-1). *Recommended*: it holds through the transaction-mode pooler, it reuses a pattern the tree already tests (F-12.8.40), a waiter holds no pooled connection, and Postgres releases the lock when the transaction or connection ends. It needs the idle-in-transaction timeouts to exceed the rotation, which §12.3 states.
  - (b) A Kubernetes `Lease` per subject as the lock, with the rotation renewing it. It keeps Postgres out of the lock and adds a lease object, its renewal, and its expiry handling to the gateway.
  - (c) No lock: the Secret update carries a `resourceVersion` precondition and retries on conflict, and the store writes are idempotent per successor identifier. It removes the lock and changes the rotation's design, which the step would then restate in §13.3.

- **O2. How the deny-list fallback reaches every replica (F-12.3.28).** `LISTEN` through the transaction-mode pooler delivers nothing.
  - (a) `LISTEN` through a session-mode database entry of PgBouncer reserved for it, such as a second entry with `pool_mode = session`. It keeps `NOTIFY` and works only with the chart's PgBouncer: a managed provider's proxy needs its own route, and a notification raised while a replica's listener is down is still lost.
  - (b) `LISTEN` on a direct connection to Postgres that bypasses the pooler, with a DSN setting and a §13.2.4 egress row from the gateway to Postgres. It keeps `NOTIFY`, adds a network path, a credential path, and a setting each deployer configures, and still loses notifications raised while the listener is down.
  - (c) Polling: the publisher inserts each revocation into a table, and every replica reads the new rows once a second through the pooler (TP-2), as 0127 and 0148 poll for the same reason. *Recommended*: it works through any pooler that §12.3 admits, adds no network path or setting, delivers what a disconnected replica missed, and costs one indexed query a second per replica. When the build finds that 0133 and 0127 leave the deny list without a publisher in the gateway, the step removes the fallback with `pkg/storage/pgnotify` and states so in §4.9 and §10.3 rather than building the table.
  - (d) No Postgres fallback: revocations propagate through Redis alone. A revocation during a Redis outage then reaches only the replica that served it, which §4.9 rules out today.

- **O3. Admin console rights for the runbooks (F-17.7.14).** The runbooks run `SET default_pool_size` and `RELOAD`, which need an `admin_users` entry.
  - (a) No user holds `admin_users`: the runbooks reload by restarting the PgBouncer Deployment and resize the pools through chart values (TP-4). *Recommended*: the `DATABASE_URL` user is the application's login, and admin rights would let it pause, kill, or shut down the pooler; a restart under the PodDisruptionBudget covers both procedures.
  - (b) The chart appends the `DATABASE_URL` user to `admin_users` as it does to `stats_users`, and the runbooks keep `SET` and `RELOAD` on port 5432. It keeps the runtime resize and gives the application's login control of the pooler.
  - (c) The chart creates a separate admin login from a Secret the operator supplies, added to the auth file and to `admin_users`. It keeps the runtime commands without giving them to the application's login, and adds a Secret and an auth-file entry.

- **O4. A static guard against session-level state (TP-3).**
  - (a) Add the test of TP-3 to `tests/static/lint`, which fails on `pg_advisory_lock(`, `pg_advisory_unlock(`, `pg_advisory_lock_shared(`, and `LISTEN` in production code. *Recommended*: both defects of this change were written after §12.3 required transaction pooling, and the check costs one source scan in a package that already scans sources. The branch takes the merge-gate review.
  - (b) No guard: §12.3 states the rule, and review catches a new site.

- **O5. The defaults of `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn`.**
  - (a) PgBouncer's own defaults (20 and 100), so rendering the values changes nothing for an existing install, with §12.3 **Sizing guidance:** and the runbook stating how to size them. *Recommended*: the values become visible and settable without changing behavior, and the sizing guidance already gives the formula.
  - (b) Defaults derived from the gateway's pool size and replica count in the chart. It encodes a sizing formula the chart cannot check against the database's `max_connections`.

## Decisions

1. **The change is created.** The owner approved the new single-topic changes of the plan's retirement, of which this is item D8, in the words "D1-D9: ok if you think these don't belong in other existing changes" (owner's answer of 2026-11-30). The placement check found no unfinished change whose topic covers the pooler: 0127 and 0148 poll for their own reads and do not touch `pgnotify`, `issuedtokenstore`, or the PgBouncer runbooks, and 0184 adds only a note on remediation locks to `docs/runbooks/postgres-failover.md`.
