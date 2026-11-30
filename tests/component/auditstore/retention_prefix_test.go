//go:build component

// SPDX-License-Identifier: MIT

package auditstore_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/audit/auditstore"
	"github.com/lennylabs/lenny/pkg/audit/integrity"
	"github.com/lennylabs/lenny/pkg/gateway/api/admin"
	"github.com/lennylabs/lenny/pkg/tenancy/tenantstore"
	"github.com/lennylabs/lenny/tests/testinfra/auditquery"
)

var (
	sweepOld    = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC) // older than sweepCutoff
	sweepRecent = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC) // inside the window
	sweepCutoff = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
)

// TestRetentionSweepLeavesNoHoleAfterTheFirstRowItKeeps pins decision 8 of
// change 0180 on PruneRetention and the forced drop. created_at is not
// monotonic in sequence_number, so row 3 is older than the cutoff while
// row 2 before it is not. The sweep deletes row 1 and keeps row 3, which
// lies after row 2, the first row it keeps; the chain still verifies, and
// the forced-drop statistics count the rows the forced drop deletes.
//
// spec: §16.4 (Logging), §11.7 (Audit Logging)
// diagnosis: the retention sweep deleted every row older than the cutoff,
// so it removed row 3 between rows 2 and 4 and broke the chain the
// verifiers check from the first ordinary row; or the forced-drop payload
// counted rows the drop keeps.
func TestRetentionSweepLeavesNoHoleAfterTheFirstRowItKeeps(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	for _, at := range []time.Time{sweepOld, sweepRecent, sweepOld, sweepRecent, sweepOld} {
		mustAppend(t, ctx, store, "acme", "session.created", at)
	}

	stats, err := store.RetentionWindowStats(ctx, "acme", sweepCutoff)
	if err != nil {
		t.Fatalf("RetentionWindowStats: %v", err)
	}
	if stats.Count != 1 {
		t.Errorf("forced-drop statistics count %d rows, want 1 (row 1 alone)", stats.Count)
	}
	n, err := store.PruneRetention(ctx, "acme", auditstore.PruneOptions{GeneralCutoff: sweepCutoff, Force: true})
	if err != nil {
		t.Fatalf("PruneRetention: %v", err)
	}
	if n != 1 {
		t.Fatalf("the sweep deleted %d rows, want 1", n)
	}
	if seqs := remainingSeqs(t, ctx, store, "acme"); !equalSeqs(seqs, []uint64{2, 3, 4, 5}) {
		t.Fatalf("remaining seqs = %v, want [2 3 4 5]: rows older than the cutoff after row 2 stay", seqs)
	}
	if res, err := store.Verify(ctx, "acme"); err != nil || res.Integrity != audit.ChainVerified {
		t.Fatalf("Verify after the sweep = %+v, %v; want verified", res, err)
	}

	// Once row 2 and row 4 age out, the next sweep deletes the prefix and
	// keeps the newest row, row 5, whatever its age (decision 10).
	later := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if n, err := store.PruneRetention(ctx, "acme", auditstore.PruneOptions{GeneralCutoff: later, Force: true}); err != nil || n != 3 {
		t.Fatalf("the later sweep deleted %d rows, %v; want 3", n, err)
	}
	if seqs := remainingSeqs(t, ctx, store, "acme"); !equalSeqs(seqs, []uint64{5}) {
		t.Fatalf("remaining seqs after the later sweep = %v, want [5], the newest row", seqs)
	}
}

// TestVerifiersPassAfterASweepThatKeepsGDPRRows pins decisions 3 and 8 of
// change 0180 on Store.Verify, the window check, and the §25.9 list. The
// sweep deletes rows 1 and 3 and keeps the gdpr.* row 2 and the recent
// row 4, whose prev_hash names the deleted row 3. Row 4 is the first row
// that is not gdpr.*, so the link checks start there, and no verifier
// reports a break (AUDIT-I10, AUDIT-I11). A row removed after the start
// still reads broken.
//
// spec: §11.7 (Audit Logging), §12.3 (Postgres HA Requirements), §16.4 (Logging)
// diagnosis: a verifier checked the link of row 4 to the row the sweep
// removed, or asserted the genesis sentinel on the oldest remaining row,
// so a lawful retention sweep read as a broken chain.
func TestVerifiersPassAfterASweepThatKeepsGDPRRows(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	router := admin.NewRouter(tenantstore.NewMemory(), admin.Options{
		Clock: func() time.Time { return sweepRecent.Add(time.Hour) },
	}).WithAuditLog(store)
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	mustAppend(t, ctx, store, "acme", "session.created", sweepOld)
	mustAppend(t, ctx, store, "acme", "gdpr.erasure_deadletter_redacted", sweepOld)
	mustAppend(t, ctx, store, "acme", "session.created", sweepOld)
	mustAppend(t, ctx, store, "acme", "session.created", sweepRecent)
	mustAppend(t, ctx, store, "acme", "session.created", sweepRecent)
	mustAppend(t, ctx, store, "acme", "session.created", sweepRecent)

	if n, err := store.PruneRetention(ctx, "acme", auditstore.PruneOptions{GeneralCutoff: sweepCutoff}); err != nil || n != 2 {
		t.Fatalf("PruneRetention deleted %d rows, %v; want 2", n, err)
	}
	if seqs := remainingSeqs(t, ctx, store, "acme"); !equalSeqs(seqs, []uint64{2, 4, 5, 6}) {
		t.Fatalf("remaining seqs = %v, want [2 4 5 6]", seqs)
	}

	if res, err := store.Verify(ctx, "acme"); err != nil || res.Integrity != audit.ChainVerified {
		t.Errorf("Verify after the sweep = %+v, %v; want verified", res, err)
	}
	results, err := integrity.CheckChainContinuityRecent(ctx, pg.Pool, pg.Pool, 1000)
	if err != nil {
		t.Fatalf("CheckChainContinuityRecent: %v", err)
	}
	if broken := integrity.FirstBroken(results); broken != nil {
		t.Errorf("window check after the sweep = %+v, want no broken chain", broken.Result)
	}
	chain := readSweptChain(t, router)
	if got, ok := chain.Integrity(4); !ok || got != "verified" {
		t.Errorf("the list after the sweep reads row 4, the start, %q (listed %v), want verified", got, ok)
	}
	if chain.Report.Broken != 0 {
		t.Errorf("the list after the sweep reports %d broken rows: %+v", chain.Report.Broken, chain.NotVerified())
	}

	// A removal after the start is still a break.
	deleteAuditRowAt(t, ctx, pg, "acme", 5)
	if res, err := store.Verify(ctx, "acme"); err != nil || res.Integrity != audit.ChainBroken || res.BreakSeq != 6 {
		t.Errorf("Verify after removing row 5 = %+v, %v; want broken at 6", res, err)
	}
	results, err = integrity.CheckChainContinuityRecent(ctx, pg.Pool, pg.Pool, 1000)
	if err != nil {
		t.Fatalf("CheckChainContinuityRecent: %v", err)
	}
	if broken := integrity.FirstBroken(results); broken == nil || broken.Result.BreakSeq != 6 {
		t.Errorf("window check after removing row 5 = %+v, want broken at 6", broken)
	}
}

// readSweptChain reads tenant acme's §25.9 list through the admin router.
func readSweptChain(t *testing.T, router *admin.Router) auditquery.Chain {
	t.Helper()
	// The list reads at most 90 days; the verdicts come from the whole chain.
	since := sweepRecent.Add(-24 * time.Hour).Format(time.RFC3339)
	until := sweepRecent.Add(2 * time.Hour).Format(time.RFC3339)
	chain, err := auditquery.ReadChain("acme", since, until, func(path string) (int, []byte, error) {
		rr := httptest.NewRecorder()
		router.Handler().ServeHTTP(rr, asPlatformAdmin(httptest.NewRequest(http.MethodGet, path, nil)))
		return rr.Code, rr.Body.Bytes(), nil
	})
	if err != nil {
		t.Fatalf("read the §25.9 list: %v", err)
	}
	return chain
}

// TestRetentionSweepPrefixWithTheSIEMGuardAndTheGDPRWindow pins decision 8
// of change 0180 where the prefix bound meets the SIEM delivery guard and
// the gdpr.* retention window. A row the guard holds is a row the sweep
// keeps, so it bounds the prefix; the SIEM held-row count counts the rows
// past the cutoff that the guard holds and leaves out those the prefix
// rule holds; and a gdpr.* row older than the gdpr.* cutoff stays when it
// lies after the first ordinary row the sweep keeps.
//
// spec: §16.4 (Logging), §12.8 (Compliance Interfaces)
// diagnosis: the prefix bound ignored the SIEM delivery guard, counted
// rows the prefix rule holds as held by the guard, or deleted a gdpr.*
// row after the first ordinary row the sweep keeps, leaving a hole the
// verifiers read as a broken chain.
func TestRetentionSweepPrefixWithTheSIEMGuardAndTheGDPRWindow(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()

	t.Run("the SIEM guard bounds the prefix", func(t *testing.T) {
		seedTenant(t, ctx, pg, "acme")
		for _, ev := range []struct {
			et string
			at time.Time
		}{
			{"session.created", sweepOld},
			{"session.created", sweepOld},
			{"gdpr.erasure_deadletter_redacted", sweepOld},
			{"session.created", sweepOld},
			{"session.created", sweepRecent},
		} {
			mustAppend(t, ctx, store, "acme", ev.et, ev.at)
		}
		if _, err := pg.Pool.Exec(ctx,
			`INSERT INTO siem_delivery_state (tenant_id, last_acked_sequence) VALUES ('acme', 1)`); err != nil {
			t.Fatalf("seed siem_delivery_state: %v", err)
		}
		n, err := store.PruneRetention(ctx, "acme", auditstore.PruneOptions{GeneralCutoff: sweepCutoff, SIEMConfigured: true})
		if err != nil || n != 1 {
			t.Fatalf("guarded sweep deleted %d rows, %v; want 1 (row 1)", n, err)
		}
		if seqs := remainingSeqs(t, ctx, store, "acme"); !equalSeqs(seqs, []uint64{2, 3, 4, 5}) {
			t.Fatalf("remaining seqs = %v, want [2 3 4 5]", seqs)
		}
		held, err := store.SIEMHeldCount(ctx, "acme", sweepCutoff)
		if err != nil || held != 2 {
			t.Fatalf("SIEMHeldCount = %d, %v; want 2 (rows 2 and 4)", held, err)
		}
		n, err = store.PruneRetention(ctx, "acme", auditstore.PruneOptions{
			GeneralCutoff: sweepCutoff, GDPRCutoff: sweepCutoff, SIEMConfigured: true, Force: true,
		})
		if err != nil || n != 3 {
			t.Fatalf("forced sweep deleted %d rows, %v; want 3 (rows 2, 3, and 4)", n, err)
		}
		if res, err := store.Verify(ctx, "acme"); err != nil || res.Integrity != audit.ChainVerified {
			t.Fatalf("Verify after the forced sweep = %+v, %v; want verified", res, err)
		}
	})

	t.Run("a gdpr row after the first kept row stays", func(t *testing.T) {
		seedTenant(t, ctx, pg, "globex")
		mustAppend(t, ctx, store, "globex", "session.created", sweepOld)
		mustAppend(t, ctx, store, "globex", "session.created", sweepRecent)
		mustAppend(t, ctx, store, "globex", "gdpr.erasure_deadletter_redacted", sweepOld)
		mustAppend(t, ctx, store, "globex", "session.created", sweepRecent)
		stats, err := store.RetentionWindowStats(ctx, "globex", sweepCutoff)
		if err != nil || stats.Count != 1 {
			t.Fatalf("forced-drop statistics = %+v, %v; want 1 row (row 1)", stats, err)
		}
		n, err := store.PruneRetention(ctx, "globex", auditstore.PruneOptions{
			GeneralCutoff: sweepCutoff, GDPRCutoff: sweepCutoff, Force: true,
		})
		if err != nil || n != 1 {
			t.Fatalf("sweep deleted %d rows, %v; want 1 (row 1)", n, err)
		}
		if seqs := remainingSeqs(t, ctx, store, "globex"); !equalSeqs(seqs, []uint64{2, 3, 4}) {
			t.Fatalf("remaining seqs = %v, want [2 3 4]: the gdpr row after row 2 stays", seqs)
		}
		if res, err := store.Verify(ctx, "globex"); err != nil || res.Integrity != audit.ChainVerified {
			t.Fatalf("Verify after the sweep = %+v, %v; want verified", res, err)
		}
	})
}
