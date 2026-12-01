---
id: UPGRADE-I2
status: closed
kind: spec-defect
severity: low
requirements: []
closed: obsolete
closed-by: proposal 0093 and the no-compatibility rule
legacy: F-10.5.15
---

# A gateway rollout across the keyed slot set ran two slot structures for one pod

## Specification

§10.5 Upgrade and Rollback Strategy (mixed-version gateway replicas coexist during a rollout).

## Evidence

- BUILD-GAPS F-10.5.15 (Info) recorded that a gateway built before proposal 0093 counts slots on an untagged string while a later one keeps the hash-tagged set, and its suggested resolution was "No code change", closing once every standing cluster runs a build with the hash-tagged set.
- Every build since proposal 0093 keeps the hash-tagged set, Lenny has no deployments outside the project, and `.claude/rules/design-principles.md` ("No compatibility machinery") forbids a migration path.

## Gap

The transition occurred only once, on test clusters, and no later rollout runs two key schemes.

## Suggested resolution

Closed as obsolete on 2026-11-30 by the retirement of `gateway-runtime-comms-remediation.md` (decision document "Retiring the gateway-runtime remediation plan", carry-over row "Close as done").
