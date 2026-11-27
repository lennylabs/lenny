// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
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
//
// The tier profiles go to a directory the run creates for itself outside
// the checkout, and the merge reads only that directory, so a profile an
// earlier run left, or a file a test writes under tests/results/, is
// never merged. The directory is removed when the run ends. The branch
// under test runs the test binaries that write the profiles, so this is
// no defense against the branch itself, the limit gate_cover_hash.go
// states. The harness is contributor tooling, so this file carries no
// specification annotation.

// coverTiers are the tiers, besides the unit tier, whose tests a gate run
// with --cover builds with coverage of the changed packages, in the order
// their profiles are merged.
var coverTiers = []string{tierComponent, tierContract}

// coverPackagesTimeout bounds the git and `go list` calls that resolve the
// changed packages to import paths.
const coverPackagesTimeout = 5 * time.Minute

// tierCoverProfile returns the path the n-th `go test` invocation of tier
// writes its coverage profile to, in the run's coverage directory dir.
func tierCoverProfile(dir, tier string, n int) string {
	return filepath.Join(dir, fmt.Sprintf("%s-%d.out", tier, n))
}

// tierCoverFlags returns the coverage flags of the n-th `go test`
// invocation of a component or contract plan: atomic mode, the changed
// packages as -coverpkg, and a profile of the invocation's own. A plan
// with no coverage directory or no package to cover gets none.
func tierCoverFlags(p tierPlan, n int) []string {
	if p.coverDir == "" || len(p.coverPkgs) == 0 {
		return nil
	}
	return []string{
		"-covermode=atomic",
		"-coverpkg=" + strings.Join(p.coverPkgs, ","),
		"-coverprofile=" + tierCoverProfile(p.coverDir, p.name, n),
	}
}

// planTierCoverage sets the coverage directory and the packages to cover
// on the plans of coverTiers that the run selected.
func planTierCoverage(plans map[string]tierPlan, dir string, pkgs []string) {
	for _, t := range coverTiers {
		p, ok := plans[t]
		if !ok {
			continue
		}
		p.coverDir = dir
		p.coverPkgs = append([]string{}, pkgs...)
		plans[t] = p
	}
}

// prepareTierCoverage readies the component and contract tiers of a run
// with --cover: it lists the packages the branch changes against base,
// creates the run's coverage directory, and sets both on the plans
// (planTierCoverage). It returns the directory, or "" when the run
// selected neither tier or changed no package, in which case the tiers
// run without coverage. A tier whose coverage cannot be readied does not
// run and fails with the reason, as the unit tier does when its profile
// cannot be readied, so coverage --diff finds no profile that passed.
func (g gateRunner) prepareTierCoverage(v *verdict, plans map[string]tierPlan, base string) string {
	var selected []string
	for _, t := range coverTiers {
		if _, ok := plans[t]; ok {
			selected = append(selected, t)
		}
	}
	if len(selected) == 0 || g.coverPkgs == nil {
		return ""
	}
	pkgs, err := g.coverPkgs(base)
	var dir string
	if err == nil && len(pkgs) > 0 {
		dir, err = os.MkdirTemp("", "lenny-gate-cover-")
	}
	if err != nil {
		for _, t := range selected {
			delete(plans, t)
			v.recordTier(t, verdictstatus.Fail, 0, "ready the coverage of the "+t+" tests: "+err.Error())
		}
		return ""
	}
	if dir != "" {
		planTierCoverage(plans, dir, pkgs)
	}
	return dir
}

// finishTierCoverage merges the component and contract profiles of the
// run's coverage directory dir into profile (mergeTierCoverage), fails
// each tier whose profiles it could not merge, records the tiers whose
// coverage the profile holds as gate.cover_tiers, and removes dir. It runs
// after the last phase and before the gate hashes the profile, so the hash
// covers the merged profile.
func (g gateRunner) finishTierCoverage(v *verdict, dir, profile, root string) {
	if dir != "" {
		defer os.RemoveAll(dir)
	}
	_, statErr := os.Stat(profile)
	unitWrote := statErr == nil
	merged, failed := mergeTierCoverage(dir, profile, root)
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

// mergeTierCoverage merges the profiles of each tier of coverTiers in the
// coverage directory dir into profile, and writes profile when it merged
// any. It returns the tiers whose profiles it merged and, for each tier
// whose profiles it could not read or merge, the reason; that tier's
// coverage is left out. A profile it cannot read is the unit tier's
// failure. A run whose unit tier wrote no profile starts from an empty
// one of mode atomic, the mode tierCoverFlags sets.
func mergeTierCoverage(dir, profile, root string) ([]string, map[string]error) {
	if dir == "" {
		return nil, nil
	}
	files, err := tierProfileFiles(dir)
	if err != nil {
		failed := map[string]error{}
		for _, t := range coverTiers {
			failed[t] = err
		}
		return nil, failed
	}
	acc := newCoverMerge("atomic")
	if f, err := os.Open(profile); err == nil {
		err = acc.add(f)
		f.Close()
		if err != nil {
			return nil, map[string]error{tierUnit: fmt.Errorf("read the coverage profile %s to merge the component and contract profiles into: %w", profile, err)}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, map[string]error{tierUnit: fmt.Errorf("read the coverage profile %s to merge the component and contract profiles into: %w", profile, err)}
	}
	var merged []string
	failed := map[string]error{}
	for _, t := range coverTiers {
		if len(files[t]) == 0 {
			continue
		}
		tier := newCoverMerge(acc.mode)
		if err := tier.addFiles(t, files[t]); err != nil {
			failed[t] = err
			continue
		}
		acc.fold(tier)
		merged = append(merged, t)
	}
	if len(merged) == 0 {
		return nil, failed
	}
	if err := writeFileAtomic(profile, acc.bytes(), 0o644); err != nil {
		for _, t := range merged {
			failed[t] = fmt.Errorf("write the coverage profile %s with the %s coverage: %w", profile, t, err)
		}
		return nil, failed
	}
	matchOwner(profile, root)
	return merged, failed
}

// tierProfileFiles lists the profiles in the coverage directory dir by
// tier, each tier's in name order: the files tierCoverProfile names.
func tierProfileFiles(dir string) (map[string][]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list the coverage directory %s: %w", dir, err)
	}
	files := map[string][]string{}
	for _, e := range entries {
		for _, t := range coverTiers {
			if strings.HasPrefix(e.Name(), t+"-") && strings.HasSuffix(e.Name(), ".out") {
				files[t] = append(files[t], filepath.Join(dir, e.Name()))
			}
		}
	}
	return files, nil
}

// coverMerge accumulates Go coverage profiles of one mode: a block that
// several profiles name gets the sum of its counts (in set mode, 1 when
// any profile covers it), and the order in which blocks first appear is
// kept. It reads each profile line by line and holds one entry per
// distinct block, so its memory grows with the blocks of the covered
// packages rather than with the number of profiles.
type coverMerge struct {
	mode   string
	counts map[string]int64
	order  []string
}

func newCoverMerge(mode string) *coverMerge {
	return &coverMerge{mode: mode, counts: map[string]int64{}}
}

// add merges one profile read from r.
func (m *coverMerge) add(r io.Reader) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return err
		}
		return errors.New("it is empty")
	}
	mode, ok := strings.CutPrefix(sc.Text(), "mode: ")
	if !ok || mode == "" {
		return errors.New("it does not open with a mode line")
	}
	if mode != m.mode {
		return fmt.Errorf("its mode is %s and the profile it merges into has mode %s", mode, m.mode)
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		cut := strings.LastIndexByte(line, ' ')
		if cut < 0 {
			return fmt.Errorf("malformed profile line %q", line)
		}
		n, err := strconv.ParseInt(line[cut+1:], 10, 64)
		if err != nil {
			return fmt.Errorf("malformed count in profile line %q", line)
		}
		m.count(line[:cut], n)
	}
	return sc.Err()
}

// addFiles merges each of a tier's profiles.
func (m *coverMerge) addFiles(tier string, files []string) error {
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			return fmt.Errorf("read the %s coverage profile %s: %w", tier, name, err)
		}
		err = m.add(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("merge the %s coverage profile %s: %w", tier, name, err)
		}
	}
	return nil
}

// count adds n to block.
func (m *coverMerge) count(block string, n int64) {
	prev, seen := m.counts[block]
	if !seen {
		m.order = append(m.order, block)
	}
	if m.mode == "set" {
		if prev > 0 || n > 0 {
			m.counts[block] = 1
		} else {
			m.counts[block] = 0
		}
		return
	}
	m.counts[block] = prev + n
}

// fold merges other, of the same mode, into m.
func (m *coverMerge) fold(other *coverMerge) {
	for _, block := range other.order {
		m.count(block, other.counts[block])
	}
}

// bytes renders the merged profile.
func (m *coverMerge) bytes() []byte {
	var out bytes.Buffer
	out.WriteString("mode: " + m.mode + "\n")
	for _, block := range m.order {
		fmt.Fprintf(&out, "%s %d\n", block, m.counts[block])
	}
	return out.Bytes()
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
	out, err := gitOutput(ctx, root, "diff", "--name-only", "-z", "--diff-filter=d", base, "HEAD", "--", "*.go")
	if err != nil {
		return nil, fmt.Errorf("list the Go files changed since %s: %w", shortCommit(base), err)
	}
	var dirs []string
	for _, d := range changedCoverPaths(strings.Split(out, "\x00")) {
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
