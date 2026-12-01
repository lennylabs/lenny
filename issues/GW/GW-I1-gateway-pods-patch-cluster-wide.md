---
id: GW-I1
status: open
kind: build-gap
severity: medium
requirements: []
---

# The gateway's `pods` grant reaches every namespace, while §4.6.3 scopes it to the agent namespaces

## Specification

§4.6.3 (CRD Field Ownership and Write Boundaries), **Gateway ServiceAccount RBAC grants:**, lists among the gateway's required grants "`get`/`patch` on `Pods` in agent namespaces (`lenny-agents`, `lenny-agents-kata`) for the tenant-id label and the drain-request annotation".

## Evidence

- `charts/lenny/templates/gateway-deployment.yaml` defines the `ClusterRole` `lenny-gateway` with the rule `apiGroups: [""]`, `resources: ["pods"]`, `verbs: ["get", "list", "watch", "patch"]`.
- The same template binds that `ClusterRole` to the `lenny-gateway` ServiceAccount through the `ClusterRoleBinding` `lenny-gateway`, so the rule applies in every namespace of the cluster.
- Found by the review of open decision O28 of `changes/0145-session-isolation` on 2026-11-30.

## Gap

The gateway's ServiceAccount can patch the labels and annotations of any pod in any namespace, including the pods of `lenny-system` and of workloads outside Lenny, while the specification grants it `patch` on pods in the agent namespaces alone. The rule also carries `list` and `watch`, which §4.6.3 does not list. A compromised gateway can therefore relabel pods outside the agent namespaces, such as a label that a NetworkPolicy or a controller of another workload selects on.

## Suggested resolution

Move the `pods` rule out of the `ClusterRole` and bind it in each agent namespace with a `RoleBinding`, either to a `Role` in that namespace or to a `ClusterRole` bound per namespace, as the controllers' grants are scoped. Reconcile the verbs with §4.6.3: keep `list` and `watch` only if the specification is amended to state why the gateway needs them. Add a chart test that the rendered RBAC gives the gateway's ServiceAccount no `patch` on pods outside the agent namespaces.
