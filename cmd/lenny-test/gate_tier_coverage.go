// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lennylabs/lenny/cmd/lenny-test/verdictstatus"
)

// This file extends the coverage profile of a gate run with --cover to the
// component and contract tiers (change 0181, CV-1 to CV-3). The unit tier
// measures each package by its own tests. Code that only a component or a
// contract test reaches, such as a Postgres store or a controller, would
// otherwise read as uncovered to `lenny-test coverage --diff` (issue
// GATE-I14). The gate lists the packages the branch changes, builds the
// component and contract tests with coverage of those packages
// (-coverpkg), and merges the profiles they write into the unit tier's
// profile before it hashes the profile (change 0172, decision 18), so the
// hash, verdict, and tier checks of `coverage --diff` read one profile.
// The harness is contributor tooling, so this file carries no
// specification annotation.

// coverTiers are the tiers, besides the unit tier, whose tests a gate run
// with --cover builds with coverage of the changed packages, in the order
// their profiles are merged.
var coverTiers = []string{tierComponent, tierContract}

// coverPackagesTimeout bounds the `go list` that resolves the changed
// packages to import paths.
const coverPackagesTimeout = 5 * time.Minute

// tierCoverProfile returns the path the n-th `go test` invocation of tier
// writes its coverage profile to: next to profile, the gate's profile.
func tierCoverProfile(profile, tier string, n int) string {
	return filepath.Join(filepath.Dir(profile), fmt.Sprintf("cover-%s-%d.out", tier, n))
}

// tierCoverGlob matches every profile tierCoverProfile names for tier.
func tierCoverGlob(profile, tier string) string {
	return filepath.Join(filepath.Dir(profile), "cover-"+tier+"-*.out")
}

// tierCoverFlags returns the coverage flags of the n-th `go test`
// invocation of a component or contract plan: atomic mode, the changed
// packages as -coverpkg, and a profile of the invocation's own. A plan
// with no gate profile or no package to cover gets none.
func tierCoverFlags(p tierPlan, n int) []string {
	if p.coverProfile == "" || len(p.coverPkgs) == 0 {
		return nil
	}
	return []string{
		"-covermode=atomic",
		"-coverpkg=" + strings.Join(p.coverPkgs, ","),
		"-coverprofile=" + tierCoverProfile(p.coverProfile, p.name, n),
	}
}

// planTierCoverage sets the gate's profile and the packages to cover on
// the plans of coverTiers that the run selected. A run with no changed
// package leaves the plans without coverage.
func planTierCoverage(plans map[string]tierPlan, profile string, pkgs []string) {
	if len(pkgs) == 0 {
		return
	}
	for _, t := range coverTiers {
		p, ok := plans[t]
		if !ok {
			continue
		}
		p.coverProfile = profile
		p.coverPkgs = append([]string{}, pkgs...)
		plans[t] = p
	}
}

// removeTierCoverProfiles removes the tier profiles an earlier run left
// next to profile, so a merge reads only this run's.
func removeTierCoverProfiles(profile string) error {
	for _, t := range coverTiers {
		matches, err := filepath.Glob(tierCoverGlob(profile, t))
		if err != nil {
			return fmt.Errorf("list the %s coverage profiles: %w", t, err)
		}
		for _, m := range matches {
			if err := os.Remove(m); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("remove the earlier %s coverage profile %s: %w", t, m, err)
			}
		}
	}
	return nil
}

// mergeTierCoverage merges the profiles the tiers of coverTiers wrote next
// to profile into it and removes them. It returns the tiers whose
// profiles it merged and, for each tier whose profile it could not read
// or merge, the reason; that tier's profiles stay in place. A profile it
// cannot read is the unit tier's failure. A run whose
// unit tier wrote no profile starts from an empty one of mode atomic,
// the mode tierCoverFlags sets. The merged profile is written only when
// a tier profile was merged.
func mergeTierCoverage(profile, root string) ([]string, map[string]error) {
	base, err := os.ReadFile(profile)
	if errors.Is(err, fs.ErrNotExist) {
		base = []byte("mode: atomic\n")
	} else if err != nil {
		return nil, map[string]error{tierUnit: fmt.Errorf("read the coverage profile %s to merge the component and contract profiles into: %w", profile, err)}
	}
	var merged []string
	failed := map[string]error{}
	var done []string
	for _, t := range coverTiers {
		matches, err := filepath.Glob(tierCoverGlob(profile, t))
		if err != nil {
			failed[t] = fmt.Errorf("list the %s coverage profiles: %w", t, err)
			continue
		}
		if len(matches) == 0 {
			continue
		}
		sort.Strings(matches)
		next, err := mergeTierProfiles(base, t, matches)
		if err != nil {
			failed[t] = err
			continue
		}
		base = next
		merged = append(merged, t)
		done = append(done, matches...)
	}
	if len(merged) == 0 {
		return nil, failed
	}
	if err := writeFileAtomic(profile, base, 0o644); err != nil {
		for _, t := range merged {
			failed[t] = fmt.Errorf("write the coverage profile %s with the %s coverage: %w", profile, t, err)
		}
		return nil, failed
	}
	matchOwner(profile, root)
	for _, m := range done {
		_ = os.Remove(m)
	}
	return merged, failed
}

// mergeTierProfiles merges each of a tier's profiles into base.
func mergeTierProfiles(base []byte, tier string, files []string) ([]byte, error) {
	for _, f := range files {
		add, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("read the %s coverage profile %s: %w", tier, f, err)
		}
		next, err := mergeCoverProfiles(base, add)
		if err != nil {
			return nil, fmt.Errorf("merge the %s coverage profile %s: %w", tier, f, err)
		}
		base = next
	}
	return base, nil
}

// changedCoverPaths returns the directories, relative to the module root,
// of the changed Go files that `lenny-test coverage --diff` measures: a
// file that is not a test file, outside a tier's test directory, a
// testdata directory, and vendor/. names are the changed paths.
func changedCoverPaths(names []string) []string {
	seen := map[string]bool{}
	var dirs []string
	for _, n := range names {
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		dir := path.Dir(n)
		if tierOfDir(dir) != "" || dir == "vendor" || strings.HasPrefix(dir, "vendor/") ||
			strings.Contains("/"+dir+"/", "/testdata/") {
			continue
		}
		if !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	sort.Strings(dirs)
	return dirs
}

// changedCoverPackages returns the import paths of the module's packages
// that hold a non-test Go file the branch adds or changes against base,
// in the checkout at root. A directory that no longer exists, holds no
// buildable non-test file, or belongs to no package of the module is left
// out, because -coverpkg refuses a pattern that matches no package.
func changedCoverPackages(root, base string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), coverPackagesTimeout)
	defer cancel()
	out, err := gitOutput(ctx, root, "diff", "--name-only", "--diff-filter=d", base, "HEAD", "--", "*.go")
	if err != nil {
		return nil, fmt.Errorf("list the Go files changed since %s: %w", shortCommit(base), err)
	}
	var dirs []string
	for _, d := range changedCoverPaths(strings.Fields(out)) {
		if info, err := os.Stat(filepath.Join(root, d)); err == nil && info.IsDir() {
			dirs = append(dirs, "./"+d)
		}
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	args := append([]string{"list", "-e", "-f", "{{if and (not .Error) (or .GoFiles .CgoFiles)}}{{.ImportPath}}{{end}}"}, dirs...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	list, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list the changed packages: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.Fields(string(list)), nil
}

// prepareTierCoverage readies the component and contract tiers of a run
// with --cover: it removes the tier profiles an earlier run left next to
// profile, lists the packages the branch changes against base, and sets
// them on the plans (planTierCoverage). A tier whose coverage cannot be
// readied does not run and fails with the reason, as the unit tier does
// when its profile cannot be readied, so coverage --diff finds no profile
// that passed.
func (g gateRunner) prepareTierCoverage(v *verdict, plans map[string]tierPlan, profile, base string) {
	var selected []string
	for _, t := range coverTiers {
		if _, ok := plans[t]; ok {
			selected = append(selected, t)
		}
	}
	if len(selected) == 0 {
		return
	}
	err := removeTierCoverProfiles(profile)
	var pkgs []string
	if err == nil && g.coverPkgs != nil {
		pkgs, err = g.coverPkgs(base)
	}
	if err != nil {
		for _, t := range selected {
			delete(plans, t)
			v.recordTier(t, verdictstatus.Fail, 0, "ready the coverage of the "+t+" tests: "+err.Error())
		}
		return
	}
	planTierCoverage(plans, profile, pkgs)
}

// finishTierCoverage merges the component and contract profiles into
// profile (mergeTierCoverage), fails each tier whose profile it could not
// merge, and records the tiers whose coverage the profile holds as
// gate.cover_tiers. It runs after the last phase and before the gate
// hashes the profile, so the hash covers the merged profile.
func (g gateRunner) finishTierCoverage(v *verdict, profile, root string) {
	_, statErr := os.Stat(profile)
	unitWrote := statErr == nil
	merged, failed := mergeTierCoverage(profile, root)
	for _, t := range append([]string{tierUnit}, coverTiers...) {
		if err, ok := failed[t]; ok {
			failCoverTier(v, t, err)
		}
	}
	var tiers []string
	if unitWrote {
		tiers = append(tiers, tierUnit)
	}
	v.Gate.CoverTiers = append(tiers, merged...)
}

// failCoverTier fails tier for a coverage error, keeping the counts, the
// failures, and the detail its run recorded.
func failCoverTier(v *verdict, tier string, err error) {
	prev, had := v.Tiers[tier]
	detail := err.Error()
	if had && prev.Detail != "" {
		detail = prev.Detail + "\n" + detail
	}
	v.recordTier(tier, verdictstatus.Fail, time.Duration(prev.DurationMS)*time.Millisecond, detail)
	if !had {
		return
	}
	t := v.Tiers[tier]
	t.Total, t.Passed, t.Failed, t.Skipped = prev.Total, prev.Passed, prev.Failed, prev.Skipped
	t.Failures, t.PackageFailures = prev.Failures, prev.PackageFailures
	v.Tiers[tier] = t
}
