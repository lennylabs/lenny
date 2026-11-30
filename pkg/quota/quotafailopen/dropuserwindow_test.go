// SPDX-License-Identifier: MIT

package quotafailopen

import (
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/quota"
)

// TestDropUserWindowRemovesOneCurrentUserWindow pins DropUserWindow: it
// removes the user's window of one period when that window contains the
// instant, and leaves the user's other periods, the other users, and the
// per-tenant rollup. It removes nothing for a window that has rolled, an
// empty tenant or user id, the rolling period, or a nil accumulator. The
// restore fence calls it for a fenced user.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestDropUserWindowRemovesOneCurrentUserWindow(t *testing.T) {
	a := New()
	a.Record("acme", "alice", quota.ResetHourly, fixed, 100)
	a.Record("acme", "alice", quota.ResetDaily, fixed, 40)
	a.Record("acme", "bob", quota.ResetHourly, fixed, 30)

	if a.DropUserWindow("acme", "alice", quota.ResetHourly, fixed.Add(time.Hour)) {
		t.Errorf("DropUserWindow for the next hour removed alice's window, want nothing removed")
	}
	for _, tc := range []struct{ tenant, user string }{{"", "alice"}, {"acme", ""}} {
		if a.DropUserWindow(tc.tenant, tc.user, quota.ResetHourly, fixed) {
			t.Errorf("DropUserWindow(%q, %q) removed a window", tc.tenant, tc.user)
		}
	}
	if a.DropUserWindow("acme", "alice", quota.ResetRolling, fixed) {
		t.Errorf("DropUserWindow(rolling) removed a window")
	}
	if !a.DropUserWindow("acme", "alice", quota.ResetHourly, fixed) {
		t.Fatalf("DropUserWindow(alice, hourly) = false, want true")
	}
	if got := a.UserWindow("acme", "alice", quota.ResetHourly, fixed); got != 0 {
		t.Errorf("alice hourly = %d, want 0", got)
	}
	if got := a.UserWindow("acme", "alice", quota.ResetDaily, fixed); got != 40 {
		t.Errorf("alice daily = %d, want 40", got)
	}
	if got := a.UserWindow("acme", "bob", quota.ResetHourly, fixed); got != 30 {
		t.Errorf("bob hourly = %d, want 30", got)
	}
	if got := a.TenantRollup("acme", quota.ResetHourly, fixed); got != 130 {
		t.Errorf("tenant rollup = %d, want 130", got)
	}
	if a.DropUserWindow("acme", "alice", quota.ResetHourly, fixed) {
		t.Errorf("a second DropUserWindow removed a window")
	}
	var nilAcc *Accumulator
	if nilAcc.DropUserWindow("acme", "alice", quota.ResetHourly, fixed) {
		t.Errorf("nil DropUserWindow = true")
	}
}
