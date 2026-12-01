---
id: GATE-I44
status: open
kind: test-gap
severity: medium
requirements: []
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
