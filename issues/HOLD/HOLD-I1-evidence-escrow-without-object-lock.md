---
id: HOLD-I1
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0127.S10
---

# Evidence batches moved into escrow carry no object lock

## Specification

§12.8 sub-step 3 of the `--acknowledge-hold-override` admin action states that an escrow object "is immutable under MinIO object-lock in `COMPLIANCE` mode for the duration of the hold". Decisions 5 and 6 of [0186](../../changes/0186-legal-hold-and-escrow/decisions.md#decisions) replace that with a legal-hold lock that the escrow writer sets on each escrow object as it writes it and that the releaser clears before it deletes the object (LH-5, built by 0186.S4). Decision 31 of [0128](../../changes/0128-forensics-evidence-preservation/decisions.md#decisions) extends the lock to the security-hold copies that FE-3 writes under `security-hold/{tenant}/{case}/`.

## Evidence

- [0127](../../changes/0127-egress-and-git/change.md), "Evidence streams", **Erasure and holds.**: the `EvidenceStore` interface "has an operation that moves batches to the escrow prefix and rewraps their keys. It escrows marked batches, and at tenant teardown it also escrows every batch inside the retention window of a stream in the security retention class, marked or not". **Store.** writes the batches under `/{tenant_id}/evidence/{stream}/{hour}/` in the object store. Step 0127.S10 (EG-10) builds `EvidenceStore`.
- [0128](../../changes/0128-forensics-evidence-preservation/change.md) FE-3, **Tenant deletion.**: "`EvidenceStore` moves marked batches to the escrow prefix, unwraps per-session keys under the tenant KEK, and rewraps them under the escrow KEK before Phase 4a destroys the tenant key". FE-3, "Security retention class": tenant teardown moves the batches of a stream with `retentionClass: security` "into the escrow prefix, where they stay for `forensics.retention.afterTeardownDays`, regardless of any hold". Step 0128.S4 builds the escrow of evidence and the retention class.
- [0128](../../changes/0128-forensics-evidence-preservation/change.md) FE-3, **Object lock (decision 31).**: the objects written through the locking escrow writer are "the copies of artifacts, output files, checkpoint packs with the platform packs they reference, and transcripts, and the audit segment". The list names no evidence batch, and the `evidence` row of FE-3's table holds evidence through the held marker on manifest rows rather than through a copy.
- [0186](../../changes/0186-legal-hold-and-escrow/change.md) LH-5: the lock is set by `blobescrow.Writer.Write` and cleared by `legalholdescrow.Releaser`. Neither path reaches a batch that `EvidenceStore` moves.
- Code: `git grep -n EvidenceStore` on `main` at `db23a8a8f` matches only files under `changes/`. No `EvidenceStore` exists under `pkg/` or `cmd/`, and `spec/` does not name it, so the gap is in the decided designs rather than in built code.

## Gap

The decided designs write every escrow object of a legal hold and of a security hold through the locking escrow writer, except the evidence batches that `EvidenceStore` moves into the escrow prefix at tenant teardown. Those batches sit in the lock-enabled escrow bucket without a lock, so any holder of the escrow store's credentials can delete them while their hold is active, which is the defect F-12.8.63 records for the tenant-visible escrow. A batch escrowed under the security retention class outside any hold has no hold whose release would clear a lock: it stays for `forensics.retention.afterTeardownDays`, and no design names the path that deletes it at the end of that period or what that path does with a lock.

## Suggested resolution

The escrow operation of `EvidenceStore` writes each batch it moves through the locking escrow writer of 0186.S4, and every path that deletes an escrowed batch clears the lock first: the release of the hold that marked it, and the end of `forensics.retention.afterTeardownDays` for a batch of the security retention class, whose deleting path the owning design names. The lock interface of 0186.S4 provides the writer and the clear, and 0186.S4 does not build `EvidenceStore`. The candidate changes are [0127](../../changes/0127-egress-and-git/change.md), whose step 0127.S10 builds `EvidenceStore` and its escrow operation, and [0186](../../changes/0186-legal-hold-and-escrow/change.md), whose step 0186.S4 builds the locking writer. Step 0128.S4 of [0128](../../changes/0128-forensics-evidence-preservation/change.md), which builds the escrow of evidence at teardown and the security retention class and depends on both 0127.S10 and 0186.S4, calls the operation. The owner placed the fix in 0127.S10 on 2026-11-30, in the words "HOLD-I1: 0127.S10". 0127 ("Evidence streams", **Erasure and holds.**) now writes each escrowed batch through the locking writer and removes an escrowed batch only through `DeleteEscrowed`, which clears the lock first, for the release of a hold and for the expiry of a batch of the security retention class, which evidence retention runs from the end time recorded on the batch's manifest row. 0127.S10 depends on 0186.S4.
