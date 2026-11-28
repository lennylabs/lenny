// SPDX-License-Identifier: MIT

//go:build component

package stores_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// spec: §7.1 (Normal Flow), §12.3 (Postgres HA Requirements)
// diagnosis: the Postgres session store did not hold the upload phase rules
// of migration 0208. Either upload_phase did not round-trip (secret as
// written, none for a row that wrote no marker), concurrent creates of one
// user with one digest both committed or the loser did not come back as
// sessionstore.ErrUploadDigestInUse (pgstore maps the unique violation of
// idx_sessions_upload_token_digest_live by constraint name), two rows of
// one user with no digest collided, another user's row with the digest was
// refused, or a digest stayed held after its session left created and
// finalizing.
func TestSessionStoreUploadPhaseAndDigestIndex(t *testing.T) {
	t.Parallel()
	store, pg := startStore(t)
	ctx := context.Background()
	tenant := freshTenant(t, ctx, pg)
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := func(user, digest string) sessionstore.Session {
		s := sessionstore.Session{
			ID: newUUID(t), TenantID: tenant, UserID: user, RuntimeRef: "echo",
			State: session.StateCreated, CreatedAt: now, UpdatedAt: now,
		}
		if digest != "" {
			s.UploadPhase = sessionstore.UploadPhaseSecret
			s.UploadTokenDigest = digest
			s.UploadTokenExpiry = now.Add(5 * time.Minute)
		}
		return s
	}

	t.Run("marker round-trips", func(t *testing.T) {
		_, digest := uploadtokentest.NewSecret()
		withPhase, without := row("alice@acme.com", digest), row("alice@acme.com", "")
		for _, s := range []sessionstore.Session{withPhase, without} {
			if err := store.Create(ctx, s); err != nil {
				t.Fatalf("create: %v", err)
			}
		}
		if got, _ := store.Get(ctx, tenant, withPhase.ID); got.UploadPhase != sessionstore.UploadPhaseSecret || got.UploadTokenDigest != digest {
			t.Errorf("row with a digest reads phase %q digest %q", got.UploadPhase, got.UploadTokenDigest)
		}
		if got, _ := store.Get(ctx, tenant, without.ID); got.UploadPhase != sessionstore.UploadPhaseNone {
			t.Errorf("row with no marker reads phase %q, want none", got.UploadPhase)
		}
	})

	t.Run("concurrent creates of one user with one digest commit once", func(t *testing.T) {
		_, digest := uploadtokentest.NewSecret()
		const n = 8
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = store.Create(ctx, row("bob@acme.com", digest))
			}()
		}
		wg.Wait()
		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case !errors.Is(err, sessionstore.ErrUploadDigestInUse):
				t.Errorf("loser error = %v, want ErrUploadDigestInUse", err)
			}
		}
		if ok != 1 {
			t.Errorf("creates that committed = %d, want 1", ok)
		}
		if err := store.Create(ctx, row("carol@acme.com", digest)); err != nil {
			t.Errorf("another user's create with the digest: %v, want nil", err)
		}
	})

	t.Run("rows with no digest never collide", func(t *testing.T) {
		for range 2 {
			if err := store.Create(ctx, row("dave@acme.com", "")); err != nil {
				t.Fatalf("create with no digest: %v", err)
			}
		}
	})

	t.Run("a digest is free once its session leaves created and finalizing", func(t *testing.T) {
		_, digest := uploadtokentest.NewSecret()
		first := row("erin@acme.com", digest)
		if err := store.Create(ctx, first); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Update(ctx, tenant, first.ID, func(s *sessionstore.Session) error {
			s.State = session.StateReady
			return nil
		}); err != nil {
			t.Fatalf("move to ready: %v", err)
		}
		if err := store.Create(ctx, row("erin@acme.com", digest)); err != nil {
			t.Errorf("create with the digest of a ready session: %v, want nil", err)
		}
	})
}
