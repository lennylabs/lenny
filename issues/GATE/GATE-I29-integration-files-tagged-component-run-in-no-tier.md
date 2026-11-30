---
id: GATE-I29
status: open
kind: test-gap
severity: medium
requirements: []
---

# Five files under tests/integration carry the component build tag and run in no tier

## Specification

No specification page owns the merge gate, which `TESTING.md` ("Merge gate") and `.claude/rules/test-coverage.md` ("Gates") define; the issue is filed under `GATE`, the code `issues/README.md` ("Codes outside the specification") assigns to it. `.claude/rules/spec-driven-development.md` ("Test-driven"): "A behavior is not done until a test pins it to its spec section and that test passes."

## Evidence

- These files under `tests/integration/` start with `//go:build component`, while 172 other files of the package carry `//go:build integration` (two of them with an `&& linux` or `&& !linux` term) and two carry `//go:build smoke`: `ops_event_emission_test.go` (2 tests), `gateway_postgres_e2e_test.go` (2 tests), `pool_upgrade_journey_test.go` (4 tests), `gateway_redis_e2e_test.go` (2 tests), and `schema_migration_journey_test.go` (2 tests).
- `go vet -tags component ./tests/integration/` on `main` at `c620ee6d9` fails with `tests/integration/gateway_postgres_e2e_test.go:42:8: undefined: sharedDatabase`, because `sharedDatabase` is declared in `tests/integration/main_test.go`, which carries `//go:build integration`. The package does not compile under the component tag.
- `tierBuildTag` (`cmd/lenny-test/cmd_list_resolve.go`) builds the integration tier with the `integration` tag alone, which leaves the five files out, and `tierExtraTrees` (`cmd/lenny-test/tiers.go`) adds only `tests/testinfra/containers` and `cmd/lenny-ops` to the component tier, so the component tier never builds `tests/integration`.
- Found while building step 0182.S2 of change 0182 on 2026-11-29.

## Gap

The twelve tests in the five files are compiled by no tier and run in no gate, so a regression in the behavior they pin, such as the gateway's Postgres and Redis wiring, the operational event emission, the pool upgrade journey, and the schema migration journey, goes unreported. A tier selection that someday builds `tests/integration` with the component tag would fail to compile the package.

## Suggested resolution

Change the five files to `//go:build integration`, run them in the integration tier, and fix what they find. Add a static check that every `_test.go` file under `tests/<tier>/` carries that tier's build tag, so a file tagged for another tier is refused.
