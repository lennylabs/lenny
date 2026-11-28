// SPDX-License-Identifier: MIT

//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lennylabs/lenny/pkg/blobstore"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/uploadhandler"
	"github.com/lennylabs/lenny/pkg/idempotency/idempotencymw"
	idempotencypg "github.com/lennylabs/lenny/pkg/idempotency/idempotencymw/pgstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/pgstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
	"github.com/lennylabs/lenny/tests/testinfra/containers"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
	"github.com/lennylabs/lenny/tests/testinfra/uploadwire"
)

// twoReplicaTenant is the tenant the two-replica upload test runs under.
const twoReplicaTenant = "acme"

// uploadTokenReplica builds one gateway replica as the gateway process
// wires it: its own session server and upload handler over the shared
// Postgres session rows, and the idempotency middleware over the shared
// Postgres records. The replicas share no signing key.
func uploadTokenReplica(t *testing.T, pg *containers.Postgres, blobs blobstore.Store) http.Handler {
	t.Helper()
	srv := sessionserver.New(pgstore.New(pg.Pool), sessionserver.Options{DevTenantHeader: true})
	uploadwire.Attach(t, srv, uploadhandler.Options{Blobs: blobs})
	return ownerprincipal.Wrap(idempotencymw.Wrap(apifront.Handler(srv),
		idempotencypg.New(pg.Pool), idempotencymw.Options{PrincipalFromRequest: ownerprincipal.Scope}), ownerprincipal.Alice)
}

// replicaRequest sends one request for the test tenant to h.
func replicaRequest(h http.Handler, method, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("X-Lenny-Tenant-ID", twoReplicaTenant)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// spec: §7.1 (Normal Flow), §11.5 (Idempotency), §12.3 (Postgres HA
// Requirements)
// diagnosis: Two gateway replicas over one Postgres do not agree on the
// client's upload token with no shared key. Replica b refused an upload
// with the token whose digest the create on replica a sent (the verifier
// does not read the digest from the Postgres row), the replay of the create
// on replica b differed from the original or carried a token, a finalize on
// replica a after the upload on replica b failed, an upload on replica b
// after the finalize was not refused with 410 UPLOAD_TOKEN_CONSUMED (the
// consumed mark is not read from the row), or the partial unique index of
// migration 0208 did not refuse a second live session of the user with the
// same digest, or refused one after the first left created and finalizing.
func TestUploadTokenWorksAcrossTwoReplicasOverPostgres(t *testing.T) {
	pg := sharedDatabase(t)
	seedTenant(t, pg, twoReplicaTenant)
	blobs := blobstore.NewMemoryStore(nil)
	a := uploadTokenReplica(t, pg, blobs)
	b := uploadTokenReplica(t, pg, blobs)

	secret, digest := uploadtokentest.NewSecret()
	createBody, _ := json.Marshal(sessionserver.CreateSessionRequest{RuntimeRef: "echo", UploadTokenDigest: digest})
	jsonHeaders := map[string]string{"Content-Type": "application/json", idempotencymw.HeaderName: "two-replicas"}
	rr := replicaRequest(a, http.MethodPost, "/v1/sessions", createBody, jsonHeaders)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create on replica a: %d %s", rr.Code, rr.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil || created["id"] == nil {
		t.Fatalf("create response %s (err %v), want an id", rr.Body.String(), err)
	}
	if _, ok := created["uploadToken"]; ok {
		t.Fatalf("create response carries uploadToken: %s", rr.Body.String())
	}
	id, _ := created["id"].(string)
	tokenHeader := map[string]string{"Content-Type": "text/markdown", "X-Lenny-Upload-Token": secret}

	if rr := replicaRequest(b, http.MethodPost, "/v1/sessions/"+id+"/upload", []byte("# notes"), tokenHeader); rr.Code != http.StatusCreated {
		t.Fatalf("upload on replica b with the client's token: %d %s", rr.Code, rr.Body.String())
	}
	rr = replicaRequest(b, http.MethodPost, "/v1/sessions", createBody, jsonHeaders)
	if rr.Code != http.StatusCreated {
		t.Fatalf("replay of the create on replica b: %d %s", rr.Code, rr.Body.String())
	}
	var replayed map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &replayed)
	if replayed["id"] != id {
		t.Fatalf("replay on replica b returned session %v, want %s", replayed["id"], id)
	}

	// A second create of the user with the same digest, under no key, while
	// the first session is in created, is refused on either replica.
	plain := map[string]string{"Content-Type": "application/json"}
	rr = replicaRequest(b, http.MethodPost, "/v1/sessions", createBody, plain)
	if rr.Code != http.StatusBadRequest || !bytes.Contains(rr.Body.Bytes(), []byte(`"digest_in_use"`)) {
		t.Fatalf("second live create with the same digest: %d %s, want 400 digest_in_use", rr.Code, rr.Body.String())
	}
	if bytes.Contains(rr.Body.Bytes(), []byte(id)) {
		t.Errorf("the digest_in_use refusal names the other session: %s", rr.Body.String())
	}

	finalizeHeader := map[string]string{"X-Lenny-Upload-Token": secret}
	if rr := replicaRequest(a, http.MethodPost, "/v1/sessions/"+id+"/finalize", nil, finalizeHeader); rr.Code != http.StatusOK {
		t.Fatalf("finalize on replica a: %d %s", rr.Code, rr.Body.String())
	}
	rr = replicaRequest(b, http.MethodPost, "/v1/sessions/"+id+"/upload", []byte("# late"), tokenHeader)
	if rr.Code != http.StatusGone || !bytes.Contains(rr.Body.Bytes(), []byte("UPLOAD_TOKEN_CONSUMED")) {
		t.Errorf("upload on replica b after the finalize on replica a: %d %s, want 410 UPLOAD_TOKEN_CONSUMED", rr.Code, rr.Body.String())
	}

	// The first session left created and finalizing, so the digest is free.
	if rr := replicaRequest(a, http.MethodPost, "/v1/sessions", createBody, plain); rr.Code != http.StatusCreated {
		t.Errorf("create with the digest after the first session became ready: %d %s, want 201", rr.Code, rr.Body.String())
	}
}
