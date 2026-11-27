// SPDX-License-Identifier: MIT

package pipeline

import (
	"context"
	"testing"

	pkgauth "github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
)

// TestRequestCallerReadsThePrincipal checks that the caller identity is the
// context's principal, copied field by field, and that a context with no
// principal names no caller. The principal's source and rotation chain pass
// through unchanged.
// spec: GWSEAM-RequestCaller
func TestRequestCallerReadsThePrincipal(t *testing.T) {
	if _, ok := (Callers{}).RequestCaller(context.Background()); ok {
		t.Fatal("a context with no principal resolved a caller")
	}
	groups := []string{"eng"}
	ctx := authmw.WithPrincipal(context.Background(), authmw.Principal{
		Subject: "alice", TenantID: "acme", SessionID: "sess_1", CallerType: "agent", Groups: groups,
		JTI: "jti-1", Origin: "playground", Source: pkgauth.SourceLenny, Chain: "c1",
	})
	got, ok := (Callers{}).RequestCaller(ctx)
	want := seam.Caller{Subject: "alice", TenantID: "acme", SessionID: "sess_1", CallerType: "agent", Groups: []string{"eng"}}
	if !ok || got.Subject != want.Subject || got.TenantID != want.TenantID || got.SessionID != want.SessionID ||
		got.CallerType != want.CallerType || len(got.Groups) != 1 || got.Groups[0] != "eng" ||
		got.JTI != "jti-1" || got.Origin != "playground" || got.Source != "lenny" || got.Chain != "c1" {
		t.Fatalf("RequestCaller = %+v, %v; want %+v, true", got, ok, want)
	}
	got.Groups[0] = "changed"
	if groups[0] != "eng" {
		t.Error("the caller shares its group slice with the principal")
	}
}

// TestRequestCallerCarriesTheActingPartyOfTheActClaim checks that the caller
// identity carries the sub and the session_id of the principal's act claim,
// and empty values for a principal whose bearer carries no act claim.
// spec: GWSEAM-RequestCaller
func TestRequestCallerCarriesTheActingPartyOfTheActClaim(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		act                  *jwt.ActorClaim
		wantSub, wantSession string
	}{
		{"no act claim", nil, "", ""},
		{"delegating session", &jwt.ActorClaim{Subject: "agent-7", TenantID: "acme", SessionID: "s-parent", DelegationDepth: 1}, "agent-7", "s-parent"},
		{"actor with no session", &jwt.ActorClaim{Subject: "agent-7", TenantID: "acme"}, "agent-7", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := authmw.WithPrincipal(context.Background(), authmw.Principal{Subject: "alice", TenantID: "acme", Act: tc.act})
			got, ok := (Callers{}).RequestCaller(ctx)
			if !ok || got.ActSubject != tc.wantSub || got.ActSessionID != tc.wantSession {
				t.Errorf("RequestCaller = %+v, %v; want act (%q, %q)", got, ok, tc.wantSub, tc.wantSession)
			}
		})
	}
}
