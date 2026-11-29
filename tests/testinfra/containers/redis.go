// SPDX-License-Identifier: MIT

package containers

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// defaultRedisImage is the Redis image used by tests. Pinned by major.
const defaultRedisImage = "redis:7-alpine"

// defaultRedisStartupTimeout is the StartupTimeout of StartRedis when the
// caller sets none. It matches the 60 seconds of the Postgres, MinIO, and
// fake GCS fixtures. At 30 seconds, a burst of parallel starts on a loaded
// workstation ran past the bound in the Docker API call that starts the
// container, and a rerun on the same commit passed (GATE-I19). The wait ends
// as soon as the container is ready, so the bound adds time only to a start
// that would otherwise fail. Change 0181, decision 2, sets the value.
const defaultRedisStartupTimeout = 60 * time.Second

// RedisOptions configures StartRedis. The zero value is sensible.
type RedisOptions struct {
	// Image is the container image. Defaults to defaultRedisImage.
	Image string
	// StartupTimeout caps how long each start attempt waits for the
	// container to be created and started, to log that it accepts
	// connections, and to publish its port. Defaults to
	// defaultRedisStartupTimeout.
	StartupTimeout time.Duration
}

// withDefaults returns opts with each unset field set to its default.
func (opts RedisOptions) withDefaults() RedisOptions {
	if opts.Image == "" {
		opts.Image = defaultRedisImage
	}
	if opts.StartupTimeout == 0 {
		opts.StartupTimeout = defaultRedisStartupTimeout
	}
	return opts
}

// Redis is the handle returned by StartRedis.
type Redis struct {
	// Addr is a host:port the go-redis client can dial.
	Addr string
	// Client is a ready-to-use go-redis client. Closed on cleanup.
	Client *redis.Client
	// container is the underlying testcontainers handle.
	container testcontainers.Container
}

// StartRedis provisions a Redis container and returns a Redis handle.
// The cleanup hook stops the container at test end.
func StartRedis(t testing.TB, opts RedisOptions) *Redis {
	t.Helper()
	opts = opts.withDefaults()

	container, err := genericContainer(defaultStaleReaperRetry, opts.StartupTimeout, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        opts.Image,
			ExposedPorts: []string{"6379/tcp"},
			// The mapped-port strategy holds the start until Docker
			// has published 6379/tcp; mappedEndpoint retries the
			// same race as a second guard.
			WaitingFor: wait.ForAll(
				wait.ForLog("Ready to accept connections").
					WithStartupTimeout(opts.StartupTimeout),
				wait.ForMappedPort("6379/tcp").
					WithStartupTimeout(opts.StartupTimeout),
			),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("StartRedis: %v", err)
	}
	t.Cleanup(func() { _ = terminateContainer(container) })

	ctx, cancel := context.WithTimeout(context.Background(), opts.StartupTimeout)
	defer cancel()
	addr, err := mappedEndpoint(ctx, container, "6379/tcp")
	if err != nil {
		t.Fatalf("StartRedis: endpoint: %v", err)
	}

	client := redis.NewClient(&redis.Options{Addr: addr})
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("StartRedis: ping: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	return &Redis{Addr: addr, Client: client, container: container}
}

// Stop terminates the Redis container mid-test so a caller can inject a
// genuine Redis outage: subsequent client operations fail to connect rather
// than returning a miss. It is the testcontainers analogue of the tier-8
// "scale the Redis Deployment to zero" injection, used by the §12.4
// slot-counter Postgres-fallback failure/recovery tests. The t.Cleanup
// registered by StartRedis tolerates a double Terminate.
func (r *Redis) Stop(t testing.TB) {
	t.Helper()
	if err := terminateContainer(r.container); err != nil {
		t.Fatalf("Redis.Stop: terminate: %v", err)
	}
}
