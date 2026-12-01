// SPDX-License-Identifier: MIT

package cataloging

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/blobstore"
	"github.com/lennylabs/lenny/pkg/blobstore/artifactcatalog"
)

// sweepOnlyStore is an inner store with the surface of the S3, GCS, and
// Azure Blob stores: Store, PrefixLister, and Tombstoner, and no
// DeleteBySession. It keeps its objects in a MemoryStore, which it does not
// embed, so the MemoryStore's own DeleteBySession is not promoted. The
// error fields make the corresponding method fail.
type sweepOnlyStore struct {
	blobstore.Store
	mem *blobstore.MemoryStore

	listErr   error
	deleteErr error
	statErr   error
	// deleteFailAfter, when positive, makes HardDeleteObject fail once
	// that many objects have been deleted.
	deleteFailAfter int
	deleted         int
}

func newSweepOnlyStore() *sweepOnlyStore {
	mem := blobstore.NewMemoryStore(nil)
	return &sweepOnlyStore{Store: mem, mem: mem}
}

func (s *sweepOnlyStore) ListByPrefix(ctx context.Context, u blobstore.URI) ([]blobstore.BlobInfo, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.mem.ListByPrefix(ctx, u)
}

func (s *sweepOnlyStore) SoftDelete(u blobstore.URI) error { return s.mem.SoftDelete(u) }

func (s *sweepOnlyStore) HardPrune(now time.Time, retention time.Duration) int {
	return s.mem.HardPrune(now, retention)
}

func (s *sweepOnlyStore) HardDeleteObject(u blobstore.URI) error {
	if s.deleteErr != nil && s.deleted >= s.deleteFailAfter {
		return s.deleteErr
	}
	if err := s.mem.HardDeleteObject(u); err != nil {
		return err
	}
	s.deleted++
	return nil
}

func (s *sweepOnlyStore) StatIncludingTombstones(u blobstore.URI) (blobstore.BlobInfo, blobstore.BlobState, error) {
	if s.statErr != nil {
		return blobstore.BlobInfo{}, blobstore.BlobStateNotFound, s.statErr
	}
	return s.mem.StatIncludingTombstones(u)
}

var (
	_ blobstore.Tombstoner   = (*sweepOnlyStore)(nil)
	_ blobstore.PrefixLister = (*sweepOnlyStore)(nil)
	_ sessionSweeper         = (*sweepOnlyStore)(nil)
)

// storeOnly has the blobstore.Store methods and nothing else, so it can
// neither delete a session itself nor be swept.
type storeOnly struct{ blobstore.Store }

// listErrCatalog fails ListBySession and otherwise behaves as fakeCatalog.
type listErrCatalog struct {
	*fakeCatalog
	err error
}

func (c listErrCatalog) ListBySession(context.Context, string, string) ([]artifactcatalog.Record, error) {
	return nil, c.err
}

func sweepURI(tenant string, ot blobstore.ObjectType, session, part string) blobstore.URI {
	return blobstore.URI{TenantID: tenant, ObjectType: ot, SessionID: session, PartID: part, TTL: time.Hour}
}

// putAll writes each URI through the decorator, so each gets a catalog row.
func putAll(t *testing.T, s *Store, uris ...blobstore.URI) {
	t.Helper()
	for _, u := range uris {
		if _, err := s.Put(u, "application/octet-stream", strings.NewReader("body-"+u.PartID)); err != nil {
			t.Fatalf("Put %s: %v", u.String(), err)
		}
	}
}

// requireState checks the bucket state of u in the inner store.
func requireState(t *testing.T, inner *sweepOnlyStore, u blobstore.URI, want blobstore.BlobState) {
	t.Helper()
	_, got, _ := inner.mem.StatIncludingTombstones(u)
	if got != want {
		t.Errorf("object %s state = %q, want %q", u.String(), got, want)
	}
}

// TestDeleteBySessionSweepsStoreWithoutItsOwnDeleter erases a session on an
// inner store that has no DeleteBySession, as on S3, GCS, and Azure Blob.
// The sweep deletes every object of the session under each object type,
// including a nested checkpoint chunk and a soft-deleted object that the
// listing leaves out, keeps the objects of another session and of another
// tenant, and moves the session's catalog rows to tombstoned.
//
// spec: §12.8 (Compliance Interfaces), §12.5 (Artifact Store)
func TestDeleteBySessionSweepsStoreWithoutItsOwnDeleter(t *testing.T) {
	inner := newSweepOnlyStore()
	cat := newFakeCatalog()
	store := New(inner, cat, Options{})
	ctx := context.Background()

	mine := []blobstore.URI{
		sweepURI("acme", blobstore.ObjectTypeWorkspace, "s_1", "snapshot.tar"),
		sweepURI("acme", blobstore.ObjectTypeCheckpoint, "s_1", "ck-1/chunk-00000.tar.gz"),
		sweepURI("acme", blobstore.ObjectTypeTranscript, "s_1", "transcript.jsonl"),
		sweepURI("acme", blobstore.ObjectTypeUpload, "s_1", "notes.txt"),
		sweepURI("acme", blobstore.ObjectTypeEviction, "s_1", "context"),
		sweepURI("acme", blobstore.ObjectTypeExport, "s_1", "export.tar"),
		sweepURI("acme", blobstore.ObjectTypeSessionLog, "s_1", "stderr.log"),
	}
	softDeleted := sweepURI("acme", blobstore.ObjectTypeUpload, "s_1", "removed.txt")
	otherSession := sweepURI("acme", blobstore.ObjectTypeUpload, "s_2", "notes.txt")
	otherTenant := sweepURI("globex", blobstore.ObjectTypeUpload, "s_1", "notes.txt")
	putAll(t, store, append(mine, softDeleted, otherSession, otherTenant)...)
	if err := store.SoftDelete(softDeleted, time.Hour); err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	requireState(t, inner, softDeleted, blobstore.BlobStateSoftDeleted)

	deleted, err := store.DeleteBySession(ctx, "acme", "s_1")
	if err != nil {
		t.Fatalf("DeleteBySession: %v", err)
	}
	if want := len(mine) + 1; deleted != want {
		t.Errorf("DeleteBySession count = %d, want %d", deleted, want)
	}
	for _, u := range append(mine, softDeleted) {
		requireState(t, inner, u, blobstore.BlobStateNotFound)
	}
	requireState(t, inner, otherSession, blobstore.BlobStateActive)
	requireState(t, inner, otherTenant, blobstore.BlobStateActive)

	rows, err := cat.ListBySession(ctx, "acme", "s_1")
	if err != nil {
		t.Fatalf("ListBySession: %v", err)
	}
	for _, r := range rows {
		if r.State != artifactcatalog.StateTombstoned {
			t.Errorf("catalog row %s state = %q, want %q", r.URI, r.State, artifactcatalog.StateTombstoned)
		}
	}

	// A second erasure of the same session finds nothing to delete.
	again, err := store.DeleteBySession(ctx, "acme", "s_1")
	if err != nil || again != 0 {
		t.Errorf("repeated DeleteBySession = (%d, %v), want (0, nil)", again, err)
	}
}

// TestDeleteBySessionSweepOfEmptySessionDeletesNothing erases a session with
// no objects and no catalog rows on a store without its own deleter.
//
// spec: §12.8 (Compliance Interfaces)
func TestDeleteBySessionSweepOfEmptySessionDeletesNothing(t *testing.T) {
	store := New(newSweepOnlyStore(), newFakeCatalog(), Options{})
	deleted, err := store.DeleteBySession(context.Background(), "acme", "s_empty")
	if err != nil || deleted != 0 {
		t.Fatalf("DeleteBySession of an empty session = (%d, %v), want (0, nil)", deleted, err)
	}
}

// TestDeleteBySessionSweepRefusesLegalHold erases a session one of whose
// catalog rows carries a legal hold. The sweep refuses with
// ErrSessionLegalHold and deletes no object of the session, held or not.
//
// spec: §12.8 (Compliance Interfaces)
func TestDeleteBySessionSweepRefusesLegalHold(t *testing.T) {
	inner := newSweepOnlyStore()
	cat := newFakeCatalog()
	store := New(inner, cat, Options{})
	ctx := context.Background()

	held := sweepURI("acme", blobstore.ObjectTypeWorkspace, "s_1", "held.tar")
	free := sweepURI("acme", blobstore.ObjectTypeUpload, "s_1", "free.txt")
	putAll(t, store, held, free)
	if err := cat.SetLegalHold(ctx, held.String(), true, "alice", time.Now(), "litigation"); err != nil {
		t.Fatalf("SetLegalHold: %v", err)
	}

	deleted, err := store.DeleteBySession(ctx, "acme", "s_1")
	if !errors.Is(err, ErrSessionLegalHold) {
		t.Fatalf("DeleteBySession error = %v, want ErrSessionLegalHold", err)
	}
	if deleted != 0 {
		t.Errorf("DeleteBySession count = %d, want 0", deleted)
	}
	requireState(t, inner, held, blobstore.BlobStateActive)
	requireState(t, inner, free, blobstore.BlobStateActive)
	row, err := cat.Get(ctx, free.String())
	if err != nil {
		t.Fatalf("catalog Get: %v", err)
	}
	if row.State != artifactcatalog.StateLive {
		t.Errorf("catalog row of the unheld object state = %q, want %q", row.State, artifactcatalog.StateLive)
	}
}

// TestDeleteBySessionFailsOnStoreThatCannotSweep erases a session on an
// inner store with neither its own DeleteBySession nor the listing and
// deletion methods of the sweep. The call fails with
// ErrSessionSweepUnsupported rather than reporting zero objects deleted.
//
// spec: §12.8 (Compliance Interfaces)
func TestDeleteBySessionFailsOnStoreThatCannotSweep(t *testing.T) {
	cat := newFakeCatalog()
	store := New(storeOnly{blobstore.NewMemoryStore(nil)}, cat, Options{})
	putAll(t, store, sweepURI("acme", blobstore.ObjectTypeUpload, "s_1", "notes.txt"))

	_, err := store.DeleteBySession(context.Background(), "acme", "s_1")
	if !errors.Is(err, ErrSessionSweepUnsupported) {
		t.Fatalf("DeleteBySession error = %v, want ErrSessionSweepUnsupported", err)
	}
	rows, _ := cat.ListBySession(context.Background(), "acme", "s_1")
	for _, r := range rows {
		if r.State != artifactcatalog.StateLive {
			t.Errorf("catalog row %s state = %q after a failed erasure, want %q", r.URI, r.State, artifactcatalog.StateLive)
		}
	}
}

// TestDeleteBySessionSweepSurfacesStoreErrors drives each failure the sweep
// can meet and checks that the erasure fails with it rather than reporting
// completion: a catalog read, a listing, a stat of a soft-deleted object, a
// delete part-way through, a catalog row that does not parse or names
// another session, and a cancelled context.
//
// spec: §12.8 (Compliance Interfaces)
func TestDeleteBySessionSweepSurfacesStoreErrors(t *testing.T) {
	boom := errors.New("provider unavailable")
	objects := []blobstore.URI{
		sweepURI("acme", blobstore.ObjectTypeUpload, "s_1", "a.txt"),
		sweepURI("acme", blobstore.ObjectTypeUpload, "s_1", "b.txt"),
	}
	setup := func(t *testing.T) (*Store, *sweepOnlyStore, *fakeCatalog) {
		t.Helper()
		inner := newSweepOnlyStore()
		cat := newFakeCatalog()
		store := New(inner, cat, Options{})
		putAll(t, store, objects...)
		return store, inner, cat
	}
	ctx := context.Background()

	t.Run("catalog read fails", func(t *testing.T) {
		inner := newSweepOnlyStore()
		store := New(inner, listErrCatalog{fakeCatalog: newFakeCatalog(), err: boom}, Options{})
		if _, err := store.DeleteBySession(ctx, "acme", "s_1"); !errors.Is(err, boom) {
			t.Fatalf("error = %v, want the catalog error", err)
		}
	})

	t.Run("listing fails", func(t *testing.T) {
		store, inner, _ := setup(t)
		inner.listErr = boom
		if _, err := store.DeleteBySession(ctx, "acme", "s_1"); !errors.Is(err, boom) {
			t.Fatalf("error = %v, want the listing error", err)
		}
		requireState(t, inner, objects[0], blobstore.BlobStateActive)
	})

	t.Run("stat of a soft-deleted object fails", func(t *testing.T) {
		store, inner, _ := setup(t)
		if err := store.SoftDelete(objects[0], time.Hour); err != nil {
			t.Fatalf("SoftDelete: %v", err)
		}
		inner.statErr = boom
		if _, err := store.DeleteBySession(ctx, "acme", "s_1"); !errors.Is(err, boom) {
			t.Fatalf("error = %v, want the stat error", err)
		}
	})

	t.Run("delete fails part-way", func(t *testing.T) {
		store, inner, cat := setup(t)
		inner.deleteErr = boom
		inner.deleteFailAfter = 1
		deleted, err := store.DeleteBySession(ctx, "acme", "s_1")
		if !errors.Is(err, boom) {
			t.Fatalf("error = %v, want the delete error", err)
		}
		if deleted != 1 {
			t.Errorf("count = %d, want the 1 object deleted before the failure", deleted)
		}
		// The catalog keeps its rows, so a retried erasure still finds
		// the object left in the bucket.
		rows, _ := cat.ListBySession(ctx, "acme", "s_1")
		for _, r := range rows {
			if r.State != artifactcatalog.StateLive {
				t.Errorf("catalog row %s state = %q after a failed sweep, want %q", r.URI, r.State, artifactcatalog.StateLive)
			}
		}
		inner.deleteErr = nil
		again, err := store.DeleteBySession(ctx, "acme", "s_1")
		if err != nil || again != 1 {
			t.Errorf("retried DeleteBySession = (%d, %v), want (1, nil)", again, err)
		}
	})

	t.Run("catalog row does not parse", func(t *testing.T) {
		store, _, cat := setup(t)
		if err := cat.Insert(ctx, artifactcatalog.Record{URI: "not-a-blob-uri", TenantID: "acme", SessionID: "s_1"}); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		_, err := store.DeleteBySession(ctx, "acme", "s_1")
		if !errors.Is(err, blobstore.ErrInvalidURI) {
			t.Fatalf("error = %v, want ErrInvalidURI", err)
		}
	})

	t.Run("catalog row names another session", func(t *testing.T) {
		store, inner, cat := setup(t)
		foreign := sweepURI("acme", blobstore.ObjectTypeUpload, "s_9", "x.txt")
		if err := cat.Insert(ctx, artifactcatalog.Record{URI: foreign.String(), TenantID: "acme", SessionID: "s_1"}); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		_, err := store.DeleteBySession(ctx, "acme", "s_1")
		if err == nil || !strings.Contains(err.Error(), "names another session") {
			t.Fatalf("error = %v, want a refusal naming the mismatched row", err)
		}
		requireState(t, inner, objects[0], blobstore.BlobStateActive)
	})

	t.Run("context cancelled", func(t *testing.T) {
		store, inner, _ := setup(t)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		deleted, err := store.DeleteBySession(cctx, "acme", "s_1")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if deleted != 0 {
			t.Errorf("count = %d, want 0", deleted)
		}
		requireState(t, inner, objects[0], blobstore.BlobStateActive)
	})
}
