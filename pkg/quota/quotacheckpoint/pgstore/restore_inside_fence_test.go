// SPDX-License-Identifier: MIT

package pgstore_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint/pgstore"
	embpostgres "github.com/lennylabs/lenny/tests/testinfra/embpg"
)

// TestRestoreRunsInsideTheFenceTransactionWhileItHoldsTheUserRow pins the
// order of the restore against the Postgres store. For a user the fence
// clears, RestoreUnlessFenced calls the restore while its transaction holds
// the user row FOR SHARE: a SELECT ... FOR UPDATE of the row from another
// connection, the lock erasurejob/pgstore.Store.Start and Complete take,
// waits until the restore returns, and a FOR SHARE read, the lock the
// creation fence takes, does not wait. A restore error ends the transaction,
// is returned unwrapped, and releases the row. A user whose processing is
// restricted gets no restore call.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestRestoreRunsInsideTheFenceTransactionWhileItHoldsTheUserRow(t *testing.T) {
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

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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
	for _, u := range []string{"alice", "bob", "carol"} {
		insertUser(t, ctx, pool, "acme", u)
	}
	setProcessingRestricted(t, ctx, pool, "acme", "carol")
	store := pgstore.New(pool)
	since := time.Date(2026, 6, 8, 13, 59, 30, 0, time.UTC)

	// alice: the restore holds her row until it returns.
	entered := make(chan struct{})
	release := make(chan struct{})
	var restoreReturned atomic.Bool
	type verdict struct {
		fenced bool
		err    error
	}
	restoreDone := make(chan verdict, 1)
	go func() {
		fenced, err := store.RestoreUnlessFenced(ctx, "acme", "alice", since, func(context.Context) error {
			close(entered)
			<-release
			restoreReturned.Store(true)
			return nil
		})
		restoreDone <- verdict{fenced, err}
	}()
	select {
	case <-entered:
	case v := <-restoreDone:
		t.Fatalf("RestoreUnlessFenced for alice returned (%v, %v) without calling the restore", v.fenced, v.err)
	case <-time.After(20 * time.Second):
		t.Fatal("RestoreUnlessFenced never called the restore for alice")
	}

	// A FOR SHARE read of the row, as the creation fence takes, does not wait.
	if err := lockUserRow(ctx, pool, "acme", "alice", "FOR SHARE"); err != nil {
		t.Fatalf("FOR SHARE read of alice's row while the restore runs: %v", err)
	}

	// A FOR UPDATE of the row waits for the restore.
	lockDone := make(chan bool, 1)
	lockErr := make(chan error, 1)
	go func() {
		err := lockUserRow(ctx, pool, "acme", "alice", "FOR UPDATE")
		afterRestore := restoreReturned.Load()
		lockErr <- err
		lockDone <- afterRestore
	}()
	waitForLockWait(t, ctx, pool, "%FOR UPDATE%", lockErr)
	close(release)
	select {
	case err := <-lockErr:
		if err != nil {
			t.Fatalf("FOR UPDATE of alice's row: %v", err)
		}
		if !<-lockDone {
			t.Error("the FOR UPDATE of alice's row was granted before the restore returned")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the FOR UPDATE of alice's row was not granted after the restore returned")
	}
	if v := <-restoreDone; v.err != nil || v.fenced {
		t.Fatalf("RestoreUnlessFenced for alice = (%v, %v), want (false, nil)", v.fenced, v.err)
	}

	// bob: a restore error ends the transaction and is returned unwrapped.
	errRedis := errors.New("redis: i/o timeout")
	fenced, err := store.RestoreUnlessFenced(ctx, "acme", "bob", since, func(context.Context) error { return errRedis })
	if !errors.Is(err, errRedis) || err.Error() != errRedis.Error() || fenced {
		t.Errorf("RestoreUnlessFenced with a failing restore = (%v, %v), want (false, the restore's error unwrapped)", fenced, err)
	}
	lockCtx, lockCancel := context.WithTimeout(ctx, 5*time.Second)
	if err := lockUserRow(lockCtx, pool, "acme", "bob", "FOR UPDATE NOWAIT"); err != nil {
		t.Errorf("FOR UPDATE NOWAIT of bob's row after the failed restore: %v, want the row released", err)
	}
	lockCancel()

	// carol: her processing is restricted, so no restore runs.
	ran := false
	fenced, err = store.RestoreUnlessFenced(ctx, "acme", "carol", since, func(context.Context) error {
		ran = true
		return nil
	})
	if err != nil || !fenced || ran {
		t.Errorf("RestoreUnlessFenced for a restricted user = (%v, %v), restore ran %v, want (true, nil) and no restore", fenced, err, ran)
	}
}

// lockUserRow locks the user row of (tenantID, subject) with the given
// locking clause in its own transaction under the tenant's RLS context, and
// commits.
func lockUserRow(ctx context.Context, pool *pgxpool.Pool, tenantID, subject, clause string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.current_tenant', $1, true)`, tenantID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE tenant_id = $1 AND subject = $2 `+clause, tenantID, subject); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// waitForLockWait polls pg_stat_activity until a backend whose query
// matches pattern waits on a lock. It fails the test when early receives
// first, which means the statement finished without waiting.
func waitForLockWait(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pattern string, early <-chan error) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case err := <-early:
			t.Fatalf("the statement matching %q finished (%v) without waiting on the row lock", pattern, err)
		default:
		}
		var waiting int
		if err := pool.QueryRow(ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE $1`, pattern).Scan(&waiting); err != nil {
			t.Fatalf("read pg_stat_activity: %v", err)
		}
		if waiting > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no statement matching %q waited on the row lock", pattern)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
