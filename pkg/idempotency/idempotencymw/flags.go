// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"flag"
	"time"

	"github.com/lennylabs/lenny/pkg/common/envdefault"
)

// Flags holds the flags only the idempotency stage of the request pipeline
// reads.
type Flags struct {
	// MaxBodyBytes is the --idempotency-max-body-bytes flag.
	MaxBodyBytes *int64
	// FinalWriteTimeoutSeconds is the
	// --idempotency-final-write-timeout-seconds flag.
	FinalWriteTimeoutSeconds *int
}

// FinalWriteTimeout returns the --idempotency-final-write-timeout-seconds
// value as a duration, or zero, which selects DefaultFinalWriteTimeout, for
// a value that is not positive.
func (f *Flags) FinalWriteTimeout() time.Duration {
	if f == nil || f.FinalWriteTimeoutSeconds == nil || *f.FinalWriteTimeoutSeconds <= 0 {
		return 0
	}
	return time.Duration(*f.FinalWriteTimeoutSeconds) * time.Second
}

// RegisterFlags registers these flags on fs and returns their values, which
// fs fills when it parses. Each flag's default is read from its environment
// variable, as the composition root read it before the flags moved here.
func RegisterFlags(fs *flag.FlagSet) *Flags {
	f := &Flags{}
	f.MaxBodyBytes = fs.Int64("idempotency-max-body-bytes",
		envdefault.Int64("LENNY_IDEMPOTENCY_MAX_BODY_BYTES", 8<<20),
		"§11.5 cap on the request body the idempotency middleware buffers and hashes. A request larger than this is rejected with 413 BODY_TOO_LARGE before reaching the inner handler. Default 8 MiB covers the §11.5 critical operations (CreateSession ~10KB, FinalizeWorkspace and StartSession ~KB, Resume body that may carry a TaskResult). Operators raise it when their delegation payloads (taskInput) or replay/derive bodies exceed the default. Override via LENNY_IDEMPOTENCY_MAX_BODY_BYTES.")
	f.FinalWriteTimeoutSeconds = fs.Int("idempotency-final-write-timeout-seconds",
		envdefault.Int("LENNY_IDEMPOTENCY_FINAL_WRITE_TIMEOUT_SECONDS", int(DefaultFinalWriteTimeout/time.Second)),
		"§11.5 bound on the final store or release of an idempotency record after the operation ran. The write runs without the request's cancellation, so a client that disconnects after the operation ran still leaves a stored response or a released claim. A value of zero or less selects the default of 5 seconds. Override via LENNY_IDEMPOTENCY_FINAL_WRITE_TIMEOUT_SECONDS.")
	return f
}
