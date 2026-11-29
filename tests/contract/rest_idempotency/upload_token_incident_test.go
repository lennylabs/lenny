// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// incidentClock is the settable clock the replicas of one test share.
type incidentClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *incidentClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// incidentState is the shared state of the replicas of one test: the
// session rows and the idempotency records.
type incidentState struct {
	sharedState
}

// incidentReplica is one gateway replica on a shared clock: its REST
// session surface.
type incidentReplica struct {
	ts *httptest.Server
}

// clockedReplica starts one replica over the shared state with clock.
func (s incidentState) clockedReplica(t *testing.T, clock *incidentClock) incidentReplica {
	t.Helper()
	srv := sessionserver.New(s.sessions, sessionserver.Options{
		DevTenantHeader: true,
		Clock:           clock.Now,
	})
	ts := httptest.NewServer(ownerprincipal.Wrap(idempotencymw.Wrap(apifront.Handler(srv),
		s.idem, idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope}), ownerprincipal.Alice))
	t.Cleanup(ts.Close)
	return incidentReplica{ts: ts}
}

func newIncidentState() incidentState {
	return incidentState{
		sharedState: sharedState{sessions: memstore.New(), idem: idempotencymw.NewMemoryStore()},
	}
}

// hmacFormToken returns a token of the '.'-separated HMAC form that earlier
// gateway versions issued for id: the session id, an expiry in Unix
// seconds, and 64 hexadecimal characters.
func hmacFormToken(id string) string {
	return id + ".1767225600." + strings.Repeat("0f", 32)
}

// createSession creates a session on ts with a fresh upload token and
// returns its id and the token. A POST /v1/sessions/start body carries no
// digest, because that route opens no upload phase.
func createSession(t *testing.T, ts *httptest.Server, path string) (string, string) {
	t.Helper()
	secret, digest := uploadtokentest.NewSecret()
	body := map[string]any{"runtimeRef": "claude-code"}
	if path != "/v1/sessions/start" {
		body["uploadTokenDigest"] = digest
	}
	resp, out := post(t, ts, path, "", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST %s: status %d %v", path, resp.StatusCode, out)
	}
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("POST %s: no session id", path)
	}
	if _, ok := out["uploadToken"]; ok {
		t.Fatalf("POST %s: the response carries uploadToken: %v", path, out)
	}
	return id, secret
}

// spec: §7.1 (uploadToken format and security properties), §7.4 (Upload
// Safety)
// diagnosis: a token other than the one whose digest the session row
// records was admitted at finalize: the token of another session, a token
// of the old HMAC form, or no token. The verifier
// does not compare the presented token's digest with the row's
// (checkUploadToken in pkg/gateway/core/session/sessionserver).
func TestAForgedTokenForALiveSessionIsRefusedOnEveryReplica(t *testing.T) {
	clock := &incidentClock{now: time.Now().UTC().Truncate(time.Second)}
	state := newIncidentState()
	a := state.clockedReplica(t, clock)
	b := state.clockedReplica(t, clock)
	id, issued := createSession(t, a.ts, "/v1/sessions")
	_, otherSessionToken := createSession(t, b.ts, "/v1/sessions")
	hmacForm := hmacFormToken(id)
	for name, r := range map[string]incidentReplica{"a": a, "b": b} {
		for kind, forged := range map[string]string{"another session's token": otherSessionToken, "an HMAC token": hmacForm, "no token": ""} {
			if code, errCode := finalizeWithToken(t, r.ts, id, forged); code != http.StatusUnauthorized || errCode != "UPLOAD_TOKEN_INVALID" {
				t.Errorf("%s on replica %s: %d %s, want 401 UPLOAD_TOKEN_INVALID", kind, name, code, errCode)
			}
		}
	}
	if code, errCode := finalizeWithToken(t, b.ts, id, issued); code != http.StatusOK {
		t.Fatalf("the issued token on replica b: %d %s, want 200", code, errCode)
	}
}

// spec: §7.1 (uploadToken format and security properties), §15.1 (REST
// API)
// diagnosis: a finalize of a session that POST /v1/sessions/start created
// was admitted, or refused with another code. The create-and-start row
// write does not record the upload phase marker none (consumeAtStart in
// pkg/gateway/core/session/sessionserver), or the verifier does not refuse
// a row with no upload phase whatever the header carries.
func TestACreateAndStartTokenIsRefusedAfterStart(t *testing.T) {
	clock := &incidentClock{now: time.Now().UTC().Truncate(time.Second)}
	state := newIncidentState()
	a := state.clockedReplica(t, clock)
	b := state.clockedReplica(t, clock)
	id, tok := createSession(t, a.ts, "/v1/sessions/start")
	for name, r := range map[string]incidentReplica{"a": a, "b": b} {
		if code, errCode := finalizeWithToken(t, r.ts, id, tok); code != http.StatusUnauthorized || errCode != "UPLOAD_TOKEN_INVALID" {
			t.Errorf("a token for a create-and-start session on replica %s: %d %s, want 401 UPLOAD_TOKEN_INVALID", name, code, errCode)
		}
	}
}
