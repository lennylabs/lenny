// SPDX-License-Identifier: MIT

package quotacheckpoint_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	"github.com/lennylabs/lenny/pkg/quota/quotastore"
)

// fixedNow is the injectable clock used across the suite so the window
// labels the Service computes are deterministic.
var fixedNow = time.Date(2026, 6, 2, 14, 30, 0, 0, time.UTC)

func clock() time.Time { return fixedNow }

// counterKey identifies a window in the fake Redis counter: subject "" is
// the per-tenant rollup.
type counterKey struct {
	tenant, subject string
	period          quota.ResetPeriod
}

// fakeCounter is an in-memory WindowReader + CounterRestorer; reads and
// restores share state so a reconcile's MAX rule and InMemoryValue are
// observable. When store is set, each per-user restore appends a
// "restore:tenant|user" event to the store's events and records the pair in
// outside when the store is not running that pair's fence transaction.
// failUser fails the per-user restores, and failUsage the per-user reads,
// of the tenant|user pairs they hold.
type fakeCounter struct {
	m         map[counterKey]int64
	store     *fakeStore
	outside   []string
	failUser  map[string]error
	failUsage map[string]error
}

func newFakeCounter() *fakeCounter { return &fakeCounter{m: map[counterKey]int64{}} }

func (f *fakeCounter) Usage(_ context.Context, tenant, user string, period quota.ResetPeriod, _ time.Time) (int64, error) {
	if err := f.failUsage[tenant+"|"+user]; err != nil {
		return 0, err
	}
	return f.m[counterKey{tenant, user, period}], nil
}

func (f *fakeCounter) TenantRollupUsage(_ context.Context, tenant string, period quota.ResetPeriod, _ time.Time) (int64, error) {
	return f.m[counterKey{tenant, "", period}], nil
}

func (f *fakeCounter) RestoreUserWindow(_ context.Context, tenant, user string, period quota.ResetPeriod, _ time.Time, v int64) (int64, error) {
	pair := tenant + "|" + user
	if f.store != nil {
		f.store.events = append(f.store.events, "restore:"+pair)
		if f.store.inFence != pair {
			f.outside = append(f.outside, pair)
		}
	}
	if err := f.failUser[pair]; err != nil {
		return 0, err
	}
	k := counterKey{tenant, user, period}
	if v > f.m[k] {
		f.m[k] = v
	}
	return f.m[k], nil
}

func (f *fakeCounter) RestoreTenantRollupWindow(_ context.Context, tenant string, period quota.ResetPeriod, _ time.Time, v int64) (int64, error) {
	k := counterKey{tenant, "", period}
	if v > f.m[k] {
		f.m[k] = v
	}
	return f.m[k], nil
}

// fakeStore is an in-memory quotacheckpoint.Store keyed by the table PK.
// restricted holds the tenant|user pairs whose processing is restricted,
// which WriteUnlessRestricted skips; writes and fencedWrites count the calls
// of each write path, and completedSince records the completed-erasure
// cutoff of the last fenced write. completed holds the completion time of
// each tenant|user pair's completed erasure job, which RestoreUnlessFenced
// reads with restricted; fenceErr fails every RestoreUnlessFenced read,
// fenceFailN fails that many reads first, commitErr fails each commit after
// a restore, and fenceReads records each call's tenant|user pair and cutoff.
// inFence names the pair whose restore is running inside the fence
// transaction, and events records "begin:", "commit:", and "rollback:" for
// each pair's transaction, between which a fakeCounter with this store
// records its "restore:" events.
type fakeStore struct {
	rows           map[string]quotacheckpoint.Row
	restricted     map[string]bool
	completed      map[string]time.Time
	fenceErr       error
	fenceFailN     int
	commitErr      error
	fenceReads     []fenceRead
	inFence        string
	events         []string
	writes         int
	fencedWrites   int
	completedSince time.Time
}

// fenceRead is one RestoreUnlessFenced call.
type fenceRead struct {
	subject        string
	completedSince time.Time
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		rows:       map[string]quotacheckpoint.Row{},
		restricted: map[string]bool{},
		completed:  map[string]time.Time{},
	}
}

func (s *fakeStore) RestoreUnlessFenced(ctx context.Context, tenantID, userID string, completedSince time.Time, restore func(context.Context) error) (bool, error) {
	k := tenantID + "|" + userID
	s.fenceReads = append(s.fenceReads, fenceRead{subject: k, completedSince: completedSince})
	s.events = append(s.events, "begin:"+k)
	fail := func(err error) (bool, error) {
		s.events = append(s.events, "rollback:"+k)
		return false, err
	}
	if s.fenceErr != nil {
		return fail(s.fenceErr)
	}
	if s.fenceFailN > 0 {
		s.fenceFailN--
		return fail(errors.New("primary unreachable"))
	}
	at, done := s.completed[k]
	if s.restricted[k] || (done && !at.Before(completedSince)) {
		s.events = append(s.events, "commit:"+k)
		return true, nil
	}
	s.inFence = k
	err := restore(ctx)
	s.inFence = ""
	if err != nil {
		return fail(err)
	}
	if s.commitErr != nil {
		return fail(s.commitErr)
	}
	s.events = append(s.events, "commit:"+k)
	return false, nil
}

func pk(r quotacheckpoint.Row) string {
	return r.TenantID + "|" + r.Scope + "|" + r.SubjectID + "|" + r.Period + "|" + r.WindowLabel
}

func (s *fakeStore) WriteUnlessRestricted(_ context.Context, rows []quotacheckpoint.Row, completedSince time.Time) error {
	s.fencedWrites++
	s.completedSince = completedSince
	for _, r := range rows {
		if r.Scope == quotacheckpoint.ScopeUser && s.restricted[r.TenantID+"|"+r.SubjectID] {
			continue
		}
		r.CheckpointAt = fixedNow
		s.rows[pk(r)] = r
	}
	return nil
}

func (s *fakeStore) Write(_ context.Context, rows []quotacheckpoint.Row) error {
	s.writes++
	for _, r := range rows {
		r.CheckpointAt = fixedNow
		s.rows[pk(r)] = r
	}
	return nil
}

func (s *fakeStore) ListActive(_ context.Context) ([]quotacheckpoint.Row, error) {
	return s.all(), nil
}

func (s *fakeStore) ListByTenant(_ context.Context, tenantID string) ([]quotacheckpoint.Row, error) {
	var out []quotacheckpoint.Row
	for _, r := range s.all() {
		if r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *fakeStore) DeleteByUser(_ context.Context, tenantID, userID string) (int, error) {
	n := 0
	for k, r := range s.rows {
		if r.TenantID == tenantID && r.Scope == quotacheckpoint.ScopeUser && r.SubjectID == userID {
			delete(s.rows, k)
			n++
		}
	}
	return n, nil
}

func (s *fakeStore) DeleteByTenant(_ context.Context, tenantID string) (int, error) {
	n := 0
	for k, r := range s.rows {
		if r.TenantID == tenantID {
			delete(s.rows, k)
			n++
		}
	}
	return n, nil
}

func (s *fakeStore) all() []quotacheckpoint.Row {
	out := make([]quotacheckpoint.Row, 0, len(s.rows))
	for _, r := range s.rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return pk(out[i]) < pk(out[j]) })
	return out
}

// fakeSubjects returns a fixed subject set.
type fakeSubjects []quotacheckpoint.Subject

func (f fakeSubjects) ListActiveSubjects(context.Context) ([]quotacheckpoint.Subject, error) {
	return []quotacheckpoint.Subject(f), nil
}

// fakePeriods maps tenants to reset periods (default hourly).
type fakePeriods map[string]quota.ResetPeriod

func (f fakePeriods) ResolvePeriod(_ context.Context, tenantID string) (quota.ResetPeriod, error) {
	if p, ok := f[tenantID]; ok {
		return p, nil
	}
	return quota.ResetHourly, nil
}

// fakeMetrics counts reconcile outcomes.
type fakeMetrics struct{ counts map[string]int }

func (m *fakeMetrics) IncQuotaCheckpointReconcile(outcome string) { m.counts[outcome]++ }

func label(t *testing.T, period quota.ResetPeriod) string {
	t.Helper()
	l, err := quotastore.WindowLabel(period, fixedNow)
	if err != nil {
		t.Fatalf("WindowLabel: %v", err)
	}
	return l
}

// spec: §11.2 — Checkpoint persists each active (tenant, user)
// window total and a single deduped per-tenant rollup row; a zero window
// and a rolling-period tenant contribute no rows.
func TestCheckpoint_spec_11_2_line44(t *testing.T) {
	t.Parallel()
	cnt := newFakeCounter()
	cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}] = 100
	cnt.m[counterKey{"acme", "bob@acme.com", quota.ResetHourly}] = 200
	cnt.m[counterKey{"acme", "", quota.ResetHourly}] = 300
	cnt.m[counterKey{"globex", "carol@globex.com", quota.ResetDaily}] = 0 // zero → skip user row
	cnt.m[counterKey{"globex", "", quota.ResetDaily}] = 50
	cnt.m[counterKey{"initech", "dave@initech.com", quota.ResetRolling}] = 999 // rolling → skip

	store := newFakeStore()
	svc := &quotacheckpoint.Service{
		Store: store,
		Subjects: fakeSubjects{
			{TenantID: "acme", UserID: "alice@acme.com"},
			{TenantID: "acme", UserID: "bob@acme.com"},
			{TenantID: "globex", UserID: "carol@globex.com"},
			{TenantID: "initech", UserID: "dave@initech.com"},
		},
		Periods:  fakePeriods{"globex": quota.ResetDaily, "initech": quota.ResetRolling},
		Reader:   cnt,
		Restorer: cnt,
		Now:      clock,
	}
	svc.Checkpoint(context.Background())

	want := map[string]int64{
		"acme|user|alice@acme.com|hourly|" + label(t, quota.ResetHourly): 100,
		"acme|user|bob@acme.com|hourly|" + label(t, quota.ResetHourly):   200,
		"acme|tenant||hourly|" + label(t, quota.ResetHourly):             300,
		"globex|tenant||daily|" + label(t, quota.ResetDaily):             50,
	}
	got := store.all()
	if len(got) != len(want) {
		t.Fatalf("checkpoint wrote %d rows, want %d: %+v", len(got), len(want), got)
	}
	for _, r := range got {
		w, ok := want[pk(r)]
		if !ok {
			t.Errorf("unexpected row %q", pk(r))
			continue
		}
		if r.TokenTotal != w {
			t.Errorf("row %q total = %d, want %d", pk(r), r.TokenTotal, w)
		}
	}
}

// spec: §11.2 — CheckpointSubject writes the final reconciliation
// for one (tenant, user) on session completion.
func TestCheckpointSubject_spec_11_2_line44(t *testing.T) {
	t.Parallel()
	cnt := newFakeCounter()
	cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}] = 777
	cnt.m[counterKey{"acme", "", quota.ResetHourly}] = 1500
	store := newFakeStore()
	svc := &quotacheckpoint.Service{
		Store: store, Periods: fakePeriods{}, Reader: cnt, Now: clock,
	}
	if err := svc.CheckpointSubject(context.Background(), "acme", "alice@acme.com"); err != nil {
		t.Fatalf("CheckpointSubject: %v", err)
	}
	rows := store.all()
	if len(rows) != 2 {
		t.Fatalf("final checkpoint wrote %d rows, want 2 (user + tenant): %+v", len(rows), rows)
	}
}

// spec: §11.2 / §24.6 — Reconcile applies the MAX rule to
// every still-current checkpoint, lifting a counter Redis lost while
// leaving a higher live value intact, and records per-counter MAX inputs.
func TestReconcileMaxRule_spec_11_2_line48(t *testing.T) {
	t.Parallel()
	hourly := label(t, quota.ResetHourly)
	store := newFakeStore()
	_ = store.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 500},
		{TenantID: "acme", Scope: quotacheckpoint.ScopeTenant, Period: "hourly", WindowLabel: hourly, TokenTotal: 900},
		// Stale window: a label that has already rolled over.
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "bob@acme.com", Period: "hourly", WindowLabel: "hourly-2020010100", TokenTotal: 42},
	})
	cnt := newFakeCounter()
	cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}] = 100 // Redis lost most of it
	cnt.m[counterKey{"acme", "", quota.ResetHourly}] = 1000              // live already higher than checkpoint
	metrics := &fakeMetrics{counts: map[string]int{}}
	svc := &quotacheckpoint.Service{Store: store, Reader: cnt, Restorer: cnt, Metrics: metrics, Now: clock}

	res, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if res.CountersWritten != 2 || res.TenantsReconciled != 1 {
		t.Fatalf("result = %d counters / %d tenants, want 2 / 1", res.CountersWritten, res.TenantsReconciled)
	}
	if got := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; got != 500 {
		t.Errorf("user counter after restore = %d, want 500 (lifted to checkpoint)", got)
	}
	if got := cnt.m[counterKey{"acme", "", quota.ResetHourly}]; got != 1000 {
		t.Errorf("tenant counter after restore = %d, want 1000 (live preserved)", got)
	}
	if metrics.counts[quotacheckpoint.OutcomeRestored] != 2 || metrics.counts[quotacheckpoint.OutcomeSkipped] != 1 {
		t.Errorf("metrics = %+v, want restored=2 skipped=1", metrics.counts)
	}
	// Confirm the per-counter MAX inputs are reported.
	var sawUser bool
	for _, c := range res.Counters {
		if c.Scope == quotacheckpoint.ScopeUser && c.SubjectID == "alice@acme.com" {
			sawUser = true
			if c.CheckpointValue != 500 || c.InMemoryValue != 100 || c.WrittenValue != 500 {
				t.Errorf("user MAX inputs = checkpoint %d / live %d / written %d, want 500/100/500",
					c.CheckpointValue, c.InMemoryValue, c.WrittenValue)
			}
		}
	}
	if !sawUser {
		t.Error("reconcile result missing the per-user counter detail")
	}
}

// spec: §24.6 — a per-tenant reconcile naming an unknown tenant
// returns ErrTenantNotFound; a known tenant scopes the pass to its rows.
func TestReconcilePerTenant_spec_24_6(t *testing.T) {
	t.Parallel()
	hourly := label(t, quota.ResetHourly)
	store := newFakeStore()
	_ = store.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 10},
		{TenantID: "globex", Scope: quotacheckpoint.ScopeUser, SubjectID: "carol@globex.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 20},
	})
	cnt := newFakeCounter()
	svc := &quotacheckpoint.Service{
		Store: store, Reader: cnt, Restorer: cnt, Now: clock,
		Tenants: quotacheckpoint.TenantExistsFunc(func(_ context.Context, id string) (bool, error) {
			return id == "acme", nil
		}),
	}
	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{TenantID: "ghost"}); !errors.Is(err, quotacheckpoint.ErrTenantNotFound) {
		t.Fatalf("Reconcile(unknown tenant) err = %v, want ErrTenantNotFound", err)
	}
	res, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{TenantID: "acme"})
	if err != nil {
		t.Fatalf("Reconcile(acme): %v", err)
	}
	if res.CountersWritten != 1 || res.TenantsReconciled != 1 {
		t.Errorf("per-tenant result = %d counters / %d tenants, want 1 / 1", res.CountersWritten, res.TenantsReconciled)
	}
}

// A nil *Service is safe (typed-nil passed as the interface in dev mode).
func TestNilServiceSafe(t *testing.T) {
	t.Parallel()
	var svc *quotacheckpoint.Service
	svc.Checkpoint(context.Background())
	if err := svc.CheckpointSubject(context.Background(), "acme", "alice@acme.com"); err != nil {
		t.Errorf("nil CheckpointSubject err = %v, want nil", err)
	}
	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Errorf("nil Reconcile err = %v, want nil", err)
	}
}

// TestPeriodicCheckpointSkipsARestrictedUserAndTheFinalCheckpointDoesNot pins
// which write each checkpoint takes: the periodic pass writes through the
// fenced WriteUnlessRestricted, so a restricted user's per-user row is not
// written while another user's row and the tenant rollup are, and the final
// checkpoint of a completed session writes through Write, which the fence
// does not cover.
//
// spec: §12.8 (Lifecycle fence and drain), §11.2
func TestPeriodicCheckpointSkipsARestrictedUserAndTheFinalCheckpointDoesNot(t *testing.T) {
	t.Parallel()
	cnt := newFakeCounter()
	cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}] = 100
	cnt.m[counterKey{"acme", "bob@acme.com", quota.ResetHourly}] = 200
	cnt.m[counterKey{"acme", "", quota.ResetHourly}] = 300
	store := newFakeStore()
	store.restricted["acme|alice@acme.com"] = true
	svc := &quotacheckpoint.Service{
		Store: store,
		Subjects: fakeSubjects{
			{TenantID: "acme", UserID: "alice@acme.com"},
			{TenantID: "acme", UserID: "bob@acme.com"},
		},
		Periods: fakePeriods{},
		Reader:  cnt,
		Now:     clock,
	}

	svc.Checkpoint(context.Background())
	if store.fencedWrites != 1 || store.writes != 0 {
		t.Fatalf("periodic pass writes = (fenced %d, plain %d), want (1, 0)", store.fencedWrites, store.writes)
	}
	hour := label(t, quota.ResetHourly)
	if _, ok := store.rows["acme|user|alice@acme.com|hourly|"+hour]; ok {
		t.Error("periodic pass wrote the restricted user's row")
	}
	if r, ok := store.rows["acme|user|bob@acme.com|hourly|"+hour]; !ok || r.TokenTotal != 200 {
		t.Errorf("bob row = %+v (present %v), want token_total 200", r, ok)
	}
	if r, ok := store.rows["acme|tenant||hourly|"+hour]; !ok || r.TokenTotal != 300 {
		t.Errorf("tenant rollup = %+v (present %v), want token_total 300", r, ok)
	}

	if err := svc.CheckpointSubject(context.Background(), "acme", "alice@acme.com"); err != nil {
		t.Fatalf("CheckpointSubject: %v", err)
	}
	if store.writes != 1 || store.fencedWrites != 1 {
		t.Fatalf("after the final checkpoint writes = (fenced %d, plain %d), want (1, 1)", store.fencedWrites, store.writes)
	}
	if r, ok := store.rows["acme|user|alice@acme.com|hourly|"+hour]; !ok || r.TokenTotal != 100 {
		t.Errorf("alice row after the final checkpoint = %+v (present %v), want token_total 100", r, ok)
	}
}

// listingSubjects is a SubjectLister that records how many times clock
// had been read when the pass listed its subjects.
type listingSubjects struct {
	subjects    fakeSubjects
	clockReads  *int
	readsAtList int
}

func (l *listingSubjects) ListActiveSubjects(ctx context.Context) ([]quotacheckpoint.Subject, error) {
	l.readsAtList = *l.clockReads
	return l.subjects.ListActiveSubjects(ctx)
}

// TestPeriodicCheckpointPassesAPassStartTakenBeforeItListsItsSubjects pins
// the cutoff the periodic pass hands the fenced write: the completed-erasure
// cutoff is a clock reading taken before the pass listed its subjects, minus
// the pipeline wait margin, so an erasure that completes after any counter
// read of the pass completes at or after the pass start. With no margin the
// cutoff is the pass start itself.
//
// spec: §12.8 (Lifecycle fence and drain), §11.2
func TestPeriodicCheckpointPassesAPassStartTakenBeforeItListsItsSubjects(t *testing.T) {
	t.Parallel()
	for _, margin := range []time.Duration{30 * time.Second, 0} {
		cnt := newFakeCounter()
		cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}] = 100
		store := newFakeStore()
		reads := 0
		// Each clock read returns a time one second later than the last.
		tick := func() time.Time {
			reads++
			return fixedNow.Add(time.Duration(reads) * time.Second)
		}
		lister := &listingSubjects{subjects: fakeSubjects{{TenantID: "acme", UserID: "alice@acme.com"}}, clockReads: &reads}
		svc := &quotacheckpoint.Service{
			Store:              store,
			Subjects:           lister,
			Periods:            fakePeriods{},
			Reader:             cnt,
			Now:                tick,
			PipelineWaitMargin: margin,
		}

		svc.Checkpoint(context.Background())
		if store.fencedWrites != 1 {
			t.Fatalf("margin %v: fenced writes = %d, want 1", margin, store.fencedWrites)
		}
		if lister.readsAtList < 1 {
			t.Fatalf("margin %v: the pass read its clock %d times before it listed its subjects, want at least once", margin, lister.readsAtList)
		}
		start := store.completedSince.Add(margin)
		read := int(start.Sub(fixedNow) / time.Second)
		if !fixedNow.Add(time.Duration(read)*time.Second).Equal(start) || read < 1 || read > lister.readsAtList {
			t.Errorf("margin %v: cutoff %v plus the margin is %v, want a clock reading taken before the listing (reads 1..%d)",
				margin, store.completedSince, start, lister.readsAtList)
		}
	}
}
