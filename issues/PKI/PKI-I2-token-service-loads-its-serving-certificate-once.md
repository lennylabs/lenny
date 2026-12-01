---
id: PKI-I2
status: open
kind: build-gap
severity: high
requirements: []
legacy: F-10.3.26
---

# The Token Service loads its serving certificate once, so it serves an expired leaf a day after it starts

## Specification

[§10.3](../../spec/10_gateway-internals.md#103-mtls-pki) (mTLS PKI): the certificate table gives the Token Service a 24h certificate with "cert-manager auto-renewal". The **For long-running sessions:** paragraph requires filesystem-watching TLS (`GetCertificate` callbacks that re-read the cert-manager-managed volume) so that a renewed certificate is served without restarting the pod.

## Evidence

- `cmd/lenny-token-service/main.go`: `tokenServiceCreds` calls `tls.LoadX509KeyPair(certPath, keyPath)` once and passes the result as `tls.Config.Certificates`, so the gRPC server never reads the renewed keypair.
- `charts/lenny/values.yaml`: `mtls.leafDurationHours` gives the Token Service leaf a 24-hour lifetime.
- BUILD-GAPS F-10.3.26 lists this site as the same pattern as the admission webhooks (PKI-I1). It was not observed failing.

## Gap

A Token Service pod that runs past its leaf's expiry presents an expired certificate, and the gateway's mTLS handshake to it fails, so every credential and token operation the gateway routes to the Token Service fails until the pod restarts.

## Suggested resolution

Build the server `tls.Config` with `GetCertificate` from a `certreload.Reloader` over the mounted keypair, as the admission webhooks do after PKI-I1, with a unit test that rotates the files and observes the new certificate on the next handshake.
