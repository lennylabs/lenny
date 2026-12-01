---
id: KADMIT-I2
status: open
kind: build-gap
severity: medium
requirements: []
---

# The label-immutability webhook names the gateway and controller ServiceAccounts in `lenny-system`

## Specification

§25.4 (The `lenny-ops` Service): "All resources live in the `{Release.Namespace}` namespace (default `lenny-system`); the chart is parameterized for namespace overrides via standard Helm `--namespace` and `Release.Namespace` substitution." §5.2 (Pool Configuration and Execution Modes), **Kubernetes layer (admission webhook):**, has the `lenny-tenant-label-immutability` webhook permit the privileged label transitions only to the gateway and the controller.

## Evidence

- `pkg/admission/label_immutability/label_immutability.go` defines `GatewayServiceAccount` as `system:serviceaccount:lenny-system:lenny-gateway`, `WarmPoolControllerSA` as `system:serviceaccount:lenny-system:lenny-controller`, and `PoolScalingControllerSA` as `system:serviceaccount:lenny-system:lenny-pool-scaling-controller`, and authorizes the privileged transitions by comparing the request's username with them.
- §4.6.3 (CRD Field Ownership and Write Boundaries), **Gateway ServiceAccount RBAC grants:**, also spells the gateway's ServiceAccount as `system:serviceaccount:lenny-system:lenny-gateway`.
- Found by the adversarial general review of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) on 2026-11-30 (finding M4).

## Gap

In a release installed into any namespace other than `lenny-system`, the gateway's and the controller's usernames carry that namespace, so the webhook refuses the tenant label's first assignment and the other privileged transitions, and agent pods cannot be assigned. 0189.S1 removes the gateway DNS name's pin to `lenny-system` (CHGWPOD-I21), and this pin remains.

## Suggested resolution

Pass the release namespace to the webhook by flag, rendered by the chart, build the three usernames from it, refuse to start without it outside dev mode, and restate the §4.6.3 and §5.2 usernames with `<release namespace>`. Add a unit test with the release in `acme-lenny` and a chart render test.
