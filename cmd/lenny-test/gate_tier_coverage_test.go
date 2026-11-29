// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/cmd/lenny-test/verdictstatus"
)

// The coverage of the component and contract tiers in a gate run with
// --cover is contributor tooling (change 0181, CV-1 to CV-3), so these
// cases carry no specification annotation.

// argIndex returns the index of the first argument with prefix, or -1.
func argIndex(args []string, prefix string) int {
	for i, a := range args {
		if strings.HasPrefix(a, prefix) {
			return i
		}
	}
	return -1
}

// TestTierCoverFlagsCoverTheChangedPackagesInEachInvocation checks that a
// component or contract plan with a coverage directory and changed packages
// gives each `go test` invocation atomic mode, the packages as -coverpkg,
// and a profile of its own, ahead of the package arguments, and that a
// plan without them gets no coverage flag.
func TestTierCoverFlagsCoverTheChangedPackagesInEachInvocation(t *testing.T) {
	dir := t.TempDir()
	pkgs := []string{"github.com/lennylabs/lenny/pkg/a", "github.com/lennylabs/lenny/pkg/b"}
	plan := tierPlan{
		name:      tierComponent,
		pkgs:      []string{"./tests/component/a"},
		funcs:     map[string][]string{"./tests/component/b": {"TestB"}},
		cover:     newTierCoverage(dir),
		coverPkgs: pkgs,
	}
	calls := recordGoTest(t)
	runScopedTier("component", []string{"-count=1", "-tags=component"}, plan)
	if len(*calls) != 2 {
		t.Fatalf("invocations = %v; want two", *calls)
	}
	for n, args := range *calls {
		want := []string{
			"-covermode=atomic",
			"-coverpkg=" + strings.Join(pkgs, ","),
			"-coverprofile=" + filepath.Join(dir, "component-"+string(rune('0'+n))+".out"),
		}
		for _, w := range want {
			if !slices.Contains(args, w) {
				t.Errorf("invocation %d = %v; want %s", n, args, w)
			}
		}
		if cov, first := argIndex(args, "-coverpkg="), argIndex(args, "./tests/"); first >= 0 && cov > first {
			t.Errorf("invocation %d = %v; want the coverage flags before the packages", n, args)
		}
	}

	if got := plan.cover.written()[tierComponent]; !reflect.DeepEqual(got, []string{filepath.Join(dir, "component-0.out"), filepath.Join(dir, "component-1.out")}) {
		t.Errorf("recorded component profiles = %v; want one per invocation", got)
	}

	*calls = nil
	runContractTier(tierPlan{name: tierContract, cover: newTierCoverage(dir), coverPkgs: pkgs})
	if args := (*calls)[0]; !slices.Contains(args, "-coverprofile="+filepath.Join(dir, "contract-0.out")) || argIndex(args, "-coverpkg=") > argIndex(args, "./tests/contract/...") {
		t.Errorf("the unscoped contract invocation = %v; want its profile and -coverpkg before the packages", args)
	}
	*calls = nil
	runComponentTier(tierPlan{name: tierComponent, cover: newTierCoverage(dir), coverPkgs: pkgs})
	if args := (*calls)[0]; !slices.Contains(args, "-coverprofile="+filepath.Join(dir, "component-0.out")) || argIndex(args, "-coverpkg=") > argIndex(args, "./tests/component/...") {
		t.Errorf("the unscoped component invocation = %v; want its profile and -coverpkg before the packages", args)
	}

	for _, p := range []tierPlan{
		{name: tierContract, pkgs: []string{"./tests/contract/a"}},
		{name: tierContract, pkgs: []string{"./tests/contract/a"}, cover: newTierCoverage(dir)},
		{name: tierContract, pkgs: []string{"./tests/contract/a"}, coverPkgs: pkgs},
	} {
		*calls = nil
		runContractTier(p)
		if args := (*calls)[0]; argIndex(args, "-cover") >= 0 {
			t.Errorf("plan %+v ran %v; want no coverage flag", p, args)
		}
	}
}

// tierCoverRunner returns a lane runner whose changed packages are pkgs,
// whose unit tier writes unitProfile to profile, and whose component and
// contract tiers write the given tier profiles through the plan's flags,
// recording each plan in l.
func tierCoverRunner(t *testing.T, l *laneLog, profile, unitProfile string, pkgs []string, listErr error, tierProfiles map[string]string) gateRunner {
	t.Helper()
	g := laneRunner(l, nil, nil)
	g.coverPkgs = func(string, string) ([]string, error) { return pkgs, listErr }
	wrap := func(name string, write func(p tierPlan)) {
		inner := g.exec[name]
		g.exec[name] = func(p tierPlan) (string, string, *tierResult) {
			write(p)
			return inner(p)
		}
	}
	wrap(tierUnit, func(tierPlan) {
		if unitProfile == "" {
			return
		}
		if err := os.WriteFile(profile, []byte(unitProfile), 0o644); err != nil {
			t.Error(err)
		}
	})
	for _, tier := range coverTiers {
		tier := tier
		wrap(tier, func(p tierPlan) {
			body, ok := tierProfiles[tier]
			if !ok || p.cover == nil {
				return
			}
			if err := os.WriteFile(p.cover.profile(tier, 0), []byte(body), 0o644); err != nil {
				t.Error(err)
			}
			// A test that writes a profile of another name into the
			// coverage directory is not merged.
			if err := os.WriteFile(tierCoverProfile(p.cover.dir, tier, 9), []byte("mode: atomic\nm/pkg/a/planted.go:1.1,2.2 1 9\n"), 0o644); err != nil {
				t.Error(err)
			}
		})
	}
	return g
}

// runWithCover runs g with --cover into profile.
func runWithCover(g gateRunner, root, profile string) *verdict {
	return g.run(gateOptions{root: root, base: "main", rdepsDepth: fullRdepsDepth, cover: true, coverProfile: profile, environment: "lenny-gate:test"})
}

// TestGateCoverMergesTheComponentAndContractProfiles checks that a run
// with --cover gives the component and contract plans the changed
// packages and a coverage directory of the run's own outside the results
// directory, merges the tier profiles into the unit profile before
// hashing it, ignores a profile-like file under tests/results/, removes
// the directory, and records the tiers in the verdict and the summary.
func TestGateCoverMergesTheComponentAndContractProfiles(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "tests", "results", "cover.out")
	if err := os.MkdirAll(filepath.Dir(profile), 0o755); err != nil {
		t.Fatal(err)
	}
	planted := filepath.Join(filepath.Dir(profile), "contract-7.out")
	if err := os.WriteFile(planted, []byte("mode: atomic\nm/pkg/a/d.go:1.1,2.2 1 9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs := []string{"m/pkg/a"}
	l := &laneLog{}
	g := tierCoverRunner(t, l, profile, "mode: atomic\nm/pkg/a/a.go:1.1,2.2 1 1\nm/pkg/a/b.go:1.1,2.2 1 0\n", pkgs, nil, map[string]string{
		tierComponent: "mode: atomic\nm/pkg/a/b.go:1.1,2.2 1 2\n",
		tierContract:  "mode: atomic\nm/pkg/a/c.go:1.1,2.2 1 3\n",
	})
	v := runWithCover(g, root, profile)

	cover := l.plans[tierComponent].cover
	if cover == nil {
		t.Fatal("the component plan carries no coverage")
	}
	dir := cover.dir
	for _, tier := range coverTiers {
		p := l.plans[tier]
		if p.cover != cover || !reflect.DeepEqual(p.coverPkgs, pkgs) {
			t.Errorf("the %s plan has coverage %+v and packages %v; want the run's coverage and %v", tier, p.cover, p.coverPkgs, pkgs)
		}
	}
	if strings.HasPrefix(dir, root) {
		t.Errorf("the coverage directory %s is inside the checkout %s", dir, root)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the coverage directory %s is still there after the run: %v", dir, err)
	}
	body, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	want := "mode: atomic\nm/pkg/a/a.go:1.1,2.2 1 1\nm/pkg/a/b.go:1.1,2.2 1 2\nm/pkg/a/c.go:1.1,2.2 1 3\n"
	if string(body) != want {
		t.Errorf("merged profile =\n%s\nwant\n%s", body, want)
	}
	if v.Gate.CoverProfileSHA256 != bytesSHA256(body) {
		t.Errorf("the verdict's hash %s is not the merged profile's", v.Gate.CoverProfileSHA256)
	}
	if _, err := os.Stat(planted); err != nil {
		t.Errorf("the run removed a file it did not write: %v", err)
	}
	if !reflect.DeepEqual(v.Gate.CoverTiers, []string{tierUnit, tierComponent, tierContract}) {
		t.Errorf("gate.cover_tiers = %v", v.Gate.CoverTiers)
	}
	if v.Verdict != verdictstatus.VerdictPass {
		t.Errorf("verdict %s: %+v", v.Verdict, v.Tiers)
	}
	var b strings.Builder
	printGateSummary(&b, v, "x")
	if !strings.Contains(b.String(), "the coverage of the unit, component, and contract tests") {
		t.Errorf("summary lacks the coverage tiers:\n%s", b.String())
	}
	hist := filepath.Join(t.TempDir(), verdictHistoryFile)
	if err := appendHistory(hist, v); err != nil {
		t.Fatal(err)
	}
	line, err := os.ReadFile(hist)
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		CoverTiers []string `json:"cover_tiers"`
	}
	if err := json.Unmarshal(line, &rec); err != nil || !reflect.DeepEqual(rec.CoverTiers, v.Gate.CoverTiers) {
		t.Errorf("the history line %s lacks the coverage tiers (%v)", line, err)
	}
}

// TestGateCoverWithoutAUnitProfileMergesIntoAnEmptyOne checks that a run
// whose unit tier wrote no profile merges the tier profiles into an empty
// one of mode atomic and records only those tiers.
func TestGateCoverWithoutAUnitProfileMergesIntoAnEmptyOne(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	g := tierCoverRunner(t, &laneLog{}, profile, "", []string{"m/pkg/a"}, nil, map[string]string{
		tierComponent: "mode: atomic\nm/pkg/a/b.go:1.1,2.2 1 2\n",
	})
	v := runWithCover(g, root, profile)
	if body, _ := os.ReadFile(profile); string(body) != "mode: atomic\nm/pkg/a/b.go:1.1,2.2 1 2\n" {
		t.Errorf("profile = %q", body)
	}
	if !reflect.DeepEqual(v.Gate.CoverTiers, []string{tierComponent}) {
		t.Errorf("gate.cover_tiers = %v; want the component tier alone", v.Gate.CoverTiers)
	}
}

// TestGateCoverFailsATierWhoseProfileCannotBeMerged checks that a tier
// profile of another mode fails its tier, keeps the tier's counts, leaves
// the tier out of gate.cover_tiers, and keeps the other tier's coverage.
func TestGateCoverFailsATierWhoseProfileCannotBeMerged(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	g := tierCoverRunner(t, &laneLog{}, profile, "mode: atomic\nm/pkg/a/a.go:1.1,2.2 1 1\n", []string{"m/pkg/a"}, nil, map[string]string{
		tierComponent: "mode: set\nm/pkg/a/b.go:1.1,2.2 1 1\n",
		tierContract:  "mode: atomic\nm/pkg/a/c.go:1.1,2.2 1 3\n",
	})
	v := runWithCover(g, root, profile)
	comp := v.Tiers[tierComponent]
	if v.Verdict != verdictstatus.VerdictFail || comp.Status != verdictstatus.Fail || !strings.Contains(comp.Detail, "merge the component coverage profile") {
		t.Errorf("verdict %s, component %+v; want the component tier failed on the merge", v.Verdict, comp)
	}
	if comp.Total != 1 || comp.Passed != 1 {
		t.Errorf("component counts %d/%d; want the run's 1/1 kept", comp.Passed, comp.Total)
	}
	if !reflect.DeepEqual(v.Gate.CoverTiers, []string{tierUnit, tierContract}) {
		t.Errorf("gate.cover_tiers = %v; want unit and contract", v.Gate.CoverTiers)
	}
	if body, _ := os.ReadFile(profile); !strings.Contains(string(body), "c.go") || strings.Contains(string(body), "b.go") {
		t.Errorf("profile = %q; want the contract coverage and not the component's", body)
	}
}

// TestGateCoverFailsTheTiersWhenTheChangedPackagesCannotBeListed checks
// that a run that cannot list the changed packages does not run the
// component and contract tiers and fails them with the reason.
func TestGateCoverFailsTheTiersWhenTheChangedPackagesCannotBeListed(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	l := &laneLog{}
	g := tierCoverRunner(t, l, profile, "", nil, errors.New("go list failed"), nil)
	v := runWithCover(g, root, profile)
	for _, tier := range coverTiers {
		if l.index("start "+tier) >= 0 {
			t.Errorf("the %s tier ran: %v", tier, l.events)
		}
		if st := v.Tiers[tier]; st.Status != verdictstatus.Fail || !strings.Contains(st.Detail, "go list failed") {
			t.Errorf("tier %s = %+v; want a failure naming the listing", tier, st)
		}
	}
	if v.Verdict != verdictstatus.VerdictFail {
		t.Errorf("verdict %s", v.Verdict)
	}
}

// TestGateCoverWithNoChangedPackageRunsTheTiersWithoutCoverage checks that
// a branch that changes no measured package runs the component and
// contract tiers without coverage flags, and that a run without --cover
// never lists the changed packages.
func TestGateCoverWithNoChangedPackageRunsTheTiersWithoutCoverage(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	l := &laneLog{}
	g := tierCoverRunner(t, l, profile, "", nil, nil, nil)
	runWithCover(g, root, profile)
	for _, tier := range coverTiers {
		if p := l.plans[tier]; p.cover != nil || len(p.coverPkgs) > 0 || len(tierCoverFlags(p, 0)) > 0 {
			t.Errorf("the %s plan %+v carries coverage with no changed package", tier, p)
		}
	}
	g.coverPkgs = func(string, string) ([]string, error) {
		t.Error("a run without --cover listed the changed packages")
		return nil, nil
	}
	g.run(gateOptions{root: root, base: "main", rdepsDepth: fullRdepsDepth, coverProfile: profile, environment: "lenny-gate:test"})
}

// TestChangedCoverPathsKeepTheFilesCoverageDiffMeasures checks the
// directories whose packages a run covers: those of changed non-test Go
// files outside a tier's test directory, testdata, and vendor, once each.
func TestChangedCoverPathsKeepTheFilesCoverageDiffMeasures(t *testing.T) {
	got := changedCoverPaths([]string{
		"pkg/a/a.go",
		"pkg/a/b.go",
		"pkg/a/a_test.go",
		"pkg/b/b_test.go",
		"cmd/lenny-test/main.go",
		"tests/component/x/x.go",
		"tests/testinfra/containers/postgres.go",
		"pkg/c/testdata/fixture.go",
		"vendor/example.com/v/v.go",
		"main.go",
		"README.md",
	})
	want := []string{".", "cmd/lenny-test", "pkg/a", "tests/testinfra/containers"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changedCoverPaths = %v; want %v", got, want)
	}
}

// TestChangedCoverPackagesListsTheModulePackagesTheBranchChanges checks
// the listing against a module in a git repository: a changed production
// file selects its package, a test-only change and a deleted package
// select nothing, a directory with no buildable file is left out, and a
// package whose files carry a tier's build tag is listed for that tier
// alone.
func TestChangedCoverPackagesListsTheModulePackagesTheBranchChanges(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("blocked: go is not on PATH")
	}
	r := newLintRepo(t, "main")
	r.commit("go.mod", "module example.com/m\n\ngo 1.22\n", "module")
	r.commit("pkg/keep/keep.go", "package keep\n", "keep")
	r.commit("pkg/gone/gone.go", "package gone\n", "gone")
	r.commit("pkg/tested/tested.go", "package tested\n", "tested")
	base := r.git("rev-parse", "HEAD")
	r.commit("pkg/keep/keep.go", "package keep\n\nfunc F() {}\n", "change keep")
	r.commit("pkg/tested/tested_test.go", "package tested\n", "test only")
	r.commit("pkg/ignored/ignored.go", "//go:build never\n\npackage ignored\n", "never built")
	r.commit("pkg/tagged/tagged.go", "//go:build component\n\npackage tagged\n", "component only")
	r.git("rm", "-q", "pkg/gone/gone.go")
	r.git("commit", "-q", "-m", "remove gone")

	got, err := changedCoverPackages(r.root, base, tierContract)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"example.com/m/pkg/keep"}; !reflect.DeepEqual(got, want) {
		t.Errorf("changedCoverPackages with the contract tag = %v; want %v", got, want)
	}
	got, err = changedCoverPackages(r.root, base, tierComponent)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"example.com/m/pkg/keep", "example.com/m/pkg/tagged"}; !reflect.DeepEqual(got, want) {
		t.Errorf("changedCoverPackages with the component tag = %v; want %v", got, want)
	}
	if got, err := changedCoverPackages(r.root, "HEAD", tierComponent); err != nil || len(got) != 0 {
		t.Errorf("no change: %v, %v; want none", got, err)
	}
	if _, err := changedCoverPackages(r.root, "no-such-ref", tierComponent); err == nil {
		t.Error("an unknown base listed packages")
	}
}

// TestCoverageDiffNoteNamesTheCoverageTiers checks that the note of
// coverage --diff names the tiers whose coverage the gate run's profile
// holds, as its verdict records them.
func TestCoverageDiffNoteNamesTheCoverageTiers(t *testing.T) {
	r := newLintRepo(t, "main")
	head := r.git("rev-parse", "HEAD")
	profile := filepath.Join(r.root, coverProfileFile)
	written := []byte("mode: atomic\nexample.com/m/a.go:1.1,2.2 1 1\n")
	hash := profileHash(written)
	writeCoverHistory(t, r.root, []historyLine{{RunID: "c1", Verdict: "PASS", TriggerMode: "gate", GitRevision: head, Cover: true, CoverProfileSHA256: hash}}, map[string]string{"c1": "-"})
	body, err := json.Marshal(map[string]any{"verdict": "PASS", "gate": map[string]any{
		"cover": true, "cover_profile_sha256": hash,
		"restricted_to": []string{tierStatic, tierUnit, tierComponent, tierContract},
		"cover_tiers":   []string{tierUnit, tierComponent, tierContract},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.root, gateResultsDir, "gate-c1.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	note, err := checkProfileAgainstGate(r.root, profile, written, true)
	if err != nil || !strings.Contains(note, "it holds the coverage of the unit, component, and contract tests") {
		t.Errorf("note %q, %v; want the coverage tiers named", note, err)
	}
}

// TestGateCoverWithoutComponentOrContractTiersMergesNothing checks that a
// run whose selection holds neither tier creates no coverage directory,
// lists no package, and records the unit tier alone.
func TestGateCoverWithoutComponentOrContractTiersMergesNothing(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	g := tierCoverRunner(t, &laneLog{}, profile, "mode: atomic\nm/pkg/a/a.go:1.1,2.2 1 1\n", nil, nil, nil)
	g.coverPkgs = func(string, string) ([]string, error) {
		t.Error("a run that selected neither tier listed the changed packages")
		return nil, nil
	}
	g.plan = func(string, int, bool) (resolvedSelector, error) {
		return resolvedSelector{tiers: []tierPlan{{name: tierStatic}, {name: tierUnit, pkgs: []string{"./pkg/a"}}}}, nil
	}
	v := runWithCover(g, root, profile)
	if !reflect.DeepEqual(v.Gate.CoverTiers, []string{tierUnit}) {
		t.Errorf("gate.cover_tiers = %v; want the unit tier alone", v.Gate.CoverTiers)
	}
	if body, _ := os.ReadFile(profile); string(body) != "mode: atomic\nm/pkg/a/a.go:1.1,2.2 1 1\n" {
		t.Errorf("profile = %q; want the unit profile unchanged", body)
	}
}

// TestCoverMergeSumsCountsAndRefusesAMalformedProfile checks the merge of
// tier profiles: counts of a block several profiles name are summed in
// atomic mode and capped at 1 in set mode, first-seen order is kept, and
// an empty profile, a missing mode line, another mode, and a malformed
// line or count are refused.
func TestCoverMergeSumsCountsAndRefusesAMalformedProfile(t *testing.T) {
	m := newCoverMerge("atomic")
	for _, p := range []string{"mode: atomic\na.go:1.1,2.2 1 1\nb.go:1.1,2.2 1 0\n", "mode: atomic\n\nb.go:1.1,2.2 1 2\na.go:1.1,2.2 1 3\n"} {
		if err := m.add(strings.NewReader(p)); err != nil {
			t.Fatal(err)
		}
	}
	if got := string(m.bytes()); got != "mode: atomic\na.go:1.1,2.2 1 4\nb.go:1.1,2.2 1 2\n" {
		t.Errorf("atomic merge = %q", got)
	}
	s := newCoverMerge("set")
	other := newCoverMerge("set")
	if err := s.add(strings.NewReader("mode: set\na.go:1.1,2.2 1 1\nb.go:1.1,2.2 1 0\n")); err != nil {
		t.Fatal(err)
	}
	if err := other.add(strings.NewReader("mode: set\na.go:1.1,2.2 1 1\nb.go:1.1,2.2 1 0\nc.go:1.1,2.2 1 1\n")); err != nil {
		t.Fatal(err)
	}
	s.fold(other)
	if got := string(s.bytes()); got != "mode: set\na.go:1.1,2.2 1 1\nb.go:1.1,2.2 1 0\nc.go:1.1,2.2 1 1\n" {
		t.Errorf("set merge = %q", got)
	}
	for body, want := range map[string]string{
		"":                              "empty",
		"a.go:1.1,2.2 1 1\n":            "mode line",
		"mode: set\na.go:1.1,2.2 1 1\n": "mode is set",
		"mode: atomic\nnospace\n":       "malformed profile line",
		"mode: atomic\na.go:1.1 1 x\n":  "malformed count",
	} {
		err := newCoverMerge("atomic").add(strings.NewReader(body))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("add(%q) = %v; want an error naming %q", body, err, want)
		}
	}
}

// TestMergeTierCoverageReadsEveryProfileOfATier checks the merge of the
// recorded tier profiles: several profiles of one tier, and a block a
// profile repeats once per test package, are summed; a file of the
// coverage directory that no invocation was given is ignored; a recorded
// profile that was never written is skipped; the profile's directory is
// created; and a profile that cannot be written fails the tiers whose
// coverage it would hold.
func TestMergeTierCoverageReadsEveryProfileOfATier(t *testing.T) {
	dir := t.TempDir()
	c := newTierCoverage(dir)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(c.profile(tierComponent, 0), "mode: atomic\nm/a.go:1.1,2.2 1 1\nm/a.go:1.1,2.2 1 0\nm/b.go:1.1,2.2 1 0\n")
	write(c.profile(tierComponent, 1), "mode: atomic\nm/b.go:1.1,2.2 1 4\n")
	write(c.profile(tierContract, 0), "mode: atomic\nm/c.go:1.1,2.2 1 0\n")
	c.profile(tierContract, 1) // an invocation that wrote no profile
	write(tierCoverProfile(dir, tierComponent, 7), "mode: atomic\nm/z.go:1.1,2.2 1 9\n")
	write(filepath.Join(dir, "other.out"), "mode: atomic\nm/z.go:1.1,2.2 1 9\n")
	profile := filepath.Join(t.TempDir(), "new", "cover.out")
	merged, failed := mergeTierCoverage(c, profile, ".")
	if len(failed) != 0 || !reflect.DeepEqual(merged, []string{tierComponent, tierContract}) {
		t.Fatalf("merged %v, failed %v", merged, failed)
	}
	body, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	if want := "mode: atomic\nm/a.go:1.1,2.2 1 1\nm/b.go:1.1,2.2 1 4\nm/c.go:1.1,2.2 1 0\n"; string(body) != want {
		t.Errorf("profile = %q, want %q", body, want)
	}

	writeMergedProfile = func(string, []byte, os.FileMode) error { return errors.New("disk full") }
	merged, failed = mergeTierCoverage(c, filepath.Join(t.TempDir(), "cover.out"), ".")
	writeMergedProfile = writeFileAtomic
	if len(merged) != 0 || failed[tierComponent] == nil || failed[tierContract] == nil {
		t.Errorf("an unwritable profile: merged %v, failed %v; want both tiers failed", merged, failed)
	}
	if merged, failed := mergeTierCoverage(nil, profile, "."); merged != nil || failed != nil {
		t.Errorf("no tier coverage: merged %v, failed %v; want nothing", merged, failed)
	}
}

// TestGateCoverFailsTheUnitTierWhenItsProfileCannotBeMergedInto checks
// that a unit profile the merge cannot read fails the unit tier, records
// the reason as its coverage error, and leaves the profile as the unit
// run wrote it.
func TestGateCoverFailsTheUnitTierWhenItsProfileCannotBeMergedInto(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	unit := "mode: set\nm/pkg/a/a.go:1.1,2.2 1 1\n"
	g := tierCoverRunner(t, &laneLog{}, profile, unit, []string{"m/pkg/a"}, nil, map[string]string{
		tierComponent: "mode: atomic\nm/pkg/a/b.go:1.1,2.2 1 2\n",
	})
	v := runWithCover(g, root, profile)
	st := v.Tiers[tierUnit]
	if v.Verdict != verdictstatus.VerdictFail || st.Status != verdictstatus.Fail || !strings.Contains(st.CoverageError, "merge the component and contract profiles into") {
		t.Errorf("verdict %s, unit %+v; want the unit tier failed on the merge", v.Verdict, st)
	}
	if body, _ := os.ReadFile(profile); string(body) != unit {
		t.Errorf("profile = %q; want the unit profile unchanged", body)
	}
}

// TestGateCoverFailsTheTiersWhenTheCoverageDirectoryCannotBeCreated
// checks that a run that cannot create its coverage directory does not
// run the component and contract tiers and fails them with the reason.
func TestGateCoverFailsTheTiersWhenTheCoverageDirectoryCannotBeCreated(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	l := &laneLog{}
	g := tierCoverRunner(t, l, profile, "", []string{"m/pkg/a"}, nil, nil)
	g.coverMkdir = func() (string, error) { return "", errors.New("no space left") }
	v := runWithCover(g, root, profile)
	for _, tier := range coverTiers {
		if l.index("start "+tier) >= 0 {
			t.Errorf("the %s tier ran: %v", tier, l.events)
		}
		if st := v.Tiers[tier]; st.Status != verdictstatus.Fail || !strings.Contains(st.Detail, "no space left") {
			t.Errorf("tier %s = %+v; want a failure naming the directory", tier, st)
		}
	}
}

// TestGateCoverListsTheChangedPackagesOfEachTier checks that each tier's
// plan covers the changed packages that load with its own build tag, and
// that a tier with none runs without coverage.
func TestGateCoverListsTheChangedPackagesOfEachTier(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "cover.out")
	l := &laneLog{}
	g := tierCoverRunner(t, l, profile, "", nil, nil, nil)
	g.coverPkgs = func(_, tier string) ([]string, error) {
		if tier == tierComponent {
			return []string{"m/pkg/a", "m/pkg/c"}, nil
		}
		return nil, nil
	}
	runWithCover(g, root, profile)
	if p := l.plans[tierComponent]; p.cover == nil || !reflect.DeepEqual(p.coverPkgs, []string{"m/pkg/a", "m/pkg/c"}) {
		t.Errorf("the component plan covers %v with %+v; want its own packages", p.coverPkgs, p.cover)
	}
	if p := l.plans[tierContract]; p.cover != nil || len(p.coverPkgs) > 0 {
		t.Errorf("the contract plan covers %v with %+v; want no coverage", p.coverPkgs, p.cover)
	}
}
