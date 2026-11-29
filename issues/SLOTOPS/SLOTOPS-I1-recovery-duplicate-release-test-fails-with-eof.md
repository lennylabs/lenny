---
id: SLOTOPS-I1
status: open
kind: test-gap
severity: low
requirements: []
---

# `TestRecoveryDuplicateReleaseAfterFlagDelete_spec_12_4` failed once with `EXISTS flag P: EOF` and passed on the same commit

## Specification

§5.2 **Post-recovery rehydration atomicity** and §12.4 Redis failure behavior: a session released again after the rebuild deleted its pod's flag seeds its own member, removes it, and reports removed with remaining 0.

## Evidence

- `pkg/gateway/core/session/slotcounter/recovery_test.go`, `TestRecoveryDuplicateReleaseAfterFlagDelete_spec_12_4`, reads the flag with `flagSet(t, e.cl, "P")` right after `e.up()` and a probe tick on the outage environment of `newOutageEnv`.
- Gate run `7d8683ae6ea2313dbc0272e7` on commit `3c835d447` (branch `change/0176.S3-periodic-writers-and-margin-ceiling`, image `lenny-gate:7d2b778c8f53`), unit tier: `recovery_test.go:470: EXISTS flag P: EOF`, the only unit failure. The branch does not touch the package; the restricted gate selected it as a direct importer of a changed package.
- `go test -count=5 -run '^TestRecoveryDuplicateReleaseAfterFlagDelete_spec_12_4$' ./pkg/gateway/core/session/slotcounter/` on the same commit, on the macOS host, on 2026-11-28: 5 of 5 passed. `lenny-test gate --rerun-failed` could not rerun it, because the same gate run also failed the static tier.

## Gap

The test fails intermittently, and the cause is not established. The failing read runs right after the simulated outage is restored, and an `EOF` from the Redis client is what a read over a connection the outage closed returns. Whether the test reads before the client has reconnected, or the product's client keeps a closed pooled connection after the restore, has not been checked.

## Suggested resolution

Confirm with `lenny-test stress --test TestRecoveryDuplicateReleaseAfterFlagDelete_spec_12_4 --runs 200` in the gate image. If the failure is the test's, have `flagSet` retry a connection error until the restored server answers, waiting for the event rather than a fixed time; if a pooled connection survives `up` closed in the product's client, file it as a product defect.
