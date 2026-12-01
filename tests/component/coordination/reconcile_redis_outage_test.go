//go:build component

// SPDX-License-Identifier: MIT

package coordination_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/redis/go-redis/v9"

	"github.com/lennylabs/lenny/migrations"
	"github.com/lennylabs/lenny/pkg/ops/coordination"
	"github.com/lennylabs/lenny/pkg/ops/coordination/pgstore"
	"github.com/lennylabs/lenny/pkg/ops/coordination/redisstore"
	"github.com/lennylabs/lenny/pkg/redisconn/slotguard"
	"github.com/lennylabs/lenny/tests/testinfra/containers"
)

// errRedisOutage is the error the outage hook returns for a refused
// command.
var errRedisOutage = errors.New("redis: connection refused (injected outage)")

// outageHook refuses every Redis command its predicate selects, so a test
// can make the live Redis container unreachable to one client and then
// reachable again in the same test. Stopping the container cannot be
// undone, and the recovery half of the test needs the same Redis data.
type outageHook struct {
	mu   sync.Mutex
	fail func(redis.Cmder) bool
}

func (h *outageHook) set(fail func(redis.Cmder) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.fail = fail
}

func (h *outageHook) refuses(cmd redis.Cmder) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fail != nil && h.fail(cmd)
}

func (h *outageHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (h *outageHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if h.refuses(cmd) {
			cmd.SetErr(errRedisOutage)
			return errRedisOutage
		}
		return next(ctx, cmd)
	}
}

func (h *outageHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		for _, cmd := range cmds {
			if h.refuses(cmd) {
				for _, c := range cmds {
					c.SetErr(errRedisOutage)
				}
				return errRedisOutage
			}
		}
		return next(ctx, cmds)
	}
}

// isEpochRead reports whether cmd is the Redis store's read of the outage
// epoch key.
func isEpochRead(cmd redis.Cmder) bool {
	args := cmd.Args()
	return cmd.Name() == "get" && len(args) == 2 && args[1] == "ops:{lock}:epoch"
}

// TestReconcileWaitsForAnUnreachableRedisTier drives the recovery
// reconciliation against a real Postgres and a real Redis while the Redis
// tier cannot be read, first entirely and then only for the lock scan. The
// pass must fail with the store-unavailable error and commit nothing in
// Postgres: the Postgres epoch stays below the Redis epoch and the Tier 2
// lock is not yet copied. Once Redis answers, the next pass writes the
// MAX epoch and copies the Tier 2 lock.
//
// diagnosis: a failure means the reconciliation pass read an unreachable
// Redis tier as an empty one and committed in Postgres without the Tier 2
// locks or the Redis epoch, so Tier 1 can grant a scope a Tier 2 holder
// still holds.
//
// spec: §25.4 (The lenny-ops Service: Tier Transitions and Split-Brain
// Prevention)
// spec: §12.4 (Redis HA and Failure Modes: Shared Redis topology.)
func TestReconcileWaitsForAnUnreachableRedisTier(t *testing.T) {
	cases := []struct {
		name string
		fail func(redis.Cmder) bool
	}{
		{"redis unreachable", func(redis.Cmder) bool { return true }},
		{"lock scan fails after the epoch read", func(cmd redis.Cmder) bool { return !isEpochRead(cmd) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pg := containers.StartPostgres(t, containers.PostgresOptions{})
			rd := containers.StartRedis(t, containers.RedisOptions{})
			ctx := context.Background()

			up, err := migrations.FS.ReadFile("0121_ops_remediation_locks.up.sql")
			if err != nil {
				t.Fatalf("read migration 0121: %v", err)
			}
			if _, err := pg.Pool.Exec(ctx, string(up)); err != nil {
				t.Fatalf("apply migration 0121: %v", err)
			}

			client := redis.NewClient(&redis.Options{Addr: rd.Addr})
			t.Cleanup(func() { _ = client.Close() })
			hook := &outageHook{}
			client.AddHook(hook)
			pgStore := pgstore.New(pg.Pool)
			rdStore := redisstore.New(slotguard.Install(client))
			svc := coordination.NewService(coordination.ServiceOptions{Postgres: pgStore, Redis: rdStore})

			// During the Postgres outage the Redis epoch moved to 1 and bob
			// took pool:alpha at Tier 2.
			postEpoch, err := rdStore.IncrementEpoch(ctx)
			if err != nil {
				t.Fatalf("increment redis epoch: %v", err)
			}
			if _, err := rdStore.Acquire(ctx, coordination.LockRequest{Scope: "pool:alpha", Operation: "scale", AcquiredBy: "bob", TTLSeconds: 300}, postEpoch); err != nil {
				t.Fatalf("post-outage redis acquire: %v", err)
			}

			pgEpoch := func() int64 {
				t.Helper()
				var e int64
				if err := pg.Pool.QueryRow(ctx,
					`SELECT COALESCE((SELECT current FROM ops_lock_epoch WHERE id = 'singleton'), 0)`).Scan(&e); err != nil {
					t.Fatalf("read postgres epoch: %v", err)
				}
				return e
			}
			pgHolder := func() string {
				t.Helper()
				locks, err := pgStore.List(ctx)
				if err != nil {
					t.Fatalf("list postgres locks: %v", err)
				}
				for _, l := range locks {
					if l.Scope == "pool:alpha" {
						return l.AcquiredBy
					}
				}
				return ""
			}

			// Postgres is back and Redis cannot be read.
			hook.set(tc.fail)
			if err := svc.Reconcile(ctx); !errors.Is(err, coordination.ErrStoreUnavailable) {
				t.Fatalf("reconcile with Redis unreadable: err %v, want ErrStoreUnavailable", err)
			}
			if e := pgEpoch(); e != 0 {
				t.Errorf("postgres epoch after the failed pass = %d, want 0 (nothing committed)", e)
			}
			if h := pgHolder(); h != "" {
				t.Errorf("pool:alpha copied into Postgres by the failed pass (holder %q), want no row", h)
			}

			// Redis answers again: the next pass reconciles.
			hook.set(nil)
			if err := svc.Reconcile(ctx); err != nil {
				t.Fatalf("reconcile after Redis recovers: %v", err)
			}
			if e := pgEpoch(); e != 1 {
				t.Errorf("postgres epoch after recovery = %d, want 1 (MAX)", e)
			}
			if h := pgHolder(); h != "bob" {
				t.Errorf("pool:alpha holder in Postgres after recovery = %q, want bob (Redis lock copied)", h)
			}
		})
	}
}
