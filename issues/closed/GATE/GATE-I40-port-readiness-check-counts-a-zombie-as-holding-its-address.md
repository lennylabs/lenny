---
id: GATE-I40
status: closed
kind: test-gap
severity: low
requirements: []
closed: fixed
closed-by: 06701f9d0
legacy: T-17.4.49
---

# The subprocess readiness check counted a zombie process as owning its address

## Specification

None. The test harness is outside the specification; `TESTING.md` and `.claude/rules/test-coverage.md` define it.

## Evidence

- TEST-GAPS T-17.4.49 recorded the gap, and it still reads OPEN there.
- Commit `06701f9d0` ("ports: read an exited, unreaped child as not holding its address", 2026-11-17) fixed it in `tests/testinfra/ports`.

## Gap

Under load, a harness start that lost its address could return a process that was not serving.

## Suggested resolution

Fixed by commit `06701f9d0`. Filed closed on 2026-11-30 so the open gap-record entry resolves to its fix.
