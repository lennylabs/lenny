// SPDX-License-Identifier: MIT

package supervisorbuild

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	sanitizedFlags = "-fsanitize=address,undefined -fno-sanitize-recover=all"
	fallbackFlags  = "-fstack-protector-strong -D_FORTIFY_SOURCE=2"
)

// writeFuzzRecord writes the files the fuzz target leaves next to the
// driver into a new directory; an empty check writes no check output.
func writeFuzzRecord(t *testing.T, flags, check string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fuzzFlagsFile), []byte(flags), 0o644); err != nil {
		t.Fatal(err)
	}
	if check != "" {
		if err := os.WriteFile(filepath.Join(dir, fuzzSanCheckFile), []byte(check), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func envOf(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// The tests below check the test harness's reading of the fuzz target's
// record rather than a requirement of the specification, so they carry
// no annotation. TestRuntimeSupervisorBoundedFuzz_spec_28_5_3 carries the
// citation of the behavior the driver checks.

func TestReadFuzzBuildClassifiesTheFlagSet(t *testing.T) {
	b, err := ReadFuzzBuild(writeFuzzRecord(t, sanitizedFlags+"\n", ""))
	if err != nil || !b.Sanitized || b.Flags != sanitizedFlags || b.SanitizerCheck != "" {
		t.Fatalf("sanitized record = %+v, %v; want Sanitized with flags %q", b, err, sanitizedFlags)
	}
	b, err = ReadFuzzBuild(writeFuzzRecord(t, fallbackFlags+"\n", "AddressSanitizer:DEADLYSIGNAL\n"))
	if err != nil || b.Sanitized || b.Flags != fallbackFlags || b.SanitizerCheck != "AddressSanitizer:DEADLYSIGNAL" {
		t.Fatalf("fallback record = %+v, %v; want the fallback with its check output", b, err)
	}
	// A flag set with only part of the sanitizer options is the fallback.
	b, err = ReadFuzzBuild(writeFuzzRecord(t, "-fsanitize=address,undefined\n", ""))
	if err != nil || b.Sanitized {
		t.Fatalf("partial record = %+v, %v; want the fallback", b, err)
	}
}

func TestReadFuzzBuildRefusesAMissingOrEmptyRecord(t *testing.T) {
	if _, err := ReadFuzzBuild(t.TempDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing record: err = %v; want os.ErrNotExist", err)
	}
	if _, err := ReadFuzzBuild(writeFuzzRecord(t, "\n", "")); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty record: err = %v; want an error naming the empty record", err)
	}
}

func TestRequireSanitizedFuzzFailsOnlyForTheFallbackInTheGateImage(t *testing.T) {
	sanitized := FuzzBuild{Flags: sanitizedFlags, Sanitized: true}
	fallback := FuzzBuild{Flags: fallbackFlags, SanitizerCheck: "cannot find -lasan"}
	gate := envOf(map[string]string{GateImageEnv: "lenny-gate:0123456789ab"})
	host := envOf(nil)

	if err := RequireSanitizedFuzz(sanitized, gate); err != nil {
		t.Errorf("sanitized build in the gate image: %v; want nil", err)
	}
	if err := RequireSanitizedFuzz(sanitized, host); err != nil {
		t.Errorf("sanitized build outside the gate image: %v; want nil", err)
	}
	if err := RequireSanitizedFuzz(fallback, host); err != nil {
		t.Errorf("fallback outside the gate image: %v; want nil", err)
	}
	err := RequireSanitizedFuzz(fallback, gate)
	if !errors.Is(err, ErrFuzzUnsanitized) {
		t.Fatalf("fallback in the gate image: %v; want ErrFuzzUnsanitized", err)
	}
	for _, want := range []string{"lenny-gate:0123456789ab", fallbackFlags, "cannot find -lasan"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	err = RequireSanitizedFuzz(FuzzBuild{Flags: fallbackFlags}, gate)
	if !errors.Is(err, ErrFuzzUnsanitized) || !strings.Contains(err.Error(), "(no output)") {
		t.Errorf("fallback without check output in the gate image: %v; want ErrFuzzUnsanitized naming no output", err)
	}
}
