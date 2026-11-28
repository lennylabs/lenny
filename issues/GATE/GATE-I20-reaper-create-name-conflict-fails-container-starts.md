---
id: GATE-I20
status: open
kind: test-gap
severity: medium
requirements: []
---

# Container starts fail when the session's reaper name is already in use at create

## Specification

None: the defect is in the test infrastructure, `tests/testinfra/containers`, and in the testcontainers-go module it uses. The issue is filed under `GATE`, as GATE-I18 is for the reaper of the session in another state.

## Evidence

- Three local runs of `lenny-test gate --tier static,unit,component,contract --cover` on the branch `change/0181.S5-redis-start-and-stop-timeouts` (2026-11-27 and 2026-11-28) failed component tests at a container start with the same error: `create container: reaper: new reaper: run container: container create: Error response from daemon: Conflict. The container name "/reaper_<session ID>" is already in use by container "<id>". You have to remove (or rename) that container to be able to reuse that name.`
  - Run `3de5a71f997941956311b128` on `75f2f7935`: `TestProdSourceCredentialPoolLoad_spec_25_6` (`tests/component/stores`), at `StartPostgres`, after 57 seconds.
  - Run `8909210933119620c31a7dd7` on `512b339df`: `TestOpsEventStreamPollResolvesCursorBeyondDefaultStreamLength` (`tests/component/eventstream`) at `StartRedis`, `TestReconcilerExcludesPartialManifestRotation` (`tests/component/legalholdreconciler`) at `StartPostgres`, and `TestBudgetScriptsSentinelAndTTLRulesOnRealRedis_spec_8_3` (`tests/component/treebudget`) at `StartRedis`. The host slept during this run, and 30 other tests failed at Docker API calls past their deadlines.
  - Run `c27c66174688f9fb3873721e` on `975831960`: `TestTerminalWriterCellsOnPostgres_spec_7_2/lenny/cancel_session` (`tests/component/lifecycle`), at `StartPostgres`, after 57 seconds.
- The commits differ only in records merged from `main`, so the tests ran the same code in each run. Gate run `20b4ea9fa1e6343157d47925` on `975831960` passed every component test, these among them, and `lenny-test run --container --pkg tests/testinfra/containers --tier component`, which runs the same 33 packages, passed every test on the branch (run `77bf0895206e489f14374bec`) and on `main` `50d1955ad` (run `5d4a215536fef7ea1d9a550a`) on 2026-11-28. The failure is a flaky failure that a run on the same code does not reproduce.
- In testcontainers-go v0.42.0, the version in `go.mod`, `reaperSpawner.reuseOrCreate` looks the reaper up by its session labels and creates one named `reaper_<session ID>` when the lookup finds none. `retryError` treats a name conflict at create as retryable, and the retry runs until the start's context ends, which is why each failure took the 57 to 60 seconds of the start timeout. A name conflict that lasts that long means that Docker holds the name for a container that the label lookup does not return during the retry, such as a create of another test binary of the same session that has not finished on a slow daemon.
- `startContainer` in `tests/testinfra/containers/reaper.go` retries a start only while the error names a reaper found in a state other than running (GATE-I18), so a name conflict at create is final.
- After these runs the host held 8 reaper containers of other sessions in the `created` state, which a create that finished after its caller gave up leaves behind, and about 1,000 other containers in the `created` state from test runs of earlier sessions.

## Gap

A component test binary that starts its first container while the session's reaper name is held by a container the lookup does not return fails that start after the whole start timeout, and the gate fails on a test the branch does not touch.

## Suggested resolution

Confirm the cause with the Docker daemon's events for the reaper name during a failing run. When testcontainers-go releases pull request 3868 (GATE-I18), check whether it covers a name conflict at create. If it does not, retry a start in `startContainer` while the error is a name conflict for the session's reaper, with a test that holds the name with a container whose labels the lookup does not match.
