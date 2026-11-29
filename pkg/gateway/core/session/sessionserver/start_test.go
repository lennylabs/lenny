// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	gatewayseam "github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// spec: §15.1 POST /v1/sessions/start convenience endpoint.

func TestSessionStartCreatesRunningSession(t *testing.T) {
	store := memstore.New()
	srv := sessionserver.New(store, sessionserver.Options{
		DevTenantHeader: true,
		IDFunc:          func() string { return "sess_start_1" },
		Clock:           func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
	})

	body, _ := json.Marshal(sessionserver.CreateAndStartRequest{
		RuntimeRef: "echo",
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/start", bytes.NewReader(body))
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: %d, body=%s", rr.Code, rr.Body.String())
	}

	var resp sessionserver.CreateSessionResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.State != string(session.StateRunning) {
		t.Errorf("state: got %q, want running", resp.State)
	}
	if strings.Contains(rr.Body.String(), `"uploadToken"`) {
		t.Errorf("the create-and-start response carries an uploadToken field: %s", rr.Body.String())
	}

	row, err := store.Get(context.Background(), "acme", "sess_start_1")
	if err != nil {
		t.Fatalf("not stored: %v", err)
	}
	if row.State != session.StateRunning {
		t.Errorf("stored state: %q", row.State)
	}
}

// TestASessionStartTokenIsConsumedAtCreation checks that create-and-start
// writes a row with no upload phase: the marker none, no digest, and the
// consumed mark at the creation instant, so every replica refuses any
// token for it, while a two-step create's row records the client's digest
// and admits the client's token.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Upload phase and Single-use invalidation; §15.1 (REST API)
func TestASessionStartTokenIsConsumedAtCreation(t *testing.T) {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return created }
	store := memstore.New()
	ids := []string{"sess_start_tok", "sess_create_tok"}
	srv := sessionserver.New(store, sessionserver.Options{
		DevTenantHeader: true,
		IDFunc:          func() string { id := ids[0]; ids = ids[1:]; return id },
		Clock:           clock,
	})
	post := func(path string, v any) sessionserver.CreateSessionResponse {
		t.Helper()
		body, _ := json.Marshal(v)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("X-Lenny-Tenant-ID", "acme")
		rr := httptest.NewRecorder()
		asOwner(srv.Handler()).ServeHTTP(rr, req)
		if rr.Code != http.StatusCreated {
			t.Fatalf("%s: status %d, body=%s", path, rr.Code, rr.Body.String())
		}
		var resp sessionserver.CreateSessionResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &resp)
		return resp
	}
	_ = post("/v1/sessions/start", sessionserver.CreateAndStartRequest{RuntimeRef: "echo"})
	secret, digest := uploadtokentest.NewSecret()
	_ = post("/v1/sessions", sessionserver.CreateSessionRequest{RuntimeRef: "echo", UploadTokenDigest: digest})

	row, err := store.Get(context.Background(), "acme", "sess_start_tok")
	if err != nil {
		t.Fatal(err)
	}
	if !row.UploadTokenConsumedAt.Equal(created) || row.UploadTokenDigest != "" || row.UploadPhase != sessionstore.UploadPhaseNone {
		t.Errorf("create-and-start row: consumed at %s, digest %q, phase %q; want consumed at %s, no digest, phase none",
			row.UploadTokenConsumedAt, row.UploadTokenDigest, row.UploadPhase, created)
	}
	seam := srv.UploadSeam()
	if err := seam.VerifyUploadToken(context.Background(), "acme", "sess_start_tok", secret); !errors.Is(err, gatewayseam.ErrUploadTokenInvalid) {
		t.Errorf("token on the create-and-start session: %v, want ErrUploadTokenInvalid", err)
	}
	if err := seam.VerifyUploadToken(context.Background(), "acme", "sess_create_tok", secret); err != nil {
		t.Errorf("two-step create token: %v, want nil", err)
	}
}

func TestSessionStartRecordsEnvironment(t *testing.T) {
	store := memstore.New()
	srv := sessionserver.New(store, sessionserver.Options{
		DevTenantHeader: true,
		IDFunc:          func() string { return "sess_start_env" },
		Clock:           func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
	})

	body, _ := json.Marshal(sessionserver.CreateAndStartRequest{
		RuntimeRef:  "echo",
		Environment: "security-team",
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/start", bytes.NewReader(body))
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: %d, body=%s", rr.Code, rr.Body.String())
	}
	var resp sessionserver.CreateSessionResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.Environment != "security-team" {
		t.Errorf("response environment: got %q, want security-team", resp.Environment)
	}
	row, err := store.Get(context.Background(), "acme", "sess_start_env")
	if err != nil {
		t.Fatalf("not stored: %v", err)
	}
	if row.Environment != "security-team" {
		t.Errorf("stored environment: got %q, want security-team", row.Environment)
	}
}

// spec: §4.4 (proposal: /start is launch-only), §15.1 (/start precondition,
// ready → running).
// TestTwoStepStartLaunchesReadySession exercises the two-step
// `POST /v1/sessions/{id}/start` on the minimal gateway (no pod binder): a
// `ready` session reaching `running` is the pure ready → running launch
// transition, with no claim, materialization, setup, or credential work. The
// preparation barrier already ran at /finalize, so /start is launch-only even
// on the minimal gateway, where the launch is a plain state transition.
func TestTwoStepStartLaunchesReadySession(t *testing.T) {
	store := memstore.New()
	if err := store.Create(context.Background(), sessionstore.Session{
		ID:       "sess_ready_1",
		TenantID: "acme",
		UserID:   "alice@acme.com",
		State:    session.StateReady,
	}); err != nil {
		t.Fatalf("seed ready session: %v", err)
	}
	srv := sessionserver.New(store, sessionserver.Options{DevTenantHeader: true})

	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/sess_ready_1/start", nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("start: status %d, body=%s", rr.Code, rr.Body.String())
	}
	var resp sessionserver.SessionResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.State != string(session.StateRunning) {
		t.Errorf("state = %q, want running", resp.State)
	}
	row, err := store.Get(context.Background(), "acme", "sess_ready_1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if row.State != session.StateRunning {
		t.Errorf("stored state = %q, want running", row.State)
	}
}

// spec: §15.1 (/start precondition: only a `ready` session may start).
// A two-step /start against a session that has not finalized (still
// `created`) is rejected by the precondition gate, so /start cannot run the
// launch against a pod that was never prepared.
func TestTwoStepStartRejectsNonReadyState(t *testing.T) {
	store := memstore.New()
	if err := store.Create(context.Background(), sessionstore.Session{
		UserID:   testOwner,
		ID:       "sess_created_1",
		TenantID: "acme",
		State:    session.StateCreated,
	}); err != nil {
		t.Fatalf("seed created session: %v", err)
	}
	srv := sessionserver.New(store, sessionserver.Options{DevTenantHeader: true})

	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/sess_created_1/start", nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	if rr.Code != http.StatusConflict {
		t.Errorf("start on a created session: status %d, want 409 (precondition)", rr.Code)
	}
}

func TestSessionStartRejectsMissingRuntime(t *testing.T) {
	store := memstore.New()
	srv := sessionserver.New(store, sessionserver.Options{DevTenantHeader: true})
	body, _ := json.Marshal(sessionserver.CreateAndStartRequest{})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/start", bytes.NewReader(body))
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("missing runtime: got %d, want 400", rr.Code)
	}
}

func TestSessionStartValidatesWorkspacePlan(t *testing.T) {
	store := memstore.New()
	srv := sessionserver.New(store, sessionserver.Options{
		DevTenantHeader: true,
		IDFunc:          func() string { return "sess_start_wp" },
	})
	body, _ := json.Marshal(sessionserver.CreateAndStartRequest{
		RuntimeRef: "echo",
		WorkspacePlan: json.RawMessage(`{
			"schemaVersion": 1,
			"sources": [{"type":"inlineFile","path":"a","content":"b","mode":"04755"}]
		}`),
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/start", bytes.NewReader(body))
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(srv.Handler()).ServeHTTP(rr, req)
	// Setuid mode → WORKSPACE_PLAN_INVALID
	if rr.Code != http.StatusBadRequest {
		t.Errorf("setuid mode: got %d, want 400", rr.Code)
	}
}
