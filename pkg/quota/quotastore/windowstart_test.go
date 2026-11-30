// SPDX-License-Identifier: MIT

package quotastore_test

import (
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/quota"
	"github.com/lennylabs/lenny/pkg/quota/quotastore"
)

// TestWindowStartIsTheUTCStartOfTheLabelledWindow pins WindowStart: the
// start of the hour, day, or month in UTC of the window WindowLabel names,
// for an instant given in another zone and for an instant at the window's
// start; the rolling period and an unknown period return an error. The
// restore fence compares an erasure's completion with it.
//
// spec: §12.8 (Lifecycle fence and drain)
func TestWindowStartIsTheUTCStartOfTheLabelledWindow(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("UTC-8", -8*3600)
	at := time.Date(2026, 6, 2, 17, 45, 10, 5, zone) // 2026-06-03 01:45:10 UTC
	for _, tc := range []struct {
		period quota.ResetPeriod
		at     time.Time
		want   time.Time
	}{
		{quota.ResetHourly, at, time.Date(2026, 6, 3, 1, 0, 0, 0, time.UTC)},
		{quota.ResetDaily, at, time.Date(2026, 6, 3, 0, 0, 0, 0, time.UTC)},
		{quota.ResetMonthly, at, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)},
		{quota.ResetMonthly, time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
		{quota.ResetHourly, time.Date(2026, 6, 3, 1, 0, 0, 0, time.UTC), time.Date(2026, 6, 3, 1, 0, 0, 0, time.UTC)},
	} {
		got, err := quotastore.WindowStart(tc.period, tc.at)
		if err != nil {
			t.Fatalf("WindowStart(%s, %v): %v", tc.period, tc.at, err)
		}
		if !got.Equal(tc.want) || got.Location() != time.UTC {
			t.Errorf("WindowStart(%s, %v) = %v, want %v in UTC", tc.period, tc.at, got, tc.want)
		}
		label, _ := quotastore.WindowLabel(tc.period, tc.at)
		if startLabel, _ := quotastore.WindowLabel(tc.period, got); startLabel != label {
			t.Errorf("the start %v labels %q, want the window's label %q", got, startLabel, label)
		}
		if before, _ := quotastore.WindowLabel(tc.period, got.Add(-time.Nanosecond)); before == label {
			t.Errorf("one nanosecond before the start %v still labels %q", got, label)
		}
	}
	for _, p := range []quota.ResetPeriod{quota.ResetRolling, quota.ResetPeriod("weekly")} {
		if _, err := quotastore.WindowStart(p, at); err == nil {
			t.Errorf("WindowStart(%q) = nil error, want an error", p)
		}
	}
}
