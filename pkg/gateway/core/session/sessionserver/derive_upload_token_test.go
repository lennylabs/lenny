// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/uploadhandler"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/uploadwire"
)

// sourceDigest is the upload token digest the source sessions of these
// tests record, so a test can tell that the new row does not take it.
var sourceDigest = uploadtokentest.Digest("source-session-upload-token-0123456789abcdef")

// tokenRoute is one handler that creates a session from a source session's
// snapshot, with the call that drives it under an upload token digest.
type tokenRoute struct {
	name     string
	sourceID string
	owner    string
	seed     func(t *testing.T, store sessionstore.Store)
	call     func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder
}

// withSourceDigest gives a source row an upload token digest of its own.
func withSourceDigest(s *sessionstore.Session) { s.UploadTokenDigest = sourceDigest }

// tokenRoutes returns derive and both replay modes.
func tokenRoutes() []tokenRoute {
	replay := func(mode sessionserver.ReplayMode) func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder {
		return func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder {
			return replayReq(t, h, sessionserver.ReplayRequest{ReplayMode: mode, TargetRuntime: "gemini-cli", UploadTokenDigest: digest})
		}
	}
	return []tokenRoute{
		{
			name: "derive", sourceID: "sess_source", owner: "alice@acme.com",
			seed: func(t *testing.T, store sessionstore.Store) { newSourceSession(t, store, withSourceDigest) },
			call: func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder {
				return deriveRequest(t, h, sessionserver.DeriveRequest{UploadTokenDigest: digest})
			},
		},
		{
			name: "replay workspace_derive", sourceID: "sess_src", owner: testOwner,
			seed: func(t *testing.T, store sessionstore.Store) { seedTerminalSource(t, store, withSourceDigest) },
			call: replay(sessionserver.ReplayWorkspaceDerive),
		},
		{
			name: "replay prompt_history", sourceID: "sess_src", owner: testOwner,
			seed: func(t *testing.T, store sessionstore.Store) { seedTerminalSource(t, store, withSourceDigest) },
			call: replay(sessionserver.ReplayPromptHistory),
		},
	}
}

// TestDeriveAndReplayMintAnUploadToken_spec_15_1 pins that derive and both
// replay modes record the digest the client sent on the new row with the
// marker secret and the expiry at the creation time plus the token
// lifetime, never the source session's digest, return no uploadToken, and
// that the client's token authorizes an upload into the new session before
// finalize.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Upload phase, and Transcript as downloadable artifact; §15.1 (REST API)
// Session Replay Semantics; §7.4 (Upload Safety) Upload authorization.
func TestDeriveAndReplayMintAnUploadToken_spec_15_1(t *testing.T) {
	t.Parallel()
	for _, rt := range tokenRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			t.Parallel()
			store := memstore.New()
			rt.seed(t, store)
			t0 := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
			snap := snapshotFor(t, rt.sourceID)
			srv := sessionserver.New(store, snap.wire(sessionserver.Options{
				DevTenantHeader: true,
				Clock:           func() time.Time { return t0 },
				IDFunc:          func() string { return "sess_new" },
				UploadTokenTTL:  300 * time.Second,
			}))
			// The upload that proves the token goes through the upload
			// handler, attached as the composition root attaches it.
			uploadwire.Attach(t, srv, uploadhandler.Options{Blobs: snap.blobs})
			h := asOwner(srv.RawHandler())

			secret, digest := uploadtokentest.NewSecret()
			rr := rt.call(t, h, digest)
			if rr.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201; body=%s", rr.Code, rr.Body.String())
			}
			if strings.Contains(rr.Body.String(), `"uploadToken"`) {
				t.Errorf("the response carries an uploadToken field: %s", rr.Body.String())
			}
			row, err := store.Get(context.Background(), "acme", "sess_new")
			if err != nil {
				t.Fatalf("get new row: %v", err)
			}
			if row.UploadTokenDigest != digest || row.UploadPhase != sessionstore.UploadPhaseSecret {
				t.Errorf("stored digest %q phase %q, want the client's digest and secret", row.UploadTokenDigest, row.UploadPhase)
			}
			if row.UploadTokenDigest == sourceDigest {
				t.Error("the new row took the source session's digest")
			}
			if want := t0.Add(300 * time.Second); !row.UploadTokenExpiry.Equal(want) {
				t.Errorf("stored expiry = %v, want %v (creation + maxCreatedStateTimeoutSeconds)", row.UploadTokenExpiry, want)
			}

			upReq := httptest.NewRequest(http.MethodPost, "/v1/sessions/sess_new/upload", bytes.NewReader([]byte("hello")))
			upReq.Header.Set("X-Lenny-Tenant-ID", "acme")
			upReq.Header.Set("X-Lenny-Upload-Token", secret)
			upReq.Header.Set("Content-Type", "text/plain")
			up := httptest.NewRecorder()
			h.ServeHTTP(up, upReq)
			if up.Code != http.StatusCreated {
				t.Errorf("upload with the client's token: status %d, want 201; body=%s", up.Code, up.Body.String())
			}
		})
	}
}

// TestDeriveAndReplayRequireTheDigest_spec_15_1 pins that derive and both
// replay modes refuse a body without uploadTokenDigest, and one with a
// malformed digest, with 400 VALIDATION_ERROR naming the field, and persist
// no row.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Digest and Upload phase; §15.1 (REST API) Upload token digest.
func TestDeriveAndReplayRequireTheDigest_spec_15_1(t *testing.T) {
	t.Parallel()
	for _, rt := range tokenRoutes() {
		for _, digest := range []string{"", strings.Repeat("A", 64)} {
			t.Run(rt.name+"/"+digest, func(t *testing.T) {
				t.Parallel()
				store := memstore.New()
				rt.seed(t, store)
				snap := snapshotFor(t, rt.sourceID)
				srv := sessionserver.New(store, snap.wire(sessionserver.Options{
					DevTenantHeader: true,
					IDFunc:          func() string { return "sess_new" },
				}))
				rr := rt.call(t, asOwner(srv.RawHandler()), digest)
				assertDigestFieldRefusal(t, rr, "")
				if _, err := store.Get(context.Background(), "acme", "sess_new"); err == nil {
					t.Error("a row was persisted although the digest was refused")
				}
			})
		}
	}
}

// TestDeriveAndReplayMintFailureLeavesNoRowAndNoCopy_spec_7_1 pins the §7.1
// atomicity on derive and replay when the digest is in use by another
// session of the new session's owner: the request answers 400
// VALIDATION_ERROR with reason digest_in_use, persists no row, and deletes
// the snapshot copy.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Digest in use, and Atomicity of session creation (steps 2–8).
func TestDeriveAndReplayMintFailureLeavesNoRowAndNoCopy_spec_7_1(t *testing.T) {
	t.Parallel()
	for _, rt := range tokenRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			t.Parallel()
			store := memstore.New()
			rt.seed(t, store)
			_, digest := uploadtokentest.NewSecret()
			seedLiveDigest(t, store, "sess_live", rt.owner, digest)
			snap := snapshotFor(t, rt.sourceID)
			srv := sessionserver.New(store, snap.wire(sessionserver.Options{
				DevTenantHeader: true,
				IDFunc:          func() string { return "sess_new" },
			}))
			rr := rt.call(t, asOwner(srv.RawHandler()), digest)
			assertDigestFieldRefusal(t, rr, "digest_in_use")
			if _, err := store.Get(context.Background(), "acme", "sess_new"); err == nil {
				t.Error("a row was persisted although the digest is in use")
			}
			if _, _, err := snap.blobs.Get(derivedChunk("sess_new", "sess_new")); err == nil {
				t.Error("the snapshot copy survived the refused insert")
			}
		})
	}
}

// seedLiveDigest stores a session of owner in created whose row records
// digest, so a create of owner with the same digest is refused.
func seedLiveDigest(t *testing.T, store sessionstore.Store, id, owner, digest string) {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.Create(context.Background(), sessionstore.Session{
		ID: id, TenantID: "acme", UserID: owner, RuntimeRef: "claude-code",
		State: session.StateCreated, CreatedAt: at, UpdatedAt: at,
		UploadPhase: sessionstore.UploadPhaseSecret, UploadTokenDigest: digest,
		UploadTokenExpiry: at.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

// assertDigestFieldRefusal checks that rr is 400 VALIDATION_ERROR naming
// uploadTokenDigest in details.fields[0].field, with details.reason reason
// when reason is set, and that it names no session.
func assertDigestFieldRefusal(t *testing.T, rr *httptest.ResponseRecorder, reason string) {
	t.Helper()
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rr.Code, rr.Body.String())
	}
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Details struct {
				Fields []struct {
					Field string `json:"field"`
				} `json:"fields"`
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rr.Body.String())
	}
	if env.Error.Code != "VALIDATION_ERROR" || len(env.Error.Details.Fields) != 1 || env.Error.Details.Fields[0].Field != "uploadTokenDigest" {
		t.Errorf("error = %s; want VALIDATION_ERROR naming uploadTokenDigest", rr.Body.String())
	}
	if env.Error.Details.Reason != reason {
		t.Errorf("details.reason = %q, want %q", env.Error.Details.Reason, reason)
	}
	if strings.Contains(rr.Body.String(), "sess_") {
		t.Errorf("the refusal names a session: %s", rr.Body.String())
	}
}
