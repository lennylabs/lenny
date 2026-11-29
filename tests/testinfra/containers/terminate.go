// SPDX-License-Identifier: MIT

package containers

import (
	"context"
	"time"

	"github.com/testcontainers/testcontainers-go"
)

// containerStopTimeout bounds each termination of a fixture's container: the
// Docker API calls that stop it and remove it, in the cleanup a fixture
// registers and in a Stop that injects an outage mid-test. At 10 seconds, the
// stop call of a MinIO container on a loaded workstation ran past the bound
// and a rerun on the same commit passed (GATE-I19). Docker answers as soon as
// the container stops, so the bound adds time only to a call that would
// otherwise fail. The grace period Docker gives the container before it kills
// it stays the 10 seconds testcontainers passes, so the bound also covers a
// container that ignores the stop signal. Change 0181, decision 2, sets the
// value.
const containerStopTimeout = 30 * time.Second

// terminateContainer stops and removes c within containerStopTimeout and
// returns the error of the termination.
func terminateContainer(c testcontainers.Container) error {
	ctx, cancel := context.WithTimeout(context.Background(), containerStopTimeout)
	defer cancel()
	return c.Terminate(ctx)
}
