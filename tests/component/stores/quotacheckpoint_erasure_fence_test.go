//go:build component

// SPDX-License-Identifier: MIT

package stores_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	quotacheckpointpg "github.com/lennylabs/lenny/pkg/quota/quotacheckpoint/pgstore"
	"github.com/lennylabs/lenny/pkg/quota/quotastore"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
)

// completingReader is a quotacheckpoint.WindowReader that runs the end of
// alice's erasure the first time the pass reads her counter: the job's
// QuotaStore deletion of her checkpoint rows, then the job's completion
// through erasurejob/pgstore.Store.Complete, which clears her restriction.
// The pass has then read her counter before the deletion, and its write
// follows the completion.
type completingReader struct {
	t           *testing.T
	env         *erasureEnv
	quota       *quotacheckpointpg.Store
	jobID       string
	completedAt time.Time
	totals      map[string]int64
	done        bool
}

func (r *completingReader) Usage(ctx context.Context, tenantID, userID string, _ quota.ResetPeriod, _ time.Time) (int64, error) {
	if userID == "alice" && !r.done {
		r.done = true
		if _, err := r.quota.DeleteByUser(ctx, tenantID, userID); err != nil {
			r.t.Fatalf("QuotaStore DeleteByUser: %v", err)
		}
		job, err := r.env.jobs.Get(ctx, tenantID, r.jobID)
		if err != nil {
			r.t.Fatalf("Get job: %v", err)
		}
		if _, err := r.env.jobs.Complete(ctx, r.jobID, r.completedAt, job); err != nil {
			r.t.Fatalf("Complete: %v", err)
		}
	}
	return r.totals[userID], nil
}

func (r *completingReader) TenantRollupUsage(context.Context, string, quota.ResetPeriod, time.Time) (int64, error) {
	return r.totals[""], nil
}

type quotaFenceSubjects []quotacheckpoint.Subject

func (s quotaFenceSubjects) ListActiveSubjects(context.Context) ([]quotacheckpoint.Subject, error) {
	return []quotacheckpoint.Subject(s), nil
}

// TestPeriodicQuotaCheckpointAfterTheErasureJobCompletesLeavesNoRowForTheUser
// runs a periodic quota checkpoint pass on the production migrations whose
// reader reads alice's counter, then runs her erasure job's QuotaStore
// deletion and erasurejob/pgstore.Store.Complete, which clears her
// processing restriction, before the pass writes. The pass writes no
// per-user row for alice, and it writes bob's row and the tenant rollup. A
// later pass that starts more than one pipeline wait margin after the
// completion writes alice's row again.
//
// spec: §12.8 (Lifecycle fence and drain), §12.8 (Processing restriction during erasure (GDPR Article 18)), §11.2
// diagnosis: a failure means a periodic quota checkpoint pass that read an
// erased user's counter before the erasure deleted the user's quota rows,
// and that wrote after the job completed, recreated a row keyed to the
// erased user's id; or that the check skips a user well past the margin.
func TestPeriodicQuotaCheckpointAfterTheErasureJobCompletesLeavesNoRowForTheUser(t *testing.T) {
	ctx := context.Background()
	e := newErasureEnv(t)
	qs := quotacheckpointpg.New(e.pg.Pool)

	const margin = 30 * time.Second
	passStart := erasureAt.Add(time.Hour)
	label, err := quotastore.WindowLabel(quota.ResetHourly, passStart)
	if err != nil {
		t.Fatalf("WindowLabel: %v", err)
	}
	// An earlier pass checkpointed alice before her erasure started.
	if err := qs.Write(ctx, []quotacheckpoint.Row{
		{TenantID: e.tenant, Scope: quotacheckpoint.ScopeUser, SubjectID: "alice", Period: string(quota.ResetHourly), WindowLabel: label, TokenTotal: 40},
	}); err != nil {
		t.Fatalf("seed Write: %v", err)
	}
	j := e.start(t, "erasure_q_"+e.tenant, "alice")

	reader := &completingReader{
		t: t, env: e, quota: qs, jobID: j.ID,
		// The job completes two seconds after the pass started.
		completedAt: passStart.Add(2 * time.Second),
		totals:      map[string]int64{"alice": 100, "bob": 50, "": 150},
	}
	pass := func(start time.Time) {
		svc := &quotacheckpoint.Service{
			Store:    qs,
			Subjects: quotaFenceSubjects{{TenantID: e.tenant, UserID: "alice"}, {TenantID: e.tenant, UserID: "bob"}},
			Periods: quotacheckpoint.PeriodResolverFunc(func(context.Context, string) (quota.ResetPeriod, error) {
				return quota.ResetHourly, nil
			}),
			Reader:             reader,
			Now:                func() time.Time { return start },
			PipelineWaitMargin: margin,
		}
		svc.Checkpoint(ctx)
	}

	pass(passStart)
	if !reader.done {
		t.Fatal("the pass never read alice's counter, so the erasure did not complete during it")
	}
	if u := e.user(t, "alice"); u.ProcessingRestricted {
		t.Fatalf("alice = %+v after Complete, want the restriction cleared", u)
	}
	if c := quotaRowCount(t, ctx, e, quotacheckpoint.ScopeUser, "alice"); c != 0 {
		t.Errorf("alice rows after a pass whose write follows her erasure's completion = %d, want 0", c)
	}
	if c := quotaRowCount(t, ctx, e, quotacheckpoint.ScopeUser, "bob"); c != 1 {
		t.Errorf("bob rows = %d, want 1 (bob was not erased)", c)
	}
	if c := quotaRowCount(t, ctx, e, quotacheckpoint.ScopeTenant, ""); c != 1 {
		t.Errorf("tenant rollup rows = %d, want 1 (the rollup names no user)", c)
	}

	// A pass that starts more than one margin after the completion writes
	// the row of a user id that is active again.
	pass(reader.completedAt.Add(margin + time.Second))
	if c := quotaRowCount(t, ctx, e, quotacheckpoint.ScopeUser, "alice"); c != 1 {
		t.Errorf("alice rows after a pass that started one margin plus one second after the completion = %d, want 1", c)
	}
}

// quotaRowCount counts the token_usage_checkpoint rows of the env's tenant
// for (scope, subject).
func quotaRowCount(t *testing.T, ctx context.Context, e *erasureEnv, scope, subject string) int {
	t.Helper()
	var n int
	if err := pgtenant.InTx(ctx, e.pg.Pool, e.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT count(*) FROM token_usage_checkpoint WHERE tenant_id = $1 AND scope = $2 AND subject_id = $3`,
			e.tenant, scope, subject).Scan(&n)
	}); err != nil {
		t.Fatalf("count quota rows: %v", err)
	}
	return n
}
