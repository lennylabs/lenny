---
id: INSTALL-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-17.6.26
---

# The §17.6 installer "Target environment" question lists `local | dev | prod` and omits `staging`

## Specification

§17.6 Packaging and Installation, the installer question row "Target environment" and the **Note — independent axes.**; §17.9.1 Composition Dimensions, the **Environment** row (`local` | `dev` | `staging` | `prod`).

## Evidence

- `spec/17_deployment-topology.md` gives three values in the question row and the note, checked on 2026-11-30, and four in §17.9.1.
- The wizard accepts all four (`knownEnvironments` in `pkg/ctlcli/install.go`).
- BUILD-GAPS F-17.6.26 records the defect, filed from proposal 0103 on 2026-10-26.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

§17.6 and §17.9.1 disagree on the environment values, and §17.6 disagrees with the wizard it describes.

## Suggested resolution

Awaits the INSTALL area's M3 triage under v1 decision 9. The fix adds `staging` to the §17.6 question row and the note.
