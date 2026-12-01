# Steps: 0192 Postgres through the transaction-mode pooler

## Validation owed

- The runbook commands of TP-4 run against the chart's PgBouncer on a Kind install, from a client pod, before step 0192.S3 lands: `SHOW POOLS`, `SHOW CONFIG`, and `SHOW STATS` as the `stats_users` entry, and the rollout restart. The run is recorded in the step's digest. Waits on it: 0192.S3.
- The longest admin credential rotation, measured in the component test of step 0192.S1, against the idle-in-transaction timeouts that the chart and the answer files set. Waits on it: 0192.S1.

## Steps

The steps follow the recommended answers to the open decisions. They are independent, and the M3 sequencing step places them.

### 0192.S1 Rotation lock on a dedicated connection
- status: Planned
- lanes: [specification, code]
- depends-on: []
- closes: [F-12.3.25]

TP-1 of `change.md`, under open decision O1, and TP-3 under O4. First the specification: §12.3 **Connection pooling:** and §13.3 **Per-subject serialization.**. Then the code: `WithSubjectLock` in `pkg/storage/issuedtokenstore` on a dedicated lock connection, and the guard of TP-3 in `tests/static/lint`. The component tests through the chart's PgBouncer image and the unit tests of the guard. Under O4 (a) the branch touches `tests/static/`, so it takes the review of `.claude/rules/git-workflow.md`, "Review changes to the merge gate". The documentation of the idle-in-transaction timeouts lands with 0192.S3, which edits the same operator pages.

### 0192.S2 Deny-list fallback by polling
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.3.28]

TP-2 of `change.md`, under open decision O2. First the specification: §4.9 **Emergency Credential Revocation** step 3 and the revoke route's row, §10.3 **Certificate revocation:**, §12.6 **`PostgresPodRegistry` implementation guidance.**, and the table under O2 (c). Then the code: the migration with its rollback and test, the polled fallback behind `propagator.Fallback`, the wiring in `cmd/lenny-gateway/revocation.go`, and the removal of `pkg/storage/pgnotify`. The component and integration tests of "Tests". Then `docs/runbooks/credential-revocation.md` and `docs/runbooks/deny-list-under-redis-outage.md`.

The step reads which credential kinds the deny list carries once 0133 and 0127 have removed theirs, as open decision O2 states; when no publisher remains, it removes the fallback instead.

### 0192.S3 PgBouncer runbooks and pool values
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [RUNBOOK-I2, RUNBOOK-I1 (part)]

TP-4 of `change.md`, under open decisions O3 and O5. First the specification: the §17.7 entries **Postgres failover** and **PgBouncer pool saturation**, and the `pgbouncer.*` values where the specification lists them. Then the chart: `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn` rendered into `pgbouncer.ini`, the ConfigMap checksum on the PgBouncer Deployment, and their Helm unit tests. Then `docs/runbooks/pgbouncer-saturation.md`, `docs/runbooks/postgres-failover.md`, `docs/operator-guide/configuration.md`, and `docs/operator-guide/installation.md`, with the idle-in-transaction timeouts of 0192.S1.

The step closes the part of RUNBOOK-I1 that concerns `docs/runbooks/postgres-failover.md`, whose `kubectl exec deploy/lenny-gateway -- psql` commands it rewrites to run from a client pod with the rest of the runbook. RUNBOOK-I1 stays open for the other runbooks it lists.
