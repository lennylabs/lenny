---
id: CHGWPOD-I21
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0189.S1
---

# The gateway DNS name is pinned to the `lenny-system` namespace

## Specification

§10.3 (mTLS PKI), **Pod ↔ Gateway mTLS peer validation (NET-060).**: "Pod (adapter) validates gateway identity on every outbound handshake against the gateway's DNS SAN `lenny-gateway.lenny-system.svc`". **Gateway ↔ Gateway mTLS peer validation (NET-072).** has the dialling replica set `tls.Config.ServerName` to the same name. The **Certificate lifecycle:** table gives the gateway, controller, and Token Service leaves DNS SANs in `lenny-system`, while §25.4 and §13.2 place the control plane in the release namespace, "default `lenny-system`".

## Evidence

- `pkg/adapter/gatewaycontrol/gatewaycontrol.go` defines `GatewayDNSName` as the constant `lenny-gateway.lenny-system.svc`.
- `ConnectGateway` (`pkg/adapter/gatewaylink.go`) pins it as the `ServerName` of the adapter's `LNK-GWCONTROL` dial.
- The inter-replica forward client sets it as `ServerName` (`pkg/gateway/core/session/sessionserver/holder_forward.go`), and the forward listener requires it in the peer certificate's DNS SANs (`holder_forward_listener.go`).
- `charts/lenny/templates/mtls-pki.yaml` issues `lenny-gateway-tls` for `lenny-gateway.{{ .Release.Namespace }}.svc`.

## Gap

An install into a namespace other than `lenny-system` gets a gateway certificate that does not cover the pinned name, so the adapter's handshake to the gateway and every inter-replica forward fail. The specification states the `lenny-system` name as fixed, so it contradicts the chart's install into the release namespace.

## Suggested resolution

Step 0189.S1 of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) (TI-3) restates §10.3 with the release namespace, passes the gateway DNS name to the gateway and the adapter through a `--gateway-dns-name` flag that the chart and the controller render from the release namespace, refuses a start without it outside dev mode, and removes the constant. Found by the review of `gateway-runtime-comms-remediation.md` (step R14) on 2026-11-30.
