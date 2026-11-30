// SPDX-License-Identifier: MIT

package quotacheckpoint_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	"github.com/lennylabs/lenny/pkg/quota/quotafailopen"
)

// fenceMargin is the pipeline wait margin the fence tests run with.
const fenceMargin = 30 * time.Second

// hourStart is the start of the hourly window containing fixedNow.
var hourStart = time.Date(2026, 6, 2, 14, 0, 0, 0, time.UTC)

// fenceService returns a Service over store and cnt whose accumulator holds
// a 700-token hourly window for alice and for bob of tenant acme, so the
// tenant rollup window holds 1400. cnt records its per-user restores in the
// events of store.
func fenceService(store *fakeStore, cnt *fakeCounter, logs *[]string) (*quotacheckpoint.Service, *quotafailopen.Accumulator) {
	acc := quotafailopen.New()
	acc.Record("acme", "alice@acme.com", quota.ResetHourly, fixedNow, 700)
	acc.Record("acme", "bob@acme.com", quota.ResetHourly, fixedNow, 700)
	cnt.store = store
	svc := &quotacheckpoint.Service{
		Store: store, Reader: cnt, Restorer: cnt, FailOpen: acc, Now: clock,
		PipelineWaitMargin: fenceMargin,
		Logf: func(format string, args ...any) {
			if logs != nil {
				*logs = append(*logs, format)
			}
		},
	}
	return svc, acc
}

// TestReconcileLeavesOutTheFailOpenWindowOfAUserWhoseErasureFencesIt pins
// the §12.8 fence on the reconcile for a window with no checkpoint row. alice's erasure job completed after the
// hourly window started; the reconcile restores no counter for her, removes
// her window from the accumulator, and restores bob's window and the tenant
// rollup, which names no user, from the accumulator as before. The fence is
// read with the window's start minus the margin, and only for the users
// whose window the accumulator holds.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileLeavesOutTheFailOpenWindowOfAUserWhoseErasureFencesIt(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	store.completed["acme|alice@acme.com"] = hourStart.Add(10 * time.Minute)
	cnt := newFakeCounter()
	var logs []string
	svc, acc := fenceService(store, cnt, &logs)

	res, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if _, ok := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("alice counter restored to %d, want no counter (her erasure fences the window)", cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}])
	}
	if got := acc.UserWindow("acme", "alice@acme.com", quota.ResetHourly, fixedNow); got != 0 {
		t.Errorf("alice accumulator window = %d, want 0 (dropped)", got)
	}
	if got := cnt.m[counterKey{"acme", "bob@acme.com", quota.ResetHourly}]; got != 700 {
		t.Errorf("bob counter = %d, want 700", got)
	}
	if got := cnt.m[counterKey{"acme", "", quota.ResetHourly}]; got != 1400 {
		t.Errorf("tenant rollup = %d, want 1400 (the rollup names no user)", got)
	}
	if got := acc.TenantRollup("acme", quota.ResetHourly, fixedNow); got != 1400 {
		t.Errorf("tenant rollup accumulator window = %d, want 1400 (kept)", got)
	}
	if res.CountersWritten != 2 {
		t.Errorf("CountersWritten = %d, want 2 (bob and the rollup)", res.CountersWritten)
	}
	for _, c := range res.Counters {
		if c.SubjectID == "alice@acme.com" {
			t.Errorf("Counters names alice: %+v", c)
		}
	}
	wantSince := hourStart.Add(-fenceMargin)
	if len(store.fenceReads) != 2 {
		t.Fatalf("fence reads = %v, want one for alice and one for bob", store.fenceReads)
	}
	for _, r := range store.fenceReads {
		if !r.completedSince.Equal(wantSince) {
			t.Errorf("fence read %s completedSince = %v, want the window start minus the margin %v", r.subject, r.completedSince, wantSince)
		}
		if r.subject == "acme|" {
			t.Errorf("the tenant rollup window read the fence")
		}
	}
	for _, l := range logs {
		if strings.Contains(l, "alice") {
			t.Errorf("log line %q names the erased user", l)
		}
	}

	// The next reconcile on this replica no longer offers alice's window.
	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("second Reconcile: %v", err)
	}
	if _, ok := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("a second reconcile restored alice's counter")
	}
}

// TestReconcileLeavesOutTheFailOpenWindowOfAUserWhoseProcessingIsRestricted
// pins the restriction half of the fence: a user whose erasure is running
// has no fail-open window restored, and the window is dropped.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileLeavesOutTheFailOpenWindowOfAUserWhoseProcessingIsRestricted(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	store.restricted["acme|alice@acme.com"] = true
	cnt := newFakeCounter()
	svc, acc := fenceService(store, cnt, nil)

	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if _, ok := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("alice counter restored while her processing is restricted")
	}
	if got := acc.UserWindow("acme", "alice@acme.com", quota.ResetHourly, fixedNow); got != 0 {
		t.Errorf("alice accumulator window = %d, want 0 (dropped)", got)
	}
	if got := cnt.m[counterKey{"acme", "bob@acme.com", quota.ResetHourly}]; got != 700 {
		t.Errorf("bob counter = %d, want 700", got)
	}
}

// TestReconcileRestoresTheFailOpenWindowOfAUserWhoseErasureCompletedBeforeTheWindow
// pins the boundary of the fence. A job that completed one margin plus one
// nanosecond before the window started fences nothing, because the window's
// counter holds only usage recorded after the completion; a job that
// completed exactly one margin before the window started fences the window.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileRestoresTheFailOpenWindowOfAUserWhoseErasureCompletedBeforeTheWindow(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	store.completed["acme|alice@acme.com"] = hourStart.Add(-fenceMargin - time.Nanosecond)
	store.completed["acme|bob@acme.com"] = hourStart.Add(-fenceMargin)
	cnt := newFakeCounter()
	svc, acc := fenceService(store, cnt, nil)

	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if got := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; got != 700 {
		t.Errorf("alice counter = %d, want 700 (her job completed before the window, less the margin)", got)
	}
	if got := acc.UserWindow("acme", "alice@acme.com", quota.ResetHourly, fixedNow); got != 700 {
		t.Errorf("alice accumulator window = %d, want 700 (kept)", got)
	}
	if _, ok := cnt.m[counterKey{"acme", "bob@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("bob counter restored, want none (his job completed at the window start minus the margin)")
	}
}

// TestReconcileKeepsTheFailOpenWindowWhenTheFenceReadFails pins the failure
// path: a failed fence read restores nothing of the user's window and keeps
// the window in the accumulator, and the next reconcile, whose read
// succeeds, restores it. The tenant rollup is restored on the first pass.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileKeepsTheFailOpenWindowWhenTheFenceReadFails(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	store.fenceErr = errors.New("primary unreachable")
	cnt := newFakeCounter()
	pod := newFakePodUsage()
	pod.windows[podKey{"acme", "alice@acme.com", quota.ResetHourly}] = 300
	svc, acc := fenceService(store, cnt, nil)
	svc.PodUsage = pod

	res, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	for _, u := range []string{"alice@acme.com", "bob@acme.com"} {
		if _, ok := cnt.m[counterKey{"acme", u, quota.ResetHourly}]; ok {
			t.Errorf("%s counter restored on an unread fence", u)
		}
		if got := acc.UserWindow("acme", u, quota.ResetHourly, fixedNow); got != 700 {
			t.Errorf("%s accumulator window = %d, want 700 (kept for the next reconcile)", u, got)
		}
	}
	if got := cnt.m[counterKey{"acme", "", quota.ResetHourly}]; got != 1400 {
		t.Errorf("tenant rollup = %d, want 1400", got)
	}
	if res.CountersWritten != 1 {
		t.Errorf("CountersWritten = %d, want 1 (the rollup)", res.CountersWritten)
	}

	store.fenceErr = nil
	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("second Reconcile: %v", err)
	}
	if got := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; got != 700 {
		t.Errorf("alice counter after a readable fence = %d, want 700", got)
	}
}

// TestReconcileRestoresNothingOfAFencedUsersWindow pins that the fence
// covers every source of a user-scope window. A fenced user whose window
// carries a Postgres checkpoint row, and a fenced user whose window carries
// a pod-reported cumulative total and no checkpoint row, get no counter,
// and both windows leave the accumulator. When the fence read fails on the
// checkpoint-row pass, the no-checkpoint pass, whose read would succeed,
// does not restore the window from its other sources, and the log line
// names no user.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileRestoresNothingOfAFencedUsersWindow(t *testing.T) {
	t.Parallel()
	hourly := label(t, quota.ResetHourly)
	store := newFakeStore()
	_ = store.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 200},
	})
	store.completed["acme|alice@acme.com"] = hourStart
	store.completed["acme|bob@acme.com"] = hourStart
	cnt := newFakeCounter()
	pod := newFakePodUsage()
	pod.windows[podKey{"acme", "bob@acme.com", quota.ResetHourly}] = 300
	svc, acc := fenceService(store, cnt, nil)
	svc.PodUsage = pod

	res, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	for _, u := range []string{"alice@acme.com", "bob@acme.com"} {
		if v, ok := cnt.m[counterKey{"acme", u, quota.ResetHourly}]; ok {
			t.Errorf("%s counter = %d, want none (the erasure fences every source of the window)", u, v)
		}
		if got := acc.UserWindow("acme", u, quota.ResetHourly, fixedNow); got != 0 {
			t.Errorf("%s accumulator window = %d, want 0 (dropped)", u, got)
		}
	}
	for _, c := range res.Counters {
		if c.Scope == quotacheckpoint.ScopeUser {
			t.Errorf("Counters holds a user window of a fenced user: %+v", c)
		}
	}

	store2 := newFakeStore()
	_ = store2.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 200},
	})
	store2.fenceFailN = 1
	cnt2 := newFakeCounter()
	pod2 := newFakePodUsage()
	pod2.windows[podKey{"acme", "alice@acme.com", quota.ResetHourly}] = 300
	var logs []string
	svc2, acc2 := fenceService(store2, cnt2, &logs)
	svc2.PodUsage = pod2
	if _, err := svc2.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("Reconcile with a failing fence: %v", err)
	}
	if v, ok := cnt2.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("alice counter restored to %d on an unread fence", v)
	}
	if got := acc2.UserWindow("acme", "alice@acme.com", quota.ResetHourly, fixedNow); got != 700 {
		t.Errorf("alice accumulator window = %d, want 700 (kept)", got)
	}
	aliceReads := 0
	for _, r := range store2.fenceReads {
		if r.subject == "acme|alice@acme.com" {
			aliceReads++
		}
	}
	if aliceReads != 1 {
		t.Errorf("alice's fence was read %d times, want 1 (the no-checkpoint pass skips the window)", aliceReads)
	}
	for _, l := range logs {
		if strings.Contains(l, "%s/%s") {
			t.Errorf("a fence log line names the user: %q", l)
		}
	}
}

// TestReconcileReadsTheFenceForEveryUserWindow pins that the fence is read
// for each user-scope window whatever source seeds it, and for no tenant
// rollup. With an empty accumulator, a restricted user's checkpoint row and
// another restricted user's pod-reported total are not restored, and an
// unrestricted user's checkpoint row is.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileReadsTheFenceForEveryUserWindow(t *testing.T) {
	t.Parallel()
	hourly := label(t, quota.ResetHourly)
	store := newFakeStore()
	_ = store.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 200},
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "carol@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 90},
		{TenantID: "acme", Scope: quotacheckpoint.ScopeTenant, Period: "hourly", WindowLabel: hourly, TokenTotal: 590},
	})
	store.restricted["acme|alice@acme.com"] = true
	store.restricted["acme|bob@acme.com"] = true
	cnt := newFakeCounter()
	pod := newFakePodUsage()
	pod.windows[podKey{"acme", "bob@acme.com", quota.ResetHourly}] = 300
	svc := &quotacheckpoint.Service{Store: store, Reader: cnt, Restorer: cnt, FailOpen: quotafailopen.New(), PodUsage: pod, Now: clock, PipelineWaitMargin: fenceMargin}

	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	read := map[string]int{}
	for _, r := range store.fenceReads {
		read[r.subject]++
	}
	for _, u := range []string{"acme|alice@acme.com", "acme|bob@acme.com", "acme|carol@acme.com"} {
		if read[u] != 1 {
			t.Errorf("fence reads of %s = %d, want 1 (reads: %v)", u, read[u], store.fenceReads)
		}
	}
	if read["acme|"] != 0 {
		t.Errorf("the tenant rollup read the fence")
	}
	for _, u := range []string{"alice@acme.com", "bob@acme.com"} {
		if v, ok := cnt.m[counterKey{"acme", u, quota.ResetHourly}]; ok {
			t.Errorf("%s counter = %d, want none (restricted)", u, v)
		}
	}
	if got := cnt.m[counterKey{"acme", "carol@acme.com", quota.ResetHourly}]; got != 90 {
		t.Errorf("carol counter = %d, want 90", got)
	}
	if got := cnt.m[counterKey{"acme", "", quota.ResetHourly}]; got != 590 {
		t.Errorf("tenant rollup = %d, want 590", got)
	}
}
