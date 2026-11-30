// SPDX-License-Identifier: MIT

package supervisorbuild

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The fuzz target of supervisor/Makefile writes these files next to the
// driver: the flag set it built the driver with, and the output of the
// sanitizer check when that check failed and the target chose the
// fallback flags.
const (
	fuzzFlagsFile    = "fuzz.flags"
	fuzzSanCheckFile = "fuzz.sancheck.log"
)

// sanitizerOptions are the options the fuzz target passes when the
// toolchain links and runs a sanitized program. A flag set that carries
// all of them is the sanitized build; any other flag set is the fallback.
var sanitizerOptions = []string{"-fsanitize=address,undefined", "-fno-sanitize-recover=all"}

// GateImageEnv is the variable that every container of the gate image
// carries: `lenny-test gate`, `lenny-test gate --rerun-failed`, and
// `lenny-test run --container` set it to the image's tag
// (gateEnvImage and gateDockerRunArgs in cmd/lenny-test/cmd_gate.go).
// cmd/lenny-test is a main package, so the name is restated here.
const GateImageEnv = "LENNY_GATE_IMAGE"

// ErrFuzzUnsanitized reports that the fuzz driver was built without the
// sanitizers in the gate image, whose toolchain carries the sanitizer
// runtimes (GATE-I34).
var ErrFuzzUnsanitized = errors.New("the supervisor fuzz driver was built without the sanitizers in the gate image")

// FuzzBuild is the record the fuzz target leaves next to the driver.
type FuzzBuild struct {
	// Flags is the flag set the driver was built with.
	Flags string
	// Sanitized reports whether Flags is the sanitized flag set.
	Sanitized bool
	// SanitizerCheck is the output of the failed sanitizer check when
	// the target chose the fallback, and empty otherwise.
	SanitizerCheck string
}

// ReadFuzzBuild reads the record the fuzz target wrote into out. A
// missing or empty flags file is an error in any environment, because
// the target writes it whenever the driver links.
func ReadFuzzBuild(out string) (FuzzBuild, error) {
	raw, err := os.ReadFile(filepath.Join(out, fuzzFlagsFile))
	if err != nil {
		return FuzzBuild{}, fmt.Errorf("read the fuzz driver's flag record: %w", err)
	}
	flags := strings.TrimSpace(string(raw))
	if flags == "" {
		return FuzzBuild{}, fmt.Errorf("the fuzz driver's flag record %s is empty", filepath.Join(out, fuzzFlagsFile))
	}
	b := FuzzBuild{Flags: flags, Sanitized: carriesAll(strings.Fields(flags), sanitizerOptions)}
	if b.Sanitized {
		return b, nil
	}
	check, err := os.ReadFile(filepath.Join(out, fuzzSanCheckFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return b, fmt.Errorf("read the fuzz driver's sanitizer check output: %w", err)
	default:
		b.SanitizerCheck = strings.TrimSpace(string(check))
	}
	return b, nil
}

// RequireSanitizedFuzz returns an error wrapping ErrFuzzUnsanitized when
// b is the fallback build and getenv reports the gate image, and nil
// otherwise. Outside the gate image the fallback is allowed, because a
// host toolchain may lack the sanitizer runtimes; the caller logs it.
func RequireSanitizedFuzz(b FuzzBuild, getenv func(string) string) error {
	if b.Sanitized {
		return nil
	}
	image := getenv(GateImageEnv)
	if image == "" {
		return nil
	}
	check := b.SanitizerCheck
	if check == "" {
		check = "(no output)"
	}
	return fmt.Errorf("%w %s: the target chose %q because the sanitizer check failed; the check printed:\n%s", ErrFuzzUnsanitized, image, b.Flags, check)
}

// carriesAll reports whether fields holds every option in want.
func carriesAll(fields, want []string) bool {
	for _, w := range want {
		if !slices.Contains(fields, w) {
			return false
		}
	}
	return true
}
