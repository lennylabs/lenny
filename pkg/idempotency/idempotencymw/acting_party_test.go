// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/idempotency"
)

// actingParty is the acting party of a test request: the sub and the
// session_id of its bearer's act claim, both empty for a bearer with none.
type actingParty struct{ sub, session string }

// actingRequest sends one keyed POST /v1/sessions with body to h as alice in
// acme, bound to no session, with the acting party act, and returns the
// recorder.
func actingRequest(t *testing.T, h http.Handler, act actingParty, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(body))
	req.Header.Set(HeaderName, key)
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	req.Header.Set(testSubjectHeader, "alice")
	if act.sub != "" {
		req.Header.Set(testActSubjectHeader, act.sub)
	}
	if act.session != "" {
		req.Header.Set(testActSessionHeader, act.session)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestADelegateReusingTheUsersKeyAndBodyReceivesNoneOfTheUsersResponses
// sends one key and body from alice's own bearer and from bearers of alice
// whose act claim names a delegating party: the same actor from two parent
// sessions, another actor, and an actor with no session. Each runs the
// operation once rather than receiving another's stored response, in
// either order, and each retry replays its own response.
//
// spec: §11.5 (Idempotency)
func TestADelegateReusingTheUsersKeyAndBodyReceivesNoneOfTheUsersResponses(t *testing.T) {
	parties := []actingParty{
		{},
		{sub: "agent-7", session: "s-parent"},
		{sub: "agent-7", session: "s-other"},
		{sub: "agent-9", session: "s-parent"},
		{sub: "agent-7"},
	}
	for _, order := range []string{"user first", "delegates first"} {
		t.Run(order, func(t *testing.T) {
			inner, calls := countingCreate()
			h := Wrap(inner, NewMemoryStore(), testOptions(Options{}))
			const body = `{"runtime":"echo"}`
			seq := parties
			if order == "delegates first" {
				seq = append(append([]actingParty{}, parties[1:]...), parties[0])
			}

			first := map[actingParty]string{}
			for _, act := range seq {
				rec := actingRequest(t, h, act, "k1", body)
				if rec.Code != http.StatusCreated {
					t.Fatalf("acting party %+v: status %d, want 201", act, rec.Code)
				}
				for other, stored := range first {
					if rec.Body.String() == stored {
						t.Fatalf("acting party %+v received the stored response of %+v: %s", act, other, stored)
					}
				}
				first[act] = rec.Body.String()
			}
			if got := calls.Load(); got != int64(len(parties)) {
				t.Fatalf("operation ran %d times for %d acting parties, want one each", got, len(parties))
			}
			for _, act := range parties {
				if rec := actingRequest(t, h, act, "k1", body); rec.Body.String() != first[act] {
					t.Errorf("acting party %+v retry = %s, want %s", act, rec.Body.String(), first[act])
				}
			}
			if got := calls.Load(); got != int64(len(parties)) {
				t.Errorf("retries ran the operation again: %d calls, want %d", got, len(parties))
			}
		})
	}
}

// TestTheStoresKeyRecordsByActingParty checks that the in-memory store,
// directly and behind the credential wrapper, files a record of alice's own
// bearer and one of a delegate of alice under the same tenant, subject,
// session, and key as two records, and that releasing one leaves the other.
//
// spec: §11.5 (Idempotency)
func TestTheStoresKeyRecordsByActingParty(t *testing.T) {
	ctx := context.Background()
	for name, store := range map[string]Store{
		"memory":      NewMemoryStore(),
		"credentials": WithCredentials(NewMemoryStore(), passthroughRedactor{}),
	} {
		t.Run(name, func(t *testing.T) {
			own := aliceKey("k1")
			delegate := idempotency.Key{TenantID: "acme", Subject: "alice", ActSubject: "agent-7", ActSessionID: "s-parent", Value: "k1"}
			if err := store.Put(ctx, idempotency.Record{Key: own, BodyHash: "h", Response: idempotency.Response{StatusCode: 201, Body: []byte(`{}`)}}); err != nil {
				t.Fatalf("Put: %v", err)
			}
			if _, found, err := store.Get(ctx, delegate); err != nil || found {
				t.Fatalf("Get(delegate) found=%v err=%v, want not found", found, err)
			}
			if _, claimed, err := store.Claim(ctx, delegate, "h", time.Now().UTC()); err != nil || !claimed {
				t.Fatalf("Claim(delegate) claimed=%v err=%v, want claimed", claimed, err)
			}
			if err := store.Release(ctx, delegate); err != nil {
				t.Fatalf("Release(delegate): %v", err)
			}
			if _, found, _ := store.Get(ctx, own); !found {
				t.Error("releasing the delegate's record removed the subject's own record")
			}
		})
	}
}

// TestUserErasureDeletesTheUsersRecordsUnderEveryActingParty checks that
// DeleteByUser removes the records filed under the erased subject whatever
// acting party they name.
//
// spec: §12.8 (Compliance Interfaces)
func TestUserErasureDeletesTheUsersRecordsUnderEveryActingParty(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	aliceDelegate := idempotency.Key{TenantID: "acme", Subject: "alice", ActSubject: "agent-7", ActSessionID: "s1", Value: "k1"}
	bob := idempotency.Key{TenantID: "acme", Subject: "bob", Value: "k1"}
	for _, k := range []idempotency.Key{aliceKey("k1"), aliceDelegate, bob} {
		if err := store.Put(ctx, idempotency.Record{Key: k, BodyHash: "h", Response: idempotency.Response{StatusCode: 201}}); err != nil {
			t.Fatalf("Put(%+v): %v", k, err)
		}
	}
	if n, err := store.DeleteByUser(ctx, "acme", "alice"); err != nil || n != 2 {
		t.Fatalf("DeleteByUser = %d, %v; want 2, nil", n, err)
	}
	if _, found, _ := store.Get(ctx, aliceDelegate); found {
		t.Error("alice's record under an acting party survived DeleteByUser")
	}
	if _, found, _ := store.Get(ctx, bob); !found {
		t.Error("DeleteByUser(alice) removed bob's record")
	}
}
