---
id: GATE-I21
status: open
kind: test-gap
severity: medium
requirements: []
---

# The gate verdict keeps no output of a package that fails outside a test

## Specification

None: the defect is in the merge gate, `cmd/lenny-test`. The issue is filed under `GATE`.

## Evidence

- Three local runs of `lenny-test gate --tier static,unit,component,contract --cover` on the branch `change/0181.S5-redis-start-and-stop-timeouts` recorded `tests/component/stores` under `package_failures`, "a build or setup failure, a failure with no failed test, or a test binary that exited, panicked, or timed out before its tests ended": run `3de5a71f997941956311b128` on `75f2f7935` (2026-11-27), with one failed test of the package, `TestProdSourceCredentialPoolLoad_spec_25_6` (GATE-I20); run `8909210933119620c31a7dd7` on `512b339df` (2026-11-28, with the host asleep during the run); and run `c27c66174688f9fb3873721e` on `975831960` (2026-11-28), with no failed test of the package. Each run counted fewer component tests than a run in which the package passed: 2,329, 2,021, and 2,085 against 2,409.
- On the same code, the package passed: `lenny-test run --container --pkg tests/component/stores --tier component --rdeps-depth 0` runs `c34ba52298f02918cfda8907` (the branch, 256 s) and `6a3bba71801e8931cd5b0c8f` (`main` `50d1955ad`, 296 s); `lenny-test run --container --pkg tests/testinfra/containers --tier component`, which runs the gate's 33 packages, runs `77bf0895206e489f14374bec` (the branch) and `5d4a215536fef7ea1d9a550a` (`main`); and gate run `20b4ea9fa1e6343157d47925` on `975831960`, which passed 2,406 component tests.
- `parseGoTestJSON` in `cmd/lenny-test/gotest_json.go` marks a package broken when a line of its output starts with `panic: ` or when a test started and never ended, and keeps the tail of the output that is not a test event in `tierResult.RawOut`. The gate verdict records the package name under `package_failures` and keeps neither the panic line nor that tail, so the cause of the three failures above cannot be read from the runs. The component tier runs each test binary with `-timeout=600s` (`tierComponentTimeout`), and a binary that reaches it prints `panic: test timed out after 10m0s`, which is one cause that matches the evidence.
- `lenny-test gate --rerun-failed` refuses a run with a package failure and asks for a new gate run, so each of these failures cost a full gate run.

## Gap

A gate run that fails on a package outside a test records no output that says why, so the failure cannot be diagnosed or filed by cause, and the next step is a whole new gate run.

## Suggested resolution

Record in the gate verdict, for each package under `package_failures`, the line that marked it broken (the `panic:` line, or the names of the tests that started and never ended) and the tail of its output. Then file the cause of the `tests/component/stores` failures under the code it belongs to.
