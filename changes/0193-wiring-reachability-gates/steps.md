# Steps: 0193 Wiring reachability gates

## Validation owed

- The run time of each check on the owner's workstation with a warm build cache, against the 30-second budget of `tests/static/lint` and `tests/static/chart`, measured in the step that adds it. Under open decision O3 (a), a check past the budget moves to its own package in the same step.

## Steps

The steps follow the recommended answers to the open decisions. They land before the first M3 area starts, as the owner's approval of item D9 of the plan's retirement places them; the M3 sequencing step puts them in a milestone. Every step touches `tests/static/` and `tests/registers/`, and a step that changes `lenny-test validate` or the static tier's check table touches `cmd/lenny-test/`, so each takes the review of `.claude/rules/git-workflow.md`, "Review changes to the merge gate", over its diff before it merges, and its digest records the outcome.

### 0193.S1 Unreachable-surface detector
- status: Planned
- lanes: [non-specification, documentation]
- depends-on: []
- closes: []

WG-1 of `change.md`, under open decisions O1 and O3: stages 1 to 3 of G1 in `tests/static/lint` with the helper package `tests/static/lint/reachability`, the register `tests/registers/production-reachability.yaml` seeded from the run on the step's head, keyed by today's package paths and matched through `scripts/refactor/manifest`, and the removal of `ops_dead_code_test.go` into G1. Under O1 (a), the issues for the findings that no member change owns, filed in the same step. The unit fixtures and the static test of "Tests". The form check of the register in `lenny-test validate`. Then WG-5 in `TESTING.md`, the check list and the budget table, and the wiring-register section of `docs/testing/conventions.md`.

### 0193.S2 RPC bijection
- status: Planned
- lanes: [non-specification, documentation]
- depends-on: [0193.S1]
- closes: []

WG-2 of `change.md`: G2a over the services of `schemas/*.proto` in `tests/static/lint` with `tests/static/lint/rpcbijection`, the loader of `gatewaywiring` generalized to several packages, and the register `tests/registers/rpc-bijection.yaml`. The tests of "Tests". Then its paragraph in WG-5 of `TESTING.md`. It depends on 0193.S1, which writes the `TESTING.md` subsection and the register conventions it extends.

### 0193.S3 Default-values parity for the e2e overlay
- status: Planned
- lanes: [non-specification, documentation]
- depends-on: [0193.S1]
- closes: []

WG-3 of `change.md`, under open decisions O4 and O5: G6 in `tests/static/chart` and the register `tests/registers/e2e-overlay-divergences.yaml`, with the `mtls.enabled: false` row blocked on CHGWPOD-I1 and CHGWPOD-I3, and the issues of O4 (a) and O5 (a) filed under `GATE`. The tests of "Tests". Then its paragraph in WG-5 of `TESTING.md`, and the comment at the top of `tests/testinfra/kind/e2e-values.yaml` pointing to the register.

### 0193.S4 Test-double honesty
- status: Planned
- lanes: [non-specification, documentation]
- depends-on: [0193.S2]
- closes: []

WG-4 of `change.md`, under open decision O2: G10 in `tests/static/lint` and the register `tests/registers/test-double-honesty.yaml`. It depends on 0193.S2 for the type information of the production packages. The tests of "Tests". Then its paragraph in WG-5 of `TESTING.md`. Under O2 (b) the step is cancelled and an issue under `GATE` records G10.
