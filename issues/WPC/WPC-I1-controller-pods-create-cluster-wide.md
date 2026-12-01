---
id: WPC-I1
status: open
kind: build-gap
severity: medium
requirements: []
---

# The controller's `pods` grant, `create` included, reaches every namespace

## Specification

§4.6.3 (CRD Field Ownership and Write Boundaries) states the write boundaries of each controller ServiceAccount, and §17.2 places agent pods in the namespaces that `agentNamespaces` declares. §10.3 (mTLS PKI), **CA rotation procedure**, keeps the CA's private key in the `lenny-mtls-ca` Secret of the release namespace.

## Evidence

- `charts/lenny/templates/controller-rbac.yaml` defines the `ClusterRole` `lenny-controller` with the rule `apiGroups: [""]`, `resources: ["pods"]`, `verbs: ["get", "list", "watch", "create", "patch", "delete"]`, and binds it to the `lenny-controller` ServiceAccount through a `ClusterRoleBinding`, so the rule applies in every namespace.
- `charts/lenny/templates/mtls-pki.yaml` stores the key of `lenny-mtls-ca` in the Secret `lenny-mtls-ca` in the release namespace.
- Found by the adversarial security review of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) on 2026-11-30 (finding 10), next to [GW-I1](../GW/GW-I1-gateway-pods-patch-cluster-wide.md), which records the same scope for the gateway's `patch`.

## Gap

The controller only creates agent pods in the agent namespaces, but its ServiceAccount can create a pod in any namespace, the release namespace included. A pod created there can mount any Secret of that namespace, so a compromised controller can read the `lenny-mtls-ca` key and mint any identity of the `mtls.enabled` PKI, the gateway's included, and can run workloads outside the agent namespaces.

## Suggested resolution

Bind the `pods` rule, and the `pods/status` rule beside it, in each agent namespace with a `RoleBinding`, as GW-I1 suggests for the gateway, and keep cluster-wide only the verbs a cluster-wide informer needs (`get`, `list`, and `watch`). State the scope in §4.6.3. Add a chart test that the rendered RBAC gives the controller's ServiceAccount no `create` on pods outside the agent namespaces. Open decision O8 of 0189 weighs this grant when it compares a signer key in the controller with the access the controller already has.
