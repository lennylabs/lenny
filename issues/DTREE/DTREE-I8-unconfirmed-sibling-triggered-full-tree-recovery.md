---
id: DTREE-I8
status: open
kind: question
severity: low
requirements: []
---

# An unconfirmed defect in which a sibling's failure triggers recovery of the whole delegation tree has no record outside the retired remediation plan

## Specification

§8.10 Delegation Tree Recovery.

## Evidence

- `gateway-runtime-comms-remediation.md` §10.2, under proposal 0092 ("Remaining work before approval (owner decision, 2026-10-12)"), asked the next confirming sweep to re-check two unconfirmed defects that a scratch file `late-pass-classification.md` listed: a crash report dropped on a terminal row, and a sibling-triggered full-tree recovery.
- The first was settled by proposal 0092 (CODE-4 item 22a): `BindResult.MarkCrashed` exists in `pkg/gateway/core/session/podsession/bindrequest.go` and `executor/podstream.go` calls it.
- No BUILD-GAPS entry, issue, or file in the tree describes the second, and `late-pass-classification.md` is not in the tree or the scratch directories, checked on 2026-11-30. The 0092 review log records the re-check as a review step rather than a deliverable.
- Changes 0166 (delegation) and 0175 (session lifecycle model) redesign tree recovery and the paused subtree.

## Gap

Whether the defect exists in the current tree is unknown, and the only record of it leaves with the plan.

## Suggested resolution

Confirm against the tree recovery that 0166 and 0175 design whether a failure of one child can start recovery of the whole tree. If it can, restate this issue as a build gap with evidence and place it in the change that owns tree recovery; if it cannot, close it as obsolete.
