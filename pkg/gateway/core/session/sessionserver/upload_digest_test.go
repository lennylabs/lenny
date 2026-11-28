// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// digestServer builds a server over store whose session ids come from ids
// in order, with the session paths and no upload token client in front.
func digestServer(store sessionstore.Store, ids ...string) http.Handler {
	clock := func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) }
	srv := sessionserver.New(store, sessionserver.Options{
		DevTenantHeader: true,
		Clock:           clock,
		IDFunc:          func() string { id := ids[0]; ids = ids[1:]; return id },
	})
	return srv.RawHandler()
}

// postRaw posts body to path in tenant acme as subject.
func postRaw(t *testing.T, h http.Handler, path, body, subject string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	req = req.WithContext(authmw.WithPrincipal(req.Context(), authmw.Principal{Subject: subject}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// createBody is a create body for runtime claude-code with digest, or with
// no uploadTokenDigest member when digest is "-".
func createBody(digest string) string {
	if digest == "-" {
		return `{"runtimeRef":"claude-code"}`
	}
	return `{"runtimeRef":"claude-code","uploadTokenDigest":"` + digest + `"}`
}

// TestCreateRoutesRecordTheClientDigest_spec_7_1 pins that POST
// /v1/sessions and POST /v1/environments/{name}/sessions record the digest
// the client sent with the marker secret and the expiry, and that neither
// response carries an upload token or echoes the digest.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Digest, Upload phase, and TTL; §15.1 (REST API) Upload token digest.
func TestCreateRoutesRecordTheClientDigest_spec_7_1(t *testing.T) {
	for _, path := range []string{"/v1/sessions", "/v1/environments/security-team/sessions"} {
		t.Run(path, func(t *testing.T) {
			store := memstore.New()
			h := digestServer(store, "sess_d")
			_, digest := uploadtokentest.NewSecret()
			rr := postRaw(t, h, path, createBody(digest), testOwner)
			if rr.Code != http.StatusCreated {
				t.Fatalf("status = %d; body=%s", rr.Code, rr.Body.String())
			}
			if body := rr.Body.String(); strings.Contains(body, `"uploadToken"`) || strings.Contains(body, digest) {
				t.Errorf("the response carries an upload token or the digest: %s", body)
			}
			row, err := store.Get(context.Background(), "acme", "sess_d")
			if err != nil {
				t.Fatal(err)
			}
			want := time.Date(2026, 3, 1, 0, 5, 0, 0, time.UTC)
			if row.UploadTokenDigest != digest || row.UploadPhase != sessionstore.UploadPhaseSecret || !row.UploadTokenExpiry.Equal(want) {
				t.Errorf("row digest=%q phase=%q expiry=%s; want the client digest, secret, and %s",
					row.UploadTokenDigest, row.UploadPhase, row.UploadTokenExpiry, want)
			}
		})
	}
}

// TestCreateRefusesAMissingOrMalformedDigest_spec_7_1 pins that a create
// without uploadTokenDigest, and one whose digest is not 64 lowercase
// hexadecimal characters, is refused with 400 VALIDATION_ERROR naming the
// field, and that no row is written.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Digest; §15.1 (REST API) Upload token digest.
func TestCreateRefusesAMissingOrMalformedDigest_spec_7_1(t *testing.T) {
	_, good := uploadtokentest.NewSecret()
	cases := map[string]string{
		"absent":       "-",
		"empty":        "",
		"too short":    good[:63],
		"too long":     good + "0",
		"uppercase":    strings.ToUpper(good),
		"not hex":      "g" + good[1:],
		"a raw secret": "WNAYAkZXhQT_-2tH8lPtj8X0HJLJ_L-AUIHHL-WJ1wA",
	}
	for name, digest := range cases {
		t.Run(name, func(t *testing.T) {
			store := memstore.New()
			for _, path := range []string{"/v1/sessions", "/v1/environments/security-team/sessions"} {
				rr := postRaw(t, digestServer(store, "sess_bad"), path, createBody(digest), testOwner)
				assertDigestFieldRefusal(t, rr, "")
			}
			if _, err := store.Get(context.Background(), "acme", "sess_bad"); err == nil {
				t.Error("a row was written for a refused digest")
			}
		})
	}
}

// TestCreateRefusesADigestInUseByTheSameUser_spec_7_1 pins the refusal of
// a digest in use: a second create of the same user with the digest of a
// session still in created, or in finalizing, is refused with 400
// VALIDATION_ERROR, reason digest_in_use, naming no session; another user
// of the tenant may record the same digest; and once the first session has
// left created and finalizing, the user may record the digest again.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Digest in use; §12.3 (Upload token columns).
func TestCreateRefusesADigestInUseByTheSameUser_spec_7_1(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	h := digestServer(store, "sess_first", "sess_second", "sess_bob", "sess_third", "sess_fourth")
	_, digest := uploadtokentest.NewSecret()
	if rr := postRaw(t, h, "/v1/sessions", createBody(digest), testOwner); rr.Code != http.StatusCreated {
		t.Fatalf("first create: %d %s", rr.Code, rr.Body.String())
	}
	rr := postRaw(t, h, "/v1/sessions", createBody(digest), testOwner)
	assertDigestFieldRefusal(t, rr, "digest_in_use")
	if strings.Contains(rr.Body.String(), "sess_first") {
		t.Errorf("the refusal names the other session: %s", rr.Body.String())
	}
	if _, err := store.Get(ctx, "acme", "sess_second"); err == nil {
		t.Error("the refused create wrote a row")
	}
	if rr := postRaw(t, h, "/v1/sessions", createBody(digest), "bob@acme.com"); rr.Code != http.StatusCreated {
		t.Fatalf("another user's create with the same digest: %d %s, want 201", rr.Code, rr.Body.String())
	}

	setState := func(st session.State) {
		t.Helper()
		if _, err := store.Update(ctx, "acme", "sess_first", func(row *sessionstore.Session) error {
			row.State = st
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	setState(session.StateFinalizing)
	assertDigestFieldRefusal(t, postRaw(t, h, "/v1/sessions", createBody(digest), testOwner), "digest_in_use")
	setState(session.StateReady)
	if rr := postRaw(t, h, "/v1/sessions", createBody(digest), testOwner); rr.Code != http.StatusCreated {
		t.Fatalf("create after the first session left created and finalizing: %d %s, want 201", rr.Code, rr.Body.String())
	}
}

// TestCreateAndStartRefusesTheDigest_spec_7_1 pins that POST
// /v1/sessions/start, which opens no upload phase, refuses a body that
// carries uploadTokenDigest with 400 VALIDATION_ERROR naming the field, and
// writes no row.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Upload phase; §15.1 (REST API) Upload token digest.
func TestCreateAndStartRefusesTheDigest_spec_7_1(t *testing.T) {
	store := memstore.New()
	h := digestServer(store, "sess_start")
	_, digest := uploadtokentest.NewSecret()
	for _, body := range []string{
		`{"runtimeRef":"echo","uploadTokenDigest":"` + digest + `"}`,
		`{"runtimeRef":"echo","uploadTokenDigest":""}`,
		`{"runtimeRef":"echo","UploadTokenDigest":"` + digest + `"}`,
	} {
		assertDigestFieldRefusal(t, postRaw(t, h, "/v1/sessions/start", body, testOwner), "")
	}
	if _, err := store.Get(context.Background(), "acme", "sess_start"); err == nil {
		t.Error("the refused create-and-start wrote a row")
	}
}
