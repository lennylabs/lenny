---
id: LOCALDEV-I4
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-17.4.36
---

# `lenny-ops` refuses the dev trust hook and suppresses its dev relaxations in production, and no section states either gate

## Specification

§17.4 Local Development Mode, **Dev mode guard rails** item 3 ("The `LENNY_DEV_MODE` flag is the single gate for all security relaxations in dev mode, including TLS bypass, the gateway's dev bearer-trust hook ..."); §25.4 **Authentication**.

## Evidence

- `cmd/lenny-ops/main.go` refuses `--bearer-trust-hmac-key-file` in production mode with `errDevTrustInProduction` and admits its dev relaxations only through `devRelaxed(devMode, production)`.
- Item 3 names only the gateway's hook, and §25.4 states no production override.
- BUILD-GAPS F-17.4.36 records the defect, filed from proposal 0103 on 2026-10-26.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

Two security gates in `lenny-ops` have no specification basis, so a reader of §17.4 expects `LENNY_DEV_MODE=true` to admit the `lenny-ops` relaxations in every environment, and nothing pins the production override against removal.

## Suggested resolution

Awaits the LOCALDEV area's M3 triage under v1 decision 9. The fix extends §17.4 item 3 or §25.4 **Authentication** to name the `lenny-ops` hook and relaxations and states that production mode refuses the hook and suppresses the relaxations.
