// SPDX-License-Identifier: MIT

package pgstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint/pgstore"
	"github.com/lennylabs/lenny/pkg/quota/quotafailopen"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
	embpostgres "github.com/lennylabs/lenny/tests/testinfra/embpg"
)

// restoreCounter is a quotacheckpoint.WindowReader and CounterRestorer over
// a map keyed by user; the empty key is the tenant rollup. A restore raises
// a counter to the seed by the MAX rule.
type restoreCounter map[string]int64

func (c restoreCounter) Usage(_ context.Context, _, userID string, _ quota.ResetPeriod, _ time.Time) (int64, error) {
	return c[userID], nil
}

func (c restoreCounter) TenantRollupUsage(context.Context, string, quota.ResetPeriod, time.Time) (int64, error) {
	return c[""], nil
}

func (c restoreCounter) RestoreUserWindow(_ context.Context, _, userID string, _ quota.ResetPeriod, _ time.Time, v int64) (int64, error) {
	if v > c[userID] {
		c[userID] = v
	}
	return c[userID], nil
}

func (c restoreCounter) RestoreTenantRollupWindow(_ context.Context, _ string, _ quota.ResetPeriod, _ time.Time, v int64) (int64, error) {
	if v > c[""] {
		c[""] = v
	}
	return c[""], nil
}

// TestRestoreFenceReadsTheRestrictionAndTheCompletedErasureJobs pins the
// fence the restore from the fail-open accumulator reads against the
// Postgres store. With a 30-second pipeline wait margin and an hourly window
// that starts at W, a reconcile restores no fail-open window for a user
// whose processing is restricted, whose erasure job completed at W minus the
// margin (the boundary), at W minus 20 seconds (a replica whose clock is
// ahead of the job's by less than the margin), or within the window, nor
// for a user with no registry row whose job completed within the window,
// and it removes those windows from the accumulator. It restores the window
// of a user whose job completed one margin plus one second before W, of a
// user whose only job failed, of a user whose completed job belongs to
// another tenant, and the tenant rollup. A fence read that runs while a
// completion transaction, ordered as erasurejob/pgstore.Store.Complete
// orders it, holds the user row waits for it and then reports the user
// fenced. A failed job read returns an error.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestRestoreFenceReadsTheRestrictionAndTheCompletedErasureJobs(t *testing.T) {
	if testing.Short() {
		t.Skip("blocked: precondition not met: the test downloads the PostgreSQL bundle, which -short excludes")
	}
	pg := embpostgres.New(embpostgres.Config{
		DataDir:      t.TempDir(),
		Port:         0,
		Database:     "lenny",
		Username:     "lenny",
		Password:     "lenny",
		StartTimeout: 3 * time.Minute,
	})
	if err := pg.Start(); err != nil {
		t.Fatalf("embedded postgres Start: %v", err)
	}
	defer func() { _ = pg.Stop() }()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, pg.DSN())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	applyMigrations(
		t, ctx, pool,
		"0001_initial_schema.up.sql",
		"0002_rls_immutability_roles.up.sql",
		"0003_users.up.sql",
		"0009_user_processing_restriction.up.sql",
		"0042_erasure_jobs_processing_restriction_trigger.up.sql",
		"0119_token_usage_checkpoint.up.sql",
	)
	insertTenant(t, ctx, pool, "acme")
	insertTenant(t, ctx, pool, "globex")

	const margin = 30 * time.Second
	windowStart := time.Date(2026, 6, 8, 14, 0, 0, 0, time.UTC)
	now := windowStart.Add(30 * time.Minute)

	users := []string{"carol", "dave", "erin", "frank", "grace", "heidi", "judy", "mallory", "trent"}
	for _, u := range users {
		insertUser(t, ctx, pool, "acme", u)
	}
	insertUser(t, ctx, pool, "globex", "mallory")
	// carol: her erasure is running.
	setProcessingRestricted(t, ctx, pool, "acme", "carol")
	// dave: completed at the window start minus the margin, the boundary.
	insertErasureJob(t, ctx, pool, "acme", "job-dave", "dave", "completed", windowStart.Add(-margin))
	// erin: completed one margin plus one second before the window started.
	insertErasureJob(t, ctx, pool, "acme", "job-erin", "erin", "completed", windowStart.Add(-margin-time.Second))
	// frank: this replica's clock is ahead of the job's by less than the margin.
	insertErasureJob(t, ctx, pool, "acme", "job-frank", "frank", "completed", windowStart.Add(-20*time.Second))
	// grace: completed within the window.
	insertErasureJob(t, ctx, pool, "acme", "job-grace", "grace", "completed", windowStart.Add(10*time.Minute))
	// heidi: her only job failed.
	insertErasureJob(t, ctx, pool, "acme", "job-heidi", "heidi", "failed", windowStart.Add(10*time.Minute))
	// mallory: the completed job belongs to the globex user of the same id.
	insertErasureJob(t, ctx, pool, "globex", "job-mallory", "mallory", "completed", windowStart.Add(10*time.Minute))
	// oscar: no registry row, and a job that completed within the window.
	insertErasureJob(t, ctx, pool, "acme", "job-oscar", "oscar", "completed", windowStart.Add(time.Minute))

	store := pgstore.New(pool)
	acc := quotafailopen.New()
	for _, u := range append(users, "oscar") {
		acc.Record("acme", u, quota.ResetHourly, now, 100)
	}
	counter := restoreCounter{}
	svc := &quotacheckpoint.Service{
		Store:              store,
		Reader:             counter,
		Restorer:           counter,
		FailOpen:           acc,
		Now:                func() time.Time { return now },
		PipelineWaitMargin: margin,
	}
	if _, err := svc.Reconcile(ctx, quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	for _, tc := range []struct {
		user     string
		restored bool
		why      string
	}{
		{"carol", false, "her processing is restricted"},
		{"dave", false, "the job completed at the window start minus the margin"},
		{"erin", true, "the job completed one margin plus one second before the window started"},
		{"frank", false, "the replica's clock is ahead of the job's by less than the margin"},
		{"grace", false, "the job completed within the window"},
		{"heidi", true, "a failed job is not a completed erasure"},
		{"judy", true, "judy has no erasure job"},
		{"mallory", true, "the completed job belongs to another tenant"},
		{"oscar", false, "the job read applies to a user with no registry row"},
		{"trent", true, "trent has no erasure job"},
	} {
		_, got := counter[tc.user]
		if got != tc.restored {
			t.Errorf("%s restored = %v, want %v (%s)", tc.user, got, tc.restored, tc.why)
		}
		kept := acc.UserWindow("acme", tc.user, quota.ResetHourly, now) == 100
		if kept != tc.restored {
			t.Errorf("%s window kept in the accumulator = %v, want %v (%s)", tc.user, kept, tc.restored, tc.why)
		}
	}
	if got := counter[""]; got != 1000 {
		t.Errorf("tenant rollup = %d, want 1000 (the rollup names no user)", got)
	}

	// A completion in progress holds judy's user row: the fence read waits
	// for it, then reads the committed job, and reports judy fenced.
	assertRestoreFenceWaitsForTheCompletion(t, ctx, pool, store, "acme", "judy", windowStart.Add(5*time.Minute), windowStart.Add(-margin))

	// A failed job read returns an error and no verdict, and runs no restore.
	if _, err := pool.Exec(ctx, `DROP TABLE erasure_jobs`); err != nil {
		t.Fatalf("drop erasure_jobs: %v", err)
	}
	ran := false
	fenced, err := store.RestoreUnlessFenced(ctx, "acme", "trent", windowStart.Add(-margin), func(context.Context) error {
		ran = true
		return nil
	})
	if err == nil || fenced || ran {
		t.Errorf("RestoreUnlessFenced with a failing job read = (%v, %v), restore ran %v, want (false, an error) and no restore", fenced, err, ran)
	}
}

// assertRestoreFenceWaitsForTheCompletion restricts subject under an
// in-progress erasure job, then opens a transaction that records the job
// completed at completedAt and clears the restriction, in the order
// erasurejob/pgstore.Store.Complete uses (the job row, then the user row
// FOR UPDATE). While that transaction is open it starts a
// RestoreUnlessFenced of subject with the cutoff since, waits until Postgres
// reports a backend waiting on a lock, commits, and requires the call to
// report subject fenced without running its restore.
func assertRestoreFenceWaitsForTheCompletion(t *testing.T, ctx context.Context, pool *pgxpool.Pool, store *pgstore.Store, tenantID, subject string, completedAt, since time.Time) {
	t.Helper()
	jobID := "job-" + subject
	insertErasureJob(t, ctx, pool, tenantID, jobID, subject, "verifying", time.Time{})
	if err := pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE users SET processing_restricted = true, erasure_job_id = $3 WHERE tenant_id = $1 AND subject = $2`,
			tenantID, subject, jobID)
		return err
	}); err != nil {
		t.Fatalf("restrict %s: %v", subject, err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin the completion transaction: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.current_tenant', $1, true)`, tenantID); err != nil {
		t.Fatalf("set the tenant of the completion transaction: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE erasure_jobs SET status = 'completed', completed_at = $3 WHERE tenant_id = $1 AND id = $2`,
		tenantID, jobID, completedAt); err != nil {
		t.Fatalf("complete the job: %v", err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE tenant_id = $1 AND subject = $2 FOR UPDATE`, tenantID, subject); err != nil {
		t.Fatalf("lock the user row: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET processing_restricted = false, erasure_job_id = '' WHERE tenant_id = $1 AND subject = $2`,
		tenantID, subject); err != nil {
		t.Fatalf("clear the restriction: %v", err)
	}

	type verdict struct {
		fenced bool
		ran    bool
		err    error
	}
	done := make(chan verdict, 1)
	go func() {
		ran := false
		fenced, err := store.RestoreUnlessFenced(ctx, tenantID, subject, since, func(context.Context) error {
			ran = true
			return nil
		})
		done <- verdict{fenced, ran, err}
	}()

	waitDeadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case v := <-done:
			t.Fatalf("RestoreUnlessFenced returned (%v, %v) while the completion transaction held the user row, want it to wait", v.fenced, v.err)
		default:
		}
		var waiting int
		if err := pool.QueryRow(ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%processing_restricted FROM users%'`).Scan(&waiting); err != nil {
			t.Fatalf("read pg_stat_activity: %v", err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(waitDeadline) {
			t.Fatal("the fence read never waited on the user row lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit the completion: %v", err)
	}
	select {
	case v := <-done:
		if v.err != nil || !v.fenced || v.ran {
			t.Fatalf("RestoreUnlessFenced after the completion committed = (%v, %v), restore ran %v, want (true, nil) and no restore", v.fenced, v.err, v.ran)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("RestoreUnlessFenced did not return after the completion committed")
	}
}
