// SPDX-License-Identifier: MIT

// Package pgstore is the Postgres-backed quotacheckpoint.Store: the §11.2
// durable checkpoint of the Redis token-usage counters. It persists each
// window total to the token_usage_checkpoint table so the §11.2
// reconstruction and the §24.6 operator reconcile can restore the counters
// via the MAX rule on Redis recovery.
//
// checkpoint_at is stamped server-side with clock_timestamp() rather than
// a client-supplied value so a future staleness sweep compares against the
// database clock.
//
// spec: §11.2; §24.6.
package pgstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
)

// Store is the Postgres-backed quotacheckpoint.Store. Construct with New.
type Store struct {
	pool *pgxpool.Pool
}

// New returns a Store backed by pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

var _ quotacheckpoint.Store = (*Store)(nil)

// Write upserts each checkpoint row. Rows are grouped by tenant so each
// tenant's writes run under its own RLS transaction. On conflict only
// token_total and checkpoint_at are updated (checkpoint_at from
// clock_timestamp()).
func (s *Store) Write(ctx context.Context, rows []quotacheckpoint.Row) error {
	if len(rows) == 0 {
		return nil
	}
	byTenant := make(map[string][]quotacheckpoint.Row)
	for _, r := range rows {
		byTenant[r.TenantID] = append(byTenant[r.TenantID], r)
	}
	for tenantID, trows := range byTenant {
		if err := pgtenant.InTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
			for _, r := range trows {
				if err := upsertRow(ctx, tx, r); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// readUserRestrictedSQL reads the processing-restriction marker of one user
// row FOR SHARE, the lock the session creation fence takes: it conflicts
// with the FOR UPDATE that setting and clearing the marker take, so the
// read and a marker write serialize.
const readUserRestrictedSQL = `SELECT processing_restricted FROM users WHERE tenant_id = $1 AND subject = $2 FOR SHARE`

// readCompletedErasureSQL reports whether the user has an erasure job that
// completed at or after a time. It runs after readUserRestrictedSQL in the
// same READ COMMITTED transaction. erasurejob/pgstore.Store.Complete writes
// the job row and then locks the user row FOR UPDATE before it clears the
// restriction, so a FOR SHARE read that runs while a Complete is open either
// reads the restriction still set or blocks until Complete commits, and this
// statement's snapshot, taken after that read returns, then includes the job
// row Complete wrote. A user with no user row takes no lock, so the
// ordering holds only for a user with a row; Start refuses a user without
// one, and user erasure deletes no user row.
const readCompletedErasureSQL = `SELECT EXISTS (
    SELECT 1 FROM erasure_jobs
     WHERE tenant_id = $1 AND user_id = $2 AND status = 'completed' AND completed_at >= $3)`

// WriteUnlessRestricted upserts each checkpoint row as Write does, and skips
// each per-user row whose user row has processing_restricted set, or whose
// user has an erasure job with status completed and completed_at at or
// after completedSince. Each tenant's rows run in one RLS transaction on the
// pool, the Postgres primary, which reads a per-user row's user row FOR
// SHARE and then the user's completed erasure jobs before it writes that
// row. A user with no user row carries no marker, and the job read still
// applies to it. A failed marker or job read fails the tenant's transaction
// and is returned, so no row of that tenant is written. The per-tenant
// rollup row names no user and is written as before.
//
// spec: §12.8 (Lifecycle fence and drain); §11.2.
func (s *Store) WriteUnlessRestricted(ctx context.Context, rows []quotacheckpoint.Row, completedSince time.Time) error {
	if len(rows) == 0 {
		return nil
	}
	byTenant := make(map[string][]quotacheckpoint.Row)
	for _, r := range rows {
		byTenant[r.TenantID] = append(byTenant[r.TenantID], r)
	}
	for tenantID, trows := range byTenant {
		if err := pgtenant.InTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
			for _, r := range trows {
				if r.Scope == quotacheckpoint.ScopeUser {
					restricted, err := userRestricted(ctx, tx, r.TenantID, r.SubjectID)
					if err != nil {
						return err
					}
					if restricted {
						continue
					}
					erased, err := completedErasureSince(ctx, tx, r.TenantID, r.SubjectID, completedSince)
					if err != nil {
						return err
					}
					if erased {
						continue
					}
				}
				if err := upsertRow(ctx, tx, r); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// RestoreUnlessFenced runs restore inside one RLS transaction of the tenant
// on the pool, the Postgres primary, unless the user is fenced. The
// transaction reads the user row of (tenantID, userID) FOR SHARE and then
// the user's completed erasure jobs, the reads WriteUnlessRestricted makes
// before it writes a per-user row, and reports the user fenced, running no
// restore, when processing_restricted is set or a job with status completed
// has completed_at at or after completedSince. Otherwise it calls restore
// while the shared lock is held and commits after restore returns, so
// erasurejob/pgstore.Store.Start and Complete, which lock the user row FOR
// UPDATE, wait for the Redis write. A user with no user row carries no
// marker and takes no lock, and the job read still applies to it. A failed
// read is returned with false and runs no restore; an error from restore
// rolls the transaction back and is returned unwrapped.
//
// spec: §12.8 (Lifecycle fence and drain); §12.4.
func (s *Store) RestoreUnlessFenced(ctx context.Context, tenantID, userID string, completedSince time.Time, restore func(context.Context) error) (bool, error) {
	var fenced bool
	if err := pgtenant.InTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		restricted, err := userRestricted(ctx, tx, tenantID, userID)
		if err != nil {
			return err
		}
		if restricted {
			fenced = true
			return nil
		}
		erased, err := completedErasureSince(ctx, tx, tenantID, userID, completedSince)
		if err != nil {
			return err
		}
		if erased {
			fenced = true
			return nil
		}
		return restore(ctx)
	}); err != nil {
		return false, err
	}
	return fenced, nil
}

// userRestricted reports whether the user row of (tenantID, userID) has
// processing_restricted set, read FOR SHARE on tx. A missing row reports
// false. The error names no user, because the user's erasure state is
// unknown when the read fails. spec: §12.8 (Lifecycle fence and drain).
func userRestricted(ctx context.Context, tx pgx.Tx, tenantID, userID string) (bool, error) {
	var restricted bool
	err := tx.QueryRow(ctx, readUserRestrictedSQL, tenantID, userID).Scan(&restricted)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("quotacheckpoint/pgstore: read the processing restriction of a user of tenant %q: %w", tenantID, err)
	}
	return restricted, nil
}

// completedErasureSince reports whether (tenantID, userID) has an erasure
// job with status completed whose completed_at is at or after since, read on
// tx after userRestricted. spec: §12.8 (Lifecycle fence and drain).
func completedErasureSince(ctx context.Context, tx pgx.Tx, tenantID, userID string, since time.Time) (bool, error) {
	var erased bool
	if err := tx.QueryRow(ctx, readCompletedErasureSQL, tenantID, userID, since).Scan(&erased); err != nil {
		return false, fmt.Errorf("quotacheckpoint/pgstore: read the completed erasure jobs of a user of tenant %q: %w", tenantID, err)
	}
	return erased, nil
}

// upsertRow writes one checkpoint row, replacing token_total and
// checkpoint_at on conflict.
func upsertRow(ctx context.Context, tx pgx.Tx, r quotacheckpoint.Row) error {
	if _, err := tx.Exec(ctx,
		`INSERT INTO token_usage_checkpoint
		     (tenant_id, scope, subject_id, period, window_label, token_total, checkpoint_at)
		 VALUES ($1, $2, $3, $4, $5, $6, clock_timestamp())
		 ON CONFLICT (tenant_id, scope, subject_id, period, window_label)
		 DO UPDATE SET token_total = EXCLUDED.token_total,
		               checkpoint_at = clock_timestamp()`,
		r.TenantID, r.Scope, r.SubjectID, r.Period, r.WindowLabel, r.TokenTotal); err != nil {
		return fmt.Errorf("quotacheckpoint/pgstore: upsert %s/%s tenant %q: %w", r.Scope, r.SubjectID, r.TenantID, err)
	}
	return nil
}

// AddTenantTotal atomically folds delta into the per-tenant rollup
// (scope='tenant', subject_id=”) token_total for one window and returns
// the resulting authoritative total. The INSERT … ON CONFLICT DO UPDATE
// runs in a single statement so concurrent reconciles from several gateway
// replicas serialize on the row rather than racing a read-modify-write; no
// replica's contribution is lost. A zero delta reads the current total
// (the §12.4 startup slice draw) while still materialising the
// row. It is the quotabudget.CheckpointAdder used by the
// in_memory_reconciled enforcement mode. spec: §12.4; §11.2.
func (s *Store) AddTenantTotal(ctx context.Context, tenantID, period, windowLabel string, delta int64) (int64, error) {
	var total int64
	if err := pgtenant.InTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`INSERT INTO token_usage_checkpoint
			     (tenant_id, scope, subject_id, period, window_label, token_total, checkpoint_at)
			 VALUES ($1, 'tenant', '', $2, $3, $4, clock_timestamp())
			 ON CONFLICT (tenant_id, scope, subject_id, period, window_label)
			 DO UPDATE SET token_total = token_usage_checkpoint.token_total + EXCLUDED.token_total,
			               checkpoint_at = clock_timestamp()
			 RETURNING token_total`,
			tenantID, period, windowLabel, delta).Scan(&total)
	}); err != nil {
		return 0, fmt.Errorf("quotacheckpoint/pgstore: add tenant total tenant %q period %q window %q: %w", tenantID, period, windowLabel, err)
	}
	return total, nil
}

// ListActive reads every checkpoint row across all tenants under the
// platform-admin __all__ sentinel, for the recovery reconstruction.
func (s *Store) ListActive(ctx context.Context) ([]quotacheckpoint.Row, error) {
	var out []quotacheckpoint.Row
	if err := pgtenant.InAllTenants(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT tenant_id, scope, subject_id, period, window_label, token_total, checkpoint_at
			 FROM token_usage_checkpoint`)
		if err != nil {
			return err
		}
		defer rows.Close()
		out, err = scanRows(rows)
		return err
	}); err != nil {
		return nil, fmt.Errorf("quotacheckpoint/pgstore: list active: %w", err)
	}
	return out, nil
}

// ListByTenant reads every checkpoint row for tenantID under its own RLS
// transaction, for a per-tenant reconcile.
func (s *Store) ListByTenant(ctx context.Context, tenantID string) ([]quotacheckpoint.Row, error) {
	var out []quotacheckpoint.Row
	if err := pgtenant.InTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT tenant_id, scope, subject_id, period, window_label, token_total, checkpoint_at
			 FROM token_usage_checkpoint WHERE tenant_id = $1`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		out, err = scanRows(rows)
		return err
	}); err != nil {
		return nil, fmt.Errorf("quotacheckpoint/pgstore: list tenant %q: %w", tenantID, err)
	}
	return out, nil
}

// DeleteByUser removes the per-user checkpoint rows for (tenantID, userID).
// The tenant rollup (scope='tenant') is not a per-user row and survives a
// single user's erasure. A subject with no rows is a no-op returning
// (0, nil). spec: §12.1; §12.8 step 6.
func (s *Store) DeleteByUser(ctx context.Context, tenantID, userID string) (int, error) {
	var deleted int
	if err := pgtenant.InTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM token_usage_checkpoint
			 WHERE tenant_id = $1 AND scope = 'user' AND subject_id = $2`,
			tenantID, userID)
		if err != nil {
			return err
		}
		deleted = int(tag.RowsAffected())
		return nil
	}); err != nil {
		return 0, fmt.Errorf("quotacheckpoint/pgstore: delete by user tenant=%q user=%q: %w", tenantID, userID, err)
	}
	return deleted, nil
}

// DeleteByTenant removes every checkpoint row for tenantID. RLS scopes the
// DELETE to the tenant; the returned count is the rows removed. spec:
// §12.1; §12.8 Phase 4.
func (s *Store) DeleteByTenant(ctx context.Context, tenantID string) (int, error) {
	var deleted int
	if err := pgtenant.InTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM token_usage_checkpoint WHERE tenant_id = $1`, tenantID)
		if err != nil {
			return err
		}
		deleted = int(tag.RowsAffected())
		return nil
	}); err != nil {
		return 0, fmt.Errorf("quotacheckpoint/pgstore: delete by tenant %q: %w", tenantID, err)
	}
	return deleted, nil
}

// scanRows reads a result set into Rows.
func scanRows(rows pgx.Rows) ([]quotacheckpoint.Row, error) {
	var out []quotacheckpoint.Row
	for rows.Next() {
		var r quotacheckpoint.Row
		if err := rows.Scan(&r.TenantID, &r.Scope, &r.SubjectID, &r.Period,
			&r.WindowLabel, &r.TokenTotal, &r.CheckpointAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
