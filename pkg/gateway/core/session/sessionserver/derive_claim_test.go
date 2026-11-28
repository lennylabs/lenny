// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lennylabs/lenny/pkg/adapter"
	"github.com/lennylabs/lenny/pkg/api/v1/session"
	lennyv1 "github.com/lennylabs/lenny/pkg/apis/lenny/v1alpha1"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/podsession"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/sandbox/isolation"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// errInsertRejected is the insert failure insertRejectingStore injects.
var errInsertRejected = errors.New("test: derived-row insert failure injected")

// insertRejectingStore fails both inserts derive and replay use, so the
// handler reaches its insert-failure branch after a successful claim.
type insertRejectingStore struct {
	*memstore.Store
}

func (s *insertRejectingStore) CreateReserved(context.Context, sessionstore.Session) error {
	return errInsertRejected
}

func (s *insertRejectingStore) CreateWithTranscript(context.Context, sessionstore.Session, string) error {
	return errInsertRejected
}

// newSessionRoute is one handler that creates a top-level session from a
// source session's snapshot: derive or one of the two replay modes.
type newSessionRoute struct {
	name     string
	sourceID string
	newID    string
	seed     func(t *testing.T, store sessionstore.Store)
	call     func(t *testing.T, h http.Handler) *httptest.ResponseRecorder
	// callWithDigest is call with the body's uploadTokenDigest set.
	callWithDigest func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder
}

// newSessionRoutes returns derive and both replay modes, each seeding an
// `echo`-runtime source the exclusive `echo-pool` serves.
func newSessionRoutes() []newSessionRoute {
	echoSource := func(s *sessionstore.Session) {
		s.RuntimeRef = "echo"
		s.PoolRef = "echo-pool"
		s.IsolationProfile = isolation.ProfileSandboxed
	}
	replay := func(mode sessionserver.ReplayMode) func(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
		return func(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
			return replayReq(t, h, sessionserver.ReplayRequest{ReplayMode: mode, TargetRuntime: "echo"})
		}
	}
	replayDigest := func(mode sessionserver.ReplayMode) func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder {
		return func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder {
			return replayReq(t, h, sessionserver.ReplayRequest{ReplayMode: mode, TargetRuntime: "echo", UploadTokenDigest: digest})
		}
	}
	return []newSessionRoute{
		{
			name: "derive", sourceID: "sess_source", newID: "sess_new",
			seed: func(t *testing.T, store sessionstore.Store) { newSourceSession(t, store, echoSource) },
			call: func(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
				return deriveRequest(t, h, sessionserver.DeriveRequest{})
			},
			callWithDigest: func(t *testing.T, h http.Handler, digest string) *httptest.ResponseRecorder {
				return deriveRequest(t, h, sessionserver.DeriveRequest{UploadTokenDigest: digest})
			},
		},
		{
			name: "replay workspace_derive", sourceID: "sess_src", newID: "sess_new",
			seed:           func(t *testing.T, store sessionstore.Store) { seedTerminalSource(t, store, echoSource) },
			call:           replay(sessionserver.ReplayWorkspaceDerive),
			callWithDigest: replayDigest(sessionserver.ReplayWorkspaceDerive),
		},
		{
			name: "replay prompt_history", sourceID: "sess_src", newID: "sess_new",
			seed:           func(t *testing.T, store sessionstore.Store) { seedTerminalSource(t, store, echoSource) },
			call:           replay(sessionserver.ReplayPromptHistory),
			callWithDigest: replayDigest(sessionserver.ReplayPromptHistory),
		},
	}
}

// claimingServer builds a server over store with the route's source
// snapshot seeded and a pod binder over a cluster holding objs.
func claimingServer(t *testing.T, store sessionstore.Store, rt newSessionRoute, objs ...client.Object) (http.Handler, client.Client, chunkedSnapshot) {
	t.Helper()
	return claimingServerWith(t, store, rt, nil, objs...)
}

// claimingServerWith is claimingServer with mod applied to the options
// before the server is built. A nil mod changes nothing.
func claimingServerWith(t *testing.T, store sessionstore.Store, rt newSessionRoute, mod func(*sessionserver.Options), objs ...client.Object) (http.Handler, client.Client, chunkedSnapshot) {
	t.Helper()
	adapterSrv := adapter.New("adapter-test")
	adapterSrv.WorkspaceBase = t.TempDir()
	adapterSrv.Runtime = &podBindRuntime{}
	cluster := podBindClient(t, objs...)
	snap := snapshotFor(t, rt.sourceID)
	opts := sessionserver.Options{
		DevTenantHeader:         true,
		IDFunc:                  func() string { return rt.newID },
		DefaultIsolationProfile: isolation.ProfileSandboxed,
		PodBinder:               podBindBinder(t, cluster, podBindAdapterDialer(t, adapterSrv)),
		PodRegistry:             podsession.NewRegistry(),
		AgentNamespace:          testNS(t),
	}
	if mod != nil {
		mod(&opts)
	}
	srv := sessionserver.New(store, snap.wire(opts))
	return asOwner(srv.Handler()), cluster, snap
}

// TestDeriveAndReplayClaimAWarmPodAtCreate_spec_7_1 pins that derive and
// both replay modes claim a warm pod before inserting the new row, so the
// row holds the binding a later /finalize prepares and /start launches on.
//
// spec: 7.1 (Normal Flow) derive rule 2 and Atomicity of session creation
// (steps 2–8), 15.1 (REST API) the `created` state row and Session Replay
// Semantics.
func TestDeriveAndReplayClaimAWarmPodAtCreate_spec_7_1(t *testing.T) {
	t.Parallel()
	for _, rt := range newSessionRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			t.Parallel()
			store := memstore.New()
			rt.seed(t, store)
			h, cluster, _ := claimingServer(
				t, store, rt,
				podBindPodSet(t, "echo-pool", "echo", string(isolation.ProfileSandboxed)),
				podBindIdleAgentPod(t, "sbx-1", "echo-pool", "10.244.2.5"),
			)
			rr := rt.call(t, h)
			if rr.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201; body=%s", rr.Code, rr.Body.String())
			}
			row, err := store.Get(context.Background(), "acme", rt.newID)
			if err != nil {
				t.Fatalf("get new row: %v", err)
			}
			if row.State != session.StateCreated {
				t.Errorf("state = %q, want created", row.State)
			}
			if row.PodAssignment != "sbx-1" || row.PoolRef != "echo-pool" {
				t.Errorf("binding = (%q, %q), want (sbx-1, echo-pool): the row must carry the create-time claim",
					row.PodAssignment, row.PoolRef)
			}
			var claim lennyv1.PodClaim
			if err := cluster.Get(context.Background(), client.ObjectKey{Namespace: testNS(t), Name: "claim-sbx-1"}, &claim); err != nil {
				t.Fatalf("the create-time claim object is missing: %v", err)
			}
		})
	}
}

// TestDeriveAndReplayClaimFailureLeavesNoRowAndNoCopy_spec_7_1 pins the
// §7.1 atomicity rollback on derive and replay: a pool with no idle pod
// answers the create path's 503 SESSION_CREATION_FAILED with Retry-After,
// persists no row, and deletes the snapshot copy.
//
// spec: 7.1 (Normal Flow) Atomicity of session creation (steps 2–8) and
// derive rule 2, 15.1 (REST API) SESSION_CREATION_FAILED.
func TestDeriveAndReplayClaimFailureLeavesNoRowAndNoCopy_spec_7_1(t *testing.T) {
	t.Parallel()
	for _, rt := range newSessionRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			t.Parallel()
			store := memstore.New()
			rt.seed(t, store)
			h, _, snap := claimingServer(
				t, store, rt,
				podBindPodSet(t, "echo-pool", "echo", string(isolation.ProfileSandboxed)),
			)
			rr := rt.call(t, h)
			if rr.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503; body=%s", rr.Code, rr.Body.String())
			}
			code, _, details := decodeError(t, rr)
			if code != "SESSION_CREATION_FAILED" || details["reason"] != "no_idle_pods" {
				t.Errorf("error = %s %v, want SESSION_CREATION_FAILED reason no_idle_pods", code, details)
			}
			if rr.Header().Get("Retry-After") == "" {
				t.Error("Retry-After missing on the retryable claim failure")
			}
			if _, err := store.Get(context.Background(), "acme", rt.newID); err == nil {
				t.Error("a row was persisted although the claim failed")
			}
			if _, _, err := snap.blobs.Get(derivedChunk(rt.newID, rt.newID)); err == nil {
				t.Error("the snapshot copy survived the failed claim")
			}
		})
	}
}

// TestDeriveAndReplayInsertFailureReleasesTheClaim_spec_7_1 pins that an
// insert failure after a successful claim releases the claimed pod, so no
// pod is held by a response that carries no session_id.
//
// spec: 7.1 (Normal Flow) Atomicity of session creation (steps 2–8).
func TestDeriveAndReplayInsertFailureReleasesTheClaim_spec_7_1(t *testing.T) {
	t.Parallel()
	for _, rt := range newSessionRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			t.Parallel()
			mem := memstore.New()
			rt.seed(t, mem)
			h, cluster, _ := claimingServer(
				t, &insertRejectingStore{Store: mem}, rt,
				podBindPodSet(t, "echo-pool", "echo", string(isolation.ProfileSandboxed)),
				podBindIdleAgentPod(t, "sbx-1", "echo-pool", "10.244.2.5"),
			)
			rr := rt.call(t, h)
			if rr.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500; body=%s", rr.Code, rr.Body.String())
			}
			var claim lennyv1.PodClaim
			err := cluster.Get(context.Background(), client.ObjectKey{Namespace: testNS(t), Name: "claim-sbx-1"}, &claim)
			if !apierrors.IsNotFound(err) {
				t.Errorf("claim-sbx-1 after the failed insert: err=%v phase=%q, want NotFound (released)", err, claim.Status.Phase)
			}
		})
	}
}

// TestDeriveAndReplayMintFailureReleasesTheClaim_spec_7_1 pins that a
// derive or replay whose insert is refused because the digest is in use by
// another live session of the owner answers 400 digest_in_use, persists no
// row, and releases the create-time pod claim.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Digest in use, and Atomicity of session creation (steps 2–8).
func TestDeriveAndReplayMintFailureReleasesTheClaim_spec_7_1(t *testing.T) {
	t.Parallel()
	for _, rt := range newSessionRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			t.Parallel()
			store := memstore.New()
			rt.seed(t, store)
			src, err := store.Get(context.Background(), "acme", rt.sourceID)
			if err != nil {
				t.Fatal(err)
			}
			_, digest := uploadtokentest.NewSecret()
			seedLiveDigest(t, store, "sess_live", src.UserID, digest)
			h, cluster, _ := claimingServerWith(
				t, store, rt, nil,
				podBindPodSet(t, "echo-pool", "echo", string(isolation.ProfileSandboxed)),
				podBindIdleAgentPod(t, "sbx-1", "echo-pool", "10.244.2.5"),
			)
			rr := rt.callWithDigest(t, h, digest)
			assertDigestFieldRefusal(t, rr, "digest_in_use")
			if _, err := store.Get(context.Background(), "acme", rt.newID); err == nil {
				t.Error("a row was persisted although the digest is in use")
			}
			var claim lennyv1.PodClaim
			err = cluster.Get(context.Background(), client.ObjectKey{Namespace: testNS(t), Name: "claim-sbx-1"}, &claim)
			if !apierrors.IsNotFound(err) {
				t.Errorf("claim-sbx-1 after the refused insert: err=%v phase=%q, want NotFound (released)", err, claim.Status.Phase)
			}
		})
	}
}
