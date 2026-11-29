// SPDX-License-Identifier: MIT

package containers

import (
	"testing"
	"time"
)

// The tests in this file verify a test-fixture default, which implements no
// specification requirement, so they carry no spec annotation. Change 0181,
// decision 2, sets the default (GATE-I19).

// TestRedisStartupTimeoutDefaultsToSixtySeconds pins the start timeout that
// StartRedis uses when the caller sets none: 60 seconds, the default of the
// Postgres, MinIO, and fake GCS fixtures.
func TestRedisStartupTimeoutDefaultsToSixtySeconds(t *testing.T) {
	t.Parallel()
	got := RedisOptions{}.withDefaults()
	if got.StartupTimeout != 60*time.Second {
		t.Fatalf("default StartupTimeout = %s, want 60s", got.StartupTimeout)
	}
	if got.Image != defaultRedisImage {
		t.Fatalf("default Image = %q, want %q", got.Image, defaultRedisImage)
	}
}

// TestRedisStartupTimeoutKeepsTheCallersValue checks that a timeout and an
// image the caller sets are not replaced by the defaults.
func TestRedisStartupTimeoutKeepsTheCallersValue(t *testing.T) {
	t.Parallel()
	for _, want := range []time.Duration{time.Second, 30 * time.Second, 5 * time.Minute} {
		if got := (RedisOptions{StartupTimeout: want}).withDefaults().StartupTimeout; got != want {
			t.Errorf("StartupTimeout %s became %s", want, got)
		}
	}
	if got := (RedisOptions{Image: "redis:6-alpine"}).withDefaults().Image; got != "redis:6-alpine" {
		t.Errorf("Image redis:6-alpine became %q", got)
	}
}
