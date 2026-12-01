---
id: PKI-I5
status: open
kind: test-gap
severity: low
requirements: []
---

# The egress PKI's coverage without `mtls.enabled` relies on a Kind overlay that 0189 turns on

## Specification

[`0127-egress-and-git`](../../changes/0127-egress-and-git/change.md) "Transport security", **The egress PKI.**: the chart renders the egress PKI "whenever `netagent` is enabled, whatever `mtls.enabled` says".

## Evidence

- 0127's "Tests", the `chaos` tier, **The egress PKI without `mtls.enabled`.**: "The Kind overlay, which keeps `mtls.enabled: false`, runs every TLS hop and the binding push, so the `e2e_kind` tier exercises them before R14".
- [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) TI-6 sets `mtls.enabled: true` in `tests/testinfra/kind/e2e-values.yaml` in 0189.S2.
- Found by the adversarial general review of 0189 on 2026-11-30 (finding L9).

## Gap

Once 0189.S2 lands, no end-to-end run exercises the egress PKI with `mtls.enabled: false`, so a render or start that depends on the other PKI would pass the tiers.

## Suggested resolution

0127.S11 covers the egress PKI's independence from `mtls.enabled` with a chart render test and a component test with `mtls.enabled: false`, or the overlay gains a second profile. If the owner answers 0189 open decision O9 with option (a), `mtls.enabled: false` remains only in dev mode, and the test covers dev mode.
