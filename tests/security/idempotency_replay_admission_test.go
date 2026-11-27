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
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/storage/issuedtokenstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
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

// spec: §11.5 (Idempotency)
// diagnosis: a bearer whose issued_tokens row was revoked after it created
// a session received the stored create response, with its session id and a
// re-signed upload token, by replaying its Idempotency-Key, or the refusal
// wrote no session_mint_replay row. The replay admission hook must run the
// creating-caller check, which reads the row, before the replay.
func TestARevokedBearersReplayOfAStoredCreateReceivesNoCredential(t *testing.T) {
	ring := uploadtoken.NewKeyRing(uploadtoken.SigningKey{KeyID: "k1", Secret: []byte("security-secret")})
	tokens := &revocableTokens{revoked: map[string]bool{}}
	rec := &replayAudit{}
	srv := sessionserver.New(memstore.New(), sessionserver.Options{
		UploadTokenIssuer:   uploadtoken.NewIssuer(ring, nil),
		UploadTokenVerifier: uploadtoken.NewVerifier(ring, uploadtoken.NewMemoryTracker(), nil),
		CallerCheck:         callercheck.Deps{IssuedTokens: tokens, Audit: rec},
	})
	signer := jwt.NewHMACSigner("security", []byte("replay-admission-security-secret"))
	idem := idempotencymw.Wrap(apifront.Handler(srv),
		idempotencymw.WithCredentials(idempotencymw.NewMemoryStore(), uploadtoken.NewRedactor(ring)),
		idempotencymw.Options{
			PrincipalFromRequest: ownerprincipal.Scope,
			Admit:                map[string]idempotencymw.AdmitFunc{"/v1/sessions": srv.AdmitCreateReplay},
		})
	ts := httptest.NewServer(authmw.Wrap(idem, authmw.Options{Verifier: jwt.Tagged(signer, auth.SourceLenny)}))
	t.Cleanup(ts.Close)
	bearer, err := signer.Sign(jwt.Claims{
		Subject: ownerprincipal.Alice, TenantID: "default", CallerType: "human", Roles: []auth.Role{"user"},
		Typ: auth.TokenUserBearer, JWTID: "j-alice", RotationChain: "chain-alice", Expiry: time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	post := func() (int, []byte) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sessions", bytes.NewReader([]byte(`{"runtimeRef":"claude-code"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set(idempotencymw.HeaderName, "k1")
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("post: %v", err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	code, first := post()
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, first)
	}
	id, upload := sessionAndToken(t, first)

	tokens.mu.Lock()
	tokens.revoked["j-alice"] = true
	tokens.mu.Unlock()
	code, replay := post()
	if code != http.StatusForbidden {
		t.Fatalf("replay by a revoked bearer: %d %s, want 403", code, replay)
	}
	if strings.Contains(string(replay), id) || strings.Contains(string(replay), upload) {
		t.Fatalf("the refused replay carries the session id or the upload token: %s", replay)
	}
	if len(rec.types) != 1 || rec.types[0] != callercheck.ExchangeTypeSessionMintReplay {
		t.Errorf("rejection rows = %v, want one %s row", rec.types, callercheck.ExchangeTypeSessionMintReplay)
	}
}
