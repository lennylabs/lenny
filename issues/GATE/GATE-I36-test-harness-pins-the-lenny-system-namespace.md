---
id: GATE-I36
status: open
kind: test-gap
severity: low
requirements: []
---

# The end-to-end, security, and chaos harness pins the `lenny-system` namespace

## Specification

§25.4 (The `lenny-ops` Service): "All resources live in the `{Release.Namespace}` namespace (default `lenny-system`)". `TESTING.md` defines the `e2e_kind`, `security`, and `chaos` tiers that install the chart into the shared Kind cluster.

## Evidence

- `tests/security/network_policy_test.go` declares `const lennySystemNS = "lenny-system"`, and `tests/security/tls_test.go` reads every PKI object from that namespace and checks namespaced Issuers only.
- `grep -rn lenny-system tests/testinfra/kind` finds 115 references, and 43 files under `tests/e2e_kind`, `tests/security`, and `tests/chaos` name the namespace.
- The `lenny-e2e` Kind cluster is shared by worktrees, so a run that installs into another namespace changes the cluster the other worktrees use.
- Found by the adversarial general review of [`0189-in-cluster-tls-identities`](../../changes/0189-in-cluster-tls-identities/change.md) on 2026-11-30 (finding M4).

## Gap

No end-to-end test can install the release into a namespace other than `lenny-system`, so the namespace independence that 0189.S1 and KADMIT-I2 restore is covered only by chart render and unit tests.

## Suggested resolution

Read the release namespace from one harness setting with `lenny-system` as its default, replace the constants and literal names with it, and add an `e2e_kind` run that installs into another namespace once KADMIT-I2 is closed, in a cluster or a time slot that the other worktrees do not share.
