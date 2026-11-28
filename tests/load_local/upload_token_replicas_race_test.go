// SPDX-License-Identifier: MIT

//go:build load_local

package loadlocal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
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

// uploadReplica builds one gateway replica's session surface over the
// shared session store, as a gateway process builds it. The replicas share
// no signing key: each verifies the client's upload token against the row.
func uploadReplica(t *testing.T, sessions sessionstore.Store) http.Handler {
	t.Helper()
	srv := sessionserver.New(sessions, sessionserver.Options{DevTenantHeader: true})
	return ownerprincipal.Wrap(apifront.Handler(srv), ownerprincipal.Alice)
}

// finalizeOutcome posts a finalize with tok to h and returns the status and
// the error code.
func finalizeOutcome(h http.Handler, id, tok string) (int, string) {
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+id+"/finalize", bytes.NewReader(nil))
	req.Header.Set("X-Lenny-Tenant-ID", finalizeRaceTenant)
	req.Header.Set("X-Lenny-Upload-Token", tok)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &env)
	return rr.Code, env.Error.Code
}

// spec: §7.1 (Normal Flow), §15.1 (REST API)
// diagnosis: Concurrent finalize calls on two gateway replicas over one
// session store consumed the client's upload token more than once: more than one call
// answered 200, the row moved to `ready` more than once, a loser answered
// something other than 409 or 410, or the ready write did not record the
// consumed mark that refuses the token on both replicas afterwards. Run
// under -race; a data race fails the run.
func TestConcurrentFinalizeOnTwoReplicasConsumesTheTokenOnce(t *testing.T) {
	sessions := &transitionStore{Store: memstore.New()}
	a := uploadReplica(t, sessions)
	b := uploadReplica(t, sessions)

	const id = "sess-upload-replicas"
	tok, digest := uploadtokentest.NewSecret()
	if err := sessions.Create(context.Background(), sessionstore.Session{
		ID: id, TenantID: finalizeRaceTenant, UserID: ownerprincipal.Alice, RuntimeRef: "claude-code",
		State: session.StateCreated, UploadPhase: sessionstore.UploadPhaseSecret,
		UploadTokenDigest: digest, UploadTokenExpiry: time.Now().Add(uploadtoken.DefaultTTL),
	}); err != nil {
		t.Fatal(err)
	}

	const callers = 32
	type outcome struct {
		code    int
		errCode string
	}
	results := make([]outcome, callers)
	var start, done sync.WaitGroup
	start.Add(1)
	for i := range callers {
		done.Add(1)
		h := a
		if i%2 == 1 {
			h = b
		}
		go func() {
			defer done.Done()
			start.Wait()
			code, errCode := finalizeOutcome(h, id, tok)
			results[i] = outcome{code, errCode}
		}()
	}
	start.Done()
	done.Wait()

	ok := 0
	for i, r := range results {
		switch {
		case r.code == http.StatusOK:
			ok++
		case r.code == http.StatusGone && r.errCode == "UPLOAD_TOKEN_CONSUMED":
		case r.code == http.StatusConflict && r.errCode == "INVALID_STATE_TRANSITION":
		default:
			t.Errorf("caller %d: %d %s, want 200, 410 UPLOAD_TOKEN_CONSUMED, or 409 INVALID_STATE_TRANSITION", i, r.code, r.errCode)
		}
	}
	if ok != 1 {
		t.Errorf("finalize calls that answered 200 = %d, want 1", ok)
	}
	if n := sessions.count(session.StateFinalizing, session.StateReady); n != 1 {
		t.Errorf("finalizing -> ready writes = %d, want 1", n)
	}
	row, err := sessions.Get(context.Background(), finalizeRaceTenant, id)
	if err != nil || row.UploadTokenConsumedAt.IsZero() {
		t.Fatalf("consumed mark = %v, %v; want set", row.UploadTokenConsumedAt, err)
	}
	for name, h := range map[string]http.Handler{"a": a, "b": b} {
		if code, errCode := finalizeOutcome(h, id, tok); code != http.StatusGone || errCode != "UPLOAD_TOKEN_CONSUMED" {
			t.Errorf("replica %s after the race: %d %s, want 410 UPLOAD_TOKEN_CONSUMED", name, code, errCode)
		}
	}
}
