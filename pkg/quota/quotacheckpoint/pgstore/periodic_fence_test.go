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

// erasingReader is a quotacheckpoint.WindowReader that runs one step of user
// erasure the first time the pass reads erased's counter: it sets the user's
// processing restriction and deletes the user's checkpoint rows, as the
// erasure job's initiation and its QuotaStore step do. The pass has then read
// the counter before the deletion, and its write follows the erasure.
type erasingReader struct {
	t      *testing.T
	pool   *pgxpool.Pool
	store  *pgstore.Store
	tenant string
	erased string
	totals map[string]int64
	done   bool
}

func (r *erasingReader) Usage(ctx context.Context, tenantID, userID string, _ quota.ResetPeriod, _ time.Time) (int64, error) {
	if tenantID == r.tenant && userID == r.erased && !r.done {
		r.done = true
		setProcessingRestricted(r.t, ctx, r.pool, tenantID, userID)
		if _, err := r.store.DeleteByUser(ctx, tenantID, userID); err != nil {
			r.t.Fatalf("DeleteByUser: %v", err)
		}
	}
	return r.totals[userID], nil
}

func (r *erasingReader) TenantRollupUsage(context.Context, string, quota.ResetPeriod, time.Time) (int64, error) {
	return r.totals[""], nil
}

type fixedSubjects []quotacheckpoint.Subject

func (f fixedSubjects) ListActiveSubjects(context.Context) ([]quotacheckpoint.Subject, error) {
	return []quotacheckpoint.Subject(f), nil
}

// TestPeriodicCheckpointAfterErasureLeavesNoQuotaRowForTheUser pins the fence
// on the periodic quota checkpoint against the Postgres store: a pass that
// read alice's counter before her erasure deleted her checkpoint rows, and
// whose write follows the erasure, writes no row for alice, while it writes
// bob's row (not restricted), carol's row (no user row, so no marker), and the
// per-tenant rollup. The final checkpoint of the terminal pipeline, which
// writes through Write, is not fenced. A fenced write that runs while a
// transaction setting a user's restriction holds the user row waits for that
// transaction, reads the committed restriction, and skips the user. A failed
// marker read fails the tenant's write and writes none of its rows.
//
// spec: §12.8 (Lifecycle fence and drain), §11.2
func TestPeriodicCheckpointAfterErasureLeavesNoQuotaRowForTheUser(t *testing.T) {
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
	insertUser(t, ctx, pool, "acme", "alice")
	insertUser(t, ctx, pool, "acme", "bob")

	now := time.Date(2026, 6, 8, 14, 30, 0, 0, time.UTC)
	label, err := quotastore.WindowLabel(quota.ResetHourly, now)
	if err != nil {
		t.Fatalf("WindowLabel: %v", err)
	}
	store := pgstore.New(pool)
	// An earlier pass checkpointed alice before her erasure started.
	if err := store.Write(ctx, []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice", Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 40},
	}); err != nil {
		t.Fatalf("seed Write: %v", err)
	}

	reader := &erasingReader{
		t: t, pool: pool, store: store, tenant: "acme", erased: "alice",
		totals: map[string]int64{"alice": 100, "bob": 50, "carol": 25, "": 175},
	}
	svc := &quotacheckpoint.Service{
		Store: store,
		Subjects: fixedSubjects{
			{TenantID: "acme", UserID: "alice"},
			{TenantID: "acme", UserID: "bob"},
			{TenantID: "acme", UserID: "carol"},
		},
		Periods: quotacheckpoint.PeriodResolverFunc(func(context.Context, string) (quota.ResetPeriod, error) {
			return quota.ResetHourly, nil
		}),
		Reader: reader,
		Now:    func() time.Time { return now },
	}
	svc.Checkpoint(ctx)

	if !reader.done {
		t.Fatal("the pass never read alice's counter, so the erasure did not run")
	}
	if c := countRows(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, "alice"); c != 0 {
		t.Errorf("alice rows after a pass whose write follows her erasure = %d, want 0", c)
	}
	if c := countRows(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, "bob"); c != 1 {
		t.Errorf("bob rows = %d, want 1 (bob is not restricted)", c)
	}
	if c := countRows(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, "carol"); c != 1 {
		t.Errorf("carol rows = %d, want 1 (a user with no user row carries no marker)", c)
	}
	if c := countRows(t, ctx, pool, "acme", quotacheckpoint.ScopeTenant, ""); c != 1 {
		t.Errorf("tenant rollup rows = %d, want 1 (the rollup names no user)", c)
	}

	// The final checkpoint of the terminal pipeline writes through Write,
	// which does not read the marker.
	if err := svc.CheckpointSubject(ctx, "acme", "alice"); err != nil {
		t.Fatalf("CheckpointSubject: %v", err)
	}
	if c := countRows(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, "alice"); c != 1 {
		t.Errorf("alice rows after the final checkpoint = %d, want 1 (the final checkpoint is not fenced)", c)
	}

	// The marker read takes a shared row lock: a write that starts while
	// the erasure's restriction transaction holds bob's user row waits for
	// it, then reads the committed restriction and skips bob.
	assertFencedWriteWaitsForTheRestriction(t, ctx, pool, store, "acme", "bob", label)
	if got := tokenTotal(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, "bob"); got != 50 {
		t.Errorf("bob total after a write that waited on his restriction = %d, want 50 (skipped)", got)
	}

	// A failed marker read fails the tenant's whole write: with the users
	// table gone, neither bob's new total nor the rollup is written.
	if _, err := pool.Exec(ctx, `DROP TABLE users`); err != nil {
		t.Fatalf("drop users: %v", err)
	}
	err = store.WriteUnlessRestricted(ctx, []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeTenant, SubjectID: "", Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 999},
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "bob", Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 999},
	}, now)
	if err == nil {
		t.Fatal("WriteUnlessRestricted with a failing marker read = nil, want an error")
	}
	if got := tokenTotal(t, ctx, pool, "acme", quotacheckpoint.ScopeUser, "bob"); got != 50 {
		t.Errorf("bob total after a failed marker read = %d, want 50 (nothing written)", got)
	}
	if got := tokenTotal(t, ctx, pool, "acme", quotacheckpoint.ScopeTenant, ""); got != 175 {
		t.Errorf("rollup total after a failed marker read = %d, want 175 (nothing written)", got)
	}
}

// assertFencedWriteWaitsForTheRestriction opens a transaction that locks
// subject's user row FOR UPDATE and sets processing_restricted, as
// SetErasureRestrictionTx does, starts a WriteUnlessRestricted of a new total
// for subject, waits until Postgres reports a backend waiting on a lock,
// commits the restriction, and waits for the write to return. It fails the
// test when the write returns before the commit or never waits.
func assertFencedWriteWaitsForTheRestriction(t *testing.T, ctx context.Context, pool *pgxpool.Pool, store *pgstore.Store, tenantID, subject, label string) {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin the restriction transaction: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.current_tenant', $1, true)`, tenantID); err != nil {
		t.Fatalf("set the tenant of the restriction transaction: %v", err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE tenant_id = $1 AND subject = $2 FOR UPDATE`, tenantID, subject); err != nil {
		t.Fatalf("lock the user row: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET processing_restricted = true, erasure_job_id = 'job-2' WHERE tenant_id = $1 AND subject = $2`,
		tenantID, subject); err != nil {
		t.Fatalf("restrict the user: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- store.WriteUnlessRestricted(ctx, []quotacheckpoint.Row{
			{TenantID: tenantID, Scope: quotacheckpoint.ScopeUser, SubjectID: subject, Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 77},
		}, time.Now())
	}()

	waitDeadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("WriteUnlessRestricted returned (%v) while the restriction transaction held the user row, want it to wait", err)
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
		t.Fatalf("commit the restriction: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("WriteUnlessRestricted after the restriction committed: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("WriteUnlessRestricted did not return after the restriction committed")
	}
}

func insertUser(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenantID, subject string) {
	t.Helper()
	if err := pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO users (tenant_id, subject) VALUES ($1, $2)`, tenantID, subject)
		return err
	}); err != nil {
		t.Fatalf("insert user %s/%s: %v", tenantID, subject, err)
	}
}

func setProcessingRestricted(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenantID, subject string) {
	t.Helper()
	if err := pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE users SET processing_restricted = true, erasure_job_id = 'job-1'
			 WHERE tenant_id = $1 AND subject = $2`, tenantID, subject)
		return err
	}); err != nil {
		t.Fatalf("restrict user %s/%s: %v", tenantID, subject, err)
	}
}

func tokenTotal(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenantID, scope, subject string) int64 {
	t.Helper()
	var total int64
	if err := pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT token_total FROM token_usage_checkpoint
			 WHERE tenant_id = $1 AND scope = $2 AND subject_id = $3`,
			tenantID, scope, subject).Scan(&total)
	}); err != nil {
		t.Fatalf("tokenTotal %s/%s/%s: %v", tenantID, scope, subject, err)
	}
	return total
}
