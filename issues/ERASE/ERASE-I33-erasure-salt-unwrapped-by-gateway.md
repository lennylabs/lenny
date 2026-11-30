---
id: ERASE-I33
status: open
kind: spec-defect
severity: medium
requirements: []
---

# §12.8 limits the salt to the erasure job's service account, while the job runs inside the gateway

## Specification

§12.8 **Access control:** "Only the erasure job reads the salt, and only during pseudonymization. The KMS decrypt permission required to unwrap the salt is scoped to the erasure job's service account — gateway replicas and runtime pods cannot decrypt it."

## Evidence

- Found by the second review of the erasure redesign for budget data (EW-20), and checked against the tree on 2026-11-30.
- `cmd/lenny-gateway/adminrouter.go` builds the erasure runner with `erasurejob.NewRunner` inside the gateway process.
- `pkg/tenancy/tenantstore/pgstore/pgstore.go` unwraps the salt with the tenant's KEK (`saltKEKAlias`, `tenant:<id>`) through `envelope.New(s.kms, saltKEKAlias(tenantID))` in the same process.

## Gap

The erasure job has no service account of its own. The gateway's service account holds the KMS decrypt permission, so every gateway replica can unwrap a tenant's salt while one exists, which §12.8 states it cannot.

## Suggested resolution

The owner decides. Either run the erasure job under its own service account with the decrypt permission scoped to it, or restate **Access control** to match the gateway's role and name the controls that bound it. If the owner adopts the per-erasure value of the erasure redesign's BE-2, the salt and this rule go away.
