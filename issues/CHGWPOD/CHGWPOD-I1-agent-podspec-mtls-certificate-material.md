---
id: CHGWPOD-I1
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0189.S2
---

# Agent pod spec carries no mTLS certificate material

## Specification

§28.5.1 (Gateway-to-pod), `CH-ATTACH` **Endpoint.**: "Gateway-to-pod communication runs over gRPC with mTLS (§15.3), whose certificate issuance is stated in §10.3."

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Agent podspec mTLS certificate material", status `ABSENT`, anchor `#2851-gateway-to-pod`, deferral `R14`.
- Surface recorded on the row: "spec/04_system-components.md §4.4".
- Note recorded on the row: "the agent-pod mTLS client identity step supplies the certificate volumes".
- The pod spec the controller renders has no certificate volume and no TLS flags (triage, 2026-11-17).

## Gap

The agent pod receives no certificate material for the mTLS connection the card states.

## Suggested resolution

Step 0189.S2 of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) (TI-1) has the controller create a cert-manager `Certificate` for each agent pod with an owner reference to the pod, mounts the resulting Secret into the adapter container only, renders the adapter's TLS flags with its paths, and stamps `lenny.dev/cert-not-after` from the issued certificate. The claim register row deferred this work to step R14 of `gateway-runtime-comms-remediation.md`, which 0189 replaces.
