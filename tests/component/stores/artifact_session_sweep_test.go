//go:build component

// SPDX-License-Identifier: MIT

// Component tests for the per-session artifact erasure of the cataloging
// decorator on the backends that have no DeleteBySession of their own: the
// AWS SDK S3 store over a MinIO container and the GCS store over a
// fake-gcs-server container, each behind cataloging.New with the Postgres
// artifact_store catalog. No Azure emulator is provisioned in
// tests/testinfra, so the sweep reaches the Azure store only through the
// unit tests of pkg/blobstore/cataloging.
package stores_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/blobstore"
	"github.com/lennylabs/lenny/pkg/blobstore/artifactcatalog"
	"github.com/lennylabs/lenny/pkg/blobstore/cataloging"
	"github.com/lennylabs/lenny/tests/testinfra/containers"
)

// sweepBackend is a backend without its own DeleteBySession, which the
// decorator sweeps.
type sweepBackend interface {
	blobstore.Store
	blobstore.Tombstoner
	blobstore.PrefixLister
}

// sessionSweepBackends starts the real-provider backends that have no
// DeleteBySession and returns each by name.
func sessionSweepBackends(t *testing.T) map[string]sweepBackend {
	t.Helper()
	return map[string]sweepBackend{
		"s3-on-minio":  s3StoreOver(t, containers.StartMinIO(t, containers.MinIOOptions{})),
		"gcs-fake-gcs": startGCSStore(t),
	}
}

func sweepObject(tenant string, ot blobstore.ObjectType, session, part string) blobstore.URI {
	return blobstore.URI{TenantID: tenant, ObjectType: ot, SessionID: session, PartID: part, TTL: time.Hour}
}

// spec: §12.8 (Compliance Interfaces), §12.5 (Artifact Store)
// diagnosis: user erasure's per-session artifact sweep left objects behind,
// deleted another session's or tenant's objects, or ignored a legal hold on
// a backend without its own DeleteBySession (S3 or GCS) against a real
// provider API and the Postgres catalog. The erasure receipt would then
// count objects that remain, or the sweep would destroy held evidence.
func TestArtifactSessionSweepOnBackendsWithoutOwnDeleter(t *testing.T) {
	ctx := context.Background()
	for name, backend := range sessionSweepBackends(t) {
		t.Run(name, func(t *testing.T) {
			cat, pg := newArtifactCatalog(t)
			seedArtifactTenant(t, ctx, pg, "acme")
			seedArtifactTenant(t, ctx, pg, "globex")
			store := cataloging.New(backend, cat, cataloging.Options{})

			mine := []blobstore.URI{
				sweepObject("acme", blobstore.ObjectTypeWorkspace, "s_1", "snapshot.tar"),
				sweepObject("acme", blobstore.ObjectTypeCheckpoint, "s_1", "ck-1/chunk-00000.tar.gz"),
				sweepObject("acme", blobstore.ObjectTypeUpload, "s_1", "notes.txt"),
				sweepObject("acme", blobstore.ObjectTypeEviction, "s_1", "context"),
			}
			removed := sweepObject("acme", blobstore.ObjectTypeUpload, "s_1", "removed.txt")
			otherSession := sweepObject("acme", blobstore.ObjectTypeUpload, "s_2", "notes.txt")
			otherTenant := sweepObject("globex", blobstore.ObjectTypeUpload, "s_1", "notes.txt")
			heldSession := sweepObject("acme", blobstore.ObjectTypeWorkspace, "s_held", "snapshot.tar")
			for _, u := range append(mine, removed, otherSession, otherTenant, heldSession) {
				if _, err := store.Put(u, "application/octet-stream", strings.NewReader("body")); err != nil {
					t.Fatalf("Put %s: %v", u.String(), err)
				}
			}
			if err := store.SoftDelete(removed, time.Hour); err != nil {
				t.Fatalf("SoftDelete: %v", err)
			}

			deleted, err := store.DeleteBySession(ctx, "acme", "s_1")
			if err != nil {
				t.Fatalf("DeleteBySession: %v", err)
			}
			if want := len(mine) + 1; deleted != want {
				t.Errorf("DeleteBySession count = %d, want %d", deleted, want)
			}
			for _, u := range append(mine, removed) {
				if _, state, _ := backend.StatIncludingTombstones(u); state != blobstore.BlobStateNotFound {
					t.Errorf("object %s state after erasure = %q, want %q", u.String(), state, blobstore.BlobStateNotFound)
				}
			}
			for _, u := range []blobstore.URI{otherSession, otherTenant} {
				if _, state, _ := backend.StatIncludingTombstones(u); state != blobstore.BlobStateActive {
					t.Errorf("object %s outside the session state = %q, want %q", u.String(), state, blobstore.BlobStateActive)
				}
			}

			if err := cat.SetLegalHold(ctx, heldSession.String(), true, "alice", time.Now(), "litigation"); err != nil {
				t.Fatalf("SetLegalHold: %v", err)
			}
			if _, err := store.DeleteBySession(ctx, "acme", "s_held"); !errors.Is(err, cataloging.ErrSessionLegalHold) {
				t.Fatalf("DeleteBySession of a held session error = %v, want ErrSessionLegalHold", err)
			}
			if _, state, _ := backend.StatIncludingTombstones(heldSession); state != blobstore.BlobStateActive {
				t.Errorf("held object state = %q, want %q", state, blobstore.BlobStateActive)
			}
			row, err := cat.Get(ctx, heldSession.String())
			if err != nil {
				t.Fatalf("catalog Get: %v", err)
			}
			if row.State != artifactcatalog.StateLive {
				t.Errorf("held catalog row state = %q, want %q", row.State, artifactcatalog.StateLive)
			}
		})
	}
}
