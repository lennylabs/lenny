# Issues

This folder holds every known discrepancy that no change has finished: code, tests, or documentation that disagree with the specification, a specification that contradicts itself or is silent where it has to decide, and questions for the owner. Planned work is a step of a change under `changes/`, and it is not filed here.


## Layout

```text
issues/
  README.md                                 this file
  INDEX.md                                  generated: open issues by area, issues no change claims, and issues per change
  POOL/
    POOL-I12-pod-set-label-not-immutable.md
  closed/
    POOL/
      POOL-I3-claim-ignores-revision.md
```

An issue lives under the code of the specification page that owns the requirement in question. Page codes survive any reorganization of the specification, so the folders never move. An issue is named `<CODE>-I<n>-<slug>.md`, and numbers are never reused within a code.

## Codes outside the specification

A reserved issue code belongs to no specification page. It holds the issues about a part of the repository that a document outside `spec/` defines. `specshift ref check` refuses a page code that equals a reserved code or differs from one by a one-letter suffix, and `ReservedCodes` in `scripts/specshift/ref/registry.go` lists the reserved codes.

| Code | Owns the issues about |
|:--|:--|
| `GATE` | The merge gate and the test harness: `lenny-test` under `cmd/lenny-test`, the checks of each tier, and the gate registers under `tests/registers/`, which `TESTING.md` and `.claude/rules/test-coverage.md` define. |

An issue under a reserved code names no requirement, so its `requirements` list is empty.

## Moving an issue

An issue filed under a code that does not own it moves to the code that does and takes that code's next number. The commit that moves it writes a record under `closed/<old code>/` with the old identifier, `status: closed`, `closed: duplicate`, and `closed-by` naming the new identifier, so the old identifier still resolves and its number is not reused. The moved record states the identifier it was filed under. Every reference to the old identifier outside the historical records is updated in the same commit.

## Front matter

```yaml
---
id: POOL-I12
status: open            # open | planned | closed
kind: build-gap         # build-gap | test-gap | doc-gap | spec-defect | question
severity: medium        # critical | high | medium | low
requirements: [POOL-R5, KLABEL-R2]
change: 0113.S4         # the change step that will close it; set when status is planned
closed: fixed           # fixed | obsolete | duplicate | declined; set when status is closed
closed-by: 0113.S4      # the step, the design, or the issue that closed it
legacy: F-4.6.1.12      # the identifier in BUILD-GAPS.md or TEST-GAPS.md, for a migrated finding
---
```

The body has four headings: Specification (the requirement text, quoted), Evidence (file references), Gap, and Suggested resolution.

## Lifecycle

- An issue is filed `open`.
- It becomes `planned` when a change step lists it under `closes`. The step sets the `change` field.
- It becomes `closed` when that step lands, or when triage finds it obsolete or a duplicate, or when the owner declines it. The commit that closes it sets `closed` and `closed-by`, and moves the file to `closed/` under the same code.
- An issue that an exception register under `tests/registers/` names as a `blocker:` closes only after that register entry is removed or re-pointed, because `lenny-test validate` fails an entry whose blocker is closed and runs only in the static tier, which a records branch does not run. `python3 scripts/changes/changes.py check` refuses an issue record with `status: closed`, or a record under `issues/closed/`, while a `blocker:` in a YAML file under `tests/registers/` names its identifier, and the refusal names the issue record and the register file, line, and entry subject.

## Migration from the gap records

`BUILD-GAPS.md`, `TEST-GAPS.md`, and `PROPOSAL-QUEUE.md` stay frozen at the root until the triage of decision 14 of the v1 program (`changes/programs/v1.md`) deletes them, which states the rule. A finding that a design removes or settles is filed directly in `closed/` as `obsolete`, with `closed-by` naming the design's change. A finding that survives is filed `open` under the code that owns its requirement, with `legacy` set; when one fix closes several findings, one issue carries them and `legacy` lists them, as in `legacy: [F-4.6.1.12, T-4.6.3]`. An issue that the triage defers carries `v1: deferred` in its front matter.

## Severity

The triage of decision 14 assesses each issue's severity on this scale.

- **critical**: in the default configuration, data crosses a tenant boundary, data is lost, or a caller who is not authenticated can act.
- **high**: a security, isolation, or data-integrity requirement does not hold, data is lost or corrupted, or a required behavior is missing on a path that a deployment uses in normal operation.
- **medium**: a required behavior is wrong or missing on a path that is less common, or a workaround exists.
- **low**: a gap in documentation, naming, observability, or records that changes no behavior.

A test gap takes the severity of the defect it would let through undetected, one level lower, because the behavior may hold today.
