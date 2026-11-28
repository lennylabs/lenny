# Decisions: 0181 Flaky test fixes and gate coverage across tiers

## Open decisions

### O2 Where the embedded-manifest check runs (GATE-I17)

`TestEmbeddedManifestsMatchDevProfileRender_spec_17_4` is a general documentation gate (`gateDocsFiles`), which the gate on `main` runs and the check before a code merge does not. On the host it always fails, because the host's helm renders differently from the helm `tests/gate/Dockerfile` pins.

- **(a) A generator check in the static tier.** Move the check to `tests/static`, where the static tier of the check before a code merge runs it in the gate image on every branch, and skip it with a `blocked:` reason outside the gate image when the host's `helm version` differs from the `HELM_VERSION` that `tests/gate/Dockerfile` pins, so a host run reports a skip rather than a failure. The rule texts stay as they are; `TESTING.md` and `.claude/rules/test-coverage.md` ("Documentation checks") already name a generator check as a kind of check.
- **(b) A rule.** Keep the check in the docs tier, and add to the v1 merge policy in `.claude/rules/git-workflow.md` that a branch that touches `charts/` or `pkg/embedded/manifests/` runs `lenny-test run --tier docs --container` before it merges. No code changes.
- **(c) (b) with the host skip of (a)**, so the host docs tier also stops reporting the check as one of its known failures.

Recommendation: (a). The check then runs in the gate image on every code merge without a step to remember, and the host docs tier drops to the 18 failures of GATE-I9.

### O3 Adopting coverage across tiers (GATE-I14)

Step 0181.S4 builds CV-1 to CV-4 and measures the time they add to the check before a code merge, under "Validation owed" in `steps.md`. Adopting it amends [0172 decision 9](../archive/2026-11-26-0172-gate-speed/decisions.md), under which `--cover` writes the unit run's profile, and the rule texts that say so: "v1 merge policy" in `.claude/rules/git-workflow.md` and the `lenny-test gate merge` item of "How to run" in `.claude/rules/test-coverage.md`.

- **(a) Adopt.** Merge 0181.S4, and edit the two rule texts and `changes/programs/v1.md` where they describe the profile, in the same step.
- **(b) Adopt behind a bound.** Merge 0181.S4 only if the measured addition is below a bound the owner sets, such as 10% of the check's wall time, and otherwise keep the waivers.
- **(c) Do not adopt.** Close GATE-I14 as declined, and keep waiving the floor for code that only the component tier reaches.

Recommendation: given after the measurement, in the step's digest and in this entry.

### O4 The coverage floor for the call sites of 0181.S5

`lenny-test coverage --diff main --threshold 0.80 --require-gate` on the profile of gate run `20b4ea9fa1e6343157d47925` (step 0181.S5, `975831960`) reads 13 of 24 changed lines (54.2%). The 11 uncovered lines are the calls of `terminateContainer` and `withDefaults` inside the fixtures that start or stop a container: the cleanup registrations of `StartRedis`, `StartMinIO`, `StartFakeGCS`, `finishPostgres`, and `RunPromtoolRuleTest`; `Redis.Stop`, `MinIO.Stop`, `Postgres.Stop`, and `SharedPostgres.Stop`; `terminateRedisCluster`; and the `withDefaults` call in `StartRedis`. The component tests reach them, and the profile measures the unit run alone (O3). `terminateContainer` and `RedisOptions.withDefaults`, which decide the bounds, are covered at 100%.

- **(a) Waive the floor for the 11 call sites** as wiring code, as the owner did for the call sites of the GATE-I18 retry ("RF-W: waive", 2026-11-27), and record the waiver in the step's digest.
- **(b) Add unit tests of the Stop methods and `terminateRedisCluster`** through a container that records the context `Terminate` receives, which covers 5 more lines (18 of 24, 75%), and waive the 6 cleanup registrations and the `withDefaults` call. The step then needs another gate run on its new head.
- **(c) Hold the step** until step 0181.S4 lands and O3 adopts coverage across tiers, so the component tests count toward the floor.

Recommendation: (a). The bound is a single constant applied by one function, both covered; the call sites pass a container along and decide nothing, and (b) still needs a waiver.

## Decisions

1. **The Postgres start timeout (GC-1, O1).** `PostgresOptions.withDefaults` raises the default `StartupTimeout` from 30 to 60 seconds, the bound of the MinIO and fake GCS fixtures, and `SharedPostgres` takes the same default through it. The timeout bounds each attempt of the retry `startContainer` runs while the session's reaper is not running (GATE-I18), so a start that waits for a stopped reaper keeps its full 60 seconds. The next runs of the gate-main workflow show whether the timeout recurs. Step 0181.S2 builds it and closes GATE-I16. The options not chosen were (b), keeping 30 seconds and bounding how many Postgres containers one test binary starts at once with a semaphore in `runPostgres`, and (c), both. Owner's answer to GC-1 on the M3 readiness decision page, answered in chat 2026-11-27, with the words "GC-1: (a)".
2. **The Redis start timeout and the container stop timeouts (GATE-I19).** The Redis fixture's default start timeout rises from 30 to 60 seconds, the bound of the Postgres, MinIO, and fake GCS fixtures, and the stop timeouts of `MinIO.Stop`, `Redis.Stop`, and the fixtures' cleanup terminations rise from 10 seconds to a bound a loaded Docker daemon meets, 30 seconds. The next runs of the gate-main workflow show whether the timeouts recur. Step 0181.S5 builds it and closes GATE-I19. The question was asked in chat on 2026-11-27, with the recommendation to add the step; the owner answered "GATE-I19: ok".
