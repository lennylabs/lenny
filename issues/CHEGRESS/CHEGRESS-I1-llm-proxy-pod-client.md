---
id: CHEGRESS-I1
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0133.S2
---

# The pod has no client path to the LLM proxy

## Specification

§28.5.5 (Pod-egress), `CH-LLMPROXY` **Endpoint.**: "The gateway's LLM proxy port, TCP 8443, reached at the `proxyUrl` the pod receives in its `CredentialLease`".

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "LLM proxy (pod client)", status `ABSENT`, anchor `#2855-pod-egress`, deferral `R11`.
- Surface recorded on the row: "`cmd/lenny-gateway/main.go:475`, `charts/lenny/values.yaml:1695`".
- `cmd/lenny-gateway/llmproxy_server.go` serves one route, and `charts/lenny/values.yaml` sets `features.llmProxy: false` (triage, 2026-11-17).

## Gap

No pod reaches the LLM proxy through the lease's `proxyUrl` in a default install. The gap is live until 0133.S2 builds the redesigned path.

## Suggested resolution

The claim register deferred this row to a step of `gateway-runtime-comms-remediation.md`, which the v1 program retires; the owner approved on 2026-11-30 the carry-over of the plan's remaining items into v1 changes. Planned for 0133.S2, which lists this issue under `closes`. 0133 ("LU-4 Removal", decision 22) removes the LLM proxy with its pod-facing routes, so the pod-side client this row described leaves with it, and the issue closes as obsolete when 0133.S2 lands.
