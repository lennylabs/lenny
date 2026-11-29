// SPDX-License-Identifier: MIT

//go:build integration

// Integration coverage for the §10.1 / §15.1
// chunked workspace download and the §7.1 derive chunk-copy, driven against
// a live MinIO container.
//
//   - GET /v1/sessions/{id}/workspace resolves the manifest row and streams
//     the checkpoint's chunks in ascending index order as one continuous
//     archive; the gateway reads the bodies itself because the caller is the
//     API client.
//   - POST /v1/sessions/{id}/derive copies every chunk under the parent's
//     chunk_object_key_prefix into the derived session's own prefix and
//     writes a derived manifest row, so no object is shared with the parent
//     and the derived session survives the parent's GC.
//   - A derived or replayed session's first bind on a concurrent-workspace
//     pool restores the copied snapshot through FinalizeWorkspace, so the
//     bound slot's workspace is the source snapshot overlaid with the plan's
//     sources, and a restore that cannot complete fails the start.
//
// spec: §10.1; §15.1; §7.1 derive copy semantics; §7.1 Derive restore
// semantics; §5.1; §5.2.

package integration_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lennylabs/lenny/pkg/adapter"
	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/blobstore/miniostore"
	"github.com/lennylabs/lenny/pkg/checkpoint/partialmanifeststore"
	"github.com/lennylabs/lenny/pkg/gateway/core/checkpoint/resumechunks"
	"github.com/lennylabs/lenny/pkg/sandbox/isolation"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/tests/testinfra/lifecycleharness"
	"github.com/lennylabs/lenny/tests/testinfra/ownerprincipal"
)

// spec: §15.1 / §10.1 — the workspace download returns
// the concatenation of the manifest row's chunks in index order.
// diagnosis: the workspace download did not return the manifest chunks
// concatenated in index order, so a derived workspace is corrupt or
// misordered.
func TestWorkspaceDownloadStreamsConcatenatedChunks(t *testing.T) {
	t.Parallel()
	const (
		tenant = "acme"
		sessID = "sess_ws"
		ck     = "ck_ws"
	)
	store := newLiveChunkStore(t)
	mstore := partialmanifeststore.NewMemoryStore(nil)
	archive := seedCheckpoint(t, store, mstore, tenant, sessID, ck,
		[]int{3000, 3000, 900}, partialmanifeststore.ChunkEncodingTarGz)

	handler, _ := newChunkGateway(t, store, mstore, func() string { return "unused" },
		sessionstore.Session{
			UserID: ownerprincipal.Alice,
			ID:     sessID, TenantID: tenant, State: session.StateCompleted,
			WorkspaceSnapshot: &sessionstore.WorkspaceSnapshot{Ref: ck},
		})

	rr := getWorkspace(t, handler, tenant, sessID)
	if rr.Code != http.StatusOK {
		t.Fatalf("workspace status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != string(archive) {
		t.Fatalf("workspace body (%d bytes) does not match concatenated archive (%d bytes)", rr.Body.Len(), len(archive))
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/gzip" {
		t.Errorf("Content-Type = %q, want application/gzip", ct)
	}
}

// spec: §7.1 derive / §10.1.7 — deriving from a multi-chunk parent
// copies every chunk into the derived session's own prefix and writes a
// derived manifest row, so no object is shared with the parent.
//
// diagnosis: a failure here means the derived session shares the parent's
// chunk objects, so a parent-side GC or retention rotation would strip the
// derived session's workspace out from under it.
func TestDeriveCopiesEveryChunkIntoDerivedPrefix(t *testing.T) {
	t.Parallel()
	const (
		tenant   = "acme"
		parentID = "sess_source"
		parentCk = "ck_parent"
	)
	store := newLiveChunkStore(t)
	mstore := partialmanifeststore.NewMemoryStore(nil)
	archive := seedCheckpoint(t, store, mstore, tenant, parentID, parentCk,
		[]int{2048, 2048, 700}, partialmanifeststore.ChunkEncodingTar)
	ctx := context.Background()

	// idFn returns the derived session id first, then the derived checkpoint id.
	ids := []string{"sess_derived", "ck_derived"}
	handler, sessions := newChunkGateway(t, store, mstore, func() string {
		id := ids[0]
		ids = ids[1:]
		return id
	}, sessionstore.Session{
		UserID: ownerprincipal.Alice,
		ID:     parentID, TenantID: tenant, State: session.StateCompleted,
		RuntimeRef: "claude-code", PoolRef: "default-pool", IsolationProfile: isolation.ProfileSandboxed,
		WorkspaceSnapshot: &sessionstore.WorkspaceSnapshot{Ref: parentCk, Source: sessionstore.WorkspaceSnapshotSealed},
	})

	// POST /derive.
	buf, _ := json.Marshal(map[string]any{})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+parentID+"/derive", bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Lenny-Tenant-ID", tenant)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("derive status = %d, want 201; body=%s", rr.Code, rr.Body.String())
	}

	// The derived session's ref is the four-segment object-path form whose
	// last segment is the fresh derived checkpoint id.
	// spec: §10.1 / §4.5.
	derived, err := sessions.Get(ctx, tenant, "sess_derived")
	if err != nil {
		t.Fatalf("get derived session: %v", err)
	}
	const wantDerivedRef = "/acme/checkpoints/sess_derived/ck_derived"
	if derived.WorkspaceSnapshot == nil || derived.WorkspaceSnapshot.Ref != wantDerivedRef {
		t.Fatalf("derived ref = %+v, want %s", derived.WorkspaceSnapshot, wantDerivedRef)
	}

	// Every parent chunk is copied into the derived session's prefix.
	derivedObjs, err := store.ListByPrefix(ctx, resumechunkPrefixURI(tenant, "sess_derived", "ck_derived"))
	if err != nil {
		t.Fatalf("list derived prefix: %v", err)
	}
	if len(derivedObjs) != 3 {
		t.Fatalf("derived chunk objects = %d, want 3", len(derivedObjs))
	}
	// The parent's chunks are untouched (no object moved out from under it).
	parentObjs, err := store.ListByPrefix(ctx, resumechunkPrefixURI(tenant, parentID, parentCk))
	if err != nil {
		t.Fatalf("list parent prefix: %v", err)
	}
	if len(parentObjs) != 3 {
		t.Fatalf("parent chunk objects = %d, want 3 (untouched)", len(parentObjs))
	}
	// No object is shared: the derived and parent object keys are disjoint.
	parentKeys := map[string]bool{}
	for _, o := range parentObjs {
		parentKeys[o.URI.SessionID+"/"+o.URI.PartID] = true
	}
	for _, o := range derivedObjs {
		if parentKeys[o.URI.SessionID+"/"+o.URI.PartID] {
			t.Fatalf("derived object %q is shared with the parent", o.URI.PartID)
		}
	}

	// The derived manifest row is complete and reassembles to the same bytes
	// the parent held (the copy preserved every chunk).
	rec, err := mstore.Get(ctx, tenant, "ck_derived")
	if err != nil {
		t.Fatalf("get derived manifest: %v", err)
	}
	if rec.Partial || rec.ChunkCount != 3 {
		t.Fatalf("derived manifest: partial=%v chunk_count=%d, want partial=false chunk_count=3", rec.Partial, rec.ChunkCount)
	}
	rrWs := getWorkspace(t, handler, tenant, "sess_derived")
	if rrWs.Code != http.StatusOK {
		t.Fatalf("derived workspace status = %d, want 200; body=%s", rrWs.Code, rrWs.Body.String())
	}
	if rrWs.Body.String() != string(archive) {
		t.Fatalf("derived workspace bytes do not match the parent archive")
	}
}

// spec: §15.1 (Session Replay Semantics), §7.1 (Derive copy semantics),
// §10.1 — a replay in either mode copies every chunk of the source's
// checkpoint into the replayed session's own prefix with a complete
// derived manifest row, so the replayed session's stored ref names objects
// that exist, and its workspace download reassembles the source's archive.
//
// diagnosis: a failure here means a replayed session's WorkspaceSnapshot
// names no copied object (the synthetic derived-from ref F-7.1.34
// reported), so the replay starts from nothing even though §15.1 states it
// starts from the source's snapshot.
func TestReplayCopiesEveryChunkIntoReplayedPrefix(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"prompt_history", "workspace_derive"} {
		t.Run(mode, func(t *testing.T) {
			const (
				tenant   = "acme"
				parentID = "sess_source"
				parentCk = "ck_parent"
			)
			store := newLiveChunkStore(t)
			mstore := partialmanifeststore.NewMemoryStore(nil)
			archive := seedCheckpoint(t, store, mstore, tenant, parentID, parentCk,
				[]int{2048, 900}, partialmanifeststore.ChunkEncodingTar)
			ctx := context.Background()
			ids := []string{"sess_replay", "ck_replay"}
			handler, sessions := newChunkGateway(t, store, mstore, func() string {
				id := ids[0]
				ids = append(ids[1:], "unused")
				return id
			}, sessionstore.Session{
				UserID: ownerprincipal.Alice,
				ID:     parentID, TenantID: tenant, State: session.StateCompleted,
				RuntimeRef: "claude-code", PoolRef: "default-pool", IsolationProfile: isolation.ProfileSandboxed,
				WorkspaceSnapshot: &sessionstore.WorkspaceSnapshot{Ref: parentCk, Source: sessionstore.WorkspaceSnapshotSealed},
			})

			buf, _ := json.Marshal(map[string]any{"replayMode": mode, "targetRuntime": "claude-code"})
			req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+parentID+"/replay", bytes.NewReader(buf))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Lenny-Tenant-ID", tenant)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusCreated {
				t.Fatalf("replay status = %d, want 201; body=%s", rr.Code, rr.Body.String())
			}
			replayed, err := sessions.Get(ctx, tenant, "sess_replay")
			if err != nil {
				t.Fatalf("get replayed session: %v", err)
			}
			const wantRef = "/acme/checkpoints/sess_replay/ck_replay"
			if replayed.WorkspaceSnapshot == nil || replayed.WorkspaceSnapshot.Ref != wantRef {
				t.Fatalf("replayed ref = %+v, want %s", replayed.WorkspaceSnapshot, wantRef)
			}
			objs, err := store.ListByPrefix(ctx, resumechunkPrefixURI(tenant, "sess_replay", "ck_replay"))
			if err != nil {
				t.Fatalf("list replayed prefix: %v", err)
			}
			if len(objs) != 2 {
				t.Fatalf("replayed chunk objects = %d, want 2", len(objs))
			}
			rrWs := getWorkspace(t, handler, tenant, "sess_replay")
			if rrWs.Code != http.StatusOK || rrWs.Body.String() != string(archive) {
				t.Fatalf("replayed workspace = %d (%d bytes), want 200 with the source archive (%d bytes)",
					rrWs.Code, rrWs.Body.Len(), len(archive))
			}
		})
	}
}

// spec: §10.1 / §4.5 — the stored WorkspaceSnapshot.Ref
// is the four-segment object-path form /{tenant}/checkpoints/{session}/
// {checkpoint_id} the snapshot parsers accept; the workspace download
// resolves the manifest row from its trailing checkpoint_id segment and
// streams the chunk set.
//
// diagnosis: a failure here means the download handler treats the whole
// four-segment ref as a bare checkpoint_id, so the manifest lookup misses,
// the handler falls through to the legacy single-object path, and an
// N-chunk checkpoint cannot be served.
func TestWorkspaceDownloadResolvesFourSegmentRef(t *testing.T) {
	t.Parallel()
	const (
		tenant = "acme"
		sessID = "sess_fs"
		ck     = "ck_fs"
	)
	store := newLiveChunkStore(t)
	mstore := partialmanifeststore.NewMemoryStore(nil)
	archive := seedCheckpoint(t, store, mstore, tenant, sessID, ck,
		[]int{2500, 2500, 640}, partialmanifeststore.ChunkEncodingTarGz)

	fourSegmentRef := "/" + tenant + "/checkpoints/" + sessID + "/" + ck
	handler, _ := newChunkGateway(t, store, mstore, func() string { return "unused" },
		sessionstore.Session{
			UserID: ownerprincipal.Alice,
			ID:     sessID, TenantID: tenant, State: session.StateCompleted,
			WorkspaceSnapshot: &sessionstore.WorkspaceSnapshot{Ref: fourSegmentRef},
		})

	rr := getWorkspace(t, handler, tenant, sessID)
	if rr.Code != http.StatusOK {
		t.Fatalf("workspace status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != string(archive) {
		t.Fatalf("workspace body (%d bytes) does not match concatenated archive (%d bytes)", rr.Body.Len(), len(archive))
	}
}

// spec: §7.1 derive / §10.1.7 — deriving from a parent whose
// WorkspaceSnapshot.Ref is the four-segment object-path form resolves the
// parent manifest from the trailing checkpoint_id segment and copies every
// chunk into the derived session's own prefix.
//
// diagnosis: a failure here means derive treats the whole four-segment
// parent ref as a bare checkpoint_id, misses the parent manifest, and
// answers 503 DERIVE_SNAPSHOT_UNAVAILABLE for a checkpoint that exists.
func TestDeriveFromFourSegmentParentRefCopiesChunks(t *testing.T) {
	t.Parallel()
	const (
		tenant   = "acme"
		parentID = "sess_fs_parent"
		parentCk = "ck_fs_parent"
	)
	store := newLiveChunkStore(t)
	mstore := partialmanifeststore.NewMemoryStore(nil)
	archive := seedCheckpoint(t, store, mstore, tenant, parentID, parentCk,
		[]int{2048, 2048, 512}, partialmanifeststore.ChunkEncodingTar)
	ctx := context.Background()

	fourSegmentRef := "/" + tenant + "/checkpoints/" + parentID + "/" + parentCk
	ids := []string{"sess_fs_derived", "ck_fs_derived"}
	handler, sessions := newChunkGateway(t, store, mstore, func() string {
		id := ids[0]
		ids = ids[1:]
		return id
	}, sessionstore.Session{
		UserID: ownerprincipal.Alice,
		ID:     parentID, TenantID: tenant, State: session.StateCompleted,
		RuntimeRef: "claude-code", PoolRef: "default-pool", IsolationProfile: isolation.ProfileSandboxed,
		WorkspaceSnapshot: &sessionstore.WorkspaceSnapshot{Ref: fourSegmentRef, Source: sessionstore.WorkspaceSnapshotSealed},
	})

	buf, _ := json.Marshal(map[string]any{})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+parentID+"/derive", bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Lenny-Tenant-ID", tenant)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("derive status = %d, want 201; body=%s", rr.Code, rr.Body.String())
	}

	derived, err := sessions.Get(ctx, tenant, "sess_fs_derived")
	if err != nil {
		t.Fatalf("get derived session: %v", err)
	}
	const wantDerivedRef = "/acme/checkpoints/sess_fs_derived/ck_fs_derived"
	if derived.WorkspaceSnapshot == nil || derived.WorkspaceSnapshot.Ref != wantDerivedRef {
		t.Fatalf("derived ref = %+v, want %s", derived.WorkspaceSnapshot, wantDerivedRef)
	}

	derivedObjs, err := store.ListByPrefix(ctx, resumechunkPrefixURI(tenant, "sess_fs_derived", "ck_fs_derived"))
	if err != nil {
		t.Fatalf("list derived prefix: %v", err)
	}
	if len(derivedObjs) != 3 {
		t.Fatalf("derived chunk objects = %d, want 3", len(derivedObjs))
	}

	// The derived session's four-segment ref round-trips through the
	// workspace download and reassembles to the parent's archive.
	rrWs := getWorkspace(t, handler, tenant, "sess_fs_derived")
	if rrWs.Code != http.StatusOK {
		t.Fatalf("derived workspace status = %d, want 200; body=%s", rrWs.Code, rrWs.Body.String())
	}
	if rrWs.Body.String() != string(archive) {
		t.Fatalf("derived workspace bytes do not match the parent archive")
	}
}

// restoreSnapshotFiles is the source session's workspace at its sealed
// checkpoint, and restoreSessionFile is the session-file entry the bundle
// also carries, which a restore must not place in the new workspace.
var (
	restoreSnapshotFiles = map[string]string{
		"a.txt":          "restored a",
		"keep.txt":       "restored keep",
		"sub/nested.txt": "restored nested",
	}
	restoreSessionFile = "sessions/transcript.jsonl"
)

// restorePlanSources is the plan bound at finalize: it overwrites one restored
// path and adds one new path.
var restorePlanSources = map[string]string{
	"a.txt":     "from plan",
	"added.txt": "from plan",
}

// restoreBundle builds the gzip-compressed tar checkpoint bundle the source's
// sealed checkpoint holds: workspace entries under the workspace prefix and
// one session-file entry.
func restoreBundle(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	write := func(name, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	names := make([]string, 0, len(restoreSnapshotFiles))
	for name := range restoreSnapshotFiles {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		write("workspace/"+name, restoreSnapshotFiles[name])
	}
	write(restoreSessionFile, "source session file")
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// seedRestoreSource writes the restore bundle as three chunk objects of a
// sealed checkpoint of source and records its complete manifest row.
func seedRestoreSource(t *testing.T, store *miniostore.Store, mstore *partialmanifeststore.MemoryStore, source, checkpointID string) {
	t.Helper()
	raw := restoreBundle(t)
	third := (len(raw) + 2) / 3
	for i := range 3 {
		lo, hi := min(i*third, len(raw)), min((i+1)*third, len(raw))
		putChunk(t, store, lifecycleharness.Tenant, source, checkpointID, uint32(i), partialmanifeststore.ChunkEncodingTarGz, raw[lo:hi])
	}
	seedCompleteManifest(t, mstore, lifecycleharness.Tenant, source, checkpointID, 3, int64(len(raw)), partialmanifeststore.ChunkEncodingTarGz)
}

// restoreFixture is a gateway replica on a warm pool whose pods run the
// in-process adapter, wired to a live MinIO checkpoint store. The pool is a
// concurrent-workspace pool when maxConcurrent is above 1 and an exclusive
// pool otherwise.
type restoreFixture struct {
	h      *lifecycleharness.Harness
	r      *lifecycleharness.Replica
	store  *miniostore.Store
	mstore *partialmanifeststore.MemoryStore
}

// newRestoreFixture seeds pods idle pods on a pool of maxConcurrent
// sessions per pod. An exclusive pool needs one pod per session that runs. A scenario whose bind fails needs
// more than one: the failed attempt's release deletes the per-pod claim of
// a pod it was the only slot on, and the §4.6.1 occupancy projection moves
// that pod to draining, so the §5.2 slot retry lands on another pod.
func newRestoreFixture(t *testing.T, pods int, maxConcurrent int32) *restoreFixture {
	t.Helper()
	store := newLiveChunkStore(t)
	mstore := partialmanifeststore.NewMemoryStore(nil)
	transport, err := adapter.NewHTTPCheckpointTransport("")
	if err != nil {
		t.Fatalf("object-store transport: %v", err)
	}
	h := lifecycleharness.New(t, lifecycleharness.Options{
		Replicas: 1, Pods: pods, MaxConcurrentSessions: maxConcurrent,
		ObjectStore: &lifecycleharness.ObjectStore{
			Blobs: store, Manifests: mstore, Resolver: chunkResolver(store, mstore), Transport: transport,
		},
	})
	return &restoreFixture{h: h, r: h.Replicas[0], store: store, mstore: mstore}
}

// seedSource records a completed source session whose sealed snapshot is a
// seeded chunked checkpoint.
func (f *restoreFixture) seedSource(t *testing.T, source, checkpointID string) {
	t.Helper()
	seedRestoreSource(t, f.store, f.mstore, source, checkpointID)
	if err := f.h.Inner.Create(context.Background(), sessionstore.Session{
		ID: source, TenantID: lifecycleharness.Tenant, UserID: "alice@acme.com", State: session.StateCompleted,
		RuntimeRef: lifecycleharness.RuntimeRef, IsolationProfile: isolation.ProfileSandboxed,
		WorkspaceSnapshot: &sessionstore.WorkspaceSnapshot{Ref: checkpointID, Source: sessionstore.WorkspaceSnapshotSealed},
	}); err != nil {
		t.Fatalf("seed source session %s: %v", source, err)
	}
}

// copyFrom derives or replays source by the given route and body and returns
// the new session's id.
func (f *restoreFixture) copyFrom(t *testing.T, source, route string, body map[string]any) string {
	t.Helper()
	id, _ := f.copyWithToken(t, source, route, body)
	return id
}

// copyWithToken derives or replays source by the given route and body and
// returns the new session's id and the upload token the harness, as the
// client, generated for it and sent the digest of.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties.
func (f *restoreFixture) copyWithToken(t *testing.T, source, route string, body map[string]any) (string, string) {
	t.Helper()
	code, resp := f.h.Do(f.r, http.MethodPost, "/v1/sessions/"+source+"/"+route, body)
	if code != http.StatusCreated {
		t.Fatalf("%s from %s: status %d body %v", route, source, code, resp)
	}
	id, _ := resp["id"].(string)
	if id == "" {
		t.Fatalf("%s from %s answered no session id: %v", route, source, resp)
	}
	f.h.Track(id)
	if _, ok := resp["uploadToken"]; ok {
		t.Fatalf("%s from %s answered an uploadToken: %v", route, source, resp)
	}
	token := f.h.UploadToken(id)
	if token == "" {
		t.Fatalf("%s from %s: the harness kept no upload token", route, source)
	}
	return id, token
}

// finalizeAndStart binds the plan and starts the session, returning the
// /start status and body. extra sources follow the plan's inline sources.
func (f *restoreFixture) finalizeAndStart(t *testing.T, id string, extra ...map[string]any) (int, map[string]any) {
	t.Helper()
	sources := make([]map[string]any, 0, len(restorePlanSources)+len(extra))
	for path, content := range restorePlanSources {
		sources = append(sources, map[string]any{"type": "inlineFile", "path": path, "content": content})
	}
	sources = append(sources, extra...)
	code, resp := f.h.Do(f.r, http.MethodPost, "/v1/sessions/"+id+"/finalize", map[string]any{
		"workspacePlan": map[string]any{"schemaVersion": 1, "sources": sources},
	})
	if code != http.StatusOK {
		t.Fatalf("finalize %s: status %d body %v", id, code, resp)
	}
	return f.h.Do(f.r, http.MethodPost, "/v1/sessions/"+id+"/start", nil)
}

// slotTree reads the session's promoted slot workspace, on the pod its row
// is bound to, as relative path to content.
func (f *restoreFixture) slotTree(t *testing.T, id string) map[string]string {
	t.Helper()
	pod := f.h.Cluster.PodOf(f.h.Row(id).PodAssignment)
	if pod == nil {
		t.Fatalf("session %s is bound to no harness pod (pod assignment %q)", id, f.h.Row(id).PodAssignment)
	}
	current := filepath.Join(pod.Adapter.WorkspaceBase, "slots", id, "current")
	tree := map[string]string{}
	err := filepath.WalkDir(current, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		rel, _ := filepath.Rel(current, path)
		tree[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatalf("read slot workspace of %s: %v", id, err)
	}
	return tree
}

// wantRestoredTree is the source snapshot overlaid with the plan's sources.
func wantRestoredTree() map[string]string {
	want := map[string]string{}
	for k, v := range restoreSnapshotFiles {
		want[k] = v
	}
	for k, v := range restorePlanSources {
		want[k] = v
	}
	return want
}

// restoreCase is one way of creating a session from a seeded source.
type restoreCase struct {
	name          string
	route         string
	body          map[string]any
	deleteSources bool
}

// restoreCases are derive and both replay modes, most of them after the
// source session's chunk objects are deleted.
func restoreCases() []restoreCase {
	return []restoreCase{
		{name: "derive", route: "derive", body: map[string]any{}},
		{name: "derive after the source chunks are deleted", route: "derive", body: map[string]any{}, deleteSources: true},
		{
			name: "replay prompt_history after the source chunks are deleted", route: "replay",
			body: map[string]any{"replayMode": "prompt_history", "targetRuntime": lifecycleharness.RuntimeRef}, deleteSources: true,
		},
		{
			name: "replay workspace_derive after the source chunks are deleted", route: "replay",
			body: map[string]any{"replayMode": "workspace_derive", "targetRuntime": lifecycleharness.RuntimeRef}, deleteSources: true,
		},
	}
}

// A derived session and a session replayed in either mode start, on a
// concurrent-workspace pool and on an exclusive pool, with the source
// snapshot overlaid by the plan's sources, read from the derived session's
// own copy: deleting every chunk object of the source session before /start
// changes nothing, and the bundle's session-file tree never reaches the
// workspace. Against the code that carried no restore on FinalizeWorkspace,
// the slot holds only the plan's sources. On the exclusive pool the session
// reaches running only because derive and replay claim a warm pod at create
// (F-7.1.36): without that claim, /finalize prepares nothing and /start
// answers 503 STARTING_FAILED on the empty binding.
//
// spec: §7.1 (Derive restore semantics); §7.1 (Derive copy semantics); §7.1
// (Derive session semantics) derive rule 2; §7.1 (Atomicity of session
// creation (steps 2–8)); §15.1 (Session Replay Semantics); §5.1; §5.2; §14.1
// diagnosis: a derived or replayed session did not start, started without its source snapshot, restored it from the source session's objects instead of its own copy, restored the session-file tree, or let the snapshot overwrite a plan source. On the exclusive pool, a row with no pod assignment or a 503 STARTING_FAILED naming no claimed sandbox binding means derive or replay inserted the row without the create-time claim (claimForNewRow in pkg/gateway/core/session/sessionserver). Otherwise check workspaceRestore in pkg/gateway/core/session/sessionserver, mintRestoreChunks in pkg/gateway/core/session/podsession, and restoreSeed in pkg/adapter.
func TestDerivedAndReplayedSessionsStartFromTheirRestoredSnapshot_spec_7_1(t *testing.T) {
	pools := []struct {
		name          string
		maxConcurrent int32
	}{
		{name: "concurrent-workspace pool", maxConcurrent: 8},
		{name: "exclusive pool", maxConcurrent: 0},
	}
	for p, pool := range pools {
		t.Run(pool.name, func(t *testing.T) {
			cases := restoreCases()
			f := newRestoreFixture(t, len(cases), pool.maxConcurrent)
			for i, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					source := fmt.Sprintf("sess_restore_source_%d_%d", p, i)
					f.seedSource(t, source, fmt.Sprintf("ck_restore_%d_%d", p, i))
					id := f.copyFrom(t, source, tc.route, tc.body)
					if f.h.Row(id).PodAssignment == "" {
						t.Fatalf("%s persisted %s with no claimed pod", tc.route, id)
					}
					if tc.deleteSources {
						if _, err := f.store.DeleteBySession(context.Background(), lifecycleharness.Tenant, source); err != nil {
							t.Fatalf("delete the source chunk objects: %v", err)
						}
					}

					code, resp := f.finalizeAndStart(t, id)
					if code != http.StatusOK {
						t.Fatalf("start %s: status %d body %v", id, code, resp)
					}
					if st := f.h.Row(id).State; st != session.StateRunning {
						t.Errorf("session state after start = %q, want running", st)
					}
					got, want := f.slotTree(t, id), wantRestoredTree()
					if len(got) != len(want) {
						t.Errorf("slot workspace = %v, want %v", got, want)
					}
					for path, body := range want {
						if got[path] != body {
							t.Errorf("%s = %q, want %q", path, got[path], body)
						}
					}
					if _, ok := got["transcript.jsonl"]; ok {
						t.Error("the source session-file tree reached the workspace")
					}
				})
			}
		})
	}
}

// A derived chunk overwritten in place with the same number of bytes that are
// not a gzip stream passes the gateway's chunk resolver, so the restore fails
// inside the adapter. Derive reserved the session's slot at create, as
// POST /v1/sessions does, so /start binds that reserved slot once and does
// not re-reserve it: the failed bind releases the reservation, /start answers
// the retryable 503 STARTING_FAILED that a transient slot failure on a
// reserved slot carries, and no session is started on either pod.
//
// spec: §7.1 (Derive restore semantics); §7.1 (Derive session semantics)
// derive rule 2; §5.2; §4.7.1; §15.1
// diagnosis: a restore that cannot complete started the session with a different workspace, was classified as a permanent slot failure, or bound more than once on a slot reserved at create. Check the errRestore arm of FinalizeWorkspace in pkg/adapter and bindConcurrentSlot and failReservedSlot in pkg/gateway/core/session/sessionserver.
func TestCorruptDerivedChunkFailsTheStartOnTheReservedSlot_spec_7_1(t *testing.T) {
	f := newRestoreFixture(t, 2, 8)
	const source, checkpointID = "sess_restore_corrupt_source", "ck_restore_corrupt"
	f.seedSource(t, source, checkpointID)
	id := f.copyFrom(t, source, "derive", map[string]any{})

	ref := f.h.Row(id).WorkspaceSnapshot
	if ref == nil || ref.Ref == "" {
		t.Fatalf("derived session %s has no snapshot ref", id)
	}
	derivedCk := filepath.Base(ref.Ref)
	objs, err := f.store.ListByPrefix(context.Background(), resumechunkPrefixURI(lifecycleharness.Tenant, id, derivedCk))
	if err != nil || len(objs) != 3 {
		t.Fatalf("derived chunk objects = %d, %v; want 3", len(objs), err)
	}
	first := objs[0]
	for _, o := range objs[1:] {
		if o.URI.PartID < first.URI.PartID {
			first = o
		}
	}
	// The blob store is write-once (§4.5), so the in-place overwrite removes
	// the derived chunk-0 object before writing same-length non-gzip bytes
	// at the same key.
	if err := f.store.HardDeleteObject(resumechunks.ChunkObjectURI(lifecycleharness.Tenant, id, derivedCk, 0, partialmanifeststore.ChunkEncodingTarGz)); err != nil {
		t.Fatalf("remove derived chunk 0 before overwrite: %v", err)
	}
	junk := bytes.Repeat([]byte{'x'}, int(first.Size))
	putChunk(t, f.store, lifecycleharness.Tenant, id, derivedCk, 0, partialmanifeststore.ChunkEncodingTarGz, junk)

	finalizesBefore := f.finalizeCalls()
	code, resp := f.finalizeAndStart(t, id)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("start status = %d, want 503; body %v", code, resp)
	}
	errBody, _ := resp["error"].(map[string]any)
	if errBody["code"] != "STARTING_FAILED" || errBody["retryable"] != true {
		t.Errorf("error = %v %v, want the retryable STARTING_FAILED", errBody["code"], errBody["retryable"])
	}
	if n := f.finalizeCalls() - finalizesBefore; n != 1 {
		t.Errorf("FinalizeWorkspace attempts = %d, want 1 (a slot reserved at create is not re-reserved)", n)
	}
	if st := f.h.Row(id).State; st == session.StateRunning || st == session.StateStarting {
		t.Errorf("session state after the failed start = %q, want not started", st)
	}
	for _, pod := range f.h.Cluster.Pods() {
		if slices.Contains(pod.Runtime.Started(), id) {
			t.Errorf("the runtime on pod %s started the session after its restore failed", pod.Name)
		}
		if _, serr := os.Stat(filepath.Join(pod.Adapter.WorkspaceBase, "slots", id, "current")); !os.IsNotExist(serr) {
			t.Errorf("a workspace was promoted for the failed session on pod %s: %v", pod.Name, serr)
		}
	}
}

// finalizeCalls sums the FinalizeWorkspace calls every pod's adapter served.
func (f *restoreFixture) finalizeCalls() int {
	n := 0
	for _, pod := range f.h.Cluster.Pods() {
		n += pod.UnaryCalls("FinalizeWorkspace")
	}
	return n
}

// A derived session and a session replayed in either mode, on an exclusive
// pool, accept an upload before finalize with the upload token whose digest
// the derive or replay request carried, and the uploaded file reaches the
// started workspace beside the restored snapshot and the plan's inline
// sources.
//
// spec: §15.1 (Session Replay Semantics) ("identical to `POST /v1/sessions`",
// "upload → finalize → start → run"); §7.1 (Normal Flow) — uploadToken format
// and security properties; §7.4 (Upload Safety) Upload authorization; §7.1
// (Derive restore semantics)
// diagnosis: derive or replay did not record the client's digest and the upload phase marker, so the upload path refused the token, or the uploaded file did not reach the workspace. Check openUploadPhase in pkg/gateway/core/session/sessionserver/upload_digest.go and its calls in derive.go and replay.go.
func TestDerivedAndReplayedSessionsAcceptUploadsBeforeFinalize_spec_15_1(t *testing.T) {
	cases := restoreCases()
	f := newRestoreFixture(t, len(cases), 0)
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := fmt.Sprintf("sess_upload_source_%d", i)
			f.seedSource(t, source, fmt.Sprintf("ck_upload_%d", i))
			id, token := f.copyWithToken(t, source, tc.route, tc.body)
			code, resp := f.h.Upload(f.r, id, token, "text/plain", []byte("uploaded bytes"))
			if code != http.StatusCreated {
				t.Fatalf("upload into %s: status %d body %v", id, code, resp)
			}
			ref, _ := resp["uploadRef"].(string)
			if ref == "" {
				t.Fatalf("upload answered no uploadRef: %v", resp)
			}

			code, resp = f.finalizeAndStart(t, id, map[string]any{"type": "uploadFile", "path": "uploaded.txt", "uploadRef": ref})
			if code != http.StatusOK {
				t.Fatalf("start %s: status %d body %v", id, code, resp)
			}
			want := wantRestoredTree()
			want["uploaded.txt"] = "uploaded bytes"
			got := f.slotTree(t, id)
			if len(got) != len(want) {
				t.Errorf("slot workspace = %v, want %v", got, want)
			}
			for path, body := range want {
				if got[path] != body {
					t.Errorf("%s = %q, want %q", path, got[path], body)
				}
			}
		})
	}
}
