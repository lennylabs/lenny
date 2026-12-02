---
id: GATE-I44
status: closed
kind: test-gap
severity: medium
requirements: []
closed: fixed
closed-by: fix/gate-i44-formal-run-cleanup
---

# An interrupted run of a formal model leaves its TLC state on the disk

## Specification

`.claude/rules/working-practices.md`, "The owner's workstation": a formal model runs under the lock on the owner's laptop for at most one hour, and an agent cleans only Lenny's files.

## Evidence

- Each `tests/formal/*/run.sh` creates a work directory with `mktemp -d`, points TLC's `-metadir` at `$work/states`, and removes the directory with `rm -rf "$work"` after TLC returns. No `trap` removes it when the script is interrupted, and `grep -l trap tests/formal/*/run.sh` finds nothing.
- On 2026-12-01 the runs of the erasure model for revision 4.1 of the budget-data erasure redesign filled the disk ("java.io.IOException: No space left on device"). Directories left by earlier interrupted runs held 24 GB and 49 GB of TLC state under the user's temporary directory, and one run's state reached 43 GB. An agent removed the stale directories after confirming with `lsof` that no process held them, which freed about 116 GB.
- A configuration that runs close to the one-hour limit writes tens of gigabytes of state, and a run stopped at the limit is interrupted by design.

## Gap

A run stopped by the one-hour limit, a lock-holder's timeout, or a killed shell leaves its TLC state behind. The state grows until the disk fills, and other runs and builds on the workstation then fail.

## Suggested resolution

Add `trap 'rm -rf "$work"' EXIT INT TERM` after each `mktemp -d` in `tests/formal/*/run.sh`, and have each script refuse to start when the volume holding the temporary directory has less free space than a stated amount, such as 100 GB. The models are run ad hoc and belong to no gate, so the change lands as a plain commit.

## Resolution

Branch `fix/gate-i44-formal-run-cleanup` edits each TLC runner, `tests/formal/{auditchain,erasuretombstones,lockrecovery,sessionlifecycle,tokenconcurrency,uploadtokens}/run.sh`. The Alloy runner of `tests/formal/tokens` makes no work directory and is unchanged.

- Right after its `mktemp -d`, each runner sets `trap 'rm -rf "$work"' EXIT`, and traps INT and TERM with an `exit` (130 and 143), which runs the EXIT trap. The suggested `trap 'rm -rf "$work"' EXIT INT TERM` would remove the directory on INT or TERM and then let the shell go on, so a run of `all` would start the next configuration after the operator stopped it; the exiting traps stop the run instead.
- In `lockrecovery`, TLC runs in the background under a watchdog, and a non-interactive shell starts a background job with INT ignored, so stopping the shell left the JVM writing. Its INT and TERM traps first call `stop_run`, which stops and waits for the JVM and the watchdog before the EXIT trap removes the directory.
- On the host, each runner refuses to start when the volume holding the directory a probe `mktemp -d` makes has less than `TLC_MIN_FREE_GB` GiB free (default 100), and names the free space and the threshold. It measures the probe because macOS `mktemp -d` did not follow a `TMPDIR` override in the check below. A value of `TLC_MIN_FREE_GB` that is not a whole number exits 2.

Checks on 2026-12-01, without running TLC: `bash -n` and `sh -n` pass on every runner. With `TLC_MIN_FREE_GB=100000`, each of the six runners refused with "the volume holding /var/folders/…/T has 307 GiB free, under the threshold of 100000 GiB (TLC_MIN_FREE_GB)" and exit 1, and with `TLC_MIN_FREE_GB=abc` each exited 2. With a stub `TLC_JAVA` that writes into the work directory and sleeps, a TERM to the runner of `lockrecovery`, `erasuretombstones`, and `auditchain` exited 143, removed the work directory, and left no stub process. Each model's README states the cleanup and the threshold.
