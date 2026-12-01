# Decisions: 0189 In-cluster TLS identities

## Open decisions

Raised on 2026-11-30 when the change was created. Each entry states the question, the options, and a recommendation. The design text of `change.md` follows the recommendations.

- **O1. One PKI or two for the agent-pod identity and the egress hops.** 0127 decision 38 builds the egress PKI apart from the `mtls.enabled` PKI, "because the other is off in mesh deployments and in the Kind overlay until R14", and states that "R14 may decide to merge the two if it makes the other PKI always on". This change is the successor of R14. The answer has to settle before [0127.S11](../0127-egress-and-git/steps.md#steps) builds the egress PKI.
  - (a) Two PKIs. The agent-pod certificates come from the `mtls.enabled` PKI, which stays gated by `mtls.enabled`, and the egress PKI stays as 0127 decision 38 builds it. *Recommended*: 0127's hops need no pod client certificate and already work with `mtls.enabled: false`, so merging buys one fewer CA to operate at the cost of rework in a decided change, and a mesh deployment keeps its own identities for the gateway-to-pod hops while the egress hops keep theirs.
  - (b) One PKI, always on. The `mtls.enabled` PKI renders whatever `mtls.enabled` says, 0127.S11 issues its leaves from it, and `mtls.enabled` only selects whether the gateway-to-pod hops use it or a mesh. 0127's "Transport security" and its rotation procedure are rewritten, and 0127.S11 waits on this change.
  - (c) The agent-pod certificates come from the egress PKI. The gateway-to-pod hops then depend on `netagent` being enabled, which 0127 makes optional.

- **O2. How the agent-pod certificate is issued.**
  - (a) The controller creates a cert-manager `Certificate` for each agent pod in the pod's namespace, with an owner reference to the pod, and cert-manager signs and renews it into a Secret the pod mounts. *Recommended*: it uses cert-manager, which the chart already requires, the controller already knows the pool and pod name the SAN needs, and garbage collection deletes the certificate with the pod. The cost is a `Certificate`, a `CertificateRequest`, and a Secret per pod, which the spike of "Validation owed" measures.
  - (b) A CSI driver of the cert-manager project issues the certificate into an ephemeral volume at pod start. No Secret is stored, and each node runs the driver's DaemonSet, which the chart and the preflight would add as a dependency. Whether the driver can form the pool segment of the SPIFFE URI from the pod is to be confirmed.
  - (c) The controller signs each pod's certificate itself with the CA key. It needs no cert-manager object per pod, and it puts the CA private key in the controller.

- **O3. Where the signer for the agent namespaces sits.** A cert-manager `Certificate` names an Issuer in its own namespace or a `ClusterIssuer`, and agent pods run in the agent namespaces rather than the release namespace. The spike of "Validation owed" confirms the cert-manager behavior each option relies on.
  - (a) A namespaced CA Issuer in each agent namespace, each reading a copy of the CA keypair in that namespace. The CA private key is copied into every agent namespace.
  - (b) A `ClusterIssuer` of kind CA, `lenny-agent-pod-ca` **[design]**, backed by an intermediate CA for agent pods that `lenny-mtls-ca` signs, whose keypair sits in cert-manager's cluster resource namespace. *Recommended*: no CA key is copied into an agent namespace, the gateway's trust anchor stays `lenny-mtls-ca`, and a compromise of the intermediate is revoked without rotating the root. The chart gains the intermediate and the `ClusterIssuer`, and the controller gains the right to create `Certificate` objects in the agent namespaces.
  - (c) The `Certificate` objects live in the release namespace, and the controller copies each issued Secret into the agent namespace. The controller reads and writes every pod's private key.

- **O4. The certificate the gateway's admin-API TLS listener serves.** `lenny-ops` verifies a SAN that covers the gateway Service name, with the cluster trust bundle and `ops.tls.caBundleConfigMap` (§17.6, the `ops-admin-tls` check).
  - (a) `lenny-gateway-tls` of the `mtls.enabled` PKI. With `mtls.enabled: false` and `ops.tls.internalEnabled: true`, the deployer names a Secret in a new value, `gateway.internalTLSSecretName` **[design]**, or the chart refuses to render. *Recommended*: the leaf already carries the gateway Service name and is reloaded by the gateway, and a mesh deployment supplies its own certificate explicitly.
  - (b) The gateway's leaf of the egress PKI, which the chart renders whenever `netagent` is enabled. The admin hop then depends on `netagent`.
  - (c) A dedicated leaf rendered whatever `mtls.enabled` says, from a CA the chart renders for it. It adds a third CA.

- **O5. The refusal of a forwarded call for a session not assigned to the calling pod.**
  - (a) The status and message of an unknown session, as `leasecontrol.ErrSessionNotFound` maps today, with the log and the metric of TI-4 for operators. *Recommended*: the caller cannot tell whether the named session exists, which matters when the named session belongs to another tenant.
  - (b) `PermissionDenied` with a typed detail. It is clearer to a runtime author and confirms to the caller that the session exists.

- **O6. The identity the session binding compares.**
  - (a) The pod in the agent-pod certificate's SPIFFE URI. Under a service mesh the gateway sees no agent-pod certificate, so the binding does not hold there.
  - (b) The pod name in the projected service account token, which the gateway's TokenReview returns. It holds in every install where `global.saTokenAudience` is set, which the chart requires outside dev mode.
  - (c) The token's pod name always, and, when the connection carries an agent-pod certificate, a SPIFFE URI that names the same pod. *Recommended*: it holds under a mesh through the token, and with mTLS on a stolen token alone cannot pass from another pod's connection. The spike of "Validation owed" confirms that the TokenReview response carries the pod name for a projected token.

- **O7. The default of `gateway.internalTLSPort`.** 0133.S2 removes `gateway.llmProxyPort`, which shares the default 8443 today.
  - (a) Keep 8443. *Recommended*: once the LLM proxy is gone no listener collides with it, and the NetworkPolicies, the preflight, and the `lenny-ops` flags already render it.
  - (b) Move it to a port no other listener has used, which touches the same templates and the documentation and gains nothing once 0133.S2 has landed.

## Decisions

1. **Creating the change.** The owner approved on 2026-11-30, in the words "D1-D9: ok if you think these don't belong in other existing changes", the creation of the single-topic changes that the review of `gateway-runtime-comms-remediation.md` proposed, of which "In-cluster TLS identities" is D4. Before this change was written, the unfinished changes were searched for its items: no change plans CHGWPOD-I1, CHGWPOD-I3, CHAN-I6, the gateway DNS name, F-10.2.29, T-10.3.15, T-25.4.18, or T-25.4.20. [0149](../0149-tenant-scoping-identity/change.md) names F-10.2.29 as a limit it leaves open, [0139.S2](../0139-runtime-protocol/steps.md#steps) keeps `CallPlatformTool` as it is, [0133](../0133-llm-upstreams-and-cost-budgets/decisions.md) withdrew its question on the pod identity behind `spiffeBinding` with the proxy token, and 0133.S2 removes only the LLM proxy port that collides with `gateway.internalTLSPort`. The change therefore carries every item of D4.
