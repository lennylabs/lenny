# Steps: 0189 In-cluster TLS identities

## Validation owed

- Before step 0189.S2: a spike under Kind of the issuance that decisions 3 and 4 settle, run with the chart's cert-manager. It confirms against cert-manager's documentation and a run that a `Certificate` in an agent namespace can name the `ClusterIssuer` `lenny-agent-pod-ca` of decision 4 and chain to `lenny-mtls-ca`; it measures the time from pod creation to an issued certificate and the API server objects and writes per pod at the pool sizes of the Kind overlay and under a warm pool refill; and it confirms that the gateway's TokenReview of a projected token returns the pod name that decision 7 relies on. The results go under `evidence/` with a README, and a result that contradicts a settled answer becomes an open decision of this change.

## Steps

The steps follow decisions 2 to 8, which settled open decisions O1 to O7 as recommended on 2026-11-30. Their milestone placement is left to the step that sequences M3, as for the other changes that joined the v1 program on 2026-11-30. Decision 2 keeps the egress PKI of [0127.S11](../0127-egress-and-git/steps.md#steps) apart from the `mtls.enabled` PKI, so 0127.S11 does not wait on this change. The adversarial review of the design that the owner asked for on 2026-11-30 runs separately, and its findings come back as open decisions or fixes of this change.

### 0189.S1 Gateway DNS name from the release namespace
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [CHGWPOD-I21]

TI-3 of `change.md`. First the §10.3 edits that replace `lenny-system` in the SANs and in the NET-060, NET-063, and NET-072 rules, and the §4.7 adapter flag. Then the code: `--gateway-dns-name` on the gateway and the adapter, the chart's rendering for the gateway, the controller's rendering for the adapter in `pkg/controller/agentpod/podspec`, the inter-replica forward client and listener reading the flag, the refusal to start without it outside dev mode, and the removal of `gatewaycontrol.GatewayDNSName`. The `e2e_kind` install in a namespace other than `lenny-system` lands with 0189.S2, which turns the overlay's mTLS on. Then `docs/operator-guide/security.md`, `docs/reference/adapter-contract.md`, and `docs/reference/configuration.md`.

### 0189.S2 Agent-pod certificates and the adapter's identity
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0118.S4, 0189.S1]
- closes: [CHGWPOD-I1, CHGWPOD-I3, CHAN-I6, T-10.3.15]

TI-1, TI-2, and TI-6 of `change.md` except the admin-API tests, under decisions 2 to 4 and the spike of "Validation owed". First the §10.3, §28.3, §28.4, and §28.5.1 edits that "Specification" assigns to this step. Then the code: the agent-pod `Certificate` with its owner reference and the `lenny.dev/cert-not-after` stamp in the controller; the certificate volume and the adapter's TLS flags and `--sa-token-file` in the pod spec; `WithSAToken` on the adapter's `LNK-GWCONTROL` dial; the expected pod on the gateway's dial to the adapter; the chart's issuer and the controller's rights; `mtls.enabled: true` in `tests/testinfra/kind/e2e-values.yaml`; `tests/security/tls_test.go` running in place of its skip; and the off-holder forward test of TI-6, which closes T-10.3.15. It deletes the three `blocker: R14` entries of `tests/registers/exceptions-deployment-boundary.yaml`, so its diff is reviewed under "Review changes to the merge gate" in `.claude/rules/git-workflow.md`. Then `docs/operator-guide/security.md`, `docs/runbooks/certificate-expiry.md`, `docs/runbooks/cert-manager-outage.md`, `docs/reference/adapter-contract.md`, and `docs/reference/configuration.md`.

It depends on [0118.S4](../0118-agent-pod-layout/steps.md#steps), which renders the pod blueprint of "PL-1" and its volumes, so the certificate volume and the flags are rendered once, in the blueprint. The tests of "Tests" in `change.md` for the certificate rows of the table run at the unit, component, e2e_kind, security, and chaos tiers, with the check after each case that no `Certificate` or Secret outlives its pod.

### 0189.S3 Session binding of forwarded calls
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0189.S2]
- closes: [F-10.2.29]

TI-4 of `change.md`, under decisions 6 and 7. First the §10.2, §9.1, §4.7, §10.3 **Projected SA token:**, §28.3, §28.5.1, and §16.1 edits. Then the code: a token verifier that returns the pod name, the binding interceptor on the `GatewayControl` listener after the authentication interceptors, the pod of `ReportPodScrub` taken from the caller's identity, the log, and the metric. Then `docs/operator-guide/security.md` and `docs/reference/adapter-contract.md`. The tests of the forwarded-call row of the table run at the unit, contract, integration, and security tiers, the last with a session of another tenant.

It depends on 0189.S2 because the binding compares the token that step attaches and the certificate it issues. [0139.S2](../0139-runtime-protocol/steps.md#steps) keeps `CallPlatformTool` and `GWSEAM-AttachCallingSession` as they are, so either step can land first; an RPC that names a session and that a later step adds passes the interceptor. The step ends the limit "Forged adapter calls" of [0149](../0149-tenant-scoping-identity/change.md).

### 0189.S4 Gateway admin-API TLS listener
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0133.S2]
- closes: [T-25.4.18 (part), T-25.4.20]

TI-5 and the admin-API tests of TI-6 of `change.md`, under decisions 5 and 8. First the §25.4 and §13.2 edits. Then the code: `--internal-tls-addr` and its listener in `cmd/lenny-gateway`, the chart's port on the gateway container and `gateway.internalTLSSecretName` with its refusal to render (decision 5), `TestOpsAdminAPITLSHandshakeCompletes_spec_25_4` running in place of its skip with its entry deleted from `tests/registers/skip-reasons.yaml`, and the positive assertions in `TestOpsAdminAPINoPlaintextHandshake_spec_25_4`. The edit of `tests/registers/` is reviewed under "Review changes to the merge gate". Then `docs/operator-guide/ingress-and-tls.md` and `docs/reference/configuration.md`.

It depends on [0133.S2](../0133-llm-upstreams-and-cost-budgets/steps.md#steps), which removes the LLM proxy listener and `gateway.llmProxyPort` from port 8443. The step closes the half of T-25.4.18 that is the missing listener and its test; the port collision half closes with 0133.S2.
