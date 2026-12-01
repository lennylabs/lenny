---
id: PKI-I1
status: closed
kind: build-gap
severity: high
requirements: []
closed: fixed
closed-by: fix/webhook-cert-reload
legacy: F-10.3.26
---

# The admission webhooks load their serving certificate once, so the first cert-manager renewal fails every admission call

## Specification

[§10.3](../../spec/10_gateway-internals.md#103-mtls-pki) (mTLS PKI) states that cert-manager issues and auto-renews the platform certificates, and its **For long-running sessions:** paragraph requires filesystem-watching TLS, a `tls.Config` whose `GetCertificate` callback re-reads the cert-manager-managed volume, so that a renewed certificate is served without restarting the pod. The paragraph names the gateway and the runtime adapter. The webhook outage runbook of [§17.7](../../spec/17_deployment-topology.md#177-operational-runbooks) treats a webhook serving certificate that cert-manager failed to rotate as a failure mode, so the specification expects the webhook serving certificate to rotate.

## Evidence

- `cmd/lenny-webhook/main.go` (before the fix): `main` served with `srv.ListenAndServeTLS(*certFile, *keyFile)`, which read the keypair once at startup.
- `charts/lenny/templates/admission-policies/_webhook.tpl`: each webhook `Certificate` sets no `duration`, so it takes cert-manager's default lifetime and renews partway through it. The `cert-manager.io/inject-ca-from` annotation makes the cainjector copy the renewed certificate into the webhook's `caBundle`, so after a renewal the API server trusts only the new certificate.
- BUILD-GAPS F-10.3.26 records the outage on the Kind cluster `lenny-e2e` on 2026-09-28: the webhook pods kept serving the pre-renewal certificates, every admission call failed with `x509: certificate signed by unknown authority`, and no agent pod could be created until the webhook Deployments were restarted.
- `pkg/mtls/certreload` implements the reload, and the gateway's holder-forward listener (`cmd/lenny-gateway/holder_forward_listener.go`) and the adapter use it.

## Gap

A webhook pod that outlives one certificate renewal fails closed on every admission request it serves. In a long-running deployment this halts agent-pod creation cluster-wide on a schedule set by the certificate lifetime.

## Suggested resolution

Serve the webhook through a `tls.Config` whose `GetCertificate` is a `certreload.Reloader` over the mounted keypair, with a test that rotates the files under a running listener and observes the new certificate on the next handshake. The token-service server has the same one-shot load and is filed as PKI-I2. The missing row for the admission webhooks in the §10.3 certificate table is filed as PKI-I3.

## Resolution

Branch `fix/webhook-cert-reload`: `serverTLSConfig` in `cmd/lenny-webhook/main.go` builds the listener's `tls.Config` with `GetCertificate` from a `certreload.Reloader` over `--tls-cert-file` and `--tls-key-file`, and the server calls `ListenAndServeTLS("", "")`. A keypair that cannot be read at startup stops the process. `cmd/lenny-webhook/tls_test.go` rotates the files under a running listener and checks that the next handshake presents the renewed certificate, that a half-written renewal keeps the previous certificate, and that a missing keypair is refused.
