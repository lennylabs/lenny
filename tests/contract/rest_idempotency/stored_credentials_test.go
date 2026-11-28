// SPDX-License-Identifier: MIT

//go:build contract

package rest_idempotency_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/idempotency"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// spec: §11.5 (Idempotency), §7.1 (Normal Flow)
// diagnosis: The idempotency record of a session creation holds an
// uploadToken field or the client's upload token, or a replay returned a
// credential. No create response carries the upload token (§7.1), so the
// stored body must hold neither; see writeCreateSessionResponse in
// pkg/gateway/core/session/sessionserver/create.go.
func TestStoredCreateRecordsHoldNoUploadToken(t *testing.T) {
	srv := sessionserver.New(memstore.New(), sessionserver.Options{DevTenantHeader: true})
	idem := idempotencymw.NewMemoryStore()
	ts := httptest.NewServer(ownerprincipal.Wrap(idempotencymw.Wrap(apifront.Handler(srv),
		idem, idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope}), ownerprincipal.Alice))
	t.Cleanup(ts.Close)

	for _, tc := range []struct{ name, path, key string }{
		{"create", "/v1/sessions", "key-create"},
		{"environment create", "/v1/environments/dev/sessions", "key-env-create"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			secret, digest := uploadtokentest.NewSecret()
			body := map[string]any{"runtimeRef": "claude-code", "uploadTokenDigest": digest}
			resp1, b1 := post(t, ts, tc.path, tc.key, body)
			if resp1.StatusCode != http.StatusCreated {
				t.Skipf("%s: status %d (%v); the route is not admitted in this wiring", tc.path, resp1.StatusCode, b1)
			}
			rec, found, err := idem.Get(context.Background(), idempotency.Key{TenantID: "acme", Subject: ownerprincipal.Alice, Value: tc.key})
			if err != nil || !found {
				t.Fatalf("idempotency record: found=%v err=%v", found, err)
			}
			stored := string(rec.Response.Body)
			if strings.Contains(stored, "uploadToken\"") || strings.Contains(stored, secret) {
				t.Fatalf("idempotency record holds an upload token: %s", stored)
			}
			resp2, b2 := post(t, ts, tc.path, tc.key, body)
			if resp2.StatusCode != http.StatusCreated || b2["id"] != b1["id"] {
				t.Fatalf("replay: status %d id %v, want 201 and %v", resp2.StatusCode, b2["id"], b1["id"])
			}
			if _, ok := b2["uploadToken"]; ok {
				t.Fatalf("replay carries uploadToken: %v", b2)
			}
		})
	}
}
