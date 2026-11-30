---
id: GATE-I30
status: open
kind: build-gap
severity: low
requirements: []
---

# The board counts the option bullets of an open decision as open decisions

## Specification

`changes/README.md`, "`decisions.md`": the section "Open decisions" holds "Questions waiting on the owner, each with its options and a recommendation". `count_open_decisions` in `scripts/changes/changes.py` counts "a list item (a numbered item or a bullet at the start of a line) or ... a data row of a Markdown table" in that section as one decision each.

## Evidence

- Open decision O16 of change 0175, written as a `###` heading with its options as bullets (a), (b), and (c), the form O15 used, makes `python3 scripts/changes/changes.py board` show 3 open decisions for 0175 in `changes/BOARD.md`, where one question is open (2026-11-29).
- The board showed 3 for 0175 while O15 alone was open, in commit `3b02a71fb`.

## Gap

An open decision written as a heading with its options as a list is counted once per option, so the board's "Open decisions" column overstates the questions waiting on the owner.

## Suggested resolution

Count a `###` or `####` heading in the section as one decision and skip the list items under it, or state in `changes/README.md` one form for an open decision that the counter reads.
