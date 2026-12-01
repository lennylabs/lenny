---
id: CHGWPOD-I3
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0189.S2
---

# Agent pod has no mTLS client identity

## Specification

§28.5.1 (Gateway-to-pod), `CH-ATTACH` **Endpoint.**: "Gateway-to-pod communication runs over gRPC with mTLS (§15.3), whose certificate issuance is stated in §10.3."

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Agent-pod mTLS client identity", status `ABSENT`, anchor `#2851-gateway-to-pod`, deferral `R14`.
- Surface recorded on the row: "no TLS flags in `podspec.go`".
- The pod spec renderer under `pkg/controller/sandbox/podspec/` sets no TLS flag (triage, 2026-11-17).

## Gap

The adapter presents no client identity on the gateway-to-pod connection. The same missing identity leaves the `CH-LLMPROXY` peer check of §28.5.5 (Pod-egress) with no SPIFFE URI to compare, so the proxy credential is not bound to the pod (CHEGRESS-I2).

## Suggested resolution

Step 0189.S2 of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) (TI-2) renders the adapter's TLS flags, so the adapter serves `LNK-POD-GRPC` with its certificate and presents it as its client certificate on `LNK-GWCONTROL`, and has the gateway's dial to a pod expect that pod's pool and name. CHGWPOD-I1 records the certificate the identity needs, and the same step closes it. The `CH-LLMPROXY` half of the gap leaves with the LLM proxy in 0133.S2 (CHEGRESS-I2). The claim register row deferred this work to step R14 of `gateway-runtime-comms-remediation.md`, which 0189 replaces.
