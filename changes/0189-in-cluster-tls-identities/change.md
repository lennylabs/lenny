# In-cluster TLS identities

Status: `Draft`, revision 2, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

[§10.3](../../spec/10_gateway-internals.md#103-mtls-pki) (mTLS PKI) gives every in-cluster hop between the gateway and an agent pod a verified identity on both sides: the agent pod presents a certificate whose SPIFFE URI names its pool and pod, the gateway presents a certificate whose DNS SAN names the gateway Service, and the pod also presents a projected service account token on every call to the gateway. The `CH-ATTACH` card of [§28.5.1](../../spec/28_communication-channels.md#2851-gateway-to-pod) (Gateway-to-pod) states that the gateway-to-pod link runs over gRPC with mTLS, "whose certificate issuance is stated in §10.3". The tree does not meet these statements:

- No component issues an agent-pod certificate, and the pod spec the controller renders carries no certificate volume and none of the adapter's TLS flags ([CHGWPOD-I1](../../issues/CHGWPOD/CHGWPOD-I1-agent-podspec-mtls-certificate-material.md)). The adapter therefore serves `LNK-POD-GRPC` without TLS and dials `LNK-GWCONTROL` without a client identity ([CHGWPOD-I3](../../issues/CHGWPOD/CHGWPOD-I3-agent-pod-mtls-client-identity.md)).
- The adapter does not attach its projected service account token on `LNK-GWCONTROL`, so a gateway that enforces the token refuses its calls ([CHAN-I6](../../issues/CHAN/CHAN-I6-service-account-token-on-gateway-control.md)).
- The adapter and the inter-replica forward pin the gateway's DNS name as `lenny-gateway.lenny-system.svc`, while the chart issues the gateway certificate for `lenny-gateway.<release namespace>.svc`. An install into any other namespace fails both handshakes, and §10.3 states the `lenny-system` name as fixed ([CHGWPOD-I21](../../issues/CHGWPOD/CHGWPOD-I21-gateway-dns-name-pinned-to-lenny-system.md)).
- The gateway serves a platform tool call forwarded on `LNK-GWCONTROL` under whatever session ID the adapter presents. Nothing compares the session's pod assignment with the calling pod, so a compromised adapter can act for another session, including one of another tenant (F-10.2.29 in `BUILD-GAPS.md`). [`0149-tenant-scoping-identity`](../0149-tenant-scoping-identity/change.md) records this as the open limit "Forged adapter calls".
- `lenny-ops` reaches the gateway's admin API at `gateway.internalTLSPort`, which the chart sets to the port of the LLM proxy listener, and the gateway binds no admin-API TLS listener, so every handshake fails (T-25.4.18 in `TEST-GAPS.md`). The security test of that hop asserts only that no plaintext handshake occurred, so it passes while every handshake fails (T-25.4.20).
- The Kind overlay of the end-to-end tier keeps `mtls.enabled: false` because the agent pod has no certificate, so the `security` test of the PKI skips and no `e2e_kind` test exercises an off-holder forward on `CH-HOLDERFORWARD` (T-10.3.15 in `TEST-GAPS.md`).

The items came from step R14, "Agent-pod mTLS client identity", of `gateway-runtime-comms-remediation.md`, which no member change of the v1 program carries. The owner approved this change on 2026-11-30 as a single-topic change (decision 1).

## Scope

The change covers the TLS identities of the in-cluster hops between the gateway, the agent pods, and `lenny-ops`: issuing, mounting, rotating, and removing the agent pod's certificate; the adapter's use of that certificate and of its projected token on `LNK-POD-GRPC` and `LNK-GWCONTROL`; the gateway's check of both against the pod it expects; the gateway's DNS name in every install namespace; the binding of a forwarded call to the calling pod's session; the gateway's admin-API TLS listener that `lenny-ops` dials; and the test overlay and suites that exercise them.

It leaves out:

- The egress PKI of [`0127-egress-and-git`](../0127-egress-and-git/change.md) ("Transport security", **The egress PKI.**), which 0127.S11 builds. Under decision 2, which settled open decision O1 as option (a), the agent-pod certificates come from the `mtls.enabled` PKI and the two PKIs stay separate.
- The `CH-LLMPROXY` peer check and the proxy token's SPIFFE binding (CHEGRESS-I2), which leave with the LLM proxy in [0133.S2](../0133-llm-upstreams-and-cost-budgets/steps.md#steps).
- The port collision half of T-25.4.18. 0133.S2 deletes the LLM proxy listener and `gateway.llmProxyPort`, which ends the collision.
- The isolation of one slot from another inside a pod with several slots, which [`0145-session-isolation`](../0145-session-isolation/change.md) states. The binding of TI-4 is per pod.
- Service mesh issuance. A deployment that sets `mtls.enabled: false` keeps its mesh's identities, and TI-4 states the binding that still holds there.

## Terms

| Term | Meaning |
| :-- | :-- |
| Agent-pod certificate | The certificate of one agent pod, with the SPIFFE URI SAN `spiffe://<trust-domain>/agent/{pool}/{pod-name}` and a 4-hour lifetime, as the §10.3 **Certificate lifecycle:** table states. |
| Pod certificate Secret | **[design]** The Secret `<pod-name>-tls` in the pod's namespace that holds the agent-pod certificate, its key, and the CA bundle. |
| `mtls.enabled` PKI | The cluster-internal CA and leaves that `charts/lenny/templates/mtls-pki.yaml` renders when `mtls.enabled` is true: `lenny-mtls-ca`, `lenny-gateway-tls`, `lenny-controller-tls`, and `lenny-token-service-tls`. |
| Egress PKI | The CA and leaves of 0127 decision 38, which the chart renders whenever `netagent` is enabled, whatever `mtls.enabled` says. |
| Gateway DNS name | The DNS SAN of the gateway replica certificate, `lenny-gateway.<release namespace>.svc`, which the adapter and the dialling replica pin as `tls.Config.ServerName`. |
| Forwarded call | A `LNK-GWCONTROL` RPC that the adapter sends on behalf of a session it names, such as `CallPlatformTool`. |
| Session binding | **[design]** The gateway's check that the session a forwarded call names is assigned to the pod that sent the call. |
| R14 | Step R14 of `gateway-runtime-comms-remediation.md`, "Agent-pod mTLS client identity", which this change replaces. |

## Resource owners

The change allocates no pod, slot, claim, credential lease, or queue entry. It allocates the following.

| Resource | Allocated by | Released by |
| :-- | :-- | :-- |
| Agent-pod certificate (a cert-manager `Certificate` and the pod certificate Secret) | The controller, when it creates the agent pod (TI-1, under decisions 3 and 4); cert-manager signs and renews it | Kubernetes garbage collection, through the owner reference to the pod, when the pod is deleted |
| Renewed agent-pod certificate | cert-manager, at two thirds of the lifetime | Replaced in the same Secret; the previous certificate expires at its own end |
| Gateway admin-API TLS listener | The gateway at start, when `ops.tls.internalEnabled` is true (TI-5) | The gateway's shutdown sequence, with its other listeners |

## High-level design

The controller asks cert-manager for a certificate for each agent pod when it creates the pod, names the pool and pod in the SPIFFE URI, and mounts the resulting Secret into the adapter container only. The adapter serves the gateway-to-pod link with that certificate, presents it as its client certificate when it dials the gateway, and attaches its projected service account token to every call. The gateway checks on every handshake that the certificate names the pod it dialled or the pod that dialled it. cert-manager renews the certificate before it expires, and the adapter and the gateway read the renewed files without restarting. The certificate and its Secret are deleted with the pod.

The gateway's DNS name follows the release namespace. The chart passes it to the gateway and the controller passes it to the adapter, so the adapter and the dialling replica pin the name the gateway certificate carries.

When an adapter forwards a call for a session, the gateway checks that the session is assigned to the calling pod, identified by its projected token and, when the connection carries one, its certificate. A call for any other session is refused as if the session did not exist.

The gateway serves its admin API over TLS on `gateway.internalTLSPort`, which `lenny-ops` already dials, once the LLM proxy no longer holds that port.

The Kind overlay turns `mtls.enabled` on, so the end-to-end and security tiers run every hop with TLS.

## Requirements

None by identifier. §10.3 and §28.5.1 are numbered sections, and the pages that will hold their requirements, PKI and CHGWPOD, are placeholders. The build steps write the statements under "Specification" into the numbered sections, and the area step that writes those pages states them as requirements.

## Current state

On `main` at `e13b6d6d3`:

- **Agent-pod certificate.** `charts/lenny/templates/mtls-pki.yaml` renders the CA and the gateway, controller, and Token Service leaves, and its header states that agent-pod certificates "are issued per pod at pod-creation time and are not static chart resources". No component issues them. The pod spec builder under `pkg/controller/agentpod/podspec/` renders no certificate volume and none of the adapter's flags `--tls-cert-file`, `--tls-key-file`, and `--tls-client-ca-file` (`cmd/lenny-adapter/main.go`). The warm pool controller's certificate expiry replacement reads the annotation `lenny.dev/cert-not-after` (`AnnotationCertNotAfter` in `pkg/controller/warmpool/pod_reconciler.go`), which no producer stamps, and falls back to the pod's creation time plus 4 hours.
- **Adapter TLS.** With the flags empty, `adapter.TLSClientOption` (`pkg/adapter/transport.go`) dials in plaintext, and `ConnectGateway` (`pkg/adapter/gatewaylink.go`) dials `LNK-GWCONTROL` with no client certificate. The gateway's dial to the adapter (`cmd/lenny-gateway/pod_lifecycle.go`) passes no SPIFFE expectation, so it would accept any certificate from the CA.
- **Gateway inbound check.** `newGatewayControlServer` (`cmd/lenny-gateway/gwcontrol_server.go`) installs `spiffe.AgentPeerVerifier` when a client CA and a trust domain are set, with no `Expect`, so it accepts any agent identity in the trust domain. `leasecontrol.RequireVerifiedPeerInterceptor` (`pkg/gateway/platformtools/leasecontrol/auth.go`) checks only that the chain was verified, and passes every call when mTLS is off.
- **Service account token.** `injectSATokenVolume` (`pkg/controller/agentpod/podspec/sa_token.go`) mounts the projected token into container 0 at `/var/run/secrets/lenny.dev/serviceaccount` when the audience is set, and `leasecontrol.RequireSATokenInterceptor` enforces it. `gatewaycontrol.WithSAToken` (`pkg/adapter/gatewaycontrol/satoken.go`) has no caller, and the adapter has no flag for the token path.
- **Gateway DNS name.** `gatewaycontrol.GatewayDNSName` is the constant `lenny-gateway.lenny-system.svc` (`pkg/adapter/gatewaycontrol/gatewaycontrol.go`). `ConnectGateway` pins it, the inter-replica forward client pins it (`pkg/gateway/core/session/sessionserver/holder_forward.go`), and the forward listener requires it in the peer's DNS SANs (`holder_forward_listener.go`). The chart issues `lenny-gateway-tls` for `lenny-gateway.{{ .Release.Namespace }}.svc`. §10.3 names `lenny-system` in the SANs of the gateway, the controller, and the Token Service and in the NET-060, NET-063, and NET-072 rules.
- **Forwarded calls.** `leasecontrol.Service.CallPlatformTool` (`pkg/gateway/platformtools/leasecontrol/platformtools.go`) checks that a session ID and a tool name are present, and `toolbridge.Bridge.CallPlatformTool` (`pkg/gateway/platformtools/toolbridge/toolbridge.go`) attaches the named session through `AttachCallingSession` and dispatches. `connectortools.Bridge` (`pkg/gateway/connectors/connectortools/connectortools.go`) does the same for connector calls, which [`0124-connector-removal`](../0124-connector-removal/change.md) removes. `ReportSessionScrub` names a session, and `ListPlatformTools` and `ReportPodScrub` do not.
- **Admin-API TLS.** `charts/lenny/values.yaml` sets `gateway.llmProxyPort` and `gateway.internalTLSPort` to 8443. The gateway binds `--llm-proxy-addr` on that port (`charts/lenny/templates/gateway-deployment.yaml`) and has no admin-API TLS listener. `lenny-ops` dials `https://lenny-gateway.<namespace>.svc:<internalTLSPort>` (`charts/lenny/templates/ops-deployment.yaml`) with the CA bundle of `--gateway-ca-bundle-file`. `TestOpsAdminAPITLSHandshakeCompletes_spec_25_4` in `tests/security/ops_network_policy_test.go` skips, and `tests/registers/skip-reasons.yaml` records the skip.
- **Test overlay.** `tests/testinfra/kind/e2e-values.yaml` sets `mtls.enabled: false`, with a comment that names the per-pod adapter certificate as the blocker, and `tests/security/tls_test.go` skips when the PKI is absent ("§10.3 internal mTLS PKI not deployed").
- **Register.** Three entries of `tests/registers/exceptions-deployment-boundary.yaml`, for the adapter's TLS flags, carry `blocker: R14`. `openItemIDs` in `cmd/lenny-test/cmd_validate_yaml.go` resolves a blocker against the `OPEN` findings of the gap records and the step headings of the root `*-remediation.md` plans.
- No model under `tests/formal/` covers certificates, tokens on `LNK-GWCONTROL`, or the session binding. The models there cover the audit chain, the session lifecycle, the token rules, and the upload credential, so "Formal models first" in `.claude/rules/working-practices.md` does not bind this change.

## Detailed design

### TI-1 The agent-pod certificate

The controller creates the agent-pod certificate with each agent pod, in the pod's namespace, under decisions 3 and 4, which settled open decisions O2 and O3. It creates a cert-manager `Certificate` named `<pod-name>-tls` **[design]** whose SPIFFE URI SAN is `spiffe://<global.spiffeTrustDomain>/agent/<pool>/<pod-name>`, whose duration is 4 hours, and whose renewal is at two thirds of the lifetime, with an owner reference to the pod. The `Certificate` names the `ClusterIssuer` `lenny-agent-pod-ca` **[design]** of kind CA, which the chart renders backed by an intermediate CA for agent pods that `lenny-mtls-ca` signs, with the intermediate's keypair in cert-manager's cluster resource namespace (decision 4). No CA key is copied into an agent namespace, the gateway's trust anchor stays `lenny-mtls-ca`, and the controller gains the right to create `Certificate` objects in the agent namespaces. The issuer and the leaves are rendered only when `mtls.enabled` is true, and they stay apart from the egress PKI of 0127 (decision 2). The Secret it produces holds `tls.crt`, `tls.key`, and `ca.crt`.

The pod spec mounts the Secret read-only into the adapter container only, at `/run/lenny/tls` **[design]**. Neither the runtime container nor any other container mounts it. The kubelet holds the adapter container in `ContainerCreating` until the Secret exists. The controller stamps `lenny.dev/cert-not-after` on the pod from the certificate's expiry once it is issued and after each renewal, so the warm pool controller's replacement of an idle pod whose certificate expires within 30 minutes reads the issued value, and §10.3 **cert-manager Failure Modes and CA Rotation:** item 1 holds: a pod whose certificate is not issued within 60 seconds of creation is marked unhealthy and replaced.

Deleting the pod deletes the `Certificate` and the Secret through the owner reference. A pod that the controller deletes before cert-manager issues the certificate leaves no Secret behind, because the `Certificate` is deleted with it.

### TI-2 The adapter's identity on both links

The pod spec renders the adapter's `--tls-cert-file`, `--tls-key-file`, and `--tls-client-ca-file` with the paths under `/run/lenny/tls`, and a new flag, `--sa-token-file` **[design]**, with the projected token path when the token is mounted. The adapter then:

- serves `LNK-POD-GRPC` with the certificate and requires a gateway client certificate, as `adapter.TLSServerOption` already does when the flags are set;
- presents the certificate as its client certificate on `LNK-GWCONTROL`, as `ConnectGateway` already does when the flags are set;
- attaches the projected token to every `LNK-GWCONTROL` call through `gatewaycontrol.WithSAToken`, which closes CHAN-I6.

The gateway's dial to the adapter sets an `AgentPeerVerifier` whose `Expect` names the pool and pod it dials, from the claim and the `AgentPod` record, so a certificate of another pod is refused at the handshake with the `pod_identity_mismatch` log. The `GatewayControl` listener keeps its verifier, which accepts any agent of the trust domain at the handshake, because the dialling pod is not known before it. TI-4 compares the pod with the session.

Both sides already read their certificate files through `certreload`, so a renewal reaches the next handshake without a restart, as the §10.3 paragraph **For long-running sessions:** requires.

The three `blocker: R14` entries of `tests/registers/exceptions-deployment-boundary.yaml` record that the pod spec does not render these flags. Step 0189.S2 renders them and deletes the entries. When the step that sequences M3 deletes `gateway-runtime-comms-remediation.md` before 0189.S2 lands, that step points the entries at a blocker the validator resolves, as the program's "Sequencing and validation of M3" states for every register row blocked on the plan.

### TI-3 The gateway DNS name from the release namespace

The gateway DNS name becomes `lenny-gateway.<release namespace>.svc` in every place that names it:

- §10.3 states the SANs of the gateway, controller, and Token Service leaves, and the NET-060, NET-063, and NET-072 rules, with `<release namespace>` in place of `lenny-system`.
- The chart passes the gateway its own DNS name through a flag, `--gateway-dns-name` **[design]**, rendered as `lenny-gateway.{{ .Release.Namespace }}.svc`, and the inter-replica forward client and listener read it from there.
- The controller passes the same value to the adapter through the pod spec, as an adapter flag of the same name **[design]**, and `ConnectGateway` pins it.
- The constant `gatewaycontrol.GatewayDNSName` is removed. A gateway or adapter started without the flag outside dev mode refuses to start, because a guessed name would fail every handshake.

### TI-4 The session binding of forwarded calls

The gateway checks, for every `LNK-GWCONTROL` RPC that names a session, that the session's pod assignment is the calling pod, in a unary interceptor after the authentication interceptors so that every such RPC, including one a later change adds, passes it **[design]**. The calling pod is identified by the pod name in the projected token, which the TokenReview the gateway already runs returns, and, when the connection carries an agent-pod certificate, by the pod in its SPIFFE URI, which must name the same pod (decision 7, which settled open decision O6). The covered RPCs are `CallPlatformTool`, `ReportSessionScrub`, and, until 0124 removes them, `ListSessionConnectors`, `ListConnectorTools`, and `CallConnectorTool`. `ListPlatformTools` returns a catalog that names no session and is not covered. `ReportPodScrub` names no session, and the gateway takes its pod from the caller's identity in place of the request.

A call whose session is assigned to another pod, or to none, is refused as an unknown session is today, with the same status and message, so the refusal does not tell the caller that the session exists (decision 6, which settled open decision O5). The gateway logs `forwarded_call_session_mismatch` **[design]** with the calling pod and the named session, and counts it in `lenny_gatewaycontrol_session_binding_refused_total` **[design]**.

The binding holds from the gateway's write of the pod assignment, which precedes the session's start on the pod, until the assignment is cleared at a suspension, a recycle, or a terminal state. A call that arrives after the clear is refused. On a pod with several slots, every slot's session is assigned to the same pod, and the adapter binds each runtime and tool connection to the slot whose socket it arrived on (0145 "SI-2", SIR-3), so the binding is per pod.

In dev mode with no token audience and no certificate, the gateway has no caller identity and does not bind, as today. Under `mtls.enabled: false` with a service mesh, the projected token identifies the pod, so the binding holds.

[0139.S2](../0139-runtime-protocol/steps.md#steps) keeps `CallPlatformTool` and `GWSEAM-AttachCallingSession` as they are, so the binding does not depend on it, and the order of the two steps does not matter. [0149](../0149-tenant-scoping-identity/change.md)'s limit "Forged adapter calls" ends when 0189.S3 lands.

### TI-5 The gateway's admin-API TLS listener

The gateway binds its admin API on `gateway.internalTLSPort` over TLS when `ops.tls.internalEnabled` is true, through a new flag, `--internal-tls-addr` **[design]**, beside the plaintext `gateway.internalPort` listener, which stays for the plaintext path that `ops.acknowledgePlaintextAdminAPI` allows. The listener serves `lenny-gateway-tls` under decision 5, which settled open decision O4, or, with `mtls.enabled: false`, the Secret that the deployer names in `gateway.internalTLSSecretName` **[design]**; with `mtls.enabled: false`, `ops.tls.internalEnabled: true`, and no Secret named, the chart refuses to render. The certificate's SAN covers `lenny-gateway.<release namespace>.svc`, and the gateway reads it through `certreload`. It serves the same handlers and the same authentication as the plaintext admin listener, and it stops with the gateway's other listeners.

The step depends on 0133.S2, which removes `gateway.llmProxyPort` and the listener that holds 8443 today, and `gateway.internalTLSPort` keeps its default of 8443 (decision 8, which settled open decision O7).

### TI-6 The test overlay and suites

`tests/testinfra/kind/e2e-values.yaml` sets `mtls.enabled: true`, which renders the PKI and the agent-pod certificates under Kind, and its comment is removed. `tests/security/tls_test.go` then runs in place of its skip. `tests/e2e_kind/holder_forward_e2e_test.go` **[design]** reads a session's `REG-COORDLEASE` holder, sends an interrupt and a message to the other gateway pod directly, and asserts the coordinator's outcome, an interrupt acknowledgement and a `delivered` receipt, in place of `409 TARGET_NOT_READY` or `queued` (T-10.3.15). `TestOpsAdminAPITLSHandshakeCompletes_spec_25_4` runs in place of its skip, and `TestOpsAdminAPINoPlaintextHandshake_spec_25_4` also asserts that `lenny_ops_admin_api_tls_handshake_total{result="tls"}` increases after a driven request and that `result="tls_error"` does not (T-25.4.20).

## Worked example

alice's session `s1` runs on pod `p-7` of pool `py`, in the agent namespace `lenny-agents`, and Lenny is installed in `acme-lenny`.

1. The controller creates `p-7` and the `Certificate` `p-7-tls` with the SAN `spiffe://acme-prod/agent/py/p-7`. cert-manager issues it, the kubelet starts the adapter with the Secret mounted, and the controller stamps `lenny.dev/cert-not-after`.
2. The adapter dials the gateway Service with `ServerName` `lenny-gateway.acme-lenny.svc`, which the gateway certificate carries, and presents `p-7`'s certificate. The gateway accepts it as an agent of `acme-prod`.
3. The gateway claims `p-7` for `s1`, writes the pod assignment, and dials the adapter, expecting `py` and `p-7`. The handshake succeeds.
4. bob's session `s2` runs on pod `p-9`. A compromised adapter on `p-7` sends `CallPlatformTool` naming `s2`. The token and the certificate name `p-7`, `s2` is assigned to `p-9`, and the gateway answers as for an unknown session and logs `forwarded_call_session_mismatch`.
5. At 2 hours 40 minutes cert-manager renews `p-7-tls`. The adapter's next handshake presents the renewed certificate, and the controller updates the annotation.
6. `s1` ends, and the pod is deleted. Garbage collection deletes `p-7-tls` and its Secret.

## Limits, and alternatives rejected

Limits:

- In dev mode with no token audience and no certificate, forwarded calls are not bound to a pod, as today.
- The binding is per pod. A runtime in one slot of a pod with several slots relies on the adapter's mapping of its connection to its slot's session, which 0145 states.
- A pod whose certificate is not issued does not start, so a cert-manager outage stops new agent pods after the warm pool drains. §10.3 already states this failure mode and its alert, `CertExpiryImminent`.
- The gateway's `GatewayControl` listener accepts any agent identity of the trust domain at the handshake. The binding of TI-4 is the check that a pod acts only for its own sessions.
- Each agent pod adds a `Certificate`, a `CertificateRequest`, and a Secret to the API server, and a renewal every 2 hours and 40 minutes. The spike of "Validation owed" measures the load at the pool sizes of the Kind overlay.

Alternatives rejected:

- Binding forwarded calls by the certificate alone. Under a service mesh the gateway sees no agent-pod certificate, and the projected token names the pod in every non-dev install.
- Keeping `lenny-system` as a required install namespace. The chart already installs into the release namespace, and every other SAN follows it.
- Refusing a mismatched forwarded call with `PermissionDenied`. It tells the caller that the named session exists.

## Specification and non-specification changes

### Specification

The build steps write these edits.

- [§10.3 mTLS PKI](../../spec/10_gateway-internals.md#103-mtls-pki), **Certificate lifecycle:**: the SANs of the gateway, controller, and Token Service rows name `<release namespace>` in place of `lenny-system`; the agent pods row states the issuer of TI-1 and the deletion with the pod (0189.S1 for the names, 0189.S2 for the row).
- §10.3 **Pod identity:**: the controller creates the agent-pod certificate with the pod, mounts it into the adapter container only, and stamps `lenny.dev/cert-not-after`; the certificate and its Secret are deleted with the pod (0189.S2).
- §10.3 **Token Service identity:**, **Pod ↔ Gateway mTLS peer validation (NET-060).**, **Gateway ↔ Gateway mTLS peer validation (NET-072).**, and **Gateway ↔ Interceptor mTLS peer validation (NET-063).**: the gateway DNS name follows the release namespace, the gateway and the adapter receive it by flag, and a missing value outside dev mode refuses the start (0189.S1). NET-060 states that the gateway's dial to a pod expects that pod's pool and name (0189.S2).
- §10.3 **Projected SA token:**: the adapter attaches the token on every `LNK-GWCONTROL` call, and the gateway reads the pod name from it for the session binding (0189.S2, 0189.S3).
- [§10.2 Authentication](../../spec/10_gateway-internals.md#102-authentication): the session binding of TI-4, its covered RPCs, its refusal, and its dev-mode posture (0189.S3).
- [§28.3 Registers](../../spec/28_communication-channels.md#283-registers), the `LNK-GWCONTROL` row, and [§28.5.1 Gateway-to-pod](../../spec/28_communication-channels.md#2851-gateway-to-pod), the `CH-ATTACH` **Endpoint.** field: the identities each side presents and checks (0189.S2), and the session binding on the forwarded calls (0189.S3).
- [§28.4 Implementation status](../../spec/28_communication-channels.md#284-implementation-status): the rows that record the absent pod identity (0189.S2).
- [§9.1 Where MCP Is Used](../../spec/09_mcp-integration.md#91-where-mcp-is-used) and [§4.7 Runtime Adapter](../../spec/04_system-components.md#47-runtime-adapter): the forwarded platform calls act only for a session assigned to the calling pod; §4.7 gains the adapter flags of TI-2 and TI-3 (0189.S1 to 0189.S3).
- [§25.4 The `lenny-ops` Service](../../spec/25_agent-operability.md#254-the-lenny-ops-service) and [§13.2 Network Isolation](../../spec/13_security-model.md#132-network-isolation): the gateway serves the admin API over TLS on `gateway.internalTLSPort` with the certificate of decision 5 (0189.S4).
- [§16.1 Metrics](../../spec/16_observability.md#161-metrics): `lenny_gatewaycontrol_session_binding_refused_total` (0189.S3).

### Non-specification changes

- `pkg/controller/agentpod/podspec`: the certificate volume, the adapter's TLS flags, `--sa-token-file`, and `--gateway-dns-name`; the agent-pod `Certificate` with its owner reference in the controller under `pkg/controller/agentpod`, and the `lenny.dev/cert-not-after` stamp.
- `cmd/lenny-adapter` and `pkg/adapter`: `--sa-token-file` and `--gateway-dns-name`, `WithSAToken` on the `LNK-GWCONTROL` dial, and the removal of `gatewaycontrol.GatewayDNSName`.
- `cmd/lenny-gateway`: `--gateway-dns-name`, the expected pod on the dial to the adapter, the session-binding interceptor, and `--internal-tls-addr` with its listener; `pkg/gateway/core/session/sessionserver/holder_forward.go` and `holder_forward_listener.go` read the DNS name from the flag; `pkg/gateway/platformtools/leasecontrol` gains the binding and a token verifier that returns the pod name; `pkg/mtls/spiffe` is unchanged.
- `charts/lenny`: the controller's rights over `Certificate` objects in the agent namespaces, the intermediate CA and the `ClusterIssuer` `lenny-agent-pod-ca` of decision 4, the flags, the admin-API TLS port on the gateway container, and `gateway.internalTLSSecretName` of decision 5.
- `tests/testinfra/kind/e2e-values.yaml`: `mtls.enabled: true`.
- `tests/registers/exceptions-deployment-boundary.yaml`: the three `blocker: R14` entries are deleted when 0189.S2 renders the flags; `tests/registers/skip-reasons.yaml`: the skip of `TestOpsAdminAPITLSHandshakeCompletes_spec_25_4` is deleted by 0189.S4. A step that edits `tests/registers/` is reviewed under "Review changes to the merge gate" in `.claude/rules/git-workflow.md`.

## Documentation

- `docs/operator-guide/security.md` (operator): how agent pods receive their certificates, where the Secret lives and when it is deleted, the issuer and the rights the controller holds for it, the session binding of forwarded calls and its dev-mode posture, and the gateway DNS name in a namespace other than `lenny-system`.
- `docs/operator-guide/ingress-and-tls.md` (operator): the admin-API TLS listener on `gateway.internalTLSPort`, the certificate it serves under each `mtls.enabled` value, and the trust `lenny-ops` needs.
- `docs/runbooks/certificate-expiry.md` and `docs/runbooks/cert-manager-outage.md` (operator): agent pods that do not start while their certificate is not issued, the `lenny.dev/cert-not-after` annotation, and how to find a pod's `Certificate`.
- `docs/reference/adapter-contract.md` (runtime author): the adapter's TLS flags, `--sa-token-file`, and `--gateway-dns-name`, and that a forwarded platform call acts only for a session assigned to the pod.
- `docs/reference/configuration.md` (operator): the new gateway and adapter flags and `gateway.internalTLSSecretName` with its refusal to render (decision 5).
- `docs/runtime-author-guide/local-development.md` (runtime author): dev mode keeps plaintext and no session binding.

## Tests

Each test carries a `// spec:` annotation for the §10.3, §10.2, §28.5.1, or §25.4 heading it verifies, as `spec-annotations.md` states for a page that has not landed.

The change issues and deletes certificates and Secrets, which the "Releases and terminal transitions" rule of `.claude/rules/test-coverage.md` does not list, and it adds a refusal. The tests apply the rule's form to the certificate: every path that creates or deletes a pod is in a table, a fault is injected at each step, and each case asserts that no `Certificate` or Secret outlives its pod.

| Path | Steps where a fault is injected | Expected state after the fault |
| :-- | :-- | :-- |
| Warm pod creation | Before the `Certificate`; between the `Certificate` and the pod; cert-manager not issuing within 60 seconds | No pod marked idle without an issued certificate; the replacement pod gets its own `Certificate`; no orphan Secret |
| Renewal | cert-manager failing the renewal; the adapter reading a half-written file | The pod is drained before expiry; the adapter keeps the previous certificate until the new one parses |
| Pod deletion | Deletion before issuance; deletion during renewal; controller restart | The `Certificate` and Secret are gone after garbage collection |
| Forwarded call | Session assigned to the caller; to another pod; to none; assignment cleared during the call; token naming another pod than the certificate | Served; refused as unknown; refused as unknown; refused; refused |

- **Unit**: the pod spec's volume, mounts, and flags, and that only the adapter container mounts the Secret; the `Certificate` builder's SAN, duration, renewal, and owner reference; the annotation stamp; the adapter's refusal to start without `--gateway-dns-name` outside dev mode; the binding interceptor for each covered RPC, each refusal case, and the dev-mode pass-through; the expected pod on the gateway's dial; the chart's refusal to render with `mtls.enabled: false`, `ops.tls.internalEnabled: true`, and no `gateway.internalTLSSecretName` (decision 5).
- **Component** (envtest): the controller creates the `Certificate` with the pod and its owner reference; a pod deleted before issuance leaves no `Certificate`.
- **Contract**: the refusal of a mismatched forwarded call carries the status and message of an unknown session; the `LNK-GWCONTROL` call carries the `authorization` header.
- **Integration**: a forwarded call for the caller's session is served and one for another pod's session is refused, across two gateway replicas, with the metric and the log; a renewal during an open `Attach` stream keeps the stream.
- **e2e_kind**: the overlay with `mtls.enabled: true` and the release in a namespace other than `lenny-system`; a session runs end to end with TLS on every hop; `tests/security/tls_test.go`'s PKI checks run; the off-holder forward test of TI-6; the certificate and Secret are deleted with the pod.
- **Security**: a pod presenting another pod's certificate is refused at the gateway's dial; a forwarded call naming another tenant's session is refused; a plaintext dial to the adapter is refused; the admin-API handshake tests of TI-6.
- **Chaos**: cert-manager stopped while the warm pool refills, and restarted; the pool recovers and no Secret is orphaned.
- **Docs**: the documentation gates of the docs tier on the edited pages.
