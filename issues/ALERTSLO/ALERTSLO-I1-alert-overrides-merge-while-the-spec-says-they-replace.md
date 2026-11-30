---
id: ALERTSLO-I1
status: open
kind: spec-defect
severity: low
requirements: []
---

# A bundled-rule override merges into the rule, while §25.13 and the chart's values comment say it replaces the rule

## Specification

§25.13 (agent operability, alerting), **Override individual rules**: "`monitoring.alertOverrides` accepts a map of rule name → custom rule definition. The custom rule replaces the bundled one in the rendered manifest", with an example that sets `severity` at the top level of the entry.

## Evidence

- `charts/lenny/templates/prometheusrule.yaml` merges each override over the bundled rule with `mergeOverwrite (deepCopy .) $clean`, so a field the entry leaves out keeps its bundled value, and an entry that sets only `for` changes only the duration.
- The comment above `alertOverrides` in `charts/lenny/values.yaml` says an entry "supplies a full rule definition that replaces the bundled rule", and its example, like the spec's, sets `severity:` at the top level, where a rendered rule carries it under `labels`, so the merged rule keeps its bundled severity label and gains an unknown top-level key.
- Step 0180.S3 of change 0180 documents `monitoring.alertOverrides.AuditRetentionHeld.for` as the way to change the `AuditRetentionHeld` duration (decision 17), which depends on the merge. Found on 2026-11-29 while building that decision.

## Gap

An operator who follows the specification or the values comment writes a full rule, which works, or expects a partial entry to drop the bundled fields, which it does not; one who copies the example's top-level `severity` does not change the rule's severity.

## Suggested resolution

State the merge in §25.13 and in the values comment, and move `severity` under `labels` in both examples, through a change; or make the template replace the rule and document a full entry for `AuditRetentionHeld`.
