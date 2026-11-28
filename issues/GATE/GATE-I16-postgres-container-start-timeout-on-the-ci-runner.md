---
id: GATE-I16
status: planned
kind: test-gap
severity: low
requirements: []
change: 0181.S2
---

# Postgres test containers time out at start on the gate-main runner

## Specification

None: the defect is in the test infrastructure, `tests/testinfra/containers/postgres.go`, and the gate-main workflow of change 0172 decision 27. The issue is filed under `GATE`.

## Evidence

- Gate-main workflow run `45872051820` (selected run on `main` at `0384658de`, 2026-11-26, gate run `6e7ecf0201404efd760423b3`): seven component tests in `tests/component/auditintegrity` and `tests/component/auditstore` failed at `StartPostgres` with "wait until ready: \"database system is ready to accept connections\" matched 0 times, expected 2 ... context deadline exceeded" after 30 seconds. The tests run in parallel (`t.Parallel`), and each starts its own container. The previous run, `45869562906` at `ff5c50644`, whose code is the same, passed all seven. The rerun of `45872051820` (attempt 2) on the same commit passed the whole gate, so the failure is a load failure that a rerun does not reproduce.
- The local gate on the owner's workstation (2026-11-26): `lenny-test gate --tier static,unit,component,contract --cover` run `19306af756cd6720d19bf359` on `dff6d1313` (branch `change/0178.S1-S2-idempotency-scope`) failed 20 component tests in `tests/component/auditstore`, `tests/component/gateway_subsystems`, `tests/component/issuedtokencascade`, and `tests/component/legalholdreconciler` at `StartPostgres`, 19 with "wait until ready: \"database system is ready to accept connections\" matched 0 times, expected 2" (or 1 time) and one with "mapped port: ... inspect: context deadline exceeded". A kind cluster of another session was running on the machine. The next run, `cf58ebd4ff3a0f63e8dfafa0` on `1375ff152`, whose only change from `dff6d1313` is two test files under `tests/contract/rest_idempotency` and `tests/integration`, passed every component test. The failure is the same load failure on a host other than the gate-main runner.
- The local gate on the owner's workstation (2026-11-26): `lenny-test gate --tier static,unit,component,contract --cover` run `b59eaa7a06e63a3e5151a7c8` on `67992462d` (branch `change/0178.S3-acting-party`) failed `TestLegalHoldEscrowRecordsPgStore_spec_12_8_884` in `tests/component/legalholdescrow` at `StartPostgres` with "mapped port: check target: ... context deadline exceeded" after 33 seconds. `lenny-test gate --rerun-failed` run `5189579ab066f28aec781481` on the same commit passed it 3 of 3 times. The branch does not touch the test or the legal-hold escrow store.
- The local gate on the owner's workstation (2026-11-27): `lenny-test gate --tier static,unit,component,contract --cover` run `ea0b1769f6b798b06137b625` on `43affeca8` (branch `change/0178.S3-acting-party`) failed 146 component tests in 39 packages, 140 of them at `StartPostgres` and the rest at `StartRedis` or in a checker that starts a container, while another session's `e2e.test` held the host at a load average above 40. `lenny-test gate --rerun-failed` run `f3e73c9111e689fe913c442d` on the same commit passed all but 15, which failed at `StartPostgres`; rerun `0296075c1e7a3efd79798d5d`, under renewed load, failed 124 at container start; and rerun `4c02b1666b67191a1a8c70ed`, started once the load fell, passed every one and recorded `PASS`.
- `StartPostgres` waits at most 30 seconds by default (`opts.StartupTimeout`), where the MinIO and fake GCS containers wait 60 seconds. The workflow's runner has 4 vCPUs.
- The local gate on the owner's workstation (2026-11-27): run `1848ac5608074f4ac886208f` on `8785d86e9` (branch `change/0177.S3-S4-audit-tail-and-key-incidents`) failed 307 component tests across the selected component packages, `tests/component/stores` and `tests/component/auditintegrity` among them; the verdict records the test names but not their output. After the run, 61 `pgvector/pgvector:pg16` containers of one testcontainers session, all created in the same minute of the component tier, were still running and were removed by hand. The next run, `e860f5987f3c4a8a21ec9d28` on `56236fc2d`, whose changes from `8785d86e9` touch no component test of those packages other than one new test, passed all 1,279 component tests and left no container running. The burst of parallel container starts on this host, rather than the code, is the likely cause; the reason recorded by the failing tests was not captured.
- The local gate on the owner's workstation (2026-11-27, host load average between 15 and 36 from other sessions): on `6fb30a0d5` (branch `change/0182.S1-client-chosen-upload-secret`), runs `229ee6ff1c28573e3c0d576c` (static-first layout, 58 component failures at container start), `d7937ac97d1d46f246af4d4f` (serial layout, 14), and `6d38690532b3ce88285a189d` (serial layout, 52) failed only component tests, each at a Postgres or Redis container start or at the session reaper (`context deadline exceeded`, `the session's reaper was still not running`), while the unit, contract, and static tiers passed. `lenny-test gate --rerun-failed` runs `149c325f2df5add4d6d7f5bb` and `d6cb8e6ba4b1665b1a9788d1` passed most of the failed tests and failed the rest at the container start again. Run before it, `go test -tags component ./tests/component/stores/ ./tests/component/migrations/` on the host passed both packages.

## Gap

On the 4-vCPU runner, a burst of parallel container starts can take longer than 30 seconds, and the gate on `main` fails on a load failure that a rerun clears, which costs about an hour per rerun.

## Suggested resolution

Raise the Postgres start timeout to the 60 seconds the other containers use, or bound the number of containers a component package starts at once, and confirm on the next runs of the workflow that the timeout no longer recurs.
