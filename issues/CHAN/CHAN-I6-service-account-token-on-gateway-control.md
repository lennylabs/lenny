---
id: CHAN-I6
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0189.S2
---

# The adapter does not send its service-account token on GatewayControl

## Specification

§28.3 (Registers), link register, `LNK-GWCONTROL`: the pod adapter dials the gateway service ClusterIP on TCP 50051. §10.3 (mTLS PKI), **Projected SA token:**, states that the gateway validates the token's signature, expiry, and audience claim on every pod-to-gateway request.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Service-account token credential on `GatewayControl`", status `UNWIRED`, anchor `#link-register`, deferral `R12`.
- Surface recorded on the row: "`gatewaycontrol/satoken.go:64`".
- The pod spec mounts the projected token when `--sa-token-audience` is set (`pkg/controller/sandbox/podspec/sa_token.go`), and the gateway enforces it (`RequireSATokenInterceptor` in `cmd/lenny-gateway/gwcontrol_server.go`). `WithSAToken` in `pkg/adapter/gatewaycontrol/satoken.go` has no caller (triage, 2026-11-17).

## Gap

The adapter does not attach the mounted token, so an enforcing gateway refuses its calls.

## Suggested resolution

Step 0189.S2 of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) (TI-2) renders an adapter flag, `--sa-token-file`, with the projected token path, and the adapter attaches the token to every `LNK-GWCONTROL` call through `gatewaycontrol.WithSAToken`. The claim register row deferred this work to step R12 of `gateway-runtime-comms-remediation.md`; 0189 carries it with the agent pod's other in-cluster identities under the owner's approval of 2026-11-30 (0189 decision 1).
