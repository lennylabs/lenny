---
id: ALERTSLO-I2
status: open
kind: build-gap
severity: low
requirements: []
---

# The lock split-brain alert tests a counter with `> 0`, so it keeps firing after one event

## Specification

[§16.5](../../spec/16_observability.md#165-alerting-rules-and-slos) (Alerting Rules and SLOs): `OpsLockSplitBrainDetected` fires when "`lenny_ops_lock_split_brain_detected_total` incremented", with severity Critical. [§25.4](../../spec/25_agent-operability.md#254-the-lenny-ops-service) (The `lenny-ops` Service, **Remediation Coordination**, **Metrics**) defines `lenny_ops_lock_split_brain_detected_total` as a counter.

## Evidence

- `pkg/alerting/rules/rules.go` defines the rule with `Expr: lenny_ops_lock_split_brain_detected_total > 0`, and `docs/alerting/rules.yaml` carries the same expression.
- A counter keeps its value until the process restarts, so the expression stays true on the replica that counted the event.
- `docs/runbooks/ops-lock-split-brain.md` ends its verification with "the alert clears".
- Found while writing change 0184, 2026-11-30.

## Gap

After one split-brain, the critical alert stays firing until the `lenny-ops` replica that detected it restarts, so a second split-brain raises no new alert and the runbook's verification step cannot pass.

## Suggested resolution

Fire on an increase over a window, such as `increase(lenny_ops_lock_split_brain_detected_total[15m]) > 0`, in `pkg/alerting/rules/rules.go`, the regenerated `docs/alerting/rules.yaml`, and the §16.5 row, with a rule test. A change or a direct fix, as the owner decides.
