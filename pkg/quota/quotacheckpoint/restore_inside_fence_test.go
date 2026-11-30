// SPDX-License-Identifier: MIT

package quotacheckpoint_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
)

// assertRestoresInsideTheirFence requires every "restore:" event in
// store.events to sit between the "begin:" event of the same tenant|user
// pair's fence transaction and that transaction's "commit:" or "rollback:"
// event, with no other event between them, and requires the counter to
// have recorded no per-user restore outside the fence.
func assertRestoresInsideTheirFence(t *testing.T, store *fakeStore, cnt *fakeCounter) {
	t.Helper()
	if len(cnt.outside) != 0 {
		t.Errorf("per-user restores outside their fence transaction: %v", cnt.outside)
	}
	for i, ev := range store.events {
		pair, ok := strings.CutPrefix(ev, "restore:")
		if !ok {
			continue
		}
		if i == 0 || store.events[i-1] != "begin:"+pair {
			t.Errorf("event %d %q does not follow its fence read (events %v)", i, ev, store.events)
			continue
		}
		if i+1 >= len(store.events) ||
			(store.events[i+1] != "commit:"+pair && store.events[i+1] != "rollback:"+pair) {
			t.Errorf("event %d %q is not followed by the end of its fence transaction (events %v)", i, ev, store.events)
		}
	}
}

// restoredPairs returns the tenant|user pairs whose per-user restore ran.
func restoredPairs(store *fakeStore) map[string]int {
	out := map[string]int{}
	for _, ev := range store.events {
		if pair, ok := strings.CutPrefix(ev, "restore:"); ok {
			out[pair]++
		}
	}
	return out
}

// TestReconcileWritesEachUserWindowInsideTheFenceTransaction pins that both
// passes of Reconcile write a per-user window from inside the store's fence
// transaction, after its reads and before it ends: alice's window through
// the checkpoint-row pass, and bob's fail-open window and carol's
// pod-reported window through the no-checkpoint pass. A fenced user's
// restore is never called, and the tenant rollup is restored outside any
// fence transaction.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileWritesEachUserWindowInsideTheFenceTransaction(t *testing.T) {
	t.Parallel()
	hourly := label(t, quota.ResetHourly)
	store := newFakeStore()
	_ = store.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 200},
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "dave@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 90},
	})
	store.restricted["acme|dave@acme.com"] = true
	cnt := newFakeCounter()
	pod := newFakePodUsage()
	pod.windows[podKey{"acme", "carol@acme.com", quota.ResetHourly}] = 300
	svc, _ := fenceService(store, cnt, nil)
	svc.PodUsage = pod

	res, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	assertRestoresInsideTheirFence(t, store, cnt)
	got := restoredPairs(store)
	for _, pair := range []string{"acme|alice@acme.com", "acme|bob@acme.com", "acme|carol@acme.com"} {
		if got[pair] != 1 {
			t.Errorf("restores of %s = %d, want 1 (restores %v)", pair, got[pair], got)
		}
	}
	if got["acme|dave@acme.com"] != 0 {
		t.Errorf("the restore of dave, whose processing is restricted, ran %d time(s)", got["acme|dave@acme.com"])
	}
	if v, ok := cnt.m[counterKey{"acme", "dave@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("dave counter = %d, want none", v)
	}
	for _, want := range []struct {
		user string
		v    int64
	}{{"alice@acme.com", 700}, {"bob@acme.com", 700}, {"carol@acme.com", 300}} {
		if got := cnt.m[counterKey{"acme", want.user, quota.ResetHourly}]; got != want.v {
			t.Errorf("%s counter = %d, want %d", want.user, got, want.v)
		}
	}
	if got := cnt.m[counterKey{"acme", "", quota.ResetHourly}]; got != 1400 {
		t.Errorf("tenant rollup = %d, want 1400", got)
	}
	if res.CountersWritten != 4 {
		t.Errorf("CountersWritten = %d, want 4 (alice, bob, carol, and the rollup)", res.CountersWritten)
	}
}

// TestReconcileKeepsTheWindowWhenTheRedisWriteFails pins the failed write:
// a Redis error inside the fence transaction restores nothing of alice's
// window, ends the transaction, counts no restore, and keeps the window in
// the accumulator, so the next reconcile, whose write succeeds, restores it.
// bob's window and the tenant rollup are restored on the first pass.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileKeepsTheWindowWhenTheRedisWriteFails(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	cnt := newFakeCounter()
	cnt.failUser = map[string]error{"acme|alice@acme.com": errors.New("redis: connection refused")}
	svc, acc := fenceService(store, cnt, nil)

	res, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	assertRestoresInsideTheirFence(t, store, cnt)
	if v, ok := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("alice counter = %d after a failed write, want none", v)
	}
	if got := acc.UserWindow("acme", "alice@acme.com", quota.ResetHourly, fixedNow); got != 700 {
		t.Errorf("alice accumulator window = %d, want 700 (kept for the next restore)", got)
	}
	ended := false
	for _, ev := range store.events {
		if ev == "commit:acme|alice@acme.com" {
			t.Errorf("alice's fence transaction committed after a failed write")
		}
		if ev == "rollback:acme|alice@acme.com" {
			ended = true
		}
	}
	if !ended {
		t.Errorf("alice's fence transaction did not end with the failed write (events %v)", store.events)
	}
	if got := cnt.m[counterKey{"acme", "bob@acme.com", quota.ResetHourly}]; got != 700 {
		t.Errorf("bob counter = %d, want 700", got)
	}
	if res.CountersWritten != 2 {
		t.Errorf("CountersWritten = %d, want 2 (bob and the rollup)", res.CountersWritten)
	}

	cnt.failUser = nil
	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("second Reconcile: %v", err)
	}
	if got := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; got != 700 {
		t.Errorf("alice counter after a successful write = %d, want 700", got)
	}
}

// TestReconcileCallsNoRestoreOnAFailedFenceRead pins that a failed fence
// read calls no restore, in either pass, and keeps the window: alice's
// window carries a checkpoint row and bob's window only the accumulator.
// A fence transaction whose commit fails after the write counts no restore
// and keeps the no-checkpoint pass from writing the window again.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileCallsNoRestoreOnAFailedFenceRead(t *testing.T) {
	t.Parallel()
	hourly := label(t, quota.ResetHourly)
	store := newFakeStore()
	_ = store.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 200},
	})
	store.fenceErr = errors.New("primary unreachable")
	cnt := newFakeCounter()
	svc, acc := fenceService(store, cnt, nil)

	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if got := restoredPairs(store); len(got) != 0 {
		t.Errorf("restores on an unread fence: %v", got)
	}
	for _, u := range []string{"alice@acme.com", "bob@acme.com"} {
		if got := acc.UserWindow("acme", u, quota.ResetHourly, fixedNow); got != 700 {
			t.Errorf("%s accumulator window = %d, want 700 (kept)", u, got)
		}
	}

	store2 := newFakeStore()
	_ = store2.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 200},
	})
	store2.commitErr = errors.New("connection reset by peer")
	cnt2 := newFakeCounter()
	svc2, _ := fenceService(store2, cnt2, nil)
	var lines []string
	svc2.Logf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	res, err := svc2.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true})
	if err != nil {
		t.Fatalf("Reconcile with failing commits: %v", err)
	}
	assertRestoresInsideTheirFence(t, store2, cnt2)
	if got := restoredPairs(store2)["acme|alice@acme.com"]; got != 1 {
		t.Errorf("restores of alice = %d, want 1 (the no-checkpoint pass skips a window whose fence transaction failed)", got)
	}
	if res.CountersWritten != 1 {
		t.Errorf("CountersWritten = %d, want 1 (the rollup)", res.CountersWritten)
	}
	commitLines := 0
	for _, l := range lines {
		if strings.Contains(l, "commit the erasure fence transaction of a user window after its Redis write") {
			commitLines++
		}
		if strings.Contains(l, "alice@acme.com") || strings.Contains(l, "bob@acme.com") {
			t.Errorf("a fence log line names the user: %q", l)
		}
	}
	if commitLines != 2 {
		t.Errorf("log lines naming a failed commit after the Redis write = %d, want 2 (alice and bob): %q", commitLines, lines)
	}
}

// TestReconcileLogsNoUserWhenAUserRowSourceReadFails pins that the log line
// of a failed Redis read of a user-scope checkpoint row, which runs before
// the fence read and can therefore concern a user whose erasure is running,
// names no user, and that the window is neither restored nor counted.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestReconcileLogsNoUserWhenAUserRowSourceReadFails(t *testing.T) {
	t.Parallel()
	hourly := label(t, quota.ResetHourly)
	store := newFakeStore()
	_ = store.Write(context.Background(), []quotacheckpoint.Row{
		{TenantID: "acme", Scope: quotacheckpoint.ScopeUser, SubjectID: "alice@acme.com", Period: "hourly", WindowLabel: hourly, TokenTotal: 200},
	})
	store.restricted["acme|alice@acme.com"] = true
	cnt := newFakeCounter()
	cnt.failUsage = map[string]error{"acme|alice@acme.com": errors.New("redis: connection refused")}
	svc, _ := fenceService(store, cnt, nil)
	var lines []string
	svc.Logf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }

	if _, err := svc.Reconcile(context.Background(), quotacheckpoint.ReconcileScope{AllTenants: true}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if v, ok := cnt.m[counterKey{"acme", "alice@acme.com", quota.ResetHourly}]; ok {
		t.Errorf("alice counter = %d, want none", v)
	}
	failed := false
	for _, l := range lines {
		if strings.Contains(l, "alice@acme.com") {
			t.Errorf("a log line names the user whose erasure is running: %q", l)
		}
		if strings.Contains(l, "connection refused") {
			failed = true
		}
	}
	if !failed {
		t.Errorf("no log line reports the failed read: %q", lines)
	}
}
