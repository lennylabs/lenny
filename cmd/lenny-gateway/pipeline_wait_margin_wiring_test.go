// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	apisession "github.com/lennylabs/lenny/pkg/api/v1/session"
	"github.com/lennylabs/lenny/pkg/clockinject"
	"github.com/lennylabs/lenny/pkg/gateway/api/admin"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/quota/quotastore"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/storage/retentiongc"
)

// TestPipelineWaitMarginFlagDefaultsToThirtySecondsAndLeavesTheBudgetAlone
// pins the composition root's pipeline wait margin: buildPersistenceStores
// reads --terminal-pipeline-wait-margin, 30 s by default, and the margin does
// not change the terminal pipeline budget the session store, the retention
// collector, and the session server read.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestPipelineWaitMarginFlagDefaultsToThirtySecondsAndLeavesTheBudgetAlone(t *testing.T) {
	def := flagPostureWiring(t)
	if def.pipelineWaitMargin != 30*time.Second {
		t.Errorf("default margin = %v, want 30s", def.pipelineWaitMargin)
	}
	set := flagPostureWiring(t, "--terminal-pipeline-wait-margin=45s")
	if set.pipelineWaitMargin != 45*time.Second {
		t.Errorf("configured margin = %v, want 45s", set.pipelineWaitMargin)
	}
	if set.postTerminalCap != def.postTerminalCap {
		t.Errorf("budget with a margin = %v, without = %v; want the margin to leave the budget alone", set.postTerminalCap, def.postTerminalCap)
	}
}

// TestValidatePipelineWaitMarginRefusesANegativeOrOverBudgetMargin pins the
// startup check: a negative --terminal-pipeline-wait-margin, one greater than
// the terminal pipeline budget (a value in the wrong unit, such as 720h,
// included), and one whose sum with the budget overflows, are refused, and
// zero, a positive margin, and a margin equal to the budget are accepted. The
// default margin is refused with a budget shorter than it, and the refusal
// names the budget and the flags that set it.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestValidatePipelineWaitMarginRefusesANegativeOrOverBudgetMargin(t *testing.T) {
	const budget = 330 * time.Second
	for _, d := range []time.Duration{-time.Nanosecond, budget + time.Nanosecond, 720 * time.Hour, time.Duration(math.MaxInt64)} {
		if err := validatePipelineWaitMargin(d, budget); err == nil {
			t.Errorf("validatePipelineWaitMargin(%v) = nil, want an error", d)
		}
	}
	for _, d := range []time.Duration{0, 30 * time.Second, budget} {
		if err := validatePipelineWaitMargin(d, budget); err != nil {
			t.Errorf("validatePipelineWaitMargin(%v) = %v, want nil", d, err)
		}
	}
	huge := time.Duration(math.MaxInt64/2) + time.Second
	if err := validatePipelineWaitMargin(huge, huge); err == nil {
		t.Errorf("validatePipelineWaitMargin(%v, %v) = nil, want the overflow refused", huge, huge)
	}
	err := validatePipelineWaitMargin(admin.DefaultPipelineWaitMargin, 10*time.Second)
	if err == nil {
		t.Fatal("the default margin with a 10s budget = nil, want an error")
	}
	for _, want := range []string{"10s", "--workspace-seal-max-duration-seconds", "--stream-failure-report-timeout", "30s"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}
}

// TestErasureAndTenantDeletionWaitTheBudgetPlusTheMargin pins where the
// margin applies: a terminal session with no pipeline mark whose budget has
// elapsed but whose budget plus margin has not still holds the erasure
// pipeline gate and the tenant-deletion terminator, while the retention
// collector, which reads the budget alone, already collects it; once the
// budget plus the margin has elapsed neither the gate nor the terminator
// holds it; and a negative margin fails both closed with
// ErrPipelineWaitMarginInvalid.
//
// spec: §12.8 (Lifecycle fence and drain), §7.1 (Pipeline-pending session)
func TestErasureAndTenantDeletionWaitTheBudgetPlusTheMargin(t *testing.T) {
	ctx := context.Background()
	w := memoryPostureWiring(t)
	seedTenantUser(t, w, "acme", "alice@acme.com")
	w.sessionSrv = sessionserver.New(w.sessions, sessionserver.Options{DevTenantHeader: true, DefaultRetention: time.Second})
	t.Cleanup(w.sessionSrv.Close)
	if w.pipelineWaitMargin <= 0 {
		t.Fatalf("margin = %v, want the positive default", w.pipelineWaitMargin)
	}
	now := clockinject.Now()
	ended := now.Add(-w.postTerminalCap - w.pipelineWaitMargin/2)
	if err := w.sessions.Create(ctx, sessionstore.Session{
		ID: "sess-late", TenantID: "acme", UserID: "alice@acme.com", State: apisession.StateCompleted,
		PodAssignment: "pod-a", TerminatedAt: ended, RetentionExpiresAt: now.Add(-time.Second),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	term := func() tenantSessionTerminator {
		return w.newTenantSessionTerminator(&sleepyDrainTerminator{}, nil, time.Second)
	}

	if ids, err := w.erasurePipelineGate()(ctx, "acme", "alice@acme.com"); err != nil || len(ids) != 1 {
		t.Errorf("erasure gate inside the margin = (%v, %v), want the session", ids, err)
	}
	if err := term().TerminateTenantSessions(ctx, "acme"); err == nil {
		t.Error("tenant terminator inside the margin = nil, want the terminal pipeline wait")
	}
	arts := &countingArtifacts{}
	c := retentiongc.New(w.sessions, retentiongc.StaticTenants{"acme"}, []retentiongc.Artifact{arts.artifact()}, w.retentionGCOptions(time.Minute))
	if n, err := c.Tick(ctx, clockinject.Now()); err != nil || n != 1 {
		t.Errorf("retention past the budget = (%d, %v), want the row collected, because the margin extends the erasure and tenant-deletion wait alone", n, err)
	}

	margin := w.pipelineWaitMargin
	w.pipelineWaitMargin = -time.Second
	if _, err := w.erasurePipelineGate()(ctx, "acme", "alice@acme.com"); !errors.Is(err, admin.ErrPipelineWaitMarginInvalid) {
		t.Errorf("erasure gate with a negative margin = %v, want ErrPipelineWaitMarginInvalid", err)
	}
	if err := term().TerminateTenantSessions(ctx, "acme"); !errors.Is(err, admin.ErrPipelineWaitMarginInvalid) {
		t.Errorf("tenant terminator with a negative margin = %v, want ErrPipelineWaitMarginInvalid", err)
	}

	w.pipelineWaitMargin = margin / 4
	if ids, err := w.erasurePipelineGate()(ctx, "acme", "alice@acme.com"); err != nil || len(ids) != 0 {
		t.Errorf("erasure gate past the budget plus the margin = (%v, %v), want none", ids, err)
	}
	if err := term().TerminateTenantSessions(ctx, "acme"); err != nil {
		t.Errorf("tenant terminator past the budget plus the margin = %v, want nil", err)
	}
}

// TestQuotaCheckpointServiceReceivesThePipelineWaitMargin pins the wiring of
// the periodic quota checkpoint's completed-erasure check: buildQuotaCheckpoint
// hands the quota checkpoint service the margin --terminal-pipeline-wait-margin
// sets, 30 s by default, which the service subtracts from its pass start.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestQuotaCheckpointServiceReceivesThePipelineWaitMargin(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want time.Duration
	}{
		{nil, admin.DefaultPipelineWaitMargin},
		{[]string{"--terminal-pipeline-wait-margin=45s"}, 45 * time.Second},
	} {
		w := flagPostureWiring(t, tc.args...)
		w.pgPool = lazyPool(t)
		w.quotaCounter = quotastore.New(nil)
		w.buildQuotaCheckpoint()
		if w.quotaCheckpointSvc == nil {
			t.Fatalf("args %v: no quota checkpoint service, want one over the counter, the pool, and the session store", tc.args)
		}
		if got := w.quotaCheckpointSvc.PipelineWaitMargin; got != tc.want {
			t.Errorf("args %v: service margin = %v, want %v", tc.args, got, tc.want)
		}
	}
}
