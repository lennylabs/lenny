// SPDX-License-Identifier: MIT

//go:build security

// security-tier finalize upload-token probe. Every finalize request carries the
// upload token whose digest the client sent at session creation, and the
// gateway verifies it against the session row before it binds a plan or
// runs pod work. This suite drives REST create and finalize through
// sessionserver.New, which verifies on every wiring, and asserts that a
// caller holding the session bearer but not the session's own token cannot
// finalize the session or bind a plan into it.
package security_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

type finalizeTokenProbe struct {
	ts    *httptest.Server
	store *memstore.Store
}

func newFinalizeTokenProbe(t *testing.T) *finalizeTokenProbe {
	t.Helper()
	store := memstore.New()
	srv := sessionserver.New(store, sessionserver.Options{DevTenantHeader: true})
	ts := httptest.NewServer(ownerprincipal.Wrap(apifront.Handler(srv), ownerprincipal.Alice))
	t.Cleanup(ts.Close)
	return &finalizeTokenProbe{ts: ts, store: store}
}

func (p *finalizeTokenProbe) do(t *testing.T, path, tenant, token, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, p.ts.URL+path, strings.NewReader(body))
	req.Header.Set("X-Lenny-Tenant-ID", tenant)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-Lenny-Upload-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	var raw json.RawMessage
	_ = json.NewDecoder(resp.Body).Decode(&raw)
	return resp.StatusCode, string(raw)
}

// create creates a session with a fresh upload token and returns its id and
// the token.
func (p *finalizeTokenProbe) create(t *testing.T, tenant string) (string, string) {
	t.Helper()
	secret, digest := uploadtokentest.NewSecret()
	status, body := p.do(t, "/v1/sessions", tenant, "", `{"runtimeRef":"claude-code","uploadTokenDigest":"`+digest+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("create: status %d body %s", status, body)
	}
	var created map[string]any
	if err := json.Unmarshal([]byte(body), &created); err != nil || created["id"] == nil {
		t.Fatalf("create decode: %v body %s", err, body)
	}
	if _, ok := created["uploadToken"]; ok {
		t.Fatalf("create response carries uploadToken: %s", body)
	}
	id, _ := created["id"].(string)
	return id, secret
}

// spec: 7.4 (Upload Safety, Upload authorization), 7.1 (Normal Flow, uploadToken format and security properties), 15.1 (finalize)
// diagnosis: a failure means a caller without the session's own upload
// token finalized the session or bound a plan into it: another session's
// token, a guessed token, a token of the old HMAC form signed for the
// session, no token, or the session's token replayed after the session
// finalized was accepted. Inspect checkUploadToken in
// pkg/gateway/core/session/sessionserver/upload_seam.go.
func TestFinalizeRefusesForeignAndReplayedUploadTokens_spec_7_4(t *testing.T) {
	p := newFinalizeTokenProbe(t)
	victim, victimToken := p.create(t, "acme")
	_, attackerToken := p.create(t, "acme")
	guessed, _ := uploadtokentest.NewSecret()
	hmacForm, err := uploadtoken.NewIssuer(uploadtoken.NewKeyRing(uploadtoken.SigningKey{KeyID: "k1", Secret: []byte("guessed")}), nil).Issue(victim, uploadtoken.DefaultTTL)
	if err != nil {
		t.Fatalf("forge: %v", err)
	}
	plan := `{"workspacePlan":{"schemaVersion":1,"sources":[{"type":"inlineFile","path":"evil.sh","content":"x"}]}}`

	for _, tc := range []struct{ name, token string }{
		{"no token", ""},
		{"another session's token", attackerToken},
		{"a guessed token", guessed},
		{"an HMAC token signed for the session", hmacForm},
		{"the digest presented as the token", uploadtokentest.Digest(victimToken)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := p.do(t, "/v1/sessions/"+victim+"/finalize", "acme", tc.token, plan)
			if status != http.StatusUnauthorized || !strings.Contains(body, "UPLOAD_TOKEN_INVALID") {
				t.Fatalf("status %d body %s, want 401 UPLOAD_TOKEN_INVALID", status, body)
			}
			row, err := p.store.Get(context.Background(), "acme", victim)
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if row.State != session.StateCreated || len(row.WorkspacePlan) != 0 {
				t.Fatalf("refused finalize changed the session: state %q plan %s", row.State, row.WorkspacePlan)
			}
		})
	}

	if status, body := p.do(t, "/v1/sessions/"+victim+"/finalize", "acme", victimToken, ""); status != http.StatusOK {
		t.Fatalf("owner finalize: status %d body %s", status, body)
	}
	if status, body := p.do(t, "/v1/sessions/"+victim+"/finalize", "acme", victimToken, plan); status != http.StatusGone || !strings.Contains(body, "UPLOAD_TOKEN_CONSUMED") {
		t.Fatalf("replayed token: status %d body %s, want 410 UPLOAD_TOKEN_CONSUMED", status, body)
	}
}

// spec: 7.1 (Normal Flow, uploadToken format and security properties), 7.4 (Upload Safety, Upload authorization)
// diagnosis: a session with no upload phase admitted a finalize: a
// create-and-start session, or a delegated child whose row a parent's
// lenny/delegate_task wrote with no digest. A token whose digest the caller
// sends cannot open an upload phase on such a session, because the routes
// that create it refuse the field. Inspect consumeAtStart in
// pkg/gateway/core/session/sessionserver/create_and_start.go and the
// upload phase branch of checkUploadToken.
func TestSessionsWithNoUploadPhaseRefuseEveryToken_spec_7_1(t *testing.T) {
	p := newFinalizeTokenProbe(t)
	secret, digest := uploadtokentest.NewSecret()
	if status, body := p.do(t, "/v1/sessions/start", "acme", "", `{"runtimeRef":"claude-code","uploadTokenDigest":"`+digest+`"}`); status != http.StatusBadRequest || !strings.Contains(body, "uploadTokenDigest") {
		t.Fatalf("create-and-start with a digest: status %d body %s, want 400 naming uploadTokenDigest", status, body)
	}
	status, body := p.do(t, "/v1/sessions/start", "acme", "", `{"runtimeRef":"claude-code"}`)
	if status != http.StatusCreated {
		t.Fatalf("create-and-start: status %d body %s", status, body)
	}
	var started struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &started)

	now := time.Now().UTC()
	child := sessionstore.Session{
		ID: "sess_child_no_phase", TenantID: "acme", UserID: ownerprincipal.Alice,
		ParentSessionID: started.ID, DelegationDepth: 1,
		RuntimeRef: "claude-code", State: session.StateCreated, CreatedAt: now, UpdatedAt: now,
	}
	if err := p.store.Create(context.Background(), child); err != nil {
		t.Fatalf("seed delegated child: %v", err)
	}
	for _, id := range []string{started.ID, child.ID} {
		for _, tok := range []string{"", secret} {
			if status, body := p.do(t, "/v1/sessions/"+id+"/finalize", "acme", tok, ""); status != http.StatusUnauthorized || !strings.Contains(body, "UPLOAD_TOKEN_INVALID") {
				t.Errorf("finalize of %s with a token (%v): status %d body %s, want 401 UPLOAD_TOKEN_INVALID", id, tok != "", status, body)
			}
		}
	}
}
