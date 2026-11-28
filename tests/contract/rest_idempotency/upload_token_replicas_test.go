// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// sharedState is what gateway replicas share in production: the session
// rows and the idempotency records. The replicas share no signing key.
type sharedState struct {
	sessions sessionstore.Store
	idem     idempotencymw.Store
}

// replica starts one gateway replica's REST surface over the shared state.
func (s sharedState) replica(t *testing.T) *httptest.Server {
	t.Helper()
	srv := sessionserver.New(s.sessions, sessionserver.Options{DevTenantHeader: true})
	ts := httptest.NewServer(ownerprincipal.Wrap(idempotencymw.Wrap(apifront.Handler(srv),
		s.idem, idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope}), ownerprincipal.Alice))
	t.Cleanup(ts.Close)
	return ts
}

// finalizeWithToken posts POST /v1/sessions/{id}/finalize with the upload
// token and returns the status and the error code, if any.
func finalizeWithToken(t *testing.T, ts *httptest.Server, id, tok string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions/"+id+"/finalize", bytes.NewReader(nil))
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	if tok != "" {
		req.Header.Set("X-Lenny-Upload-Token", tok)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &env)
	return resp.StatusCode, env.Error.Code
}

// spec: §7.1 (Normal Flow), §11.5 (Idempotency)
// diagnosis: Two gateway replicas over the same stores do not agree on the
// client's upload token. Either the replay of the create on the second
// replica did not return the stored response, the second replica refused
// the token at finalize (the verifier does not read the digest from the
// session row), or the first replica admitted a finalize after the second
// one consumed the token (the consumed mark is not read from the row). See
// checkUploadToken in pkg/gateway/core/session/sessionserver/upload_seam.go.
func TestAnUploadTokenWorksOnEveryReplicaAndIsConsumedOnAll(t *testing.T) {
	state := sharedState{sessions: memstore.New(), idem: idempotencymw.NewMemoryStore()}
	a := state.replica(t)
	b := state.replica(t)

	secret, digest := uploadtokentest.NewSecret()
	body := map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest}
	resp, created := post(t, a, "/v1/sessions", "key-replicas", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create on replica a: status %d", resp.StatusCode)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("create: no session id")
	}
	if _, ok := created["uploadToken"]; ok {
		t.Fatalf("create response carries uploadToken: %v", created)
	}

	resp, replayed := post(t, b, "/v1/sessions", "key-replicas", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replay on replica b: status %d", resp.StatusCode)
	}
	if got, _ := replayed["id"].(string); got != id {
		t.Fatalf("replay on replica b returned session %q, want %q", got, id)
	}

	other, _ := uploadtokentest.NewSecret()
	if code, errCode := finalizeWithToken(t, b, id, other); code != http.StatusUnauthorized || errCode != "UPLOAD_TOKEN_INVALID" {
		t.Fatalf("finalize with another token: %d %s, want 401 UPLOAD_TOKEN_INVALID", code, errCode)
	}
	if code, errCode := finalizeWithToken(t, b, id, secret); code != http.StatusOK {
		t.Fatalf("finalize on replica b: status %d %s, want 200", code, errCode)
	}
	if code, errCode := finalizeWithToken(t, a, id, secret); code != http.StatusGone || errCode != "UPLOAD_TOKEN_CONSUMED" {
		t.Fatalf("finalize on replica a after replica b consumed the token: %d %s, want 410 UPLOAD_TOKEN_CONSUMED", code, errCode)
	}
}
