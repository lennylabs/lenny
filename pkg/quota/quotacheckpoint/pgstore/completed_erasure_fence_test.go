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
	"github.com/lennylabs/lenny/pkg/quota/quotastore"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
	embpostgres "github.com/lennylabs/lenny/tests/testinfra/embpg"
)

// staticReader is a quotacheckpoint.WindowReader over fixed totals keyed by
// user; the empty key is the tenant rollup.
type staticReader map[string]int64

func (r staticReader) Usage(_ context.Context, _, userID string, _ quota.ResetPeriod, _ time.Time) (int64, error) {
	return r[userID], nil
}

func (r staticReader) TenantRollupUsage(context.Context, string, quota.ResetPeriod, time.Time) (int64, error) {
	return r[""], nil
}

// TestPeriodicCheckpointSkipsAUserWhoseErasureCompletedWithinTheMarginOfThePassStart
// pins the completed-erasure check of the periodic quota checkpoint against
// the Postgres store. With a 30-second pipeline wait margin and a pass that
// starts at T, the pass writes no per-user row for a user whose erasure job
// completed at T minus the margin (the boundary), at T minus 20 seconds (a
// pass whose clock is ahead of the job's by less than the margin), or after
// T, nor for a user with no registry row whose job completed after T. It
// writes the row of a user whose job completed one margin plus one second
// before T, of a user whose only job failed, of a user whose completed job
// belongs to another tenant, and the tenant rollup. A fenced write that runs
// while a completion transaction, ordered as erasurejob/pgstore.Store.Complete
// orders it, holds the user row waits for it and then skips the user, whose
// restriction that transaction cleared. A failed job read fails the
// tenant's write.
//
// spec: §12.8 (Lifecycle fence and drain), §11.2
func TestPeriodicCheckpointSkipsAUserWhoseErasureCompletedWithinTheMarginOfThePassStart(t *testing.T) {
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
	passStart := time.Date(2026, 6, 8, 14, 30, 0, 0, time.UTC)
	label, err := quotastore.WindowLabel(quota.ResetHourly, passStart)
	if err != nil {
		t.Fatalf("WindowLabel: %v", err)
	}

	users := []string{"dave", "erin", "frank", "grace", "heidi", "judy", "mallory"}
	for _, u := range users {
		insertUser(t, ctx, pool, "acme", u)
	}
	insertUser(t, ctx, pool, "globex", "mallory")
	// dave: completed at the pass start minus the margin, the boundary.
	insertErasureJob(t, ctx, pool, "acme", "job-dave", "dave", "completed", passStart.Add(-margin))
	// erin: completed one margin plus one second before the pass started.
	insertErasureJob(t, ctx, pool, "acme", "job-erin", "erin", "completed", passStart.Add(-margin-time.Second))
	// frank: the pass's clock is ahead of the job's by less than the margin.
	insertErasureJob(t, ctx, pool, "acme", "job-frank", "frank", "completed", passStart.Add(-20*time.Second))
	// grace: completed after the pass started.
	insertErasureJob(t, ctx, pool, "acme", "job-grace", "grace", "completed", passStart.Add(5*time.Second))
	// heidi: her only job failed.
	insertErasureJob(t, ctx, pool, "acme", "job-heidi", "heidi", "failed", passStart)
	// mallory: the completed job belongs to the globex user of the same id.
	insertErasureJob(t, ctx, pool, "globex", "job-mallory", "mallory", "completed", passStart)
	// oscar: no registry row, and a job that completed after the pass started.
	insertErasureJob(t, ctx, pool, "acme", "job-oscar", "oscar", "completed", passStart.Add(time.Second))

	store := pgstore.New(pool)
	subjects := fixedSubjects{}
	totals := staticReader{"": 1000}
	for i, u := range append(users, "oscar") {
		subjects = append(subjects, quotacheckpoint.Subject{TenantID: "acme", UserID: u})
		totals[u] = int64(10 * (i + 1))
	}
	svc := &quotacheckpoint.Service{
		Store:    store,
		Subjects: subjects,
		Periods: quotacheckpoint.PeriodResolverFunc(func(context.Context, string) (quota.ResetPeriod, error) {
			return quota.ResetHourly, nil
		}),
		Reader:             totals,
		Now:                func() time.Time { return passStart },
		PipelineWaitMargin: margin,
	}
	svc.Checkpoint(ctx)

	for _, tc := range []struct {
		user string
		want int
		why  string
	}{
		{"dave", 0, "the job completed at the pass start minus the margin"},
		{"erin", 1, "the job completed one margin plus one second before the pass started"},
		{"frank", 0, "the pass's clock is ahead of the job's by less than the margin"},
		{"grace", 0, "the job completed after the pass started"},
		{"heidi", 1, "a failed job is not a completed erasure"},
		{"judy", 1, "judy has no erasure job"},
		{"mallory", 1, "the completed job belongs to another tenant"},
		{"oscar", 0, "the job read applies to a user with no registry row"},
	} {
		if c := countRows(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, tc.user); c != tc.want {
			t.Errorf("%s rows = %d, want %d (%s)", tc.user, c, tc.want, tc.why)
		}
	}
	if got := tokenTotal(t, ctx, pool, "acme", quotacheckpoint.ScopeTenant, ""); got != 1000 {
		t.Errorf("tenant rollup total = %d, want 1000 (the rollup names no user)", got)
	}

	// A completion in progress holds judy's user row: the fenced write waits
	// for it, then sees the cleared restriction and the committed job, and
	// skips judy.
	assertFencedWriteWaitsForTheCompletion(t, ctx, pool, store, "acme", "judy", label, passStart, margin)
	if got := tokenTotal(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, "judy"); got != totals["judy"] {
		t.Errorf("judy total after a write that waited on her erasure's completion = %d, want %d (skipped)", got, totals["judy"])
	}

	// A failed job read fails the tenant's whole write.
	if _, err := pool.Exec(ctx, `DROP TABLE erasure_jobs`); err != nil {
		t.Fatalf("drop erasure_jobs: %v", err)
	}
	err = store.WriteUnlessRestricted(ctx, []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeTenant, SubjectID: "", Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 9999},
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "erin", Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 9999},
	}, passStart.Add(-margin))
	if err == nil {
		t.Fatal("WriteUnlessRestricted with a failing job read = nil, want an error")
	}
	if got := tokenTotal(t, ctx, pool, "acme", quotacheckpoint.ScopeTenant, ""); got != 1000 {
		t.Errorf("rollup total after a failed job read = %d, want 1000 (nothing written)", got)
	}
}

// assertFencedWriteWaitsForTheCompletion restricts subject under an
// in-progress erasure job, then opens a transaction that records the job
// completed at passStart and clears the restriction, in the order
// erasurejob/pgstore.Store.Complete uses (the job row, then the user row
// FOR UPDATE). While that transaction is open it starts a
// WriteUnlessRestricted of a new total for subject with the cutoff
// passStart minus margin, waits until Postgres reports a backend waiting on
// a lock, commits, and waits for the write to return.
func assertFencedWriteWaitsForTheCompletion(t *testing.T, ctx context.Context, pool *pgxpool.Pool, store *pgstore.Store, tenantID, subject, label string, passStart time.Time, margin time.Duration) {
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
		tenantID, jobID, passStart); err != nil {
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

	done := make(chan error, 1)
	go func() {
		done <- store.WriteUnlessRestricted(ctx, []quotacheckpoint.Row{
			{TenantID: tenantID, Scope: quotacheckpoint.ScopeUser, SubjectID: subject, Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 7777},
		}, passStart.Add(-margin))
	}()

	waitDeadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("WriteUnlessRestricted returned (%v) while the completion transaction held the user row, want it to wait", err)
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
			t.Fatal("the fenced write never waited on the user row lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit the completion: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("WriteUnlessRestricted after the completion committed: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("WriteUnlessRestricted did not return after the completion committed")
	}
}

// insertErasureJob writes an erasure_jobs row with status and, when
// completedAt is not zero, completed_at.
func insertErasureJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenantID, id, userID, status string, completedAt time.Time) {
	t.Helper()
	var at any
	if !completedAt.IsZero() {
		at = completedAt
	}
	if err := pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO erasure_jobs (id, tenant_id, user_id, status, completed_at) VALUES ($1, $2, $3, $4, $5)`,
			id, tenantID, userID, status, at)
		return err
	}); err != nil {
		t.Fatalf("insert erasure job %s/%s: %v", tenantID, id, err)
	}
}
