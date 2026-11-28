// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/api/admin"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/kms"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/signingkeys"
	"github.com/lennylabs/lenny/pkg/tenancy/tenantstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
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

func (c *incidentClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// incidentState is the shared state of the replicas of one test: the
// session rows, the idempotency records, and the upload-token signing-key
// table with its KMS master key, which the gateway still loads and rotates
// although no upload token is signed with it (§7.1).
type incidentState struct {
	sharedState
	keys   signingkeys.Store
	master []byte
}

// incidentReplica is one gateway replica on a shared clock: its REST
// session surface and its key ring.
type incidentReplica struct {
	ts   *httptest.Server
	ring *signingkeys.Ring
}

// clockedReplica starts one replica over the shared state with clock.
func (s incidentState) clockedReplica(t *testing.T, clock *incidentClock) incidentReplica {
	t.Helper()
	provider, err := kms.NewLocal(s.master)
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := signingkeys.NewEnvelopeSealer(provider, signingkeys.AliasUploadTokenSigning)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.Open(context.Background(),
		signingkeys.UploadTokenPolicy(uploadtoken.DefaultRotationInterval, uploadtoken.DefaultOverlapWindow, uploadtoken.DefaultTTL),
		s.keys, sealer, signingkeys.Options{StaleAfter: uploadtoken.DefaultOverlapWindow, Clock: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	srv := sessionserver.New(s.sessions, sessionserver.Options{
		DevTenantHeader: true,
		Clock:           clock.Now,
	})
	ts := httptest.NewServer(ownerprincipal.Wrap(idempotencymw.Wrap(apifront.Handler(srv),
		s.idem, idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope}), ownerprincipal.Alice))
	t.Cleanup(ts.Close)
	return incidentReplica{ts: ts, ring: ring}
}

func newIncidentState() incidentState {
	return incidentState{
		sharedState: sharedState{sessions: memstore.New(), idem: idempotencymw.NewMemoryStore()},
		keys:        signingkeys.NewMemoryStore(),
		master:      bytes.Repeat([]byte{0x42}, 32),
	}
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
// signed with a ring key in the old HMAC form, or no token. The verifier
// does not compare the presented token's digest with the row's
// (checkUploadToken in pkg/gateway/core/session/sessionserver).
func TestAForgedTokenForALiveSessionIsRefusedOnEveryReplica(t *testing.T) {
	clock := &incidentClock{now: time.Now().UTC().Truncate(time.Second)}
	state := newIncidentState()
	a := state.clockedReplica(t, clock)
	b := state.clockedReplica(t, clock)
	id, issued := createSession(t, a.ts, "/v1/sessions")
	_, otherSessionToken := createSession(t, b.ts, "/v1/sessions")
	ring := uploadtoken.NewKeyRing(uploadtoken.SigningKey{KeyID: "k", Secret: []byte("held")})
	hmacForm, err := uploadtoken.NewIssuer(ring, clock.Now).Issue(id, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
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

// spec: §7.1 (uploadToken format and security properties), §15.1 (REST
// API)
// diagnosis: a forced rotation through POST /v1/admin/upload-token-keys/rotate
// made a client's upload token fail, which no rotation may do because no
// upload token is signed with the ring, or the route did not answer with the
// key it wrote one publish lead ahead (signingkeys.Ring.RotateNow).
func TestAForcedRotationKeepsEveryLegitimateTokenValid(t *testing.T) {
	clock := &incidentClock{now: time.Now().UTC().Truncate(time.Second)}
	state := newIncidentState()
	a := state.clockedReplica(t, clock)
	b := state.clockedReplica(t, clock)
	before, beforeTok := createSession(t, a.ts, "/v1/sessions")

	adminTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := authmw.WithPrincipal(r.Context(), authmw.Principal{Subject: "admin@acme.com", TenantID: "platform", Roles: []auth.Role{auth.RolePlatformAdmin}})
		admin.NewRouter(tenantstore.NewMemory(), admin.Options{}).WithUploadTokenKeyRotator(b.ring).Handler().ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(adminTS.Close)
	resp, err := adminTS.Client().Post(adminTS.URL+"/v1/admin/upload-token-keys/rotate", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var rot struct {
		KeyID        string    `json:"keyId"`
		RotationSlot int64     `json:"rotationSlot"`
		ActiveFrom   time.Time `json:"activeFrom"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&rot)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || rot.KeyID == "" || !rot.ActiveFrom.Equal(clock.Now().Add(signingkeys.DefaultPublishLead)) {
		t.Fatalf("rotate: status %d body %+v, want 200 with a key active one publish lead ahead", resp.StatusCode, rot)
	}

	// Each replica reloads within the publish lead, then the key activates.
	clock.Advance(signingkeys.DefaultRefreshInterval)
	for _, r := range []incidentReplica{a, b} {
		if err := r.ring.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	clock.Advance(signingkeys.DefaultPublishLead)
	for _, r := range []incidentReplica{a, b} {
		if err := r.ring.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	after, afterTok := createSession(t, a.ts, "/v1/sessions")
	if code, errCode := finalizeWithToken(t, b.ts, before, beforeTok); code != http.StatusOK {
		t.Errorf("a token issued before the rotation, on replica b after it: %d %s, want 200", code, errCode)
	}
	if code, errCode := finalizeWithToken(t, b.ts, after, afterTok); code != http.StatusOK {
		t.Errorf("a token issued after the rotation, on the other replica: %d %s, want 200", code, errCode)
	}
}

// spec: §7.1 (uploadToken format and security properties), §15.1 (REST
// API)
// diagnosis: a second forced rotation within one publish lead of the
// first, on another replica, wrote a key or did not answer 409
// INVALID_STATE_TRANSITION naming the pending forced key, or a call at the
// pending key's activation instant was refused. Ring.RotateNow does not
// read the forced mark of the newest key from the shared store, or the
// route does not map signingkeys.ErrForcedRotationPending.
func TestASecondForcedRotationWithinThePublishLeadIsRefusedOnEveryReplica(t *testing.T) {
	clock := &incidentClock{now: time.Now().UTC().Truncate(time.Second)}
	state := newIncidentState()
	a := state.clockedReplica(t, clock)
	b := state.clockedReplica(t, clock)
	adminServer := func(ring *signingkeys.Ring) *httptest.Server {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := authmw.WithPrincipal(r.Context(), authmw.Principal{Subject: "admin@acme.com", TenantID: "platform", Roles: []auth.Role{auth.RolePlatformAdmin}})
			admin.NewRouter(tenantstore.NewMemory(), admin.Options{}).WithUploadTokenKeyRotator(ring).Handler().ServeHTTP(w, r.WithContext(ctx))
		}))
		t.Cleanup(ts.Close)
		return ts
	}
	adminA, adminB := adminServer(a.ring), adminServer(b.ring)
	rotate := func(ts *httptest.Server) (int, map[string]any) {
		t.Helper()
		resp, err := ts.Client().Post(ts.URL+"/v1/admin/upload-token-keys/rotate", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return resp.StatusCode, body
	}

	code, first := rotate(adminB)
	if code != http.StatusOK {
		t.Fatalf("first forced rotation: %d %v, want 200", code, first)
	}
	clock.Advance(signingkeys.DefaultPublishLead - time.Second)
	code, refused := rotate(adminA)
	errBody, _ := refused["error"].(map[string]any)
	details, _ := errBody["details"].(map[string]any)
	if code != http.StatusConflict || errBody["code"] != "INVALID_STATE_TRANSITION" || details["keyId"] != first["keyId"] {
		t.Fatalf("second forced rotation one second before the first key's activation: %d %v, want 409 INVALID_STATE_TRANSITION naming %v", code, refused, first["keyId"])
	}
	clock.Advance(time.Second)
	code, second := rotate(adminA)
	if code != http.StatusOK || second["rotationSlot"] != first["rotationSlot"].(float64)+1 {
		t.Errorf("forced rotation at the first key's activation instant: %d %v, want 200 at the next slot", code, second)
	}
}
