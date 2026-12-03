# Decisions: 0197 Deployer operations guide and templates

## Open decisions

## Decisions

The owner answered these on 2026-12-02 while they were open decisions O22 to O24 of [0195](../0195-retire-lenny-ops/decisions.md), in the owner's words: "O22-O23: ok" and "O24: ok".

1. **Where the deployer templates live (0195 O22, 2026-12-02).** Option (a): a tracked tree `deploy/examples/` beside `deploy/terraform/`, one directory per operational job (for example `deploy/examples/backup/cloudnativepg/`), released with each Lenny tag and linked from the documentation page that explains each job. Rejected: code blocks inside the documentation pages (b), and a separate first-party repository released on its own version (c).
2. **A gate checks the templates (0195 O23, 2026-12-02).** Option (a): a general gate of the docs tier, `TestDeployExamplesValidate`, listed in `gateDocsFiles` (`cmd/lenny-test/cmd_gate.go`), that parses every file under `deploy/examples/`, validates each Kubernetes manifest against the schema of its kind (the chart's CRDs and the CRD schemas of CloudNativePG, Velero, Argo CD, Flux, and the Prometheus Operator, vendored at pinned versions under `tests/testdata/`), renders the chart with each values example, and loads each Alertmanager configuration (against a vendored JSON schema with `github.com/santhosh-tekuri/jsonschema/v5`, which `go.mod` already requires) and Grafana dashboard. It needs no cluster. Rejected: an added `e2e_kind` case that runs the backup and restore examples end to end (b), and no check (c).
3. **Only the dashboards become a chart option (0195 O24, 2026-12-02).** Option (b): `monitoring.dashboards.enabled` (default `false`) renders `compose/grafana/provisioning/dashboards/lenny.json` and any further dashboards as ConfigMaps with the Grafana sidecar's label. No backup option joins the chart, because CloudNativePG deprecated the in-tree `barmanObjectStore` in release 1.26 and plans its removal in 1.32.0 in favor of the Barman Cloud Plugin, and a chart-owned backup would bring back the backup bucket, credentials, and retention that 0195 decision 15 removed. Rejected: no chart option (c), and a `postgres.backup.*` option with the dashboards (a).
4. **This change exists (0195 O28).** Recorded in full as [0195 decision 27](../0195-retire-lenny-ops/decisions.md).
