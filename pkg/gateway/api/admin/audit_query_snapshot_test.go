// SPDX-License-Identifier: MIT

package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/gateway/api/admin"
)

// snapshotAuditLog is a crafted audit backend that reads a tenant's rows and
// receipts in one snapshot. Its Rows and Receipts return what two separate
// reads see when an erasure commits between them: row 2 as it stood before
// the redaction, and the receipt the redaction wrote. Snapshot returns the
// redacted rows with that receipt, as one snapshot after the commit does.
type snapshotAuditLog struct {
	receiptedAuditLog
	snapRows     []audit.Row
	snapReceipts map[uint64]audit.RedactionReceipt
	snapErr      error
	snapshots    int
}

func (s *snapshotAuditLog) Snapshot(context.Context, string) ([]audit.Row, map[uint64]audit.RedactionReceipt, error) {
	s.snapshots++
	if s.snapErr != nil {
		return nil, nil, s.snapErr
	}
	return s.snapRows, s.snapReceipts, nil
}

// redactionRaceBackends returns the rows of a three-row platform chain before
// row 2's redaction, the rows after it, and the receipt of the redaction.
func redactionRaceBackends() (before, after []audit.Row, receipts map[uint64]audit.RedactionReceipt) {
	after, receipts = redactedChain(3, 2)
	ts := auditTestClock.Add(-time.Hour)
	specs := make([][3]any, 3)
	for i := range specs {
		specs[i] = [3]any{"admin.tenant.created", `{"n":` + strconv.Itoa(i+1) + `}`, ts}
	}
	return craftChain("platform", specs...), after, receipts
}

// getAuditEvent drives GET /v1/admin/audit-events/{seq} for the platform
// chain and decodes the envelope on a 200.
func getAuditEvent(t *testing.T, router *admin.Router, seq int) (*httptest.ResponseRecorder, admin.AuditEventEnvelope) {
	t.Helper()
	rr := httptest.NewRecorder()
	router.Handler().ServeHTTP(rr, withAdminPrincipal(httptest.NewRequest(http.MethodGet,
		"/v1/admin/audit-events/"+strconv.Itoa(seq)+"?tenantId=platform", nil)))
	var env admin.AuditEventEnvelope
	if rr.Code == http.StatusOK {
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode envelope: %v (body=%s)", err, rr.Body.String())
		}
	}
	return rr, env
}

// TestAuditQueryReadsRowsAndReceiptsInOneSnapshot pins decision 4 of change
// 0180 on the §25.9 list and single-event reads: a backend that reads a
// tenant's rows and receipts in one snapshot is read that way, so a
// redaction that commits during the query reads redacted_gdpr rather than
// broken. Read in two steps, the same commit leaves row 2 without the
// redaction beside its receipt, which reads broken.
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
func TestAuditQueryReadsRowsAndReceiptsInOneSnapshot(t *testing.T) {
	since := "since=" + auditTestClock.Add(-2*time.Hour).Format(time.RFC3339)
	before, after, receipts := redactionRaceBackends()

	// A control: the two-read path a backend without Snapshot takes shows
	// the race that the snapshot read closes.
	t.Run("two reads around the commit read the redacted row broken", func(t *testing.T) {
		backend := &receiptedAuditLog{craftedAuditLog{rows: before}, receipts}
		_, env := listAudit(t, newCraftedRouter(backend, &recordingSink{}), since)
		if rep := env.ChainIntegrityReport; rep == nil || rep.Broken != 1 {
			t.Fatalf("report = %+v, want the row read before the redaction beside its receipt broken", rep)
		}
	})

	t.Run("one snapshot reads the list lawful", func(t *testing.T) {
		backend := &snapshotAuditLog{
			receiptedAuditLog: receiptedAuditLog{craftedAuditLog{rows: before}, receipts},
			snapRows:          after,
			snapReceipts:      receipts,
		}
		sink := &recordingSink{}
		rr, env := listAudit(t, newCraftedRouter(backend, sink), since)
		if rr.Code != http.StatusOK {
			t.Fatalf("list: status %d: %s", rr.Code, rr.Body.String())
		}
		rep := env.ChainIntegrityReport
		if rep == nil || rep.Broken != 0 || rep.RedactedGDPR != 1 || rep.Verified != 2 {
			t.Fatalf("report = %+v, want verified 2, redacted_gdpr 1, broken 0", rep)
		}
		if backend.snapshots != 1 {
			t.Errorf("Snapshot called %d times, want once", backend.snapshots)
		}
		if sink.has("audit.chain_integrity_broken_detected") {
			t.Errorf("the broken-chain event fired on a lawfully redacted chain")
		}
	})

	t.Run("one snapshot reads the single event lawful", func(t *testing.T) {
		backend := &snapshotAuditLog{
			receiptedAuditLog: receiptedAuditLog{craftedAuditLog{rows: before}, receipts},
			snapRows:          after,
			snapReceipts:      receipts,
		}
		rr, env := getAuditEvent(t, newCraftedRouter(backend, &recordingSink{}), 2)
		if rr.Code != http.StatusOK {
			t.Fatalf("get: status %d: %s", rr.Code, rr.Body.String())
		}
		if rep := env.ChainIntegrityReport; rep == nil || rep.RedactedGDPR != 1 || rep.Broken != 0 {
			t.Fatalf("report = %+v, want row 2 redacted_gdpr", rep)
		}
		if backend.snapshots != 1 {
			t.Errorf("Snapshot called %d times, want once", backend.snapshots)
		}
	})
}

// TestAuditQuerySnapshotFailureIsUnavailable pins the §25.9 degradation
// code on the snapshot read: when the backend cannot read the snapshot, the
// list and the single-event read answer 503 AUDIT_STORE_UNAVAILABLE.
//
// spec: §25.9 (Audit Log Query API)
func TestAuditQuerySnapshotFailureIsUnavailable(t *testing.T) {
	since := "since=" + auditTestClock.Add(-2*time.Hour).Format(time.RFC3339)
	backend := &snapshotAuditLog{snapErr: errors.New("connection refused")}
	router := newCraftedRouter(backend, &recordingSink{})
	for name, rr := range map[string]*httptest.ResponseRecorder{
		"list": func() *httptest.ResponseRecorder { rr, _ := listAudit(t, router, since); return rr }(),
		"get":  func() *httptest.ResponseRecorder { rr, _ := getAuditEvent(t, router, 1); return rr }(),
	} {
		if rr.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d, want 503: %s", name, rr.Code, rr.Body.String())
			continue
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil || body.Error.Code != "AUDIT_STORE_UNAVAILABLE" {
			t.Errorf("%s: body %s, want code AUDIT_STORE_UNAVAILABLE", name, rr.Body.String())
		}
	}
}
