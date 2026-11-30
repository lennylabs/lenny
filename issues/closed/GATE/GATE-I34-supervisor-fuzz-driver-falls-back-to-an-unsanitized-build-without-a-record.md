---
id: GATE-I34
status: closed
kind: test-gap
severity: low
requirements: []
closed: fixed
closed-by: fix/gate-i34-sanitized-fuzz-required
---

# The supervisor fuzz driver falls back to an unsanitized build without a record

## Specification

`tests/testinfra/supervisorbuild/harness_test.go`, the doc comment of `TestRuntimeSupervisorBoundedFuzz_spec_28_5_3`: "The driver is built with the address and undefined-behaviour sanitizers where the toolchain runs them." `supervisor/Makefile`, target `$(OUT)/fuzz`: the driver is built with `-fsanitize=address,undefined -fno-sanitize-recover=all` when a trivial program built with those options links and runs, and with `-fstack-protector-strong -D_FORTIFY_SOURCE=2` otherwise.

## Evidence

- `supervisor/Makefile`, target `$(OUT)/fuzz`: the sanitizer check builds and runs `$(OUT)/.sancheck`, and any failure of either selects the fallback flags. The build prints the compile command it runs, and the test does not read that output.
- `TestRuntimeSupervisorBoundedFuzz_spec_28_5_3` checks only the driver's exit code and output, so a run of the unsanitized driver passes like a run of the sanitized one, and the gate's verdict does not record which build ran.
- GATE-I33: on an x86-64 kernel whose `vm.mmap_rnd_bits` is above 28, the gate image's GCC 12 sanitizer runtime can fail to start depending on the layout of each process. The sanitizer check runs on the same kernel, so it can fail on a host where the toolchain does run the sanitizers, and the driver is then built without them. The gate image's toolchain carries `libasan8` and `libubsan1`, so the fallback is never expected in the gate container.
- The merge-gate review of branch `fix/gate-main-asan-mmap` (2026-11-30) raised this finding in both its general and its security review.

## Gap

A memory-safety defect in the supervisor's parser or sweep walker that only the sanitizers detect passes the gate on any run in which the sanitizer check failed, and nothing reports that the run tested less. GATE-I33's workflow step lowers the chance on the gate-main runner; a local Linux host with a larger setting, or any other cause of a failed check, still reaches the fallback.

## Suggested resolution

This needs the owner's decision on how strict the gate is about the sanitized build. The options:

1. Record and require (recommended). The fuzz target writes the flag set it chose next to the driver, the test logs it, and the test fails when it runs in the gate image (`LENNY_GATE_IMAGE` set) and the fallback was chosen. Outside the gate image the fallback stays allowed and is logged.
2. Record only. The fuzz target writes the flag set it chose, and the test logs it without failing.
3. Keep the current behavior and close the issue as declined.

## Resolution

The owner chose option 1 in chat on 2026-11-30, "LS-17 and GS-26: go with your recommendation", where GS-26 is this issue on the M3 readiness decision page.

Branch `fix/gate-i34-sanitized-fuzz-required` makes the fuzz target of `supervisor/Makefile` write the flag set it chose to `$(OUT)/fuzz.flags` once the driver links, and keep the sanitizer check's output in `$(OUT)/fuzz.sancheck.log` when the check fails. `ReadFuzzBuild` and `RequireSanitizedFuzz` in `tests/testinfra/supervisorbuild/fuzzbuild.go` read that record. `TestRuntimeSupervisorBoundedFuzz_spec_28_5_3` fails when the record is missing or empty, logs the flag set, and fails when `LENNY_GATE_IMAGE` is set and the build chose the fallback, printing the check's output. `lenny-test gate`, `lenny-test gate --rerun-failed`, and `lenny-test run --container` set that variable in every container of the gate image (`gateDockerRunArgs` in `cmd/lenny-test/cmd_gate.go`). Outside the gate image the fallback is allowed and logged. `TESTING.md` describes the record and the check beside the gate container's options.
