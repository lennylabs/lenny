// SPDX-License-Identifier: MIT

package auditstore

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/audit"
)

// acceptAllReceipts is a ReceiptVerifier that accepts every signature, so
// these tests exercise the link and the receipt bindings alone; the
// signature check has its own tests in pkg/audit.
type acceptAllReceipts struct{}

func (acceptAllReceipts) VerifyReceipt(audit.RedactionReceipt) error { return nil }

// redactAsStored rewrites row's payload to the redacted form and returns the
// row as scanRow reads it back from audit_log, its Hash the stored row_hash
// the redaction left unchanged, with the receipt the erasure writes for it.
func redactAsStored(row audit.Row, at time.Time) (audit.Row, audit.RedactionReceipt) {
	rcpt := audit.RedactionReceipt{
		AuditEventID: row.ID,
		TenantID:     row.TenantID,
		RedactedSeq:  row.Seq,
		OriginalHash: audit.ComputeHash(row),
	}
	row.Payload = audit.BuildRedactedPayload(row.EventType, "mapping_missing", at)
	rcpt.NewHash = audit.ComputeHash(row)
	return row, rcpt
}

// successorOf seals the row an append writes after tail, as sealAndInsert
// does once scanTail has read the tail.
func successorOf(tail audit.Row, eventType string, at time.Time) audit.Row {
	row := audit.Row{
		ID:                 "row-next",
		Seq:                tail.Seq + 1,
		TenantID:           tail.TenantID,
		EventType:          eventType,
		EventSchemaVersion: audit.DefaultEventSchemaVersion,
		Payload:            json.RawMessage(`{"x":1}`),
		Timestamp:          at,
		PrevHash:           audit.LinkHash(tail),
	}
	row.Hash = audit.ComputeHash(row)
	return row
}

// TestARowAppendedAfterARedactedTailLinksToItsStoredHash pins the link a row
// appended after a redacted tail row carries: the tail's stored row_hash,
// which the redaction left unchanged, so the append reads no receipt and the
// chain built from the stored rows reads redacted_gdpr. A receipt whose
// original_hash is not the stored hash, such as one signed for a row whose
// payload was rewritten before the redaction, does not explain the
// redaction, and the chain reads broken.
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
func TestARowAppendedAfterARedactedTailLinksToItsStoredHash(t *testing.T) {
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	chain := audit.NewChain("acme")
	chain.Append("session.created", json.RawMessage(`{"user_id":"alice@acme.com"}`), at)
	original := chain.Rows()[0]
	stored, rcpt := redactAsStored(original, at)
	forged := rcpt
	forged.OriginalHash = audit.ComputeHash(audit.Row{ID: "other", Seq: 1, TenantID: "acme"})

	for _, c := range []struct {
		name string
		rcpt audit.RedactionReceipt
		want audit.ChainIntegrity
	}{
		{"a receipt whose original_hash is the stored hash", rcpt, audit.ChainRedactedGDPR},
		{"a receipt whose original_hash is another hash", forged, audit.ChainBroken},
	} {
		t.Run(c.name, func(t *testing.T) {
			next := successorOf(stored, "gdpr.erasure_deadletter_redacted", at)
			if next.PrevHash != original.Hash {
				t.Fatalf("successor prev_hash = %s, want the stored hash %s", next.PrevHash, original.Hash)
			}
			rows := []audit.Row{stored, next}
			markRedactedRows(rows)
			receipts := map[uint64]audit.RedactionReceipt{stored.Seq: c.rcpt}
			vr := audit.ChainFromRows("acme", rows, receipts).WithReceiptVerifier(acceptAllReceipts{}).Verify()
			if vr.Integrity != c.want {
				t.Errorf("chain = %q at %d (%s), want %q", vr.Integrity, vr.BreakSeq, vr.Detail, c.want)
			}
		})
	}
}

// TestMarkRedactedRowsFlagsOnlyARedactionMarkedRow pins that markRedactedRows
// flags a row whose payload carries the redaction marker and leaves every
// row's Hash, its stored row_hash, as read.
//
// spec: §12.8 (Compliance Interfaces)
func TestMarkRedactedRowsFlagsOnlyARedactionMarkedRow(t *testing.T) {
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	plain := audit.Row{ID: "r1", Seq: 1, TenantID: "acme", EventType: "session.created", Payload: json.RawMessage(`{"x":1}`), Timestamp: at}
	plain.Hash = audit.ComputeHash(plain)
	redacted, _ := redactAsStored(plain, at)
	redacted.Hash = plain.Hash

	rows := []audit.Row{plain, redacted}
	markRedactedRows(rows)
	if rows[0].Redacted || rows[0].Hash != plain.Hash {
		t.Errorf("plain row: redacted %v hash %s, want false %s", rows[0].Redacted, rows[0].Hash, plain.Hash)
	}
	if !rows[1].Redacted || rows[1].Hash != plain.Hash {
		t.Errorf("redacted row: redacted %v hash %s, want true %s", rows[1].Redacted, rows[1].Hash, plain.Hash)
	}
}
