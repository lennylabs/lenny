---
id: GATE-I45
status: open
kind: doc-gap
severity: low
requirements: []
---

# The change records hold 495 broken links, and no check fails on a new one

## Specification

`changes/README.md`, "Gates": "Links and identifiers resolve, and no link targets a heading on another page." The same file states that `changes/` is outside the domain of the gates, and its "Helpers" table names `python3 scripts/changes/changes.py links`, which lists the broken links under `changes/` or only those missing from a baseline written with `--write-baseline`.

## Evidence

`python3 scripts/changes/changes.py links`, run on `main` at commit `125addf3f` on 2026-12-01, reports 495 broken links: 491 to a file that does not exist and 4 to an anchor that does not exist.

| Location | File links | Anchor links |
|:--|--:|--:|
| `changes/archive/2026-11-16-0115-spec-structure/evidence/spike/proposed/`, the proposed specification tree of the spike of change 0115, whose links point at pages the spike did not write | 479 | 3 |
| `changes/archive/2026-11-19-0160-cli-session-new-starts/` (`change.md` and `decisions.md`, each linking the closed issue `CLIINST-I1` at its old path under `issues/CLIINST/`) | 2 | 0 |
| `changes/0117-gateway-package-layout/digests/` (`0117.S1-S2.md`, `0117.S4.md`, and `0117.S7.md`, each linking `../../interfaces/gateway-seams.md` twice) | 6 | 0 |
| `changes/0136-placement/change.md` (`17_deployment-topology.md` twice, and the anchor `#1710-placement`) | 2 | 1 |
| `changes/0119-agent-runtimes-only/` (`../../BUILD-PLAN.md` in `change.md`, `../../ROADMAP.md` in `decisions.md`) | 2 | 0 |
| Total | 491 | 4 |

The links run printed no row for any other change. No gate runs `changes.py links`: the static tier runs `check`, `board --check`, and `status-page --check`, and `scripts/changes/test_changes.py` tests the command's baseline mode on a fixture.

The owner accepted filing these pre-existing broken links as one issue on 2026-12-01, with the words "5: ok", in the same answer that settled where a decision affecting two changes is recorded (`.claude/rules/working-practices.md`, "Maintenance").

## Gap

A link in a change record that points at a moved or removed file, or at a renamed heading, is not detected, so a reader who follows it reaches nothing. The 495 existing broken links also hide any new one in the command's output.

## Suggested resolution

Fix the links in the unfinished changes (0117, 0119, and 0136) in one records-only commit, pointing each at the file or heading that now holds the content. In the same commit, rewrite the two links of the archived change 0160 to `issues/closed/CLIINST/`, because a link that a later move broke is the one edit an archived record allows (`.claude/rules/spec-driven-development.md`, "A finished record is not edited"). The spike tree of change 0115 is otherwise not edited, so its broken links stay: either exclude the spike tree of change 0115 from `changes.py links` as evidence that records a proposed tree, or record the remaining links in a baseline with `python3 scripts/changes/changes.py links --write-baseline <file>`. Then add `changes.py links --baseline <file>` to the records checks, so that a new broken link fails.
