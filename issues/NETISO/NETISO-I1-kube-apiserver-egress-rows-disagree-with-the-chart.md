---
id: NETISO-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: [F-13.2.26, F-13.2.27]
---

# The §13.2 kube-apiserver egress rows disagree with the chart on ports, on the admission webhooks, and on the controller's CIDR

## Specification

§13.2 Network Isolation: the Gateway, Warm Pool Controller / PoolScalingController, and `lenny-ops` rows name "kube-apiserver (TCP 443 ...)"; the **Admission Webhooks** row grants no kube-apiserver egress; the controller row names no CIDR.

## Evidence

- `charts/lenny/values.yaml` defines `kubeApiServerPorts` with 443 and 6443, and `charts/lenny/templates/system-network-policies.yaml` ranges over it in each kube-apiserver egress rule.
- The same template renders a kube-apiserver egress rule with `cidr: {{ .Values.kubeApiServerCIDR }}` in `allow-admission-webhooks`, `allow-controller-egress`, and `allow-pool-scaling-controller-egress`.
- `spec/13_security-model.md` still reads "kube-apiserver (TCP 443)" in the controller row, checked on 2026-11-30.
- BUILD-GAPS F-13.2.26 and F-13.2.27 record the defects, found by the review of proposal 0112 on 2026-10-31.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

A reviewer checking the rendered NetworkPolicies against §13.2 finds allows on port 6443 and from the webhook pods that no row names, and the controller rows' CIDR scoping is unstated.

## Suggested resolution

Awaits the NETISO area's M3 triage under v1 decision 9. The fix states `kubeApiServerPorts` and `kubeApiServerCIDR` in the §13.2 rows and adds the webhook row's kube-apiserver egress, or narrows the chart.
