---
id: AUDIT-I32
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0180.S4
---

# The OCSF wire format does not carry the stored row hash

## Specification

§11.7 (Audit Logging), the OCSF wire format table and item 3, **Stored row hash**, and §12.8 (Compliance Interfaces), the `RedactionReceipt` schema: an external verifier compares each row's recomputed hash with its stored `row_hash`. Decision 16 of change 0180 (owner, 2026-11-29) puts `row_hash` on the wire.

## Evidence

- `ChainExt` in `pkg/audit/ocsf/ocsf.go` carries `prev_hash`, `integrity`, and `genesis_nonce`, and no row hash; the paths that build an OCSF record from an audit row (`translation.go`, `outbox.go`, `publish.go`, `retranscribe.go`, `opsescalate.go` in `pkg/audit/auditstore`, and `pkg/gateway/api/admin/audit_query.go`) do not read `row_hash`.
- The raw-canonical output's `hash` field (`rowToCanonical` in `pkg/gateway/api/admin/audit_query.go`) carries the row's `Hash`, which is the stored `row_hash` since step 0180.S3, and §25.9 does not name it.
- Found by the general review of step 0180.S3 on 2026-11-29 (finding F4).

## Gap

An external verifier that reads the OCSF stream or the raw-canonical output, rather than `audit_log`, cannot check the content of the tenant's newest row, nor of a `gdpr.*` row before the start of the link checks.

## Suggested resolution

Step 0180.S4: add `row_hash` to `unmapped.lenny_chain`, carry it through every path that builds an OCSF record, and state the raw-canonical `hash` field as the stored `row_hash`.
