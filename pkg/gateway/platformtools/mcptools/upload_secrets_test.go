// SPDX-License-Identifier: MIT

package mcptools_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcptools"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// keeperFixture registers the edge tools with a fake creator that answers
// session s1 and a fake client API that records each call, under a clock
// the test moves.
type keeperFixture struct {
	srv     *mcp.Server
	creator *fakeSessionCreator
	svc     *fakeService
	now     time.Time
}

func newKeeperFixture(t *testing.T, ttl time.Duration) *keeperFixture {
	t.Helper()
	f := &keeperFixture{
		creator: &fakeSessionCreator{},
		svc:     &fakeService{result: sessionserver.ServiceResult{Status: 200, Body: []byte(`{}`)}},
		now:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	f.creator.resp.ID = "s1"
	f.creator.resp.State = "created"
	f.srv = mcp.NewServer()
	mcptools.Register(f.srv, mcptools.Deps{
		DevTenantFallback: true,
		Store:             memstore.New(),
		SessionCreator:    f.creator,
		SessionService:    f.svc,
		SessionAccess:     f.svc,
		TenantID:          "acme",
		Clock:             func() time.Time { return f.now },
		UploadTokenTTL:    ttl,
	})
	return f
}

func (f *keeperFixture) call(t *testing.T, name, args string) mcp.ToolResult {
	t.Helper()
	res, ok, err := f.srv.DispatchTool(ownerprincipal.Context(context.Background(), ownerprincipal.Alice), name, json.RawMessage(args))
	if !ok || err != nil {
		t.Fatalf("%s: ok=%v err=%v", name, ok, err)
	}
	return res
}

var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// TestCreateSessionKeepsTheTokenItGenerated pins the edge tools' upload
// token: lenny/create_session sends a 64-hex digest and its result carries
// no token, and lenny/upload_files and lenny/finalize_workspace present the
// token whose SHA-256 is that digest; a session the tool did not create
// gets no header.
//
// spec: §7.1 (Normal Flow), §15.2 (MCP API)
func TestCreateSessionKeepsTheTokenItGenerated(t *testing.T) {
	f := newKeeperFixture(t, 0)
	res := f.call(t, "lenny/create_session", `{"runtimeRef":"echo"}`)
	digest := f.creator.gotReq.UploadTokenDigest
	if !hexDigest.MatchString(digest) {
		t.Fatalf("forwarded digest %q is not 64 lowercase hex", digest)
	}
	if len(res.Content) != 1 {
		t.Fatalf("create_session result = %+v", res)
	}
	payload := parseToolJSON(t, res.Content[0].Text)
	if _, ok := payload["uploadToken"]; ok || len(payload) != 2 {
		t.Fatalf("create_session result = %v, want only sessionId and state", payload)
	}
	content := base64.StdEncoding.EncodeToString([]byte("x"))
	for _, tc := range []struct{ tool, args string }{
		{"lenny/upload_files", `{"sessionId":"s1","contentBase64":"` + content + `"}`},
		{"lenny/finalize_workspace", `{"sessionId":"s1"}`},
	} {
		f.svc.headers = nil
		f.call(t, tc.tool, tc.args)
		tok := f.svc.headers["X-Lenny-Upload-Token"]
		sum := sha256.Sum256([]byte(tok))
		if len(tok) != 43 || hex.EncodeToString(sum[:]) != digest {
			t.Errorf("%s presented %q, whose digest is not the one create_session sent", tc.tool, tok)
		}
	}
	f.svc.headers = nil
	f.call(t, "lenny/finalize_workspace", `{"sessionId":"other"}`)
	if _, ok := f.svc.headers["X-Lenny-Upload-Token"]; ok {
		t.Error("a session the tool did not create got an upload token header")
	}
}

// TestKeptTokenExpiresWithTheUploadTokenLifetime pins that the keeper drops
// a token after the configured lifetime, and after the 300 s default when
// none is configured.
//
// spec: §7.1 (Normal Flow)
func TestKeptTokenExpiresWithTheUploadTokenLifetime(t *testing.T) {
	for _, tc := range []struct {
		name string
		ttl  time.Duration
		life time.Duration
	}{
		{"configured", 10 * time.Second, 10 * time.Second},
		{"default", 0, 300 * time.Second},
	} {
		f := newKeeperFixture(t, tc.ttl)
		start := f.now
		f.call(t, "lenny/create_session", `{"runtimeRef":"echo"}`)
		f.now = start.Add(tc.life - time.Second)
		f.svc.headers = nil
		f.call(t, "lenny/finalize_workspace", `{"sessionId":"s1"}`)
		if f.svc.headers["X-Lenny-Upload-Token"] == "" {
			t.Errorf("%s: the token was dropped before its lifetime", tc.name)
		}
		f.now = start.Add(tc.life + time.Second)
		f.svc.headers = nil
		f.call(t, "lenny/finalize_workspace", `{"sessionId":"s1"}`)
		if _, ok := f.svc.headers["X-Lenny-Upload-Token"]; ok {
			t.Errorf("%s: the token was presented after its lifetime", tc.name)
		}
	}
}

// TestKeptTokenIsPresentedOnlyToItsCreator pins that the kept token is
// presented only to the caller whose lenny/create_session kept it: another
// credential of the same user with another origin gets no header, and a
// runtime reaching the tool through the pod tool bridge (caller type agent)
// gets none either.
//
// spec: §7.1 (Normal Flow), §15.2 (MCP API)
func TestKeptTokenIsPresentedOnlyToItsCreator(t *testing.T) {
	f := newKeeperFixture(t, 0)
	f.call(t, "lenny/create_session", `{"runtimeRef":"echo"}`)
	for name, p := range map[string]authmw.Principal{
		"another origin":  {Subject: ownerprincipal.Alice, Origin: "playground"},
		"the pod runtime": {Subject: ownerprincipal.Alice, SessionID: "s9", CallerType: "agent"},
	} {
		f.svc.headers = nil
		ctx := authmw.WithPrincipal(context.Background(), p)
		if _, ok, err := f.srv.DispatchTool(ctx, "lenny/finalize_workspace", json.RawMessage(`{"sessionId":"s1"}`)); !ok || err != nil {
			t.Fatalf("%s: ok=%v err=%v", name, ok, err)
		}
		if tok := f.svc.headers["X-Lenny-Upload-Token"]; tok != "" {
			t.Errorf("%s was presented the kept token", name)
		}
	}
	f.svc.headers = nil
	f.call(t, "lenny/finalize_workspace", `{"sessionId":"s1"}`)
	if f.svc.headers["X-Lenny-Upload-Token"] == "" {
		t.Error("the creating caller was not presented its token")
	}
}
