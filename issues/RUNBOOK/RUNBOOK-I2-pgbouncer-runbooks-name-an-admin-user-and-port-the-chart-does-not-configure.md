---
id: RUNBOOK-I2
status: planned
kind: doc-gap
severity: medium
requirements: []
change: 0192.S3
legacy: F-17.7.14
---

# The PgBouncer runbooks name an admin user, a port, chart values, and a Secret that the chart does not configure

## Specification

§17.7 (Operational Runbooks), the **Postgres failover** and **PgBouncer pool saturation** entries: each *Diagnosis* runs `psql -h <pgbouncer-host> -p 6432 -U pgbouncer pgbouncer -c "SHOW POOLS;"`. §13.2.4 admits PgBouncer clients on TCP 5432.

## Evidence

- `docs/runbooks/pgbouncer-saturation.md` and `docs/runbooks/postgres-failover.md` connect on port 6432 as the user `pgbouncer` for `SHOW POOLS`, `SHOW CONFIG`, `SHOW STATS`, `SET default_pool_size`, and `RELOAD`, as the two §17.7 entries do.
- `charts/lenny/templates/pgbouncer-deployment.yaml` refuses to render a `pgbouncer.port` other than 5432, and appends the `DATABASE_URL` user to `stats_users`; `charts/lenny/templates/pgbouncer-config.yaml` renders no `admin_users`, and the auth file holds only the `DATABASE_URL` user. No `pgbouncer` user exists, and no user may run `SET` or `RELOAD` on the admin console.
- The saturation runbook's persistent fix sets `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn`, which `charts/lenny/values.yaml` does not define, and the chart renders neither `default_pool_size` nor `max_client_conn`.
- The failover runbook edits `lenny-system/postgres-credentials`; the chart keeps the DSN in the Secret `lenny-datastore-conn` (`charts/lenny/templates/datastore-secret.yaml`).
- Migrated from `BUILD-GAPS.md` F-17.7.14 (filed 2026-10-26) and checked against `main` at `e13b6d6d3` on 2026-11-30.

## Gap

Every PgBouncer diagnosis command of both runbooks fails to connect, and the remediation steps set values the chart ignores and a Secret the chart does not create, so an operator who responds to `PgBouncerPoolSaturated` or a Postgres failover has no working procedure.

## Suggested resolution

Step 0192.S3 of change 0192 (Postgres through the transaction-mode pooler): the commands connect on 5432 as the `stats_users` entry from a client pod, `RELOAD` becomes a rollout restart, the chart gains `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn` with a ConfigMap checksum on the Deployment, and the Secret is `lenny-datastore-conn`, under that change's open decisions O3 and O5.
