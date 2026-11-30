// SPDX-License-Identifier: MIT

package integrity

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lennylabs/lenny/pkg/audit"
)

// TestTheContinuityCheckChecksARedactedRowAgainstItsStoredHash pins that the
// startup and periodic chain-continuity check reads a redacted row's
// receipt: the redacted row keeps its stored row_hash, which its successor
// links to, and its content differs from it, so the window reads verified
// only when a receipt's original_hash is that row_hash and its new_hash is
// the redacted content's hash. Without the receipt, or with a receipt for
// another original hash, the redacted row reads broken. The redacted row is
// the window's first row and the successor its newest, the layout an erasure
// of a tenant's newest row leaves behind.
//
// spec: §12.8 (Compliance Interfaces), §11.7 (Audit Logging), §12.3
// (Postgres HA Requirements)
func TestTheContinuityCheckChecksARedactedRowAgainstItsStoredHash(t *testing.T) {
	stored := bytes.Repeat([]byte{0xab}, 32)
	redacted := []any{int64(5), "session.created", []byte(`{"redacted":true,"event_type":"session.created"}`), time.Time{}, []byte("aa"), "00000000-0000-4000-8000-000000000005", "v1"}
	content, _ := hex.DecodeString(audit.ComputeHash(fixtureRow(redacted, "acme")))
	chain := [][]any{
		append(append([]any{}, redacted...), stored),
		{int64(6), "gdpr.erasure_deadletter_redacted", []byte(`{}`), time.Time{}, stored, "00000000-0000-4000-8000-000000000006", "v1"},
	}
	for _, c := range []struct {
		name     string
		receipts [][]any
		want     audit.ChainIntegrity
	}{
		{"with the receipt", [][]any{{int64(5), stored, content}}, audit.ChainVerified},
		{"without a receipt", nil, audit.ChainBroken},
		{"with a receipt for another original hash", [][]any{{int64(5), content, content}}, audit.ChainBroken},
		{"with a receipt for other redacted content", [][]any{{int64(5), stored, stored}}, audit.ChainBroken},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := &scriptQuerier{tenants: [][]any{{"acme"}}, chainRows: chain, redaction: c.receipts}
			results, err := CheckChainContinuityRecent(context.Background(), q, q, 1000)
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].Result.Integrity != c.want {
				t.Fatalf("results = %+v, want one result %q", results, c.want)
			}
		})
	}
}

// TestTheContinuityCheckReadsAnUnmarkedRewriteAsBroken pins the stored-hash
// check of a row without the redaction marker: a row whose payload differs
// from what its row_hash covers reads broken, whether it is the tenant's
// newest row, which no successor pins, or a gdpr.* row before the start of
// the link checks, which a retention sweep isolated.
//
// spec: §11.7 (Audit Logging), §12.3 (Postgres HA Requirements)
func TestTheContinuityCheckReadsAnUnmarkedRewriteAsBroken(t *testing.T) {
	other := bytes.Repeat([]byte{0xcd}, 32)
	for _, c := range []struct {
		name  string
		chain [][]any
	}{
		{"the newest row", [][]any{
			{int64(1), "session.created", []byte(`{}`), time.Time{}, make([]byte, 32), "00000000-0000-4000-8000-000000000001", "v1", other},
		}},
		{"a gdpr.* row before the start", [][]any{
			{int64(2), "gdpr.erasure_completed", []byte(`{"rewritten":true}`), time.Time{}, []byte("aa"), "00000000-0000-4000-8000-000000000002", "v1", other},
			{int64(4), "session.created", []byte(`{}`), time.Time{}, []byte("bb"), "00000000-0000-4000-8000-000000000004", "v1"},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := &scriptQuerier{tenants: [][]any{{"acme"}}, chainRows: c.chain}
			results, err := CheckChainContinuityRecent(context.Background(), q, q, 1000)
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].Result.Integrity != audit.ChainBroken {
				t.Fatalf("results = %+v, want one broken result", results)
			}
		})
	}
}

// TestTheContinuityCheckReadsNoReceiptForAWindowWithoutARedaction pins that
// a window whose rows all match their stored hash and carry no redaction
// marker costs no receipt read: a querier whose receipt rows would fail to
// scan is never asked for them.
//
// spec: §12.3 (Postgres HA Requirements)
func TestTheContinuityCheckReadsNoReceiptForAWindowWithoutARedaction(t *testing.T) {
	q := &scriptQuerier{
		tenants: [][]any{{"acme"}},
		chainRows: [][]any{
			{int64(5), "session.created", []byte(`{}`), time.Time{}, []byte("aa"), "00000000-0000-4000-8000-000000000005", "v1"},
		},
		redaction: [][]any{{"not-a-sequence", 1.5}},
	}
	if _, err := CheckChainContinuityRecent(context.Background(), q, q, 1000); err != nil {
		t.Fatalf("CheckChainContinuityRecent read the receipts of a window with no redaction: %v", err)
	}
}

// receiptFailingQuerier is a scriptQuerier whose redaction receipt read
// fails, either at the query or while iterating its rows.
type receiptFailingQuerier struct {
	*scriptQuerier
	queryErr error
	iterErr  error
}

func (q receiptFailingQuerier) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "original_hash, new_hash FROM audit_redaction_receipts") {
		if q.queryErr != nil {
			return nil, q.queryErr
		}
		return &scriptRows{iterErr: q.iterErr}, nil
	}
	return q.scriptQuerier.Query(ctx, sql, args...)
}

// TestTheContinuityCheckFailsWhenTheReceiptsCannotBeRead pins that a
// receipt read that fails, at the query or while iterating, fails the
// windowed continuity check with the error rather than reporting the chain,
// so a read failure is never mistaken for a broken or an intact chain.
//
// spec: §12.3 (Postgres HA Requirements), §12.8 (Compliance Interfaces)
func TestTheContinuityCheckFailsWhenTheReceiptsCannotBeRead(t *testing.T) {
	chain := [][]any{
		{int64(5), "session.created", []byte(`{"redacted":true}`), time.Time{}, []byte("aa"), "00000000-0000-4000-8000-000000000005", "v1"},
	}
	readErr := errors.New("receipts unreadable")
	for name, q := range map[string]receiptFailingQuerier{
		"the query fails":     {queryErr: readErr},
		"the iteration fails": {iterErr: readErr},
	} {
		t.Run(name, func(t *testing.T) {
			q.scriptQuerier = &scriptQuerier{tenants: [][]any{{"acme"}}, chainRows: chain}
			if _, err := CheckChainContinuityRecent(context.Background(), q, q, 1000); !errors.Is(err, readErr) {
				t.Fatalf("CheckChainContinuityRecent = %v, want the read error", err)
			}
		})
	}
}
