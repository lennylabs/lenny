---
id: GATE-I33
status: closed
kind: build-gap
severity: high
requirements: []
closed: fixed
closed-by: fix/gate-main-asan-mmap
---

# The gate-main runner's address randomization stops the sanitized supervisor fuzz driver

## Specification

`.claude/rules/git-workflow.md`, "The gate on `main`": the workflow `.github/workflows/gate-main.yml` runs `lenny-test gate` on `main` in the gate container on a GitHub-hosted runner, the scheduled run every Monday is a full run, and a branch merges only when the latest finished full run passed or its failure has been fixed or reverted. `supervisor/Makefile`, target `$(OUT)/fuzz`: the fuzz driver is built with `-fsanitize=address,undefined -fno-sanitize-recover=all` when a trivial program built with those options links and runs, and with stack protection otherwise.

## Evidence

- Gate-main workflow run 46420183848, the first full run (event `schedule`, head `28379e757`, gate run `a7a61cdac9362287bfbd7244`), failed in the unit tier on `TestRuntimeSupervisorBoundedFuzz_spec_28_5_3/parser` in `tests/testinfra/supervisorbuild/harness_test.go` after 0.12 s with `fuzz parser: exit -1, <nil>`, and output that holds only repeated `AddressSanitizer:DEADLYSIGNAL` lines. No other test failed, and the `walker` subtest of the same test, which runs the same driver binary, passed. Selected runs had not reached the package, so this was its first run on a GitHub-hosted runner.
- `runBounded` in the same file returns an exit code of -1 with a nil error when `ExitError.ExitCode` reports -1, which is the case for a process that a signal ended; a timeout returns the context's error instead. The driver therefore died of a signal before the parser loop reported anything.
- The runner was `ubuntu-26.04`, image version `20261122.9.1` (Ubuntu 26.04.1 LTS), on Azure. The run log does not print `vm.mmap_rnd_bits`, so the kernel value is inferred, and the fix logs it before changing it.
- The gate image (`tests/gate/Dockerfile`, base `python:3.12.12-bookworm`) supplies `cc` as Debian's GCC 12.2.0 (`12.2.0-14+deb12u1`) with `libasan8` and `libubsan1` at the same version, as `gcc --version` and `dpkg -l` print in the image built from that Dockerfile on the owner's workstation (tag `7d2b778c8f53`, the tag the run built; the workstation's image is the arm64 build of the same digest-pinned base index, and the runner builds the amd64 one). The image holds no clang.
- On x86-64, AddressSanitizer runtimes taken from LLVM before commit `fb77ca05ffb4` ("ASan: move allocator base to avoid conflict with high-entropy ASLR for x86-64 Linux", review D148280, 2023-04-13) fail at random on a kernel whose `vm.mmap_rnd_bits` is above 28, with an endless series of `AddressSanitizer:DEADLYSIGNAL` lines or a segmentation fault at start; the failure depends on where the randomized layout places the program, so the same binary can run once and fail the next time. actions/runner-images issue 9491 (checked 2026-11-30) records the failure on its Ubuntu runners with clang 14 and with GCC's sanitizers, inside containers as well as on the host, a kernel that boots with `vm.mmap_rnd_bits = 32`, and the workaround `sudo sysctl vm.mmap_rnd_bits=28` on the host. GCC 12's `libsanitizer` was imported from LLVM before that commit.
- The runner image sets the workaround by appending `vm.mmap_rnd_bits=28` to `/etc/sysctl.conf` in `images/ubuntu/scripts/build/configure-environment.sh` at tag `ubuntu26/20261122.9`, which the 26.04 template runs. actions/runner-images issue 15108 (open, checked 2026-11-30) reports that Ubuntu 26.04 no longer applies `/etc/sysctl.conf` at boot, because the `/etc/sysctl.d/99-sysctl.conf` link to it is gone, and names `vm.mmap_rnd_bits` as probably affected; pull request 15146 moves the settings to a `sysctl.d` drop-in and has not merged. The kernel therefore keeps its larger default on the run's image.
- The Makefile's sanitizer check (`$(OUT)/.sancheck`) ran a sanitized trivial program successfully in the same run, since the driver was built with the sanitizers, which fits a failure that depends on the layout of each process.

## Gap

Every gate-main run that reaches `tests/testinfra/supervisorbuild`, which each full run does, can fail on the fuzz driver for a reason in the runner's kernel setting rather than in the change under test, so `main` reads red and merges are blocked. A local x86-64 Linux host whose kernel sets `vm.mmap_rnd_bits` above 28 meets the same failure. The Makefile's sanitizer check runs a sanitized program on the same kernel and can fail the same way, and when it fails the driver is built without the sanitizers and the test passes without them; GATE-I34 records that fallback. Lowering the setting also makes the sanitized build the one the runner builds.

## Suggested resolution

The workflow logs `vm.mmap_rnd_bits`, which only root can read, sets it to 28 on the runner before it runs the gate when the setting exists and is greater, and logs the value the gate runs with, beside the step that GATE-I31 added. Branch `fix/gate-main-asan-mmap` adds that step and documents it in TESTING.md (§20.8.1 and the gate container's options). The issue closes when a run of the gate-main workflow on a commit with the step logs a value above 28 before the step and 28 after it, and a full run on such a commit passes. When the step logs a value of 28 or less before it changes anything, the diagnosis does not hold and the issue stays open. A selected run logs the value before the next scheduled full run does. Moving the gate image to a toolchain whose sanitizer runtime carries the upstream fix would remove the dependency on the host setting, and is a separate decision that changes the image's pins.

## Resolution

Branch `fix/gate-main-asan-mmap` merged as `a2a8515e4`. Gate-main workflow run 46466368787, a full run on `a2a8515e4` started by hand, logged `vm.mmap_rnd_bits = 32` before the step and `vm.mmap_rnd_bits = 28 for the gate` after it, and passed every tier it ran: static 26, unit 27,887, component 2,614, contract 958, integration 897, and docs 88 tests passed, where the full run 46420183848 on `28379e757` had failed only on `TestRuntimeSupervisorBoundedFuzz_spec_28_5_3/parser`. The selected run 46466363184 on the same commit also passed.
