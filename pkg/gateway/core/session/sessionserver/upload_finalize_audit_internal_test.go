// SPDX-License-Identifier: MIT

package sessionserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// TestHandleFinalizeEmitsAuditEvent_spec_7_4_17 pins that a successful
// finalize writes the session.finalize_workspace audit row, which carries no
// material derived from the upload token (UPLOAD-I19), and records the
// consumed mark.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Audit. F-7.4.17.
func TestHandleFinalizeEmitsAuditEvent_spec_7_4_17(t *testing.T) {
	store := memstore.New()
	clock := func() time.Time { return time.Date(2026, 5, 26, 9, 0, 0, 0, time.UTC) }
	sink := &captureLifecycleAudit{}
	srv := New(store, Options{
		DevTenantHeader:    true,
		Clock:              clock,
		LifecycleAuditSink: sink,
	})

	secret, digest := uploadtokentest.NewSecret()
	row := sessionstore.Session{
		ID: "sess_fin", TenantID: "default", UserID: testOwner,
		RuntimeRef: "claude-code", State: session.StateCreated,
		CreatedAt: clock(), UpdatedAt: clock(),
		UploadPhase:       sessionstore.UploadPhaseSecret,
		UploadTokenDigest: digest,
		UploadTokenExpiry: clock().Add(5 * time.Minute),
	}
	if err := store.Create(context.Background(), row); err != nil {
		t.Fatalf("seed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/sess_fin/finalize", nil)
	req.Header.Set("X-Lenny-Tenant-ID", "default")
	req.Header.Set("X-Lenny-Upload-Token", secret)
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rr.Code, rr.Body.String())
	}
	if len(sink.events) != 1 {
		t.Fatalf("audit events: got %d, want 1", len(sink.events))
	}
	ev := sink.events[0]
	if ev.EventType != auditSessionWorkspaceFinalized {
		t.Errorf("eventType = %q, want %q", ev.EventType, auditSessionWorkspaceFinalized)
	}
	if ev.SessionID != "sess_fin" {
		t.Errorf("SessionID = %q, want sess_fin", ev.SessionID)
	}
	for _, v := range []string{ev.Detail, ev.Reason, ev.Outcome} {
		if strings.Contains(v, digest) || strings.Contains(v, secret) {
			t.Errorf("audit row carries upload token material: %+v", ev)
		}
	}
	stored, err := store.Get(context.Background(), "default", "sess_fin")
	if err != nil {
		t.Fatal(err)
	}
	if stored.UploadTokenConsumedAt.IsZero() {
		t.Errorf("the ready write should record the upload token consumed")
	}
}
