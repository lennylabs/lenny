// SPDX-License-Identifier: MIT

//go:build contract

package rest_mcp_consistency_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcptools"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// newUploadTokenServers stands up a REST gateway that verifies the §7.1
// upload token on every wiring, and an MCP server whose client-facing tools
// dispatch through it.
func newUploadTokenServers(t *testing.T) (*httptest.Server, *httptest.Server, sessionstore.Store) {
	t.Helper()
	store := memstore.New()
	rest := sessionserver.New(store, sessionserver.Options{DevTenantHeader: true})
	tsREST := httptest.NewServer(ownerprincipal.Wrap(apifront.Handler(rest), ownerprincipal.Alice))
	t.Cleanup(tsREST.Close)
	mcpSrv := mcp.NewServer()
	mcptools.Register(mcpSrv, mcptools.Deps{
		Callers:           pipeline.Callers{},
		DevTenantFallback: true,
		Store:             store,
		SessionCreator:    rest.ToolsSeam(),
		SessionService:    rest.ToolsSeam(),
		SessionAccess:     rest.ToolsSeam(),
		Clock:             func() time.Time { return time.Now().UTC() },
		TenantID:          "acme",
	})
	tsMCP := httptest.NewServer(ownerprincipal.Wrap(mcpSrv.Handler(), ownerprincipal.Alice))
	t.Cleanup(tsMCP.Close)
	return tsREST, tsMCP, store
}

// createWithToken creates a session over REST with a fresh upload token and
// returns its id and the token.
func createWithToken(t *testing.T, restURL string) (string, string) {
	t.Helper()
	secret, digest := uploadtokentest.NewSecret()
	resp, raw := postJSON(t, restURL+"/v1/sessions", "acme", []byte(`{"runtimeRef":"claude-code","userId":"alice@acme.com","uploadTokenDigest":"`+digest+`"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d, body %s", resp.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil || created["id"] == "" {
		t.Fatalf("create decode: %v; body %s", err, raw)
	}
	if _, ok := created["uploadToken"]; ok {
		t.Fatalf("create response carries uploadToken: %s", raw)
	}
	id, _ := created["id"].(string)
	return id, secret
}

// postFinalizeToken posts a no-body finalize carrying token in the
// X-Lenny-Upload-Token header when token is non-empty.
func postFinalizeToken(t *testing.T, restURL, id, token string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, restURL+"/v1/sessions/"+id+"/finalize", nil)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	if token != "" {
		req.Header.Set("X-Lenny-Upload-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST finalize: %v", err)
	}
	defer resp.Body.Close()
	var buf json.RawMessage
	_ = json.NewDecoder(resp.Body).Decode(&buf)
	return resp.StatusCode, buf
}

// spec: 7.4 (Upload Safety, Upload authorization), 7.1 (Normal Flow, uploadToken format and security properties), 15.2.1 (REST/MCP Consistency Contract), 15.1 (finalize)
// diagnosis: a failure means POST /v1/sessions/{id}/finalize admitted a
// request whose upload token is malformed, of the old HMAC form, another
// session's, or absent; or lenny/finalize_workspace, which presents only a
// token lenny/create_session kept, answered another code than REST does for
// a request with no token; or a session's own token did not finalize it on
// either surface and was not consumed after. Inspect checkUploadToken in
// pkg/gateway/core/session/sessionserver/upload_seam.go and
// uploadTokenHeader in pkg/gateway/platformtools/mcptools/upload_secrets.go.
func TestFinalizeUploadTokenRESTMCPParity_spec_7_4(t *testing.T) {
	hmacForm := func(t *testing.T, id string) string {
		other := uploadtoken.NewIssuer(uploadtoken.NewKeyRing(uploadtoken.SigningKey{KeyID: "kx", Secret: []byte("other")}), nil)
		tok, err := other.Issue(id, uploadtoken.DefaultTTL)
		if err != nil {
			t.Fatalf("issue: %v", err)
		}
		return tok
	}
	cases := []struct {
		name  string
		token func(t *testing.T, restURL, id string) string
	}{
		{name: "malformed token", token: func(*testing.T, string, string) string { return "garbage" }},
		{name: "token of another session", token: func(t *testing.T, restURL, _ string) string {
			_, tok := createWithToken(t, restURL)
			return tok
		}},
		{name: "HMAC token bound to the session", token: func(t *testing.T, _, id string) string { return hmacForm(t, id) }},
		{name: "no token", token: func(*testing.T, string, string) string { return "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tsREST, tsMCP, store := newUploadTokenServers(t)
			id, _ := createWithToken(t, tsREST.URL)
			status, raw := postFinalizeToken(t, tsREST.URL, id, tc.token(t, tsREST.URL, id))
			if status != http.StatusUnauthorized {
				t.Fatalf("REST finalize status = %d, want 401; body %s", status, raw)
			}
			rest := decodeRESTError(t, raw)
			if rest.Code != "UPLOAD_TOKEN_INVALID" {
				t.Errorf("REST code = %q, want UPLOAD_TOKEN_INVALID", rest.Code)
			}
			// The MCP tool holds no token for a session REST created, so it
			// sends none and is refused as REST refuses a request with none.
			mcpRes := decodeMCPError(t, mcpCall(t, tsMCP.URL+"/mcp", "lenny/finalize_workspace", map[string]any{"sessionId": id}))
			if mcpRes.Code != rest.Code || mcpRes.Category != rest.Category || mcpRes.Retryable != rest.Retryable {
				t.Errorf("parity: REST=%+v MCP=%+v", rest, mcpRes)
			}
			assertStillCreated(t, store, id)
		})
	}

	t.Run("own token finalizes over rest and is then consumed", func(t *testing.T) {
		tsREST, _, store := newUploadTokenServers(t)
		id, own := createWithToken(t, tsREST.URL)
		if status, raw := postFinalizeToken(t, tsREST.URL, id, own); status != http.StatusOK {
			t.Fatalf("finalize status = %d; body %s", status, raw)
		}
		if row, err := store.Get(context.Background(), "acme", id); err != nil || row.State != session.StateReady {
			t.Fatalf("state = %v (%v), want ready", row.State, err)
		}
		status, raw := postFinalizeToken(t, tsREST.URL, id, own)
		if status != http.StatusGone || decodeRESTError(t, raw).Code != "UPLOAD_TOKEN_CONSUMED" {
			t.Errorf("reuse: status %d body %s, want 410 UPLOAD_TOKEN_CONSUMED", status, raw)
		}
	})

	t.Run("a session lenny/create_session created finalizes over mcp and is then consumed", func(t *testing.T) {
		_, tsMCP, store := newUploadTokenServers(t)
		created := mcpCall(t, tsMCP.URL+"/mcp", "lenny/create_session", map[string]any{"runtimeRef": "claude-code"})
		if created["isError"] == true {
			t.Fatalf("create_session failed: %v", created)
		}
		text := toolText(t, created)
		if strings.Contains(text, "uploadToken") {
			t.Fatalf("create_session result carries uploadToken: %s", text)
		}
		var out struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal([]byte(text), &out); err != nil || out.SessionID == "" {
			t.Fatalf("create_session result: %v %s", err, text)
		}
		if res := mcpCall(t, tsMCP.URL+"/mcp", "lenny/finalize_workspace", map[string]any{"sessionId": out.SessionID}); res["isError"] == true {
			t.Fatalf("MCP finalize failed: %v", res)
		}
		if row, err := store.Get(context.Background(), "acme", out.SessionID); err != nil || row.State != session.StateReady {
			t.Fatalf("state = %v (%v), want ready", row.State, err)
		}
		again := decodeMCPError(t, mcpCall(t, tsMCP.URL+"/mcp", "lenny/finalize_workspace", map[string]any{"sessionId": out.SessionID}))
		if again.Code != "UPLOAD_TOKEN_CONSUMED" {
			t.Errorf("second MCP finalize code = %q, want UPLOAD_TOKEN_CONSUMED", again.Code)
		}
	})

	t.Run("a tool call carrying uploadTokenDigest is refused", func(t *testing.T) {
		_, tsMCP, _ := newUploadTokenServers(t)
		_, digest := uploadtokentest.NewSecret()
		res := decodeMCPError(t, mcpCall(t, tsMCP.URL+"/mcp", "lenny/create_session", map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest}))
		if res.Code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", res.Code)
		}
	})
}

// toolText returns the text of the first content block of an MCP tool result.
func toolText(t *testing.T, res map[string]any) string {
	t.Helper()
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("tool result has no content: %v", res)
	}
	block, _ := content[0].(map[string]any)
	text, _ := block["text"].(string)
	return text
}
