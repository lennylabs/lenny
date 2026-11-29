// SPDX-License-Identifier: MIT

package containers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
)

// The tests in this file verify the stop bound of the test fixtures, which
// implements no specification requirement, so they carry no spec annotation.
// Change 0181, decision 2, sets the bound (GATE-I19).

// recordingContainer is a testcontainers.Container whose Terminate records
// the deadline of the context it receives and returns err. Every other
// method is left to the nil embedded interface, which terminateContainer
// does not call.
type recordingContainer struct {
	testcontainers.Container
	err         error
	calls       int
	deadline    time.Time
	hasDeadline bool
}

func (c *recordingContainer) Terminate(ctx context.Context, _ ...testcontainers.TerminateOption) error {
	c.calls++
	c.deadline, c.hasDeadline = ctx.Deadline()
	return c.err
}

// TestContainerStopTimeoutIsThirtySeconds pins the bound of each fixture's
// termination at 30 seconds.
func TestContainerStopTimeoutIsThirtySeconds(t *testing.T) {
	t.Parallel()
	if containerStopTimeout != 30*time.Second {
		t.Fatalf("containerStopTimeout = %s, want 30s", containerStopTimeout)
	}
}

// TestTerminateContainerBoundsTheCallByTheStopTimeout checks that
// terminateContainer calls Terminate once with a context whose deadline is
// containerStopTimeout from the call.
func TestTerminateContainerBoundsTheCallByTheStopTimeout(t *testing.T) {
	t.Parallel()
	c := &recordingContainer{}
	before := time.Now()
	if err := terminateContainer(c); err != nil {
		t.Fatalf("terminateContainer: %v", err)
	}
	after := time.Now()
	if c.calls != 1 {
		t.Fatalf("Terminate called %d times, want 1", c.calls)
	}
	if !c.hasDeadline {
		t.Fatal("Terminate received a context without a deadline")
	}
	if earliest, latest := before.Add(containerStopTimeout), after.Add(containerStopTimeout); c.deadline.Before(earliest) || c.deadline.After(latest) {
		t.Fatalf("Terminate deadline %s is outside [%s, %s]", c.deadline, earliest, latest)
	}
}

// TestTerminateContainerReturnsTheTerminateError checks that a failed
// termination reaches the caller, which Redis.Stop and MinIO.Stop report.
func TestTerminateContainerReturnsTheTerminateError(t *testing.T) {
	t.Parallel()
	want := errors.New("container stop: context deadline exceeded")
	c := &recordingContainer{err: want}
	if err := terminateContainer(c); !errors.Is(err, want) {
		t.Fatalf("terminateContainer error = %v, want %v", err, want)
	}
}
