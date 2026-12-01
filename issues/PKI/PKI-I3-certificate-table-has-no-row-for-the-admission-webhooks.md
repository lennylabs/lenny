---
id: PKI-I3
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-10.3.26
---

# The §10.3 certificate table has no row for the admission webhooks

## Specification

[§10.3](../../spec/10_gateway-internals.md#103-mtls-pki) (mTLS PKI), **Certificate lifecycle:** lists the TTL, SAN, and rotation of the gateway replicas, agent pods, controller, Token Service, and in-cluster interceptors. The **For long-running sessions:** paragraph names the gateway and the runtime adapter as the components that must reload a renewed certificate from disk.

## Evidence

- `charts/lenny/templates/admission-policies/_webhook.tpl` issues a cert-manager `Certificate` for each admission webhook from the `selfSigned` Issuer `lenny-webhook-selfsign`, with no `duration`, and injects it into the webhook's `caBundle` with `cert-manager.io/inject-ca-from`.
- `cmd/lenny-webhook/main.go` reloads the serving certificate from disk after PKI-I1.

## Gap

The specification states no lifetime, issuer, SAN, or rotation behavior for the admission webhook serving certificates, and does not list the webhook server among the components that must reload a renewed certificate.

## Suggested resolution

Through a change, add a row for the admission webhooks to the §10.3 certificate table (issuer, lifetime, DNS SAN of the webhook Service, and cert-manager auto-renewal with `caBundle` injection), and name the webhook server and the Token Service in the **For long-running sessions:** reload rule.
