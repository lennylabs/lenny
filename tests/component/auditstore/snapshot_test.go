//go:build component

// SPDX-License-Identifier: MIT

package auditstore_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/audit/auditstore"
	"github.com/lennylabs/lenny/pkg/gateway/api/admin"
	"github.com/lennylabs/lenny/pkg/storage/deadletterredaction"
	"github.com/lennylabs/lenny/pkg/tenancy/tenantstore"
	"github.com/lennylabs/lenny/tests/testinfra/auditquery"
	"github.com/lennylabs/lenny/tests/testinfra/containers"
	"github.com/lennylabs/lenny/tests/testinfra/receiptkeys"
)

// seedThreeRows appends three rows to tenant's chain and returns them as
// the store reads them back.
func seedThreeRows(t *testing.T, ctx context.Context, store *auditstore.Store, tenant string, at time.Time) []audit.Row {
	t.Helper()
	for _, payload := range []string{
		`{"actor_subject":"bob@acme.com"}`,
		`{"user_id":"alice@acme.com","note":"secret-a"}`,
		`{"actor_subject":"bob@acme.com"}`,
	} {
		if _, err := store.Append(ctx, tenant, "admin.tenant.updated", json.RawMessage(payload), at); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	rows, err := store.Rows(ctx, tenant)
	if err != nil || len(rows) != 3 {
		t.Fatalf("Rows = %d rows, %v; want 3", len(rows), err)
	}
	return rows
}

// mustHex decodes a lowercase hexadecimal hash.
func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return b
}

// waitForReceiptLockWaiter returns once a backend waits for a lock on
// audit_redaction_receipts, that is, once a reader has read the rows and
// waits to read the receipts.
func waitForReceiptLockWaiter(t *testing.T, ctx context.Context, pg *containers.Postgres) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := pg.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks l
			JOIN pg_class c ON c.oid = l.relation
			WHERE c.relname = 'audit_redaction_receipts' AND NOT l.granted`).Scan(&n); err != nil {
			t.Fatalf("read pg_locks: %v", err)
		}
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no reader waited for the receipts within 15s")
}

// commitRedactionDuring runs read while an erasure of row commits between
// read's reads of the rows and of the receipts. It holds an ACCESS
// EXCLUSIVE lock on audit_redaction_receipts in one transaction, starts
// read, waits until read is blocked on the receipts, rewrites the row to
// the redacted payload, inserts its signed receipt, and commits, which
// releases read. It returns once read has returned.
func commitRedactionDuring(t *testing.T, ctx context.Context, pg *containers.Postgres, signer *deadletterredaction.KMSReceiptSigner, row audit.Row, read func(context.Context)) {
	t.Helper()
	redactedAt := audit.ReceiptTimestamp(time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC))
	newPayload := audit.BuildRedactedPayload(row.EventType, "class_mapping_missing", redactedAt)
	redacted := row
	redacted.Payload = newPayload
	rcpt := audit.RedactionReceipt{
		ReceiptID: uuid.NewString(), AuditEventID: row.ID, TenantID: row.TenantID, RedactedSeq: row.Seq,
		OriginalHash: row.Hash, NewHash: audit.ComputeHash(redacted), ErasureJobID: uuid.NewString(),
		LegalBasis: "gdpr_art17", RedactorIdentity: "erasure-job:test", Timestamp: redactedAt,
	}
	input, err := audit.ReceiptSigningInput(rcpt)
	if err != nil {
		t.Fatalf("receipt signing input: %v", err)
	}
	sig, keyID, err := signer.Sign(ctx, input)
	if err != nil {
		t.Fatalf("sign receipt: %v", err)
	}

	tx, err := pg.Pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, stmt := range []string{
		"SELECT set_config('app.current_tenant', '" + row.TenantID + "', true)",
		"SET LOCAL lenny.erasure_mode = 'true'",
		"LOCK TABLE audit_redaction_receipts IN ACCESS EXCLUSIVE MODE",
	} {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	readCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		read(readCtx)
	}()
	waitForReceiptLockWaiter(t, ctx, pg)

	if _, err := tx.Exec(ctx, `UPDATE audit_log SET payload = $3::jsonb, payload_canonical_json = $4::jsonb
		WHERE tenant_id = $1 AND sequence_number = $2`,
		row.TenantID, int64(row.Seq), string(newPayload), string(audit.CanonicalPayload(newPayload))); err != nil {
		t.Fatalf("redact row %d: %v", row.Seq, err)
	}
	origHash, newHash := mustHex(t, rcpt.OriginalHash), mustHex(t, rcpt.NewHash)
	if _, err := tx.Exec(ctx, `INSERT INTO audit_redaction_receipts (
		receipt_id, audit_event_id, tenant_id, sequence_number,
		original_hash, new_hash, erasure_job_id, legal_basis,
		redactor_identity, "timestamp", signature, signature_kms_key_id
	) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::uuid, $8, $9, $10, $11, $12)`,
		rcpt.ReceiptID, rcpt.AuditEventID, rcpt.TenantID, int64(rcpt.RedactedSeq),
		origHash, newHash, rcpt.ErasureJobID, rcpt.LegalBasis,
		rcpt.RedactorIdentity, rcpt.Timestamp, sig, keyID); err != nil {
		t.Fatalf("insert receipt: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit redaction: %v", err)
	}
	<-done
}

// TestVerifyReadsARedactionCommittedDuringTheReadWhole pins decision 4 of
// change 0180 on Store.Verify: the rows and the receipts come from one
// snapshot, so an erasure that commits between the two reads is not seen,
// and the chain verifies; once it has committed, the row reads as a lawful
// redaction.
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
// diagnosis: Store.Verify read the rows and the receipts in separate
// transactions, so it saw row 2 before the redaction beside the receipt the
// redaction wrote and reported a lawful redaction broken.
func TestVerifyReadsARedactionCommittedDuringTheReadWhole(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	keys, signer := receiptkeys.Load(t, "", nil)
	store := auditstore.New(pg.Router(t), auditstore.WithReceiptVerifier(keys))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	rows := seedThreeRows(t, ctx, store, "acme", adminQueryClock.Add(-10*time.Minute))

	var (
		during audit.VerifyResult
		err    error
	)
	commitRedactionDuring(t, ctx, pg, signer, rows[1], func(c context.Context) {
		during, err = store.Verify(c, "acme")
	})
	if err != nil {
		t.Fatalf("Verify during the redaction: %v", err)
	}
	if during.Integrity != audit.ChainVerified {
		t.Fatalf("Verify during the redaction = %+v, want verified: the snapshot predates the commit", during)
	}
	after, err := store.Verify(ctx, "acme")
	if err != nil || after.Integrity != audit.ChainRedactedGDPR {
		t.Fatalf("Verify after the redaction = %+v, %v; want redacted_gdpr", after, err)
	}
}

// TestAuditListReadsARedactionCommittedDuringTheQueryWhole pins decision 4
// of change 0180 on the §25.9 list over Postgres: the admin router reads
// the rows and the receipts through one Store.Snapshot, so an erasure that
// commits during the query reads verified, and the next query reads it
// redacted_gdpr, with no broken row and no broken-chain event.
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
// diagnosis: the audit query read the rows, the receipts for the rows, and
// the receipts again in separate transactions, so an erasure committing
// between them left row 2 without the redaction beside its receipt and the
// list reported it broken.
func TestAuditListReadsARedactionCommittedDuringTheQueryWhole(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	keys, signer := receiptkeys.Load(t, "", nil)
	store := auditstore.New(pg.Router(t), auditstore.WithReceiptVerifier(keys))
	sink := &chainGapSink{}
	router := admin.NewRouter(tenantstore.NewMemory(), admin.Options{
		Clock: func() time.Time { return adminQueryClock },
		Audit: sink,
	}).WithAuditLog(store).WithReceiptKeys(keys)
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	rows := seedThreeRows(t, ctx, store, "acme", adminQueryClock.Add(-10*time.Minute))

	read := func(c context.Context) (auditquery.Chain, error) {
		since := adminQueryClock.Add(-time.Hour).Format(time.RFC3339)
		until := adminQueryClock.Add(time.Hour).Format(time.RFC3339)
		return auditquery.ReadChain("acme", since, until, func(path string) (int, []byte, error) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(c)
			router.Handler().ServeHTTP(rr, asPlatformAdmin(req))
			return rr.Code, rr.Body.Bytes(), nil
		})
	}

	var (
		during auditquery.Chain
		err    error
	)
	commitRedactionDuring(t, ctx, pg, signer, rows[1], func(c context.Context) {
		during, err = read(c)
	})
	if err != nil {
		t.Fatalf("read the list during the redaction: %v", err)
	}
	after, err := read(ctx)
	if err != nil {
		t.Fatalf("read the list after the redaction: %v", err)
	}
	for name, c := range map[string]struct {
		chain auditquery.Chain
		row2  string
	}{"during": {during, "verified"}, "after": {after, "redacted_gdpr"}} {
		if got, ok := c.chain.Integrity(2); !ok || got != c.row2 {
			t.Errorf("%s the redaction, row 2 = %q (listed %v), want %s", name, got, ok, c.row2)
		}
		if c.chain.Report.Broken != 0 {
			t.Errorf("%s the redaction, %d broken rows: %+v", name, c.chain.Report.Broken, c.chain.NotVerified())
		}
	}
	if sink.has("audit.chain_integrity_broken_detected") {
		t.Errorf("the broken-chain event fired on a lawful redaction")
	}
}
