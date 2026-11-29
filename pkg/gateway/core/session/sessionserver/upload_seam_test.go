// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/podsession"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
	"github.com/lennylabs/lenny/pkg/quota/storagequota"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore/memstore"
	"github.com/lennylabs/lenny/pkg/tenancy/tenantstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// seamTestRow is the session the upload seam tests seed: owned by bob in
// acme, delegated from a parent under a root, with a pool and events.
func seamTestRow() sessionstore.Session {
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	return sessionstore.Session{
		ID: "sess-seam", TenantID: "acme", UserID: "bob@acme.com", State: session.StateRunning,
		RuntimeRef: "rt", PoolRef: "pool-a", ParentSessionID: "sess-parent", RootSessionID: "sess-root",
		LastSeq: 7, CreatedAt: now, UpdatedAt: now,
	}
}

func seedSeamSession(t *testing.T) sessionstore.Store {
	t.Helper()
	store := memstore.New()
	if err := store.Create(context.Background(), seamTestRow()); err != nil {
		t.Fatal(err)
	}
	return store
}

// TestLookupSessionCarriesTheSessionRecordAndReportsAMissingSession checks
// that the core returns the session record fields a seam reads, and a
// missing session as ErrSessionNotFound.
//
// spec: GWSEAM-LookupSession
func TestLookupSessionCarriesTheSessionRecordAndReportsAMissingSession(t *testing.T) {
	core := sessionserver.New(seedSeamSession(t), sessionserver.Options{}).UploadSeam()
	got, err := core.LookupSession(context.Background(), "acme", "sess-seam")
	if err != nil {
		t.Fatal(err)
	}
	want := seam.Session{
		ID: "sess-seam", TenantID: "acme", UserID: "bob@acme.com", ParentSessionID: "sess-parent",
		RootSessionID: "sess-root", RuntimeRef: "rt", Pool: "pool-a", State: "running", LastSeq: 7,
		CreatedAt: seamTestRow().CreatedAt, UpdatedAt: seamTestRow().UpdatedAt,
	}
	if got != want {
		t.Errorf("record = %+v, want %+v", got, want)
	}
	if _, err := core.LookupSession(context.Background(), "acme", "sess-none"); !errors.Is(err, seam.ErrSessionNotFound) {
		t.Errorf("missing session: %v, want ErrSessionNotFound", err)
	}
	if _, err := core.LookupSession(context.Background(), "globex", "sess-seam"); !errors.Is(err, seam.ErrSessionNotFound) {
		t.Errorf("another tenant's session: %v, want ErrSessionNotFound", err)
	}
}

// TestAuthorizeSessionAppliesThePermissionGateAndTheOwnershipRule checks the
// order and the outcomes of the authorization operation: the permission
// gate refuses with ErrForbidden, a caller with no subject is
// ErrUnauthenticated, and a session the caller may not use answers as a
// missing one.
//
// spec: GWSEAM-AuthorizeSession; §10.2 (Session ownership) rules 3, 5, 6,
// and 7.
func TestAuthorizeSessionAppliesThePermissionGateAndTheOwnershipRule(t *testing.T) {
	core := sessionserver.New(seedSeamSession(t), sessionserver.Options{MultiTenant: true}).UploadSeam()
	as := func(subject string, roles ...auth.Role) context.Context {
		return authmw.WithPrincipal(context.Background(), authmw.Principal{Subject: subject, TenantID: "acme", Roles: roles})
	}
	cases := []struct {
		name    string
		ctx     context.Context
		id      string
		action  seam.SessionAction
		wantErr error
	}{
		{"no principal", context.Background(), "sess-seam", seam.SessionRead, seam.ErrUnauthenticated},
		{"principal without a subject", as("", auth.RoleUser), "sess-seam", seam.SessionRead, seam.ErrUnauthenticated},
		{"role without the manage permission", as("bob@acme.com", auth.RoleTenantViewer), "sess-seam", seam.SessionManage, seam.ErrForbidden},
		{"unknown action", as("bob@acme.com", auth.RoleUser), "sess-seam", seam.SessionAction(99), seam.ErrForbidden},
		{"missing session", as("bob@acme.com", auth.RoleUser), "sess-none", seam.SessionRead, seam.ErrSessionNotFound},
		{"another user's session", as("alice@acme.com", auth.RoleUser), "sess-seam", seam.SessionManage, seam.ErrSessionNotFound},
		{"tenant reader manages", as("carol@acme.com", auth.RoleTenantViewer, auth.RoleUser), "sess-seam", seam.SessionManage, seam.ErrSessionNotFound},
		{"owner's subject in another tenant", authmw.WithPrincipal(context.Background(), authmw.Principal{Subject: "bob@acme.com", TenantID: "globex", Roles: []auth.Role{auth.RoleUser}}), "sess-seam", seam.SessionManage, seam.ErrSessionNotFound},
		{"owner manages", as("bob@acme.com", auth.RoleUser), "sess-seam", seam.SessionManage, nil},
		{"tenant reader reads", as("carol@acme.com", auth.RoleTenantViewer), "sess-seam", seam.SessionRead, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := core.AuthorizeSession(tc.ctx, "acme", tc.id, tc.action)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil || got.ID != "sess-seam" {
				t.Fatalf("got (%+v, %v), want the session record", got, err)
			}
		})
	}
}

// verifierRow is a session row in created with the upload phase secret,
// the digest of secret, and an expiry at expiry.
func verifierRow(id, secret string, expiry time.Time) sessionstore.Session {
	return sessionstore.Session{
		ID: id, TenantID: "acme", UserID: "alice", State: session.StateCreated,
		UploadPhase:       sessionstore.UploadPhaseSecret,
		UploadTokenDigest: uploadtokentest.Digest(secret),
		UploadTokenExpiry: expiry,
	}
}

// TestVerifyUploadTokenMapsEachRefusalToItsSeamError checks the §7.1
// verification on every wiring, in its order: a missing row, a row with
// no upload phase whatever the token, an absent token, a token outside the
// format (too short, too long, outside the base64url alphabet, and the
// '.'-separated form of an HMAC token issued before the upgrade), a token
// whose digest differs (a token of another session included), an unset
// expiry and a passed expiry, and the consumed mark, each mapped to its
// seam error. The right token is admitted.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Verification and Session scope binding; §7.4 (Upload Safety);
// GWSEAM-VerifyUploadToken
func TestVerifyUploadTokenMapsEachRefusalToItsSeamError(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	current := now
	store := memstore.New()
	secretA, _ := uploadtokentest.NewSecret()
	secretB, _ := uploadtokentest.NewSecret()
	noExpiry, _ := uploadtokentest.NewSecret()
	consumed, _ := uploadtokentest.NewSecret()
	consumedRow := verifierRow("sess-consumed", consumed, now.Add(time.Minute))
	consumedRow.UploadTokenConsumedAt = now
	for _, row := range []sessionstore.Session{
		verifierRow("sess-a", secretA, now.Add(time.Minute)),
		verifierRow("sess-b", secretB, now.Add(time.Minute)),
		verifierRow("sess-noexp", noExpiry, time.Time{}),
		consumedRow,
		{ID: "sess-none", TenantID: "acme", UserID: "alice", State: session.StateRunning, UploadPhase: sessionstore.UploadPhaseNone},
	} {
		if err := store.Create(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	core := sessionserver.New(store, sessionserver.Options{Clock: func() time.Time { return current }}).UploadSeam()

	if err := core.VerifyUploadToken(ctx, "acme", "sess-a", secretA); err != nil {
		t.Fatalf("the right token: %v", err)
	}
	cases := []struct {
		name, id, token string
		want            error
	}{
		{"missing row", "sess-missing", secretA, seam.ErrUploadTokenInvalid},
		{"no upload phase", "sess-none", secretA, seam.ErrUploadTokenInvalid},
		{"no upload phase, no token", "sess-none", "", seam.ErrUploadTokenInvalid},
		{"absent token", "sess-a", "", seam.ErrUploadTokenInvalid},
		{"too short", "sess-a", secretA[:42], seam.ErrUploadTokenInvalid},
		{"too long", "sess-a", strings.Repeat("a", 129), seam.ErrUploadTokenInvalid},
		{"outside the alphabet", "sess-a", secretA[:42] + "+", seam.ErrUploadTokenInvalid},
		{"an HMAC token form", "sess-a", "sess-a.1767225600." + strings.Repeat("ab", 32), seam.ErrUploadTokenInvalid},
		{"digest mismatch", "sess-a", strings.Repeat("A", 43), seam.ErrUploadTokenInvalid},
		{"another session's token", "sess-a", secretB, seam.ErrUploadTokenInvalid},
		{"unset expiry", "sess-noexp", noExpiry, seam.ErrUploadTokenExpired},
		{"consumed", "sess-consumed", consumed, seam.ErrUploadTokenConsumed},
	}
	for _, tc := range cases {
		if err := core.VerifyUploadToken(ctx, "acme", tc.id, tc.token); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	current = now.Add(2 * time.Minute)
	if err := core.VerifyUploadToken(ctx, "acme", "sess-a", secretA); !errors.Is(err, seam.ErrUploadTokenExpired) {
		t.Errorf("passed expiry: %v, want ErrUploadTokenExpired", err)
	}
}

// TestVerifyUploadTokenRefusesATokenTheSessionRowMarksConsumed checks that
// every check reads the session row: a second server over the same store
// stands for another replica, which admits the token a first replica's
// create recorded and refuses it once the row carries the consumed mark.
//
// spec: §7.1 (Normal Flow) — uploadToken format and security properties,
// Verification and Single-use invalidation; §7.4 (Upload Safety);
// GWSEAM-VerifyUploadToken
func TestVerifyUploadTokenRefusesATokenTheSessionRowMarksConsumed(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	ids := []string{"sess-a"}
	replicaA := sessionserver.New(store, sessionserver.Options{DevTenantHeader: true, IDFunc: func() string { id := ids[0]; ids = ids[1:]; return id }})
	replicaB := sessionserver.New(store, sessionserver.Options{}).UploadSeam()
	secret, digest := uploadtokentest.NewSecret()
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{"runtimeRef":"echo","uploadTokenDigest":"`+digest+`"}`))
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rr := httptest.NewRecorder()
	asOwner(replicaA.Handler()).ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create on replica a: %d %s", rr.Code, rr.Body.String())
	}
	if err := replicaB.VerifyUploadToken(ctx, "acme", "sess-a", secret); err != nil {
		t.Fatalf("replica b, unconsumed token: %v, want nil", err)
	}
	if _, err := store.Update(ctx, "acme", "sess-a", func(row *sessionstore.Session) error {
		row.UploadTokenConsumedAt = time.Now().UTC()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name, core := range map[string]*sessionserver.UploadSeam{"replica a": replicaA.UploadSeam(), "replica b": replicaB} {
		if err := core.VerifyUploadToken(ctx, "acme", "sess-a", secret); !errors.Is(err, seam.ErrUploadTokenConsumed) {
			t.Errorf("%s: consumed token: %v, want ErrUploadTokenConsumed", name, err)
		}
	}
}

// errStoreDown is the read failure of an unreachable session store.
var errStoreDown = errors.New("store unreachable")

// TestVerifyUploadTokenFailsClosedWhenTheConsumedMarkCannotBeRead checks
// that a token is not admitted when the session row cannot be read: the
// seam returns the read error, which matches no token refusal, so the
// upload handler answers it as a server error.
//
// spec: §7.1 (Normal Flow), GWSEAM-VerifyUploadToken
func TestVerifyUploadTokenFailsClosedWhenTheConsumedMarkCannotBeRead(t *testing.T) {
	tok, _ := uploadtokentest.NewSecret()
	core := sessionserver.New(failingGetStore{Store: memstore.New(), err: errStoreDown}, sessionserver.Options{}).UploadSeam()
	err := core.VerifyUploadToken(context.Background(), "acme", "sess-a", tok)
	if !errors.Is(err, errStoreDown) {
		t.Fatalf("err = %v, want the read error", err)
	}
	for _, kind := range []error{seam.ErrUploadTokenInvalid, seam.ErrUploadTokenExpired, seam.ErrUploadTokenConsumed} {
		if errors.Is(err, kind) {
			t.Errorf("a read failure matches the token refusal %v", kind)
		}
	}
}

// unreadableCounter is a storage quota counter in the dual-store outage.
type unreadableCounter struct{ storagequota.Counter }

func (unreadableCounter) Reserve(context.Context, string, int64, int64) (int64, error) {
	return 0, storagequota.ErrUnavailable
}

// TestReserveStorageHoldsAnUploadAgainstItsTenantQuota checks each outcome
// of the reservation: no quota wired, no tenant row, and no limit hold
// nothing; a limited tenant needs a declared size; a reservation past the
// limit carries the usage and the limit; an unreadable counter fails
// closed; and a held reservation carries the headroom.
//
// spec: GWSEAM-ReserveStorage, GWSEAM-AdjustStorage; §11.2; §12.4.
func TestReserveStorageHoldsAnUploadAgainstItsTenantQuota(t *testing.T) {
	ctx := context.Background()
	tenants := tenantstore.NewMemory()
	for _, tn := range []tenantstore.Tenant{{ID: "acme", StorageQuotaBytes: 100}, {ID: "globex"}} {
		if err := tenants.Create(ctx, tn); err != nil {
			t.Fatal(err)
		}
	}
	counter := storagequota.NewMemory()
	core := sessionserver.New(memstore.New(), sessionserver.Options{Tenants: tenants, StorageQuota: counter}).UploadSeam()

	none := sessionserver.New(memstore.New(), sessionserver.Options{}).UploadSeam()
	if res, err := none.ReserveStorage(ctx, "acme", 10); err != nil || res.Held {
		t.Errorf("no quota wired: (%+v, %v), want no reservation", res, err)
	}
	if err := none.AdjustStorage(ctx, "acme", 10); err != nil {
		t.Errorf("adjust with no quota wired: %v", err)
	}
	if res, err := core.ReserveStorage(ctx, "initech", 10); err != nil || res.Held {
		t.Errorf("no tenant row: (%+v, %v), want no reservation", res, err)
	}
	if res, err := core.ReserveStorage(ctx, "globex", 10); err != nil || res.Held {
		t.Errorf("no limit: (%+v, %v), want no reservation", res, err)
	}
	if _, err := core.ReserveStorage(ctx, "acme", -1); !errors.Is(err, seam.ErrContentLengthRequired) {
		t.Errorf("undeclared size: %v, want ErrContentLengthRequired", err)
	}
	res, err := core.ReserveStorage(ctx, "acme", 60)
	if err != nil || res != (seam.StorageReservation{Held: true, Reserved: 60, Headroom: 100}) {
		t.Fatalf("first reservation: (%+v, %v)", res, err)
	}
	var qe *seam.StorageQuotaError
	if _, err := core.ReserveStorage(ctx, "acme", 50); !errors.As(err, &qe) || qe.CurrentBytes != 60 || qe.LimitBytes != 100 {
		t.Errorf("reservation past the limit: %v, want a quota error at 60 of 100", err)
	}
	if err := core.AdjustStorage(ctx, "acme", -60); err != nil {
		t.Fatal(err)
	}
	if used, _ := counter.Used(ctx, "acme"); used != 0 {
		t.Errorf("usage after the release = %d, want 0", used)
	}

	down := sessionserver.New(memstore.New(), sessionserver.Options{Tenants: tenants, StorageQuota: unreadableCounter{}}).UploadSeam()
	if _, err := down.ReserveStorage(ctx, "acme", 10); !errors.Is(err, seam.ErrStorageQuotaUnavailable) {
		t.Errorf("unreadable counter: %v, want ErrStorageQuotaUnavailable", err)
	}
	broken := sessionserver.New(memstore.New(), sessionserver.Options{Tenants: failingTenants{}, StorageQuota: counter}).UploadSeam()
	if _, err := broken.ReserveStorage(ctx, "acme", 10); err == nil || !strings.HasPrefix(err.Error(), "storage-quota check failed: ") {
		t.Errorf("tenant read failure: %v, want the storage-quota check failure", err)
	}
}

// TestForwardRequestRefusesAKindTheCoreHasNoRowFor checks that an unknown
// forward kind answers INTERNAL_ERROR without forwarding, and that a
// mid-session upload outside a forwarded state runs on this replica.
//
// spec: GWSEAM-ForwardRequest
func TestForwardRequestRefusesAKindTheCoreHasNoRowFor(t *testing.T) {
	core := sessionserver.New(memstore.New(), sessionserver.Options{}).UploadSeam()
	s := seam.Session{ID: "sess-a", TenantID: "acme", State: "running"}

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/sess-a/upload-to-session", nil)
	if got := core.ForwardRequest(rr, req, s, seam.ForwardKind("teleport"), req.Body); got != seam.ForwardNotDelivered {
		t.Errorf("unknown kind outcome = %v, want ForwardNotDelivered", got)
	}
	if rr.Code != http.StatusInternalServerError || !strings.Contains(rr.Body.String(), "INTERNAL_ERROR") {
		t.Errorf("unknown kind answer = %d %s, want INTERNAL_ERROR", rr.Code, rr.Body.String())
	}

	s.State = "created"
	rr = httptest.NewRecorder()
	if got := core.ForwardRequest(rr, req, s, seam.ForwardUpload, req.Body); got != seam.ForwardLocal {
		t.Errorf("upload in created outcome = %v, want ForwardLocal", got)
	}
}

// TestWriteWorkspaceNeedsALiveBinding checks that a workspace write to a
// session with no adapter binding on this replica is ErrNoLiveBinding,
// with no pod registry and with a registry that holds no binding.
//
// spec: GWSEAM-WriteWorkspace
func TestWriteWorkspaceNeedsALiveBinding(t *testing.T) {
	files := []seam.WorkspaceFile{{Path: "a.txt", Content: []byte("x")}}
	for name, opts := range map[string]sessionserver.Options{
		"no registry":       {},
		"no binding":        {PodRegistry: podsession.NewRegistry()},
		"binding no client": {PodRegistry: registryWith(&podsession.BindResult{SessionID: "sess-a"})},
	} {
		t.Run(name, func(t *testing.T) {
			core := sessionserver.New(memstore.New(), opts).UploadSeam()
			if _, err := core.WriteWorkspace(context.Background(), "sess-a", files); !errors.Is(err, seam.ErrNoLiveBinding) {
				t.Fatalf("err = %v, want ErrNoLiveBinding", err)
			}
		})
	}
}

func registryWith(b *podsession.BindResult) *podsession.Registry {
	reg := podsession.NewRegistry()
	reg.Put(b)
	return reg
}

// TestAuditUploadWritesTheSessionUploadEventUnderTheSessionsTenant checks
// that the core writes the upload audit event with the session record's
// scope, the caller's outcome, reason, and detail, and its own clock, and
// that it records nothing without a sink.
//
// spec: GWSEAM-AuditUpload
func TestAuditUploadWritesTheSessionUploadEventUnderTheSessionsTenant(t *testing.T) {
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	sink := &lifecycleSink{}
	core := sessionserver.New(memstore.New(), sessionserver.Options{
		LifecycleAuditSink: sink, Clock: func() time.Time { return at },
	}).UploadSeam()
	core.AuditUpload(context.Background(), seam.UploadAuditEvent{
		Session: seam.Session{ID: "sess-a", TenantID: "acme", UserID: "bob@acme.com", RuntimeRef: "rt", State: "created"},
		Outcome: seam.UploadRejected, Reason: "size_limit", Detail: "d",
	})
	evs := sink.eventsOf("session.upload")
	if len(evs) != 1 {
		t.Fatalf("session.upload events = %d, want 1", len(evs))
	}
	ev := evs[0]
	if ev.TenantID != "acme" || ev.SessionID != "sess-a" || ev.UserID != "bob@acme.com" || ev.RuntimeRef != "rt" ||
		ev.State != "created" || ev.Outcome != "rejected" || ev.Reason != "size_limit" || ev.Detail != "d" || !ev.At.Equal(at) {
		t.Errorf("event = %+v", ev)
	}

	quiet := sessionserver.New(memstore.New(), sessionserver.Options{}).UploadSeam()
	quiet.AuditUpload(context.Background(), seam.UploadAuditEvent{Session: seam.Session{ID: "sess-a"}})
}
