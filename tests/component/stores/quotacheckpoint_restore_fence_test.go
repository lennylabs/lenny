//go:build component

// SPDX-License-Identifier: MIT

package stores_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	quotacheckpointpg "github.com/lennylabs/lenny/pkg/quota/quotacheckpoint/pgstore"
	"github.com/lennylabs/lenny/pkg/quota/quotafailopen"
	"github.com/lennylabs/lenny/pkg/quota/quotastore"
	"github.com/lennylabs/lenny/pkg/storage/erasurejob"
	"github.com/lennylabs/lenny/tests/testinfra/containers"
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
// spec: §12.8 (Lifecycle fence and drain)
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

// heldRestorer is a quotacheckpoint.CounterRestorer over a quotastore.Counter
// that holds the per-user restore of user until release is closed: it
// closes entered when that restore starts, and sets wrote once the inner
// Redis write has returned.
type heldRestorer struct {
	*quotastore.Counter
	user    string
	entered chan struct{}
	release chan struct{}
	wrote   atomic.Bool
}

func (r *heldRestorer) RestoreUserWindow(ctx context.Context, tenantID, userID string, period quota.ResetPeriod, at time.Time, v int64) (int64, error) {
	if userID != r.user {
		return r.Counter.RestoreUserWindow(ctx, tenantID, userID, period, at, v)
	}
	close(r.entered)
	<-r.release
	written, err := r.Counter.RestoreUserWindow(ctx, tenantID, userID, period, at, v)
	r.wrote.Store(err == nil)
	return written, err
}

// TestFailOpenRestoreHeldInsideItsFenceWritesBeforeTheErasureStarts runs a
// reconcile on a replica whose fail-open accumulator holds alice's hourly
// window, against Redis and the production migrations, and holds alice's
// Redis write after the reconcile's fence read has found her unrestricted.
// Meanwhile alice's erasure starts through erasurejob/pgstore.Store.Start,
// which waits on her user row until the held write returns, so the counter
// is written before the restriction commits. The job's QuotaStore deletion
// of her Redis counter, run here through the Redis counter and Postgres
// checkpoint backends that the job's quota eraser runs, in its order, then
// leaves no counter for her, and a second
// reconcile on the same replica, which reads the restriction, writes none
// and drops her window.
//
// spec: §12.8 (Lifecycle fence and drain)
// diagnosis: a failure means the restore's Redis write ran outside the
// transaction that holds the user's row under the fence read, so an erasure
// that starts after the read can commit and delete the user's counter
// before the write recreates it under the raw user id.
func TestFailOpenRestoreHeldInsideItsFenceWritesBeforeTheErasureStarts(t *testing.T) {
	ctx := context.Background()
	e := newErasureEnv(t)
	rd := containers.StartRedis(t, containers.RedisOptions{})
	counter := quotastore.New(rd.Client)
	qs := quotacheckpointpg.New(e.pg.Pool)

	const margin = 30 * time.Second
	now := time.Now().UTC()
	gw2 := quotafailopen.New()
	gw2.Record(e.tenant, "alice", quota.ResetHourly, now, 300)
	gw2.Record(e.tenant, "bob", quota.ResetHourly, now, 200)
	restorer := &heldRestorer{Counter: counter, user: "alice", entered: make(chan struct{}), release: make(chan struct{})}
	svc := &quotacheckpoint.Service{
		Store: qs, Reader: counter, Restorer: restorer, FailOpen: gw2,
		Now: func() time.Time { return now }, PipelineWaitMargin: margin,
	}

	reconciled := make(chan error, 1)
	go func() {
		_, err := svc.Reconcile(ctx, quotacheckpoint.ReconcileScope{TenantID: e.tenant})
		reconciled <- err
	}()
	select {
	case <-restorer.entered:
	case err := <-reconciled:
		t.Fatalf("Reconcile returned (%v) without restoring alice's window", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the reconcile never reached alice's restore")
	}

	type started struct {
		job        erasurejob.Job
		err        error
		afterWrite bool
	}
	startDone := make(chan started, 1)
	go func() {
		j, err := e.jobs.Start(ctx, e.job("erasure_held_"+e.tenant, "alice"))
		startDone <- started{job: j, err: err, afterWrite: restorer.wrote.Load()}
	}()
	awaitLockWaiter(t, ctx, e.pg, startDone)
	close(restorer.release)

	var st started
	select {
	case st = <-startDone:
	case <-time.After(30 * time.Second):
		t.Fatal("Start did not return after the held restore returned")
	}
	if st.err != nil {
		t.Fatalf("Start: %v", st.err)
	}
	if !st.afterWrite {
		t.Error("Start committed before the held restore wrote alice's counter")
	}
	if err := <-reconciled; err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if u := e.user(t, "alice"); !u.ProcessingRestricted {
		t.Fatalf("alice = %+v after Start, want her processing restricted", u)
	}
	if got, err := counter.Usage(ctx, e.tenant, "alice", quota.ResetHourly, now); err != nil || got != 300 {
		t.Fatalf("alice counter after the held restore = (%d, %v), want 300", got, err)
	}

	// The job's QuotaStore step deletes her Redis counter and checkpoint rows.
	if _, err := counter.DeleteByUser(ctx, e.tenant, "alice"); err != nil {
		t.Fatalf("QuotaStore Redis DeleteByUser: %v", err)
	}
	if _, err := qs.DeleteByUser(ctx, e.tenant, "alice"); err != nil {
		t.Fatalf("QuotaStore checkpoint DeleteByUser: %v", err)
	}

	// The second reconcile reads the restriction and writes no counter.
	svc.Restorer = counter
	if _, err := svc.Reconcile(ctx, quotacheckpoint.ReconcileScope{TenantID: e.tenant}); err != nil {
		t.Fatalf("second Reconcile: %v", err)
	}
	if got, err := counter.Usage(ctx, e.tenant, "alice", quota.ResetHourly, now); err != nil || got != 0 {
		t.Errorf("alice counter after the QuotaStore deletion and a second reconcile = (%d, %v), want 0", got, err)
	}
	if got := gw2.UserWindow(e.tenant, "alice", quota.ResetHourly, now); got != 0 {
		t.Errorf("gw-2 alice window = %d after a reconcile that read her restriction, want 0 (dropped)", got)
	}
	if got, err := counter.Usage(ctx, e.tenant, "bob", quota.ResetHourly, now); err != nil || got != 200 {
		t.Errorf("bob counter = (%d, %v), want 200 (bob was not erased)", got, err)
	}
}
