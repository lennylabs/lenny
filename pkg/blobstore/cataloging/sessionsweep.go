// SPDX-License-Identifier: MIT

package cataloging

import (
	"context"
	"errors"
	"fmt"

	"github.com/lennylabs/lenny/pkg/blobstore"
	"github.com/lennylabs/lenny/pkg/blobstore/artifactcatalog"
)

// ErrSessionSweepUnsupported is returned by DeleteBySession when the inner
// store has neither its own DeleteBySession nor the listing and deletion
// methods the generic sweep needs, so the session's objects cannot be
// deleted.
var ErrSessionSweepUnsupported = errors.New("cataloging: the artifact store cannot delete a session's objects")

// ErrSessionLegalHold is returned by the generic sweep when a catalog row of
// the session carries a legal hold. The sweep deletes nothing in that case.
var ErrSessionLegalHold = errors.New("cataloging: the session is under a legal hold")

// sessionDeleter is an inner store that deletes a session's objects itself,
// as the in-memory, filesystem, and MinIO stores do.
type sessionDeleter interface {
	DeleteBySession(ctx context.Context, tenantID, sessionID string) (int, error)
}

// sessionSweeper is the surface the generic sweep needs from an inner store
// that has no DeleteBySession. Every backend that satisfies
// blobstore.CheckpointStore has it, which the gateway requires of the
// production backends (S3, GCS, Azure Blob, and MinIO), so a new backend
// gets the per-session erasure without a backend-specific implementation.
type sessionSweeper interface {
	blobstore.PrefixLister
	HardDeleteObject(u blobstore.URI) error
	StatIncludingTombstones(u blobstore.URI) (blobstore.BlobInfo, blobstore.BlobState, error)
}

// deleteSessionObjects deletes the session's objects from the inner store
// and returns the count deleted. It prefers the inner store's own
// DeleteBySession, falls back to sweepSession, and fails with
// ErrSessionSweepUnsupported when the inner store has neither.
func (s *Store) deleteSessionObjects(ctx context.Context, tenantID, sessionID string) (int, error) {
	if inner, ok := s.inner.(sessionDeleter); ok {
		return inner.DeleteBySession(ctx, tenantID, sessionID)
	}
	sweeper, ok := s.inner.(sessionSweeper)
	if !ok {
		return 0, fmt.Errorf("%w: %T has no DeleteBySession, ListByPrefix, HardDeleteObject, or StatIncludingTombstones", ErrSessionSweepUnsupported, s.inner)
	}
	return s.sweepSession(ctx, sweeper, tenantID, sessionID)
}

// sweepSession deletes every object of (tenantID, sessionID) from a store
// that has no DeleteBySession of its own. It refuses the whole session when
// any of its catalog rows carries a legal hold, as the MinIO store's sweep
// does. Otherwise it deletes the live objects that ListByPrefix finds under
// each object type's session prefix, whatever their TTL, and the
// soft-deleted objects that the catalog rows name, which ListByPrefix leaves
// out but which still hold the session's data until the hard-prune sweep
// removes them. It stops at the first error and returns the count deleted
// before it; the erasure orchestrator retries the store, and a repeated
// delete of an absent object is a no-op. It carries out step 7 of the
// DeleteByUser sequence and the legal-hold refusal over the object key
// layout of the artifact store.
//
// spec: §12.8 (Compliance Interfaces), §12.5 (Artifact Store)
func (s *Store) sweepSession(ctx context.Context, sw sessionSweeper, tenantID, sessionID string) (int, error) {
	rows, err := s.catalog.ListBySession(ctx, tenantID, sessionID)
	if err != nil {
		return 0, fmt.Errorf("cataloging: list catalog rows of session %s/%s: %w", tenantID, sessionID, err)
	}
	for _, r := range rows {
		if r.LegalHold {
			return 0, fmt.Errorf("%w: %s/%s (catalog row %s)", ErrSessionLegalHold, tenantID, sessionID, r.URI)
		}
	}
	targets, err := liveSessionObjects(ctx, sw, tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	extra, err := softDeletedRowObjects(sw, rows, targets, tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, u := range append(targets.uris, extra...) {
		if err := ctx.Err(); err != nil {
			return deleted, fmt.Errorf("cataloging: sweep of session %s/%s: %w", tenantID, sessionID, err)
		}
		if err := sw.HardDeleteObject(u); err != nil {
			return deleted, fmt.Errorf("cataloging: delete %s/%s/%s/%s: %w", u.TenantID, u.ObjectType, u.SessionID, u.PartID, err)
		}
		deleted++
	}
	return deleted, nil
}

// sweepTargets holds the objects a sweep deletes, in the order they were
// found, and their object keys.
type sweepTargets struct {
	keys map[string]bool
	uris []blobstore.URI
}

// add records u. The listings and the catalog rows that feed it name each
// object once, because objectKeyOf differs between object types.
func (t *sweepTargets) add(u blobstore.URI) {
	t.keys[objectKeyOf(u)] = true
	t.uris = append(t.uris, u)
}

// objectKeyOf returns the §12.5 object key the backends derive from u,
// `{tenant_id}/{object_type}/{session_id}/{part_id}`. Every URI the sweep
// handles comes from ListByPrefix or ParseURI, both of which set the object
// type.
func objectKeyOf(u blobstore.URI) string {
	return u.TenantID + "/" + string(u.ObjectType) + "/" + u.SessionID + "/" + u.PartID
}

// liveSessionObjects lists the live objects under each object type's
// session prefix.
func liveSessionObjects(ctx context.Context, sw sessionSweeper, tenantID, sessionID string) (*sweepTargets, error) {
	t := &sweepTargets{keys: map[string]bool{}}
	for _, ot := range blobstore.SessionObjectTypes() {
		infos, err := sw.ListByPrefix(ctx, blobstore.URI{TenantID: tenantID, ObjectType: ot, SessionID: sessionID})
		if err != nil {
			return nil, fmt.Errorf("cataloging: list %s objects of session %s/%s: %w", ot, tenantID, sessionID, err)
		}
		for _, info := range infos {
			t.add(info.URI)
		}
	}
	return t, nil
}

// softDeletedRowObjects returns the objects that the session's catalog rows
// name, that live does not hold, and that the store still holds, which are
// the soft-deleted objects ListByPrefix leaves out. A row whose URI does not
// parse, or names another tenant or session, fails the sweep: the object it
// stands for cannot be located, and an erasure that skipped it would report
// completion while data could remain.
func softDeletedRowObjects(sw sessionSweeper, rows []artifactcatalog.Record, live *sweepTargets, tenantID, sessionID string) ([]blobstore.URI, error) {
	var out []blobstore.URI
	for _, r := range rows {
		u, err := blobstore.ParseURI(r.URI)
		if err != nil {
			return nil, fmt.Errorf("cataloging: catalog row %q of session %s/%s: %w", r.URI, tenantID, sessionID, err)
		}
		if u.TenantID != tenantID || u.SessionID != sessionID {
			return nil, fmt.Errorf("cataloging: catalog row %q is listed under session %s/%s but names another session", r.URI, tenantID, sessionID)
		}
		if live.keys[objectKeyOf(u)] {
			continue
		}
		_, _, serr := sw.StatIncludingTombstones(u)
		if errors.Is(serr, blobstore.ErrNotFound) {
			continue
		}
		if serr != nil {
			return nil, fmt.Errorf("cataloging: stat %s: %w", r.URI, serr)
		}
		out = append(out, u)
	}
	return out, nil
}
