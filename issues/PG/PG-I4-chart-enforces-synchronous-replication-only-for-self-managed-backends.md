---
id: PG-I4
status: open
kind: build-gap
severity: medium
requirements: []
---

# The chart enforces synchronous replication only when `backends` is `self-managed`

## Specification

§17.3 sets an RPO of 0 for Postgres through synchronous replication, and §12.3 Postgres HA Requirements, **RPO/RTO targets:**, states "RPO: 0 (synchronous replication — no committed transaction lost)".

## Evidence

- `charts/lenny/templates/_helpers.tpl`, `lenny.selfManagedBackendCheck`: the check that fails a render with `postgres.deploy: true` and `postgres.selfManaged.synchronous` unset runs only inside `if eq (.Values.backends | default "") "self-managed"`.
- `charts/lenny/values.yaml` sets `backends: ""` by default.
- `charts/lenny/templates/postgres-cluster.yaml` fails only when `synchronous` is set with fewer than 2 instances.
- So `postgres.deploy: true` with the default `backends` renders an asynchronous CloudNativePG cluster, whose automatic failover can lose committed transactions with no operator involved.
- Found on 2026-12-02 by the case-against review of revision 8 of `changes/0195-retire-lenny-ops` (finding A9); the owner's answer of 2026-12-02 to the restore design files it.

## Gap

A default chart-deployed Postgres does not meet the §17.3 RPO, and the restore design of 0195 O25 (c) relies on synchronous replication so that only an operator rewinds the database.

## Suggested resolution

Fail the render whenever `postgres.deploy` is true and `postgres.selfManaged.synchronous` is not true, whatever `backends` says, and have preflight report `synchronous_standby_names` and `synchronous_commit` for an external DSN where the role can read them. State in the deployer guide that Patroni must run with `synchronous_mode: true`.
