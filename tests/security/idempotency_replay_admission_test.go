// SPDX-License-Identifier: MIT

//go:build security

package security_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/callercheck"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/storage/issuedtokenstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// revocableTokens is an issued-token reader whose rows a test revokes.
type revocableTokens struct {
	mu      sync.Mutex
	revoked map[string]bool
}

func (r *revocableTokens) Get(_ context.Context, tenantID, jti string) (issuedtokenstore.IssuedToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := issuedtokenstore.IssuedToken{JTI: jti, TenantID: tenantID, Subject: ownerprincipal.Alice}
	if r.revoked[jti] {
		row.RevokedAt = time.Now()
	}
	return row, nil
}

// replayAudit records the exchange_type of each token.exchanged row.
type replayAudit struct {
	mu    sync.Mutex
	types []string
}

func (a *replayAudit) Append(_ context.Context, _, _ string, payload json.RawMessage, _ time.Time) (audit.Row, error) {
	var p struct {
		ExchangeType string `json:"exchange_type"`
	}
	_ = json.Unmarshal(payload, &p)
	a.mu.Lock()
	a.types = append(a.types, p.ExchangeType)
	a.mu.Unlock()
	return audit.Row{}, nil
}

// replaySurface serves the session surface behind the bearer path with the
// idempotency lookup of the stored routes inside the request pipeline, after
// their access checks, and the session core's replay admission, as the
// gateway mounts them. It returns the server, the session store, the
// signer, and the idempotency store.
func replaySurface(t *testing.T, opts sessionserver.Options) (*httptest.Server, *memstore.Store, *jwt.HMACSigner, *idempotencymw.MemoryStore) {
	t.Helper()
	sessions := memstore.New()
	srv := sessionserver.New(sessions, opts)
	signer := jwt.NewHMACSigner("security", []byte("replay-admission-security-secret"))
	idem := idempotencymw.NewMemoryStore()
	h := apifront.IdempotentHandler(srv, srv, idem, idempotencymw.Options{
		PrincipalFromRequest: ownerprincipal.Scope, CredentialFromRequest: ownerprincipal.Credential,
	})
	ts := httptest.NewServer(authmw.Wrap(h, authmw.Options{Verifier: jwt.Tagged(signer, auth.SourceLenny)}))
	t.Cleanup(ts.Close)
	return ts, sessions, signer, idem
}

// bearerFor signs a user bearer of subject in the default tenant with jti.
func bearerFor(t *testing.T, signer *jwt.HMACSigner, subject, jti string) string {
	t.Helper()
	tok, err := signer.Sign(jwt.Claims{
		Subject: subject, TenantID: "default", CallerType: "human", Roles: []auth.Role{"user"},
		Typ: auth.TokenUserBearer, JWTID: jti, Expiry: time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// keyedPost sends a keyed POST to path with body under bearer and returns
// the status and the body.
func keyedPost(t *testing.T, ts *httptest.Server, path, bearer, key, body string, header map[string]string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set(idempotencymw.HeaderName, key)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// spec: §11.5 (Idempotency)
// diagnosis: a bearer whose issued_tokens row was revoked after it created
// a session, such as the platform-admin impersonation bearer of alice that
// reuses her key and body, received the stored create response with its
// session id by replaying the Idempotency-Key, or the refusal wrote no
// session_mint_replay row. The session core's replay admission
// (GWSEAM-AdmitRouteReplay) must run the creating-caller check, which reads
// the row, before the replay.
func TestARevokedBearersReplayOfAStoredCreateReceivesNothing(t *testing.T) {
	tokens := &revocableTokens{revoked: map[string]bool{}}
	rec := &replayAudit{}
	ts, _, signer, _ := replaySurface(t, sessionserver.Options{CallerCheck: callercheck.Deps{IssuedTokens: tokens, Audit: rec}})
	bearer := bearerFor(t, signer, ownerprincipal.Alice, "j-alice")
	_, digest := uploadtokentest.NewSecret()
	body := `{"runtimeRef":"claude-code","uploadTokenDigest":"` + digest + `"}`
	code, first := keyedPost(t, ts, "/v1/sessions", bearer, "k1", body, nil)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, first)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(first, &created)

	tokens.mu.Lock()
	tokens.revoked["j-alice"] = true
	tokens.mu.Unlock()
	code, replay := keyedPost(t, ts, "/v1/sessions", bearer, "k1", body, nil)
	if code != http.StatusForbidden {
		t.Fatalf("replay by a revoked bearer: %d %s, want 403", code, replay)
	}
	if created.ID == "" || strings.Contains(string(replay), created.ID) {
		t.Fatalf("the refused replay carries the session id %q: %s", created.ID, replay)
	}
	if len(rec.types) != 1 || rec.types[0] != callercheck.ExchangeTypeSessionMintReplay {
		t.Errorf("rejection rows = %v, want one %s row", rec.types, callercheck.ExchangeTypeSessionMintReplay)
	}
}

// spec: §11.5 (Idempotency)
// diagnosis: a credential that lost access to a session, here because the
// session's owner changed after alice's keyed finalize, received the stored
// finalize response on a replay rather than the ownership check's 404, or
// a predicted key with a missing upload secret stored the 401 refusal so
// the owner's retry with the secret replayed it. The lookup runs after the
// route's access check in pkg/gateway/api/pipeline, and the middleware
// stores no 401.
func TestAReplayAnswersTheOwnershipCheckAndAPredicted401IsNotStored(t *testing.T) {
	ts, sessions, signer, idem := replaySurface(t, sessionserver.Options{})
	alice := bearerFor(t, signer, ownerprincipal.Alice, "j-alice")
	secret, digest := uploadtokentest.NewSecret()
	code, first := keyedPost(t, ts, "/v1/sessions", alice, "create", `{"runtimeRef":"claude-code","uploadTokenDigest":"`+digest+`"}`, nil)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, first)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(first, &created)
	finalize := "/v1/sessions/" + created.ID + "/finalize"

	if code, _ := keyedPost(t, ts, finalize, alice, "predicted", `{}`, nil); code != http.StatusUnauthorized {
		t.Fatalf("finalize without the upload secret: %d, want 401", code)
	}
	key := idempotency.Key{
		TenantID: "default", Subject: ownerprincipal.Alice, Source: "lenny",
		Method: http.MethodPost, Route: "POST /v1/sessions/{id}/finalize", PathParams: map[string]string{"id": created.ID}, Value: "predicted",
	}
	if _, found, _ := idem.Get(context.Background(), key); found {
		t.Fatal("the 401 of a predicted key was stored")
	}
	if code, _ := keyedPost(t, ts, finalize, alice, "predicted", `{}`, map[string]string{uploadtokentest.Header: secret}); code == http.StatusUnauthorized {
		t.Fatalf("the owner's retry with the secret: %d, want the operation's own answer", code)
	}
	if _, err := sessions.Update(context.Background(), "default", created.ID, func(s *sessionstore.Session) error {
		s.UserID = "bob@acme.com"
		return nil
	}); err != nil {
		t.Fatalf("change the owner: %v", err)
	}
	if code, body := keyedPost(t, ts, finalize, alice, "predicted", `{}`, map[string]string{uploadtokentest.Header: secret}); code != http.StatusNotFound {
		t.Errorf("replay by a credential that lost access: %d %s, want the ownership check's 404", code, body)
	}
}

// spec: §11.5 (Idempotency)
// diagnosis: a keyed JSON-RPC call of a read tool through /mcp was stored,
// so another credential of the subject could replay the tool's result
// without the tool's own checks. The outer middleware stores only the
// tools/call requests of mcp.StoredTools (Options.Stored).
func TestAStoredMCPReadToolResultDoesNotExist(t *testing.T) {
	mcpSrv := mcp.NewServer()
	var calls int
	mcpSrv.RegisterTool(mcp.Tool{Name: "lenny/download_artifact", InputSchema: json.RawMessage(`{}`)},
		func(context.Context, json.RawMessage) (mcp.ToolResult, error) {
			calls++
			return mcp.ToolResult{Content: []mcp.ToolContent{{Type: "text", Text: `{"content":"secret file"}`}}}, nil
		})
	mcpSrv.SetIdempotency(mcp.IdempotencyConfig{Store: idempotencymw.NewMemoryStore(), Tools: mcp.StoredTools})
	h := ownerprincipal.Wrap(idempotencymw.Wrap(mcpSrv.Handler(), idempotencymw.NewMemoryStore(), idempotencymw.Options{
		PrincipalFromRequest: ownerprincipal.Scope, Stored: mcpSrv.StoresJSONRPC, AllowedPaths: []string{"/mcp"},
	}), ownerprincipal.Alice)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/download_artifact","arguments":{"idempotencyKey":"k1"}}}`
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Lenny-Tenant-ID", "acme")
		req.Header.Set(idempotencymw.HeaderName, "k1")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	if calls != 2 {
		t.Errorf("the read tool ran %d times for two keyed calls, want 2: its result was stored and replayed", calls)
	}
}
