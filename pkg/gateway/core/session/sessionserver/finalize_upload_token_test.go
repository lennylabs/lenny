// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// countingSessionStore counts the session-row reads and writes that reach
// the store, so a test can assert that a refused request touched no state.
type countingSessionStore struct {
	sessionstore.Store
	gets    atomic.Int64
	updates atomic.Int64
}

func (c *countingSessionStore) Get(ctx context.Context, tenantID, id string) (sessionstore.Session, error) {
	c.gets.Add(1)
	return c.Store.Get(ctx, tenantID, id)
}

func (c *countingSessionStore) Update(ctx context.Context, tenantID, id string, fn func(*sessionstore.Session) error) (sessionstore.Session, error) {
	c.updates.Add(1)
	return c.Store.Update(ctx, tenantID, id, fn)
}

// finalizeTokenFixture is a sessionserver over a counting memstore,
// holding one `created` session whose row records the digest of the upload
// token the client generated, and a second session with its own token.
type finalizeTokenFixture struct {
	h     http.Handler
	store *countingSessionStore
	now   *time.Time
	token string
	other string
}

const (
	finalizeTokenTenant  = "acme"
	finalizeTokenSession = "sess_fin_tok"
)

func newFinalizeTokenFixture(t *testing.T) *finalizeTokenFixture {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f := &finalizeTokenFixture{now: &now}
	clock := func() time.Time { return *f.now }
	f.store = &countingSessionStore{Store: memstore.New()}
	srv := sessionserver.New(f.store, sessionserver.Options{
		DevTenantHeader: true,
		Clock:           clock,
	})
	var digest, otherDigest string
	f.token, digest = uploadtokentest.NewSecret()
	f.other, otherDigest = uploadtokentest.NewSecret()
	for id, d := range map[string]string{finalizeTokenSession: digest, "sess_other": otherDigest} {
		row := sessionstore.Session{
			ID: id, TenantID: finalizeTokenTenant, UserID: testOwner,
			RuntimeRef: "claude-code", State: session.StateCreated,
			CreatedAt: now, UpdatedAt: now,
			UploadPhase: sessionstore.UploadPhaseSecret, UploadTokenDigest: d,
			UploadTokenExpiry: now.Add(uploadtoken.DefaultTTL),
		}
		if err := f.store.Create(context.Background(), row); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	f.h = asOwner(srv.RawHandler())
	return f
}

// reseed deletes the fixture session's row and inserts it again with fn
// applied, through the inner store, for a field such as the upload phase
// marker that only an insert writes.
func (f *finalizeTokenFixture) reseed(t *testing.T, fn func(*sessionstore.Session)) {
	t.Helper()
	ctx := context.Background()
	row, err := f.store.Store.Get(ctx, finalizeTokenTenant, finalizeTokenSession)
	if err != nil {
		t.Fatalf("read the fixture row: %v", err)
	}
	if err := f.store.Delete(ctx, finalizeTokenTenant, finalizeTokenSession); err != nil {
		t.Fatalf("delete the fixture row: %v", err)
	}
	fn(&row)
	if err := f.store.Create(ctx, row); err != nil {
		t.Fatalf("insert the fixture row again: %v", err)
	}
}

// mutate applies fn to the fixture session's row through the inner store.
func (f *finalizeTokenFixture) mutate(t *testing.T, fn func(*sessionstore.Session)) {
	t.Helper()
	if _, err := f.store.Store.Update(context.Background(), finalizeTokenTenant, finalizeTokenSession, func(row *sessionstore.Session) error {
		fn(row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *finalizeTokenFixture) finalize(t *testing.T, token string, setHeader bool, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(http.MethodPost, "/v1/sessions/"+finalizeTokenSession+"/finalize", nil)
	} else {
		req = httptest.NewRequest(http.MethodPost, "/v1/sessions/"+finalizeTokenSession+"/finalize", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Lenny-Tenant-ID", finalizeTokenTenant)
	if setHeader {
		req.Header.Set("X-Lenny-Upload-Token", token)
	}
	rr := httptest.NewRecorder()
	f.h.ServeHTTP(rr, req)
	return rr
}

func (f *finalizeTokenFixture) row(t *testing.T) sessionstore.Session {
	t.Helper()
	row, err := f.store.Store.Get(context.Background(), finalizeTokenTenant, finalizeTokenSession)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return row
}

func finalizeErrorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope: %v; body %s", err, rr.Body.String())
	}
	return env.Error.Code
}

// TestFinalizeRequiresUploadToken_spec_7_4 pins that a finalize request is
// admitted only with the upload token whose digest the session's row
// records. Every refusal answers the envelope admitUpload uses after the
// ownership read and the verifier's read of the row, writes nothing, and
// leaves the row `created` with no plan bound.
//
// spec: §7.4 (Upload Safety) Upload authorization; §7.1 (Normal Flow) —
// uploadToken format and security properties, Verification; §15.1
// (finalize)
func TestFinalizeRequiresUploadToken_spec_7_4(t *testing.T) {
	plan := `{"workspacePlan":{"schemaVersion":1,"sources":[{"type":"inlineFile","path":"a.txt","content":"x"}]}}`
	cases := []struct {
		name       string
		token      func(t *testing.T, f *finalizeTokenFixture) string
		setHeader  bool
		body       string
		wantStatus int
		wantCode   string
	}{
		{"missing header", func(*testing.T, *finalizeTokenFixture) string { return "" }, false, "", http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"empty header with a plan body", func(*testing.T, *finalizeTokenFixture) string { return "" }, true, plan, http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"too short", func(*testing.T, *finalizeTokenFixture) string { return "not-a-token" }, true, "", http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"too long", func(*testing.T, *finalizeTokenFixture) string { return strings.Repeat("a", 129) }, true, "", http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"an HMAC token issued before the upgrade", func(*testing.T, *finalizeTokenFixture) string {
			return finalizeTokenSession + ".1767225900." + strings.Repeat("0f", 32)
		}, true, "", http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"digest mismatch", func(*testing.T, *finalizeTokenFixture) string {
			tok, _ := uploadtokentest.NewSecret()
			return tok
		}, true, plan, http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"token for another session", func(_ *testing.T, f *finalizeTokenFixture) string { return f.other }, true, plan, http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"no upload phase", func(t *testing.T, f *finalizeTokenFixture) string {
			f.reseed(t, func(row *sessionstore.Session) { row.UploadPhase = sessionstore.UploadPhaseNone })
			return f.token
		}, true, "", http.StatusUnauthorized, "UPLOAD_TOKEN_INVALID"},
		{"passed expiry", func(_ *testing.T, f *finalizeTokenFixture) string {
			*f.now = f.now.Add(uploadtoken.DefaultTTL + time.Second)
			return f.token
		}, true, plan, http.StatusUnauthorized, "UPLOAD_TOKEN_EXPIRED"},
		{"unset expiry", func(t *testing.T, f *finalizeTokenFixture) string {
			f.mutate(t, func(row *sessionstore.Session) { row.UploadTokenExpiry = time.Time{} })
			return f.token
		}, true, "", http.StatusUnauthorized, "UPLOAD_TOKEN_EXPIRED"},
		{"consumed token", func(t *testing.T, f *finalizeTokenFixture) string {
			f.mutate(t, func(row *sessionstore.Session) { row.UploadTokenConsumedAt = *f.now })
			return f.token
		}, true, "", http.StatusGone, "UPLOAD_TOKEN_CONSUMED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFinalizeTokenFixture(t)
			tok := tc.token(t, f)
			gets, updates := f.store.gets.Load(), f.store.updates.Load()
			rr := f.finalize(t, tok, tc.setHeader, tc.body)
			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rr.Code, tc.wantStatus, rr.Body.String())
			}
			if got := finalizeErrorCode(t, rr); got != tc.wantCode {
				t.Errorf("code = %q, want %q", got, tc.wantCode)
			}
			// The reads are the §10.2 ownership check, which precedes the
			// token check (Session ownership rule 7), and the verifier's
			// read of the row. A refused token costs no further read.
			if n := f.store.gets.Load() - gets; n != 2 {
				t.Errorf("store Get calls = %d, want the ownership read and the verifier's read", n)
			}
			if n := f.store.updates.Load() - updates; n != 0 {
				t.Errorf("store Update calls = %d, want 0 before the token check", n)
			}
			row := f.row(t)
			if row.State != session.StateCreated {
				t.Errorf("state = %q, want created", row.State)
			}
			if len(row.WorkspacePlan) != 0 {
				t.Errorf("WorkspacePlan = %s, want none bound", row.WorkspacePlan)
			}
		})
	}
}

// TestFinalizeAdmitsIssuedTokenThenRefusesItsReuse_spec_7_4 pins that the
// client's token admits the finalize, which reaches `ready` and consumes the
// token, so a second finalize with the same token is refused as consumed
// rather than reaching the precondition check.
//
// spec: §7.4 (Upload Safety) Upload authorization; §7.1 (Normal Flow) —
// uploadToken format and security properties, Single-use invalidation;
// §15.1 (finalize)
func TestFinalizeAdmitsIssuedTokenThenRefusesItsReuse_spec_7_4(t *testing.T) {
	f := newFinalizeTokenFixture(t)
	rr := f.finalize(t, f.token, true, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("finalize: status %d, want 200; body %s", rr.Code, rr.Body.String())
	}
	if got := f.row(t).State; got != session.StateReady {
		t.Fatalf("state = %q, want ready", got)
	}
	gets, updates := f.store.gets.Load(), f.store.updates.Load()

	rr = f.finalize(t, f.token, true, "")
	if rr.Code != http.StatusGone {
		t.Fatalf("second finalize: status %d, want 410; body %s", rr.Code, rr.Body.String())
	}
	if got := finalizeErrorCode(t, rr); got != "UPLOAD_TOKEN_CONSUMED" {
		t.Errorf("code = %q, want UPLOAD_TOKEN_CONSUMED", got)
	}
	// The further reads are the §10.2 ownership check and the read of the
	// consumed mark the ready write recorded on the row.
	if f.store.gets.Load() != gets+2 || f.store.updates.Load() != updates {
		t.Errorf("refused finalize passed the token check: gets %d->%d, updates %d->%d",
			gets, f.store.gets.Load(), updates, f.store.updates.Load())
	}
	if got := f.row(t).State; got != session.StateReady {
		t.Errorf("state after refused finalize = %q, want ready", got)
	}
}

// TestFinalizeByNonOwnerWithValidTokenLeavesTheTokenUsable_spec_10_2 pins the
// order of the two finalize checks. A non-owner presenting the session's valid
// token receives the 404 of a missing session, because the ownership check
// precedes the token check, and the token is not consumed, so the owner's
// finalize still succeeds.
//
// spec: 10.2 (Session ownership) rules 5 and 7, 7.4 (Upload authorization)
func TestFinalizeByNonOwnerWithValidTokenLeavesTheTokenUsable_spec_10_2(t *testing.T) {
	f := newFinalizeTokenFixture(t)
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+finalizeTokenSession+"/finalize", nil)
	req = req.WithContext(authmw.WithPrincipal(req.Context(), authmw.Principal{Subject: "bob@acme.com"}))
	req.Header.Set("X-Lenny-Tenant-ID", finalizeTokenTenant)
	req.Header.Set("X-Lenny-Upload-Token", f.token)
	rr := httptest.NewRecorder()
	f.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("non-owner finalize: status %d, want 404; body %s", rr.Code, rr.Body.String())
	}
	if got := finalizeErrorCode(t, rr); got != "RESOURCE_NOT_FOUND" {
		t.Errorf("code = %q, want RESOURCE_NOT_FOUND", got)
	}
	if n := f.store.updates.Load(); n != 0 {
		t.Errorf("store Update calls = %d, want 0", n)
	}
	if rr := f.finalize(t, f.token, true, ""); rr.Code != http.StatusOK {
		t.Fatalf("owner finalize after the refusal: status %d, want 200; body %s", rr.Code, rr.Body.String())
	}
}
