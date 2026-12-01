---
id: PKI-I4
status: open
kind: build-gap
severity: medium
requirements: []
---

# The chart does not require the projected token audience, and renders it only with `mtls.enabled`

## Specification

§10.3 (mTLS PKI), **Projected SA token:**: the audience "is configured via Helm value `global.saTokenAudience`, which is a **required chart value with no default** — `helm install/upgrade` fails templating if unset".

## Evidence

- `charts/lenny/values.yaml` sets `global.saTokenAudience: ""`, with the comment "the gateway treats an empty audience as 'no audience check' so a stock `helm install` still serves traffic". No template marks the value `required`.
- `charts/lenny/templates/gateway-deployment.yaml` renders `--sa-token-audience` only inside `{{- if .Values.mtls.enabled }}`.
- `leasecontrol.RequireSATokenInterceptor` (`pkg/gateway/platformtools/leasecontrol/satoken.go`) passes every call through when the audience is empty.
- `tests/testinfra/kind/e2e-values.yaml` sets no audience.
- Found by the adversarial general review of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) on 2026-11-30 (finding H3).

## Gap

A default install checks no projected token on `LNK-GWCONTROL`, and an install with `mtls.enabled: false` checks none even when the audience is set, so the token layer of §10.3's defense in depth is off, and the session binding of 0189 TI-4 has no caller identity from the token.

## Suggested resolution

Open decision O10 of 0189 asks the owner whether the chart requires the value as §10.3 states, with a recommendation that it does. Under that answer, 0189.S2 and 0189.S3 make the value required, render the flag whatever `mtls.enabled` says, and set an audience in the Kind overlay, and this issue is planned in those steps. Under another answer, §10.3 changes to match.
