// SPDX-License-Identifier: MIT

package sessionserver

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/api/routetable"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
	"github.com/lennylabs/lenny/tests/testinfra/apifront"
)

// clientHandlers holds, per server, the client of the §7.1 upload token
// that Handler puts in front of the session paths, so the token a create
// through one Handler call keeps is presented on a later call's finalize.
var clientHandlers sync.Map // *Server -> *uploadClient

// uploadClient is the client of the §7.1 upload token in front of a test
// server's session paths: uploadtokentest.Handler, which presents the token
// a create through it kept, and for a session it kept none of, the token
// SeedUploadPhase recorded the digest of.
type uploadClient struct {
	*uploadtokentest.Handler
}

// ServeHTTP presents SeededUploadSecret on an upload or a finalize of a
// session the client kept no token for, then serves the request.
func (c *uploadClient) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if m := seededUploadPath.FindStringSubmatch(r.URL.Path); m != nil && r.Method == http.MethodPost &&
		r.Header.Get(uploadtokentest.Header) == "" && c.Secret(m[1]) == "" {
		r.Header.Set(uploadtokentest.Header, SeededUploadSecret(m[1]))
	}
	c.Handler.ServeHTTP(w, r)
}

// seededUploadPath matches the routes that carry the upload token.
var seededUploadPath = regexp.MustCompile(`^/v1/sessions/([^/]+)/(upload|upload-archive|finalize)$`)

// Handler returns the handler of the client listener's session paths that
// the API front's request pipeline builds for s, as the composition root
// mounts it, behind a client of the §7.1 upload token: a create, derive, or
// replay body without uploadTokenDigest gains a fresh one, and an upload or
// finalize without X-Lenny-Upload-Token presents the token the create kept,
// or SeededUploadSecret for a row a test seeded with SeedUploadPhase. A test
// of the upload token itself drives RawHandler.
func (s *Server) Handler() http.Handler {
	if h, ok := clientHandlers.Load(s); ok {
		return h.(*uploadClient)
	}
	h, _ := clientHandlers.LoadOrStore(s, &uploadClient{uploadtokentest.Wrap(apifront.Handler(s))})
	return h.(*uploadClient)
}

// SeededUploadSecret is the upload token of a session row a test seeds
// directly: a token in the §7.1 format derived from the session id, so rows
// of one user never share a digest.
func SeededUploadSecret(sessionID string) string {
	sum := sha256.Sum256([]byte("lenny-test-upload-token|" + sessionID))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// SeedUploadPhase gives a row a test seeds directly an open upload phase:
// the marker secret, the digest of SeededUploadSecret, and an expiry far
// ahead of any test clock.
func SeedUploadPhase(row *sessionstore.Session) {
	row.UploadPhase = sessionstore.UploadPhaseSecret
	row.UploadTokenDigest = uploadtokentest.Digest(SeededUploadSecret(row.ID))
	row.UploadTokenExpiry = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
}

// RawHandler returns the session paths with no upload token client in
// front, for a test that sends its own digest and token or none.
func (s *Server) RawHandler() http.Handler {
	return apifront.Handler(s)
}

// ForwardHandler returns the handler of the forward listener's session
// paths that the API front's request pipeline builds for s.
func (s *Server) ForwardHandler() http.Handler {
	return apifront.ForwardHandler(s)
}

// spyPipeline returns the handler of the client listener's session paths of
// a request pipeline over s's checks that mounts only spy, at pattern ("METHOD
// /path") behind access, so a test observes whether the check lets a request
// reach the handler.
func (s *Server) spyPipeline(pattern string, access seam.RouteAccess, spy http.HandlerFunc) http.Handler {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = seam.MethodAny, pattern
	}
	table := routetable.New()
	if err := table.HandleRoute(seam.Route{
		Listener: seam.ListenerClient, Method: method, Pattern: path, Access: access, Handler: spy,
	}); err != nil {
		panic(fmt.Sprintf("register the spy route: %v", err))
	}
	sessions, permissions := s.RequestChecks()
	p, err := pipeline.New(pipeline.Config{
		Table: table, Sessions: sessions, Permissions: permissions, DevTenantHeader: s.devTenantHeader,
	})
	if err != nil {
		panic(fmt.Sprintf("build the spy pipeline: %v", err))
	}
	return p.Handler(seam.ListenerClient)
}
