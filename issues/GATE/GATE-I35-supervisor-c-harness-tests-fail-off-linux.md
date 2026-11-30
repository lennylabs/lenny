---
id: GATE-I35
status: open
kind: test-gap
severity: low
requirements: []
---

# The runtime supervisor's C harness tests fail rather than skip off Linux

## Specification

`TESTING.md`, "Running the gate on macOS": "The runtime supervisor checks of the static tier build a Linux binary and skip on any other host". `tests/static/build/supervisor_binary_test.go`, `skipOffLinux`, skips those checks with a `blocked:` reason when `runtime.GOOS` is not `linux`, because the macOS linker rejects the freestanding flags.

## Evidence

- `tests/testinfra/supervisorbuild/harness_test.go`, `harnessBuild`, skips only when `make` or `cc` is missing from `PATH` (`supervisorbuild.CheckToolchain`), and otherwise builds the `harness` target of `supervisor/Makefile`, which builds the freestanding supervisor first.
- `go test -count=1 ./tests/testinfra/supervisorbuild/` on the owner's workstation (macOS 27.2, arm64, Apple clang 21.0.0) on 2026-11-30, at `a2a8515e4` with the branch `fix/gate-i34-sanitized-fuzz-required` applied, fails `TestRuntimeSupervisorCHarness_spec_4_7_10` and `TestRuntimeSupervisorBoundedFuzz_spec_28_5_3` with `clang: error: argument unused during compilation: '-fno-plt'` and the same error for `-no-pie`, from the build of `lenny-supervisor`. The branch does not touch that build.

## Gap

A unit-tier run on a macOS host, such as `lenny-test run` without `--container`, reports both tests as failed for a reason in the host's toolchain rather than in the supervisor, where the static tier's checks of the same sources skip with a `blocked:` reason. The tests run only in the gate container or on a Linux host.

## Suggested resolution

Skip both tests off Linux with a `blocked:` reason that names `lenny-test gate` or `lenny-test run --container`, as `skipOffLinux` does for the static tier's checks, and state the skip in `TESTING.md` beside the static tier's.
