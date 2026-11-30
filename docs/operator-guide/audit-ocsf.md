---
layout: default
title: Audit (OCSF wire format)
parent: "Operator Guide"
nav_order: 15
---

# Audit Logging and the OCSF Wire Format

{: .note }
> **Reviewing Lenny for security or compliance? Start at [Security Principles](security-principles) §1.6 and §3.** This page is the wire-format reference: OCSF v1.1.0 field mapping, hash-chain integrity, SIEM delivery configuration, and verifier guidance.

Lenny persists audit records in Postgres with a hash-chained append-only schema (see [Security](security.md#audit-logging)). Every record that leaves the Postgres hot tier — to an external SIEM, a pgaudit sink, a webhook subscriber, or an agent-operability audit query — is serialized as an [OCSF (Open Cybersecurity Schema Framework) v1.1.0](https://schema.ocsf.io/1.1.0/) JSON record. OCSF is the single wire format. There is no alternative format and no per-deployer format switch.

---

## Why OCSF

- **SIEM compatibility.** Splunk, Microsoft Sentinel, Google Chronicle, Panther, and others parse OCSF records natively, so no per-vendor connector is needed.
- **Audit portability.** OCSF is a vendor-neutral CNCF-adjacent standard, so audit data remains portable if you later change SIEMs.
- **Stable field names.** Lenny's internal schema can evolve without changing the external wire format.

---

## Field mapping (Lenny → OCSF)

Lenny's audit row columns and payload fields map onto OCSF class attributes deterministically:

| Lenny field | OCSF attribute |
|---|---|
| `id` | `metadata.uid` |
| `sequence_number` | `metadata.sequence` |
| `tenant_id` | `metadata.tenant_uid` |
| `created_at` | `time` (numeric epoch ms) |
| `event_type` | `class_uid` + `activity_id` |
| `user_id` | `actor.user.uid` |
| `caller_kind` (`human` \| `service` \| `agent`) | `actor.user.type` |
| `operation_id` | `metadata.correlation_uid` |
| `session_id` | `metadata.labels["lenny.session_id"]` |
| `policy_result` | `disposition` + `disposition_id` |
| `denial_reason` | `status_detail` |
| `resource_type`, `resource_id` | `resources[0].type`, `resources[0].uid` |
| `source_ip` | `src_endpoint.ip` |
| `user_agent` | `http_request.user_agent` |
| `prev_hash`, `chainIntegrity` | `unmapped.lenny_chain.{prev_hash,integrity}` |
| `genesis_nonce` (first entry only) | `unmapped.lenny_chain.genesis_nonce` |
| Remaining Lenny payload fields | `unmapped.lenny.*` |

The full class-uid/activity-id mapping is maintained in the repository's `schemas/ocsf-mapping.yaml` file and regenerated in CI from Lenny's event-type catalog.

---

## Hash-chain integrity across the wire format

Lenny computes the `prev_hash` chain over the **canonical Postgres tuple** (not over OCSF bytes). OCSF translation is a pure rendering step — it cannot affect chain integrity. External verifiers can either:

- Recompute the chain from `unmapped.lenny_chain.prev_hash` combined with the reversible OCSF fields, OR
- Fetch the raw canonical pre-OCSF tuple via `GET /v1/admin/audit-events/{id}?format=raw-canonical` (requires the `audit:raw-canonical:read` scope).

Chain integrity status is surfaced on every response envelope as `chainIntegrityReport` (`verified`, `broken`, `gap_suspected`, `rechained_post_outage`, `redacted_gdpr`) plus per-record `unmapped.lenny_chain.integrity`.

Each `audit_log` row stores its own hash in the `row_hash` column (32 bytes): the SHA-256 of the row's canonical tuple as the INSERT wrote it. A row's `prev_hash` is the `row_hash` of the row before it in `sequence_number` order. No database role can change `row_hash`, and a GDPR redaction leaves it unchanged, so it keeps the row's hash from before any redaction. The [Security guide](security.md#audit-chain-integrity) describes the grants and the trigger that protect the column.

The verifiers are the audit query API's chain verifier, the gateway's startup and periodic chain-continuity checks, the gateway's periodic redaction receipt scan, and an external verifier. Each one checks a row in two ways:

1. It recomputes the row's hash from the row's stored columns and compares it with the row's `row_hash`. A row whose recomputed hash differs from `row_hash` is `broken`, unless it carries the redaction marker and a redaction receipt that verifies, whose `original_hash` equals `row_hash` and whose `new_hash` equals the recomputed hash. Such a row is `redacted_gdpr`. A rewrite of a row's payload without a matching receipt therefore reads `broken` at the rewritten row, including the tenant's newest row, which no later row links to yet.
2. It checks that the row's `prev_hash` equals the `row_hash` of the row before it, from the start of the link checks described below.

The verifiers check the `prev_hash` links of a tenant's chain from the tenant's first row that is not a `gdpr.*` row. The retention sweep deletes rows only below that row, and it keeps `gdpr.*` rows for `audit.gdprRetentionDays`, so a kept `gdpr.*` row before it can sit beside rows the sweep removed. Such a row is checked alone: its recomputed hash against its `row_hash`, and against its redaction receipt when it carries the redaction marker or has a receipt. No later row links to it, and the comparison with `row_hash` detects an unmarked change of its payload all the same. The first row checked carries the genesis sentinel, the `prev_hash` value of a chain's first row (64 zero hexadecimal digits), only when its `sequence_number` is 1; otherwise its own link is not checked. Every row after it must link to the row before it. An external verifier that recomputes the chain from the `audit_log` table reads each row's `row_hash` with its other columns and applies the same checks and the same start.

The `lenny_audit_immutability` trigger refuses an INSERT whose `prev_hash` does not equal the tenant's tail `row_hash`, whose `sequence_number` is not above the tail's, or whose `created_at` is more than `audit.maxCreatedAtSkewSeconds` (default 300) seconds ahead of the database clock. It applies these checks to every database role. A row's `created_at` therefore lies at most that bound ahead of the database clock at its INSERT, and it can lie any distance behind it, as a deferred write's original timestamp does. `created_at` is not monotonic in `sequence_number`, so a verifier orders rows by `sequence_number`.

---

## Verifying redaction receipts

A GDPR erasure rewrites the payload of a dead-lettered audit row in place, which breaks that row's content hash. The erasure job writes a redaction receipt for each rewritten row, and the receipt's signature authorizes the break. A verifier accepts a `redacted_gdpr` row only when the row's receipt verifies; a row whose receipt is absent or does not verify is `broken`. The erasure job commits the payload rewrite and the receipt in one transaction, and an audit query for one tenant (`?tenantId=`) reads the tenant's rows and receipts in one database snapshot, so a query for one tenant that overlaps an erasure reports the row as it stood before the redaction or as `redacted_gdpr`. A platform-admin query across tenants verifies each chain without the receipts and reports a redacted row `broken`; the row after it links to the redacted row's stored `row_hash` and is not affected. When verifying from the tables directly, read `audit_log` and `audit_redaction_receipts` in one `REPEATABLE READ` transaction, or in one statement that joins them. The [Security guide](security.md#redaction-receipt-signing-key) describes the receipt signing key and its rotation.

A receipt is a row of the `audit_redaction_receipts` table, located by the redacted row's `tenant_id` and `sequence_number`. Its signed fields are `receipt_id`, `audit_event_id`, `tenant_id`, `sequence_number`, `original_hash`, `new_hash`, `erasure_job_id`, `legal_basis`, `redactor_identity`, and `timestamp`. The `signature` column holds the signature, and `signature_kms_key_id` names the KMS key version that produced it.

A receipt binds the row's content before and after the redaction: `original_hash` is the row's hash before the rewrite, which equals the row's stored `row_hash` and the next row's `prev_hash`, and `new_hash` is the hash of the redacted row. The erasure job computes `original_hash` from the row's columns as it reads them, so a receipt for a row whose payload was changed before the redaction carries an `original_hash` that differs from `row_hash`, and the row reads `broken`. A row appended after a redaction links to the redacted row through its `row_hash` in the same way as a row written before it: when an erasure redacts the tenant's newest row, the erasure's own `gdpr.erasure_deadletter_redacted` event takes that row's `row_hash` as its `prev_hash`. A row matches its receipt only while its current hash equals `new_hash`, so a redacted row whose payload was rewritten again after the redaction is `broken` even when its receipt's signature verifies. A row that has a receipt is checked this way even when its payload no longer carries the redaction marker, such as a row written back to its pre-redaction content.

An external verifier checks a receipt as follows:

1. Fetch the trusted public keys from `GET /v1/admin/audit-receipt-keys`, which requires the `platform-admin` or `tenant-admin` role. The response lists one entry per trusted key, each with its `keyId`, the algorithm `ES256`, and the public key as a JSON Web Key (`jwk`) whose `kid` equals the `keyId`. The trusted keys are the keys the `platform:audit-signing` and `platform:audit-verify` aliases name and the retired receipt keys that `audit.retiredReceiptKeyIds` lists.
2. Select the key whose `keyId` equals the receipt's `signature_kms_key_id`. A receipt whose key identifier matches no listed key does not verify.
3. Build the signed bytes: a JSON object of the ten signed fields, serialized with the RFC 8785 JSON Canonicalization Scheme. In that object, `original_hash` and `new_hash` are lowercase hexadecimal strings, `sequence_number` is a number, the identifiers are strings, and `timestamp` is an RFC 3339 UTC string with at most six fractional digits and no trailing zeros, such as `2026-11-26T09:00:00.123456Z`.
4. Verify the signature as ES256 over the SHA-256 digest of those bytes. The signature is 64 bytes: the big-endian `r` followed by the big-endian `s`, each 32 bytes.
5. Recompute the redacted row's hash from its current columns, as for any row of the chain, and confirm that it equals the receipt's `new_hash`, and that the receipt's `original_hash` equals the row's stored `row_hash`.

```json
{
  "keys": [
    {
      "keyId": "arn:aws:kms:us-east-1:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab",
      "alg": "ES256",
      "jwk": {
        "kty": "EC",
        "crv": "P-256",
        "x": "<base64url>",
        "y": "<base64url>",
        "kid": "arn:aws:kms:us-east-1:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab",
        "alg": "ES256",
        "use": "sig"
      }
    }
  ]
}
```

---

## OCSF version

Current wire version is **OCSF v1.1.0**, advertised on every record via `metadata.version` and on every `/v1/admin/audit-events` response envelope via `ocsfVersion`. Version upgrades are coordinated releases — there is no runtime-selectable dual-version emission.

---

## SIEM delivery

Configure `audit.siem.endpoint` in your Helm values:

```yaml
audit:
  siem:
    endpoint: "https://siem.example.com/ingest"
    failureThresholdPercent: 5
    maxDeliveryLagSeconds: 30
```

The SIEM forwarder POSTs OCSF JSON records to this endpoint. At startup the gateway sends a test OCSF record and refuses to start until it is acknowledged.

Monitor delivery health via:

- `lenny_audit_chain_verification_broken_total` — detected tampering.
- `lenny_audit_chain_rechained_post_outage_total` — chain rewrites after `lenny-ops` deferred-write recovery (expected during outages).
- `AuditSIEMDeliveryLag` alert — fires when lag exceeds `maxDeliveryLagSeconds`.
- `AuditPartitionDropBlocked` alert — fires when the SIEM forwarder falls too far behind partition GC.
- `AuditRetentionHeld` alert — fires when the retention sweep has kept a tenant's rows that are not `gdpr.*` past the retention cutoff, other than the tenant's newest row, for 24 hours. A row the SIEM delivery guard holds fires `AuditPartitionDropBlocked` as well. The [audit-retention-held runbook](../runbooks/audit-retention-held.md) tells the causes apart.

For regulated tenants (`complianceProfile: soc2 | fedramp | hipaa`) a configured SIEM endpoint is mandatory — the gateway refuses to start without one.

---

## Sample OCSF record (session terminated)

```json
{
  "metadata": {
    "version": "1.1.0",
    "uid": "01HNXZM8QR9K7SJQ5T2N3PV4WE",
    "sequence": 1847321,
    "tenant_uid": "t_acme",
    "correlation_uid": "op_8f3c2a",
    "labels": { "lenny.session_id": "sess_abc123" }
  },
  "time": 1745572800000,
  "class_uid": 6003,
  "activity_id": 4,
  "actor": {
    "user": {
      "uid": "user_alice",
      "type": "User"
    }
  },
  "disposition": "Success",
  "disposition_id": 1,
  "resources": [
    { "type": "session", "uid": "sess_abc123" }
  ],
  "unmapped": {
    "lenny_chain": {
      "prev_hash": "a3f1...c7e2",
      "integrity": "verified"
    },
    "lenny": {
      "terminated_by": "admin",
      "reason": "operator_initiated"
    }
  }
}
```

---

## Related

- [Security](security.md) — audit integrity controls, hash chaining, append-only grants.
- [Reference: Configuration](../reference/configuration.md) — `audit.*` Helm values.
- [CloudEvents catalog](../reference/cloudevents-catalog.md) — audit records travel as the `data` field of a CloudEvents envelope when delivered over the operational event stream.
