---
id: OPSHEALTH-I1
status: open
kind: build-gap
severity: low
requirements: []
---

# The certificate health check and the doctor read Certificates in the release namespace only

## Specification

§25.6 (Diagnostic Endpoints) and §25.8, "Cert-Manager Integration", have the `cert_manager` health check and `doctor` judge the deployment's cert-manager Certificates.

## Evidence

- `charts/lenny/templates/ops-rbac.yaml` grants `lenny-ops` `get`, `list`, `watch`, and `patch` on `certificates` through the `Role` `lenny-ops-namespace` in the release namespace, and its `ClusterRole` holds no `certificates` rule.
- `classifyCert` in `pkg/ops/opsservice/certmanager.go` and `detectCertExpiring` in `cmd/lenny-ops/doctorremediator.go` therefore see only the release namespace's Certificates.
- [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) decisions 3 and 4 placed a cert-manager `Certificate` per agent pod in the agent namespaces and an intermediate CA in cert-manager's cluster resource namespace; its open decision O8 reopens both, and its recommended option keeps every cert-manager object in the release namespace.
- [`0142-security-oversight`](../../changes/0142-security-oversight/change.md) SO-6 rewrites the windows and the remedy and does not state the namespaces it reads.
- Found by the adversarial general review of 0189 on 2026-11-30 (finding M7).

## Gap

A cert-manager Certificate that Lenny depends on and that lives outside the release namespace is neither reported by the health check nor handled by `doctor`. Under decisions 3 and 4 as settled, that covers every agent-pod certificate and the intermediate CA, whose expiry would stop every agent pod.

## Suggested resolution

Triage after the owner answers 0189 O8. If any Lenny Certificate lives outside the release namespace, state in §25.8 which namespaces the check reads, grant `lenny-ops` read on `certificates` there, and have SO-6's `isCA` rule cover the CA. If every Certificate lives in the release namespace, close this issue as obsolete.
