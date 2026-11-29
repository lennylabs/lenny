# Steps: 0177 Shared signing keys for upload tokens and redaction receipts

## Validation owed

The formal verifications FV-2 (upload tokens) and FV-3 (the audit chain and redaction receipts) under "Formal verifications owed before M3" in [the v1 program](../programs/v1.md), which the owner set on 2026-11-26.

## Steps

### 0177.S1 Shared signing keys, consumed state, and receipt signing
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [UPLOAD-I1, AUDIT-I2, AUDIT-I3, AUDIT-I4]

Open decisions O4, O5, and O6, raised while the step was built, touch it: the branch builds O4 option (a), O5 option (a), and O6 option (b), and a different answer changes the receipt key set, the ring's verification time, or the chain verifier. Decisions 7, 8, and 9 settle O5, O6, and O4, and step 0177.S2 builds them. When the step was framed, no open decision touched it: decisions 3, 4, and 5 settle the store (Postgres only), the behavior when the ring cannot be refreshed (stop minting, keep verifying), and the receipt key (KMS signing). §7.1 **`uploadToken` format and security properties**, §12.8 step 14 **`RedactionReceipt` schema.**, §12.3 for the key table, §12.9 for the classification of the signing keys, and the §15 admin route for the receipt public keys, as SK-5 and SK-6 in `change.md` state. Then the signing-key store in Postgres, keyed by purpose and serving the upload-token purpose, with rotation with a publish lead, refresh, and the sweep of each purpose's retired keys (SK-2), the shared consumed state (SK-3), the failure behavior (SK-4), the receipt signer that signs inside the KMS through `kms.Provider.Sign` in place of `deadletterredaction.NewKMSReceiptSigner`, the public-key lookup by key identifier in `pkg/kms`, and the chain verifier's check of the receipt signature (SK-6), the wiring in `cmd/lenny-gateway/token_signing.go` and `cmd/lenny-gateway/adminrouter.go`, and the unit, component, contract, load_local, integration, chaos, and security tests. Then `docs/operator-guide/security.md`, `docs/operator-guide/configuration.md`, `docs/operator-guide/audit-ocsf.md`, `docs/runbooks/audit-redaction-receipt-missing.md`, and `docs/api/admin.md`. The step closes [UPLOAD-I1](../../issues/closed/UPLOAD/UPLOAD-I1-upload-token-keys-and-consumed-state-per-replica.md), [AUDIT-I2](../../issues/closed/AUDIT/AUDIT-I2-redaction-receipt-signing-key-per-process.md), [AUDIT-I3](../../issues/closed/AUDIT/AUDIT-I3-chain-verifier-accepts-unverified-receipt-signatures.md), and [AUDIT-I4](../../issues/closed/AUDIT/AUDIT-I4-receipt-signing-key-reference-is-undefined.md) (decision 2). It lands before any milestone whose tests run more than one gateway replica (decision 1).

### 0177.S2 The receipt key set, the verification time of replaced keys, and the check against new_hash
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0177.S1]
- closes: [UPLOAD-I2, AUDIT-I5]

Decisions 7, 8, and 9. First the specification: §7.1 **`uploadToken` format and security properties** states that a replaced key verifies for the stale bound plus the longer of the overlap window and the token lifetime (decision 7), and §12.8 step 14 states the check of a redacted row against the receipt's `new_hash` (decision 8) and the set of receipt keys a verifier trusts, with the setting of retired receipt keys (decision 9). Then `signingkeys.UploadTokenPolicy` and its wiring in `cmd/lenny-gateway/token_signing.go` derive the verification time from the stale bound, the overlap window, and `maxCreatedStateTimeoutSeconds`; the chain verifier and the periodic receipt scan in `pkg/audit/integrity` compare a redacted row's content hash with `new_hash`; the erasure path writes a chained receipt for a second redaction of a row if a row can be redacted twice; and the chain verifier and the periodic receipt scan trust the retired receipt keys the new setting lists, read through the `kms.Provider` lookup by key identifier (decision 9). The tests: a token minted by a replica at its stale bound verifies on a peer until it expires; a token lifetime above the overlap window verifies across a rotation; a redacted row rewritten again reads `broken`; a legitimate second redaction verifies; a receipt signed by a retired key on the list verifies after two rotations; and a receipt signed by a key outside the trusted set reads `broken`. Then `docs/operator-guide/security.md`, `docs/operator-guide/configuration.md`, and `docs/operator-guide/audit-ocsf.md`. The step closes [UPLOAD-I2](../../issues/closed/UPLOAD/UPLOAD-I2-stale-replica-mints-tokens-peers-refuse-before-expiry.md) and [AUDIT-I5](../../issues/closed/AUDIT/AUDIT-I5-receipt-check-ignores-the-signed-new-hash.md).

### 0177.S3 The append after a redacted tail row
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0177.S2]
- closes: [AUDIT-I6]

Decision 10. §11.7 and §12.8 step 14 state that a row appended after a redacted row links to that row's `original_hash`. Then the append path of `pkg/audit/auditstore` (`scanTail`) reads the tail row's receipt and links to its `original_hash` when the tail is redacted, with unit and component tests that redact a tenant's newest audit row, append the erasure's `gdpr.erasure_deadletter_redacted` event and a later row, and verify the chain, and the security test of the receipt check extended to the tail case. Then `docs/operator-guide/audit-ocsf.md` and the receipt-missing runbook where they describe the chain. The step closes [AUDIT-I6](../../issues/closed/AUDIT/AUDIT-I6-row-appended-after-a-redacted-tail-links-to-its-post-redaction-hash.md).

### 0177.S4 Upload-token key incidents and the digest check
- status: Landed
- lanes: [specification, code, documentation]
- depends-on: [0177.S2]
- closes: [UPLOAD-I6, UPLOAD-I8, UPLOAD-I9, UPLOAD-I10, UPLOAD-I11, UPLOAD-I15]

Decision 11. First the specification: §7.1 **`uploadToken` format and security properties** states that the verifier refuses a token whose digest differs from the session row's recorded digest, with the rule for an empty digest; that create-and-start marks the token consumed; that a replaced key is never selected for signing after its retirement; and the admin "rotate now" operation in §15 with its audit event. Then the digest comparison in `verifyUploadTokenValue`, in constant time; the consumed mark in the create-and-start write; `Insert` keeping an earlier `delete_after` and `SigningKey` skipping a retired key in `pkg/signingkeys`; and the admin operation through the normal write path, with unit, component, contract, and security tests (a forged token for a live session is refused, a create-and-start token is refused after start, a forced rotation keeps every legitimate token valid). Then `docs/operator-guide/security.md` (the limit and the incident procedure), `docs/api/admin.md`, and the runbook. Decision 13 adds the bound on forced rotations: §7.1 **Forced rotation**, the §12.3 key table, and the §15.1 row of the route state that a forced rotation is refused with `409 INVALID_STATE_TRANSITION` while the newest key is a forced rotation's key that is not active yet; `platform_signing_keys` records whether a forced rotation wrote a key; `Ring.RotateNow` refuses such a call and the route maps the refusal; unit tests on the boundary (a pending forced key refuses, the same key at its activation instant does not, a pending scheduled key does not), a component test over Postgres, and the contract test of the route; then `docs/api/admin.md`, `docs/operator-guide/security.md`, and the runbook. The step also rewords the §7.1 sentence on the retirement instant to what the model of change 0179 shows ([UPLOAD-I15](../../issues/closed/UPLOAD/UPLOAD-I15-retired-key-sentence-overstates-what-a-stale-replica-does.md)), and closes [UPLOAD-I11](../../issues/closed/UPLOAD/UPLOAD-I11-forced-key-rotations-have-no-bound.md).

### 0177.S5 A horizon on the forced-rotation refusal
- status: Cancelled
- lanes: [specification, code, documentation]
- depends-on: [0177.S4]
- closes: []

Cancelled by decision 3 of change [0182](../0182-client-chosen-upload-secret/decisions.md) on 2026-11-27 (owner's answer to UC-3), which withdraws decision 14; its specification, code, test, and documentation commits on the branch `change/0177.S5-forced-key-horizon` are not merged, and the branch is deleted once step 0182.S2 lands, which closes UPLOAD-I16 and UPLOAD-I18 as obsolete. The step would have built decision 14. First the specification: §7.1 **Forced rotation** and the §15.1 row of `POST /v1/admin/upload-token-keys/rotate` state that the refusal of decision 13 holds only while the pending forced key's `active_from` is at most one publish lead plus the clock-skew margin ahead, and that a forced rotation otherwise writes the next slot, retiring that key, with a logged warning. Then `Ring.RotateNow` in `pkg/signingkeys` with unit tests on the boundary (a pending forced key at exactly one publish lead plus the margin ahead refuses, one tick further does not and is retired), a component test over Postgres with a planted far-future forced row, and the contract test of the route; then `docs/api/admin.md`, `docs/operator-guide/security.md`, and the runbook's escalation. The upload-token model under `tests/formal/uploadtokens/` gains the horizon and is rerun, leaving out any check a known counterexample still breaks.

