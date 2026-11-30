---
id: AUDIT-I28
status: open
kind: build-gap
severity: low
requirements: []
---

# An audit payload that JCS cannot canonicalize reads broken after its INSERT

## Specification

§11.7 (Audit Logging), item 3, **Canonicalization** and **Stored row hash**: the hash covers the RFC 8785 canonical form of the payload, and every verifier compares the recomputed hash with the stored `row_hash`.

## Evidence

- `CanonicalPayload` in `pkg/audit/chain.go` falls back to the raw bytes when `jcs.Canonicalize` fails, for example on a number outside the float64 range, which Postgres `jsonb` accepts.
- `sealAndInsert` in `pkg/audit/auditstore/auditstore.go` stores `row_hash` computed over the payload as the writer passed it. Read back through `jsonb`, the payload's text differs, so the recomputed hash never equals `row_hash` and the row reads `broken`. Before step 0180.S3 the successor linked to the read-back hash, which hid the difference. Found by the general review of step 0180.S3 on 2026-11-29 (finding F9).

## Gap

A payload with such a number makes a lawful row read as tampered for as long as it exists.

## Suggested resolution

Refuse an append whose payload JCS cannot canonicalize, or canonicalize the payload as Postgres stores it before the hash is computed.
