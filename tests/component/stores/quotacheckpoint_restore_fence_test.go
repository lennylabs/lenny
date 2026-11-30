//go:build component

// SPDX-License-Identifier: MIT

package stores_test

import (
	"context"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	quotacheckpointpg "github.com/lennylabs/lenny/pkg/quota/quotacheckpoint/pgstore"
	"github.com/lennylabs/lenny/pkg/quota/quotafailopen"
)

// sharedQuotaCounter stands in for the shared Redis token counters that
// every replica restores into: a WindowReader and CounterRestorer over a map
// keyed by user, the empty key being the tenant rollup, where a restore
// raises a counter to the seed by the MAX rule.
type sharedQuotaCounter map[string]int64

func (c sharedQuotaCounter) Usage(_ context.Context, _, userID string, _ quota.ResetPeriod, _ time.Time) (int64, error) {
	return c[userID], nil
}

func (c sharedQuotaCounter) TenantRollupUsage(context.Context, string, quota.ResetPeriod, time.Time) (int64, error) {
	return c[""], nil
}

func (c sharedQuotaCounter) RestoreUserWindow(_ context.Context, _, userID string, _ quota.ResetPeriod, _ time.Time, v int64) (int64, error) {
	if v > c[userID] {
		c[userID] = v
	}
	return c[userID], nil
}

func (c sharedQuotaCounter) RestoreTenantRollupWindow(_ context.Context, _ string, _ quota.ResetPeriod, _ time.Time, v int64) (int64, error) {
	if v > c[""] {
		c[""] = v
	}
	return c[""], nil
}

// TestFailOpenRestoreOnAnotherReplicaAfterTheErasureLeavesNoCounterForTheUser
// runs alice's erasure on the production migrations while the fail-open
// accumulators of two other replicas hold her hourly window, recorded
// before the erasure. The replica that runs the job erases only its own
// accumulator. A reconcile on the second replica while her processing is
// restricted, and one on the third replica after
// erasurejob/pgstore.Store.Complete has recorded the job completed and
// cleared the restriction, restore no counter for alice and drop her
// window, and both restore bob's window and the tenant rollup. A replica
// whose accumulator holds alice's usage of a window that starts more than
// one pipeline wait margin after the completion restores it.
//
// spec: §12.8 (Lifecycle fence and drain), §12.4
// diagnosis: a failure means a replica's fail-open accumulator recreated
// the Redis counter of a user whose erasure was running or had completed
// after the window started, which the periodic checkpoint then makes a
// durable row keyed to the erased user's id; or that the fence leaves out
// a window that started after the completion.
func TestFailOpenRestoreOnAnotherReplicaAfterTheErasureLeavesNoCounterForTheUser(t *testing.T) {
	ctx := context.Background()
	e := newErasureEnv(t)
	qs := quotacheckpointpg.New(e.pg.Pool)

	const margin = 30 * time.Second
	windowStart := erasureAt.Add(time.Hour)
	completedAt := windowStart.Add(5 * time.Minute)

	// gw-1 runs the job; gw-2 and gw-3 served alice's and bob's sessions in
	// the window before the job started.
	gw1, gw2, gw3 := quotafailopen.New(), quotafailopen.New(), quotafailopen.New()
	gw1.Record(e.tenant, "alice", quota.ResetHourly, windowStart.Add(time.Minute), 50)
	for _, acc := range []*quotafailopen.Accumulator{gw2, gw3} {
		acc.Record(e.tenant, "alice", quota.ResetHourly, windowStart.Add(2*time.Minute), 300)
		acc.Record(e.tenant, "bob", quota.ResetHourly, windowStart.Add(2*time.Minute), 200)
	}
	j := e.start(t, "erasure_r_"+e.tenant, "alice")
	// The job's QuotaStore step erases gw-1's accumulator and alice's
	// shared counter.
	if _, err := gw1.DeleteByUser(ctx, e.tenant, "alice"); err != nil {
		t.Fatalf("gw-1 accumulator DeleteByUser: %v", err)
	}
	counter := sharedQuotaCounter{}

	reconcile := func(acc *quotafailopen.Accumulator, at time.Time) {
		t.Helper()
		svc := &quotacheckpoint.Service{
			Store: qs, Reader: counter, Restorer: counter, FailOpen: acc,
			Now: func() time.Time { return at }, PipelineWaitMargin: margin,
		}
		if _, err := svc.Reconcile(ctx, quotacheckpoint.ReconcileScope{TenantID: e.tenant}); err != nil {
			t.Fatalf("Reconcile: %v", err)
		}
	}

	// While alice's processing is restricted.
	reconcile(gw2, windowStart.Add(3*time.Minute))
	if v, ok := counter["alice"]; ok {
		t.Errorf("alice counter = %d after gw-2's reconcile while her erasure runs, want none", v)
	}
	if got := gw2.UserWindow(e.tenant, "alice", quota.ResetHourly, windowStart.Add(3*time.Minute)); got != 0 {
		t.Errorf("gw-2 alice window = %d, want 0 (dropped)", got)
	}

	// The job completes.
	job, err := e.jobs.Get(ctx, e.tenant, j.ID)
	if err != nil {
		t.Fatalf("Get job: %v", err)
	}
	if _, err := e.jobs.Complete(ctx, j.ID, completedAt, job); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if u := e.user(t, "alice"); u.ProcessingRestricted {
		t.Fatalf("alice = %+v after Complete, want the restriction cleared", u)
	}

	reconcileAt := windowStart.Add(20 * time.Minute)
	reconcile(gw3, reconcileAt)
	if v, ok := counter["alice"]; ok {
		t.Errorf("alice counter = %d after gw-3's reconcile after her erasure completed, want none", v)
	}
	if got := gw3.UserWindow(e.tenant, "alice", quota.ResetHourly, reconcileAt); got != 0 {
		t.Errorf("gw-3 alice window = %d, want 0 (dropped)", got)
	}
	if got := counter["bob"]; got != 200 {
		t.Errorf("bob counter = %d, want 200 (bob was not erased)", got)
	}
	if got := counter[""]; got != 500 {
		t.Errorf("tenant rollup = %d, want 500 (the rollup names no user)", got)
	}

	// The user id is active again in the next hourly window, which starts
	// more than one margin after the completion.
	nextWindow := windowStart.Add(time.Hour)
	gw4 := quotafailopen.New()
	gw4.Record(e.tenant, "alice", quota.ResetHourly, nextWindow.Add(time.Minute), 80)
	reconcile(gw4, nextWindow.Add(2*time.Minute))
	if got := counter["alice"]; got != 80 {
		t.Errorf("alice counter = %d after a reconcile of a window that started after the completion, want 80", got)
	}
}
