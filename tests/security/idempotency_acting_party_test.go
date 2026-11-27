// SPDX-License-Identifier: MIT

//go:build security

package security_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// createWithBearer posts a CreateSession body with bearer and an
// Idempotency-Key and returns the raw 201 response.
func createWithBearer(t *testing.T, ts *httptest.Server, bearer, key string, body map[string]any) []byte {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set(idempotencymw.HeaderName, key)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create %s: status %d, body %s", key, resp.StatusCode, out)
	}
	return out
}

// sessionAndToken returns the id and the uploadToken of a create response.
func sessionAndToken(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	var out struct {
		ID          string `json:"id"`
		UploadToken string `json:"uploadToken"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode create response %s: %v", raw, err)
	}
	if out.ID == "" || out.UploadToken == "" {
		t.Fatalf("create response %s: want an id and an uploadToken", raw)
	}
	return out.ID, out.UploadToken
}

// spec: §11.5 (Idempotency)
// diagnosis: a bearer of alice whose act claim names a delegating party
// (an a2a_delegation child token) sent alice's Idempotency-Key and request
// body and received the create response stored for alice's own bearer,
// with her session id or an upload token for her session, or alice
// received the delegate's. The record scope must include the act claim's
// sub and session_id, which the resolver reads from authmw.Principal.Act.
func TestADelegateReplayingTheUsersKeyAndBodyReceivesNoneOfTheUsersSession(t *testing.T) {
	ring := uploadtoken.NewKeyRing(uploadtoken.SigningKey{KeyID: "k1", Secret: []byte("security-secret")})
	srv := sessionserver.New(memstore.New(), sessionserver.Options{
		UploadTokenIssuer:   uploadtoken.NewIssuer(ring, nil),
		UploadTokenVerifier: uploadtoken.NewVerifier(ring, uploadtoken.NewMemoryTracker(), nil),
	})
	signer := jwt.NewHMACSigner("security", []byte("acting-party-security-secret"))
	idem := idempotencymw.Wrap(apifront.Handler(srv),
		idempotencymw.WithCredentials(idempotencymw.NewMemoryStore(), uploadtoken.NewRedactor(ring)),
		idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope})
	ts := httptest.NewServer(authmw.Wrap(idem, authmw.Options{Verifier: signer}))
	t.Cleanup(ts.Close)

	sign := func(act *jwt.ActorClaim) string {
		c := jwt.Claims{
			Subject: ownerprincipal.Alice, TenantID: "default", CallerType: "human",
			Roles: []auth.Role{"user"}, Typ: auth.TokenUserBearer,
			Expiry: time.Now().Add(time.Hour).Unix(),
		}
		if act != nil {
			c.Typ, c.DelegationDepth, c.Act = auth.TokenA2ADelegation, 1, act
		}
		tok, err := signer.Sign(c)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return tok
	}
	own := sign(nil)
	delegate := sign(&jwt.ActorClaim{Subject: ownerprincipal.Alice, TenantID: "default", SessionID: "sess_parent"})
	body := map[string]any{"runtimeRef": "claude-code"}

	for _, order := range []struct {
		name          string
		first, second string
	}{
		{"delegate after the user", own, delegate},
		{"user after the delegate", delegate, own},
	} {
		t.Run(order.name, func(t *testing.T) {
			key := "shared-key-" + strings.ReplaceAll(order.name, " ", "-")
			firstID, firstToken := sessionAndToken(t, createWithBearer(t, ts, order.first, key, body))
			raw := createWithBearer(t, ts, order.second, key, body)
			if strings.Contains(string(raw), firstID) || strings.Contains(string(raw), firstToken) {
				t.Fatalf("the second bearer's response carries the first bearer's session id or upload token: %s", raw)
			}
			if id, _ := sessionAndToken(t, raw); id == firstID {
				t.Fatalf("the second bearer received session %s, want a session of its own", id)
			}
		})
	}
}
