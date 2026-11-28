// SPDX-License-Identifier: MIT

package memstore_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
)

// digestRow returns a session row of tenant acme with an upload phase.
func digestRow(id, user, digest string, st session.State) sessionstore.Session {
	return sessionstore.Session{
		ID: id, TenantID: "acme", UserID: user, RuntimeRef: "r", State: st,
		UploadPhase: sessionstore.UploadPhaseSecret, UploadTokenDigest: digest,
	}
}

// TestCreateRefusesALiveDigestOfTheSameUser pins the rule the Postgres
// partial unique index holds: a second session of one tenant and user with
// a digest that a session in created or finalizing records is refused with
// ErrUploadDigestInUse; another user, a session that left those states,
// and rows with no digest never collide.
//
// spec: §7.1 (Normal Flow), §12.3 (Postgres HA Requirements)
func TestCreateRefusesALiveDigestOfTheSameUser(t *testing.T) {
	ctx := context.Background()
	d := strings.Repeat("ab", 32)
	for _, st := range []session.State{session.StateCreated, session.StateFinalizing} {
		s := memstore.New()
		if err := s.Create(ctx, digestRow("a", "alice", d, st)); err != nil {
			t.Fatalf("%s: first create: %v", st, err)
		}
		if err := s.Create(ctx, digestRow("b", "alice", d, session.StateCreated)); !errors.Is(err, sessionstore.ErrUploadDigestInUse) {
			t.Fatalf("%s: second create of alice err = %v, want ErrUploadDigestInUse", st, err)
		}
		if _, err := s.Get(ctx, "acme", "b"); !errors.Is(err, sessionstore.ErrNotFound) {
			t.Fatalf("%s: the refused row was stored: %v", st, err)
		}
		if err := s.Create(ctx, digestRow("c", "bob", d, session.StateCreated)); err != nil {
			t.Fatalf("%s: bob with the same digest: %v", st, err)
		}
	}

	s := memstore.New()
	if err := s.Create(ctx, digestRow("ready", "alice", d, session.StateReady)); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, digestRow("next", "alice", d, session.StateCreated)); err != nil {
		t.Fatalf("a ready session held its digest: %v", err)
	}
	for _, id := range []string{"n1", "n2"} {
		if err := s.Create(ctx, digestRow(id, "alice", "", session.StateCreated)); err != nil {
			t.Fatalf("rows with no digest collided: %v", err)
		}
	}
}

// TestCreateWritesTheUploadPhaseMarker pins that a row which sets no marker
// reads back as none, and that UploadPhaseOf keeps only secret.
//
// spec: §7.1 (Normal Flow), §12.3 (Postgres HA Requirements)
func TestCreateWritesTheUploadPhaseMarker(t *testing.T) {
	ctx := context.Background()
	s := memstore.New()
	if err := s.Create(ctx, sessionstore.Session{ID: "x", TenantID: "acme", UserID: "alice", RuntimeRef: "r", State: session.StateCreated}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "acme", "x")
	if err != nil {
		t.Fatal(err)
	}
	if got.UploadPhase != sessionstore.UploadPhaseNone {
		t.Errorf("UploadPhase = %q, want none", got.UploadPhase)
	}
	for in, want := range map[string]string{"secret": "secret", "none": "none", "": "none", "derived": "none"} {
		if got := sessionstore.UploadPhaseOf(in); got != want {
			t.Errorf("UploadPhaseOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestUpdateKeepsTheUploadPhaseMarker pins that a store write never changes
// the §7.1 upload phase marker a row was inserted with, as the Postgres
// store's UPDATE never writes upload_phase.
//
// spec: §7.1 (Normal Flow), §12.3 (Postgres HA Requirements)
func TestUpdateKeepsTheUploadPhaseMarker(t *testing.T) {
	st := memstore.New()
	ctx := context.Background()
	row := sessionstore.Session{ID: "s-phase", TenantID: "acme", UserID: "alice@acme.com", State: session.StateCreated}
	if err := st.Create(ctx, row); err != nil {
		t.Fatal(err)
	}
	got, err := st.Update(ctx, "acme", "s-phase", func(s *sessionstore.Session) error {
		s.UploadPhase = sessionstore.UploadPhaseSecret
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.UploadPhase != sessionstore.UploadPhaseNone {
		t.Errorf("UploadPhase after an Update that set secret = %q, want none", got.UploadPhase)
	}
}
