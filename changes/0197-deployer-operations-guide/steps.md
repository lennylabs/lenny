# Steps: 0197 Deployer operations guide and templates

## Validation owed

- **The tools of the templates.** Before 0197.S1, confirm against each tool's current documentation the API versions and fields the templates use (CloudNativePG `Cluster`, `Backup`, and `ScheduledBackup`; pgBackRest configuration; Velero `Schedule`; Argo CD `Application` sync options; Flux `HelmRelease` CRD policies; Alertmanager configuration; Grafana dashboard schema), and record the source and the date in the step's digest ("Findings" in `.claude/rules/working-practices.md`).

## Steps

### 0197.S1 Deployer operations guide and templates
- status: Planned
- aliases: [OG-1 to OG-7]
- lanes: [specification, code, documentation]
- depends-on: [0195.S7, 0195.S8, 0195.S9]

OG-1 to OG-7 of `change.md`, under decisions 1 to 3, after "The tools of the templates" under "Validation owed". It moved here from 0195.S14 under 0195 decision 27. First the specification: under decision 3, the chart option `monitoring.dashboards.enabled` in the Helm values of §17, off by default; and `LennyCronJobFailed` in §16.5. Then the code: the templates under `deploy/examples/` (decision 1) as OG-5 lists them, linking `compose/grafana/provisioning/dashboards/lenny.json` rather than copying it; the fix in place of `deploy/terraform/cloud/aws/managed-services.tf` (`backup_retention_period` and `skip_final_snapshot`); the dashboard option and `LennyCronJobFailed` in `pkg/alerting/rules` with their chart and rule tests; and the docs-tier gate `TestDeployExamplesValidate` with the vendored CRD and Alertmanager schemas under `tests/testdata/` and its entry in `gateDocsFiles` (`cmd/lenny-test/cmd_gate.go`, a merge-gate path reviewed with the `review` skill) (decision 2); the release attaches the `deploy/examples/` tree as an archive, a change to `.github/workflows/release.yml`, also a merge-gate path. Then the new page `docs/operator-guide/operations.md` and the edits of `disaster-recovery.md` (with its section "Backup obligations"), `upgrades.md`, `observability.md`, `security.md`, `scaling.md`, `namespace-and-isolation.md`, `agent-operability.md`, `audit-ocsf.md`, `installation.md`, and `docs/alerting/routing-recommendations.md` that "Documentation" lists, each with `spec` front matter and links to its templates at the release tag. It depends on 0195.S7, 0195.S8, and 0195.S9, whose procedures the guide describes. It closes the AWS reference backups issue of "Issues to file" once filed.
