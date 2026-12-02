// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// writeYAML drops a file under t.TempDir() and returns the path.
func writeYAML(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// readFixture returns the body of a fixture register held under
// testdata.
//
// A case whose fixture has to present a reserved noun phrase, a retired
// anchor, or the retired citation form verbatim holds that text here
// rather than in a Go string literal in this source. Fixture text of
// that kind is input to a gate rather than a pointer into the
// specification, and its route out of the population is the deletion of
// the case rather than a retirement, so a baseline entry or a per-file
// count seeded for it would never fall. testdata sits outside the read
// domain of the citation resolver, the ratchet, and the residual scan,
// and outside the write domain of every pass, so no gate reports its own
// input.
//
// spec: §28.1 (N3, the naming law: the prohibition's domain excludes the
// fixture trees)
func readFixture(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read the fixture %s: %v", name, err)
	}
	return string(body)
}

// expectFail asserts a check failed and the detail contains every
// substring in want. expectPass asserts OK status.
func expectFail(t *testing.T, r checkResult, want ...string) {
	t.Helper()
	if r.ok {
		t.Fatalf("expected fail, got ok: %s", r.detail)
	}
	for _, w := range want {
		if !strings.Contains(r.detail, w) {
			t.Errorf("detail missing %q: %s", w, r.detail)
		}
	}
}

func expectPass(t *testing.T, r checkResult) {
	t.Helper()
	if !r.ok {
		t.Fatalf("expected ok, got fail: %s", r.detail)
	}
}

// ---- groups.yaml --------------------------------------------------

func TestValidateGroupsYAMLHappy(t *testing.T) {
	path := writeYAML(t, "groups.yaml", `
version: 1
groups:
  pr-fast:
    description: Fast PR feedback.
    selectors:
      changed: true
      tiers: [static, unit, component]
  pr:
    description: The merge gate's tiers.
    selectors:
      gate: merge
  phase-0-gate:
    selectors:
      tiers: [static, docs]
`)
	expectPass(t, validateGroupsYAML(path))
}

func TestValidateGroupsYAMLMissingVersion(t *testing.T) {
	path := writeYAML(t, "groups.yaml", `groups: {}`)
	expectFail(t, validateGroupsYAML(path), "expected version 1")
}

func TestValidateGroupsYAMLEmptySelectors(t *testing.T) {
	path := writeYAML(t, "groups.yaml", `
version: 1
groups:
  broken:
    description: Has no selectors.
    selectors: {}
`)
	expectFail(t, validateGroupsYAML(path), "broken", "empty")
}

func TestValidateGroupsYAMLUnknownTier(t *testing.T) {
	path := writeYAML(t, "groups.yaml", `
version: 1
groups:
  bad-tier:
    description: References a tier that does not exist.
    selectors:
      tier: nonexistent
`)
	expectFail(t, validateGroupsYAML(path), "nonexistent")
}

// TestValidateGroupsYAMLRefusesAnUnknownGateAndMaxTier pins the group
// bounds of change 0116 (CS-7): a gate must name the merge, area, or
// release gate, and max_tier, which the gates replace, is refused rather
// than ignored. It tests contributor tooling, so it carries no spec
// annotation.
func TestValidateGroupsYAMLRefusesAnUnknownGateAndMaxTier(t *testing.T) {
	path := writeYAML(t, "groups.yaml", `
version: 1
groups:
  bad-gate:
    description: Names a gate that does not exist.
    selectors:
      gate: nightly
`)
	expectFail(t, validateGroupsYAML(path), "unknown gate", "nightly")
	path = writeYAML(t, "groups.yaml", `
version: 1
groups:
  old-bound:
    description: Uses the removed bound.
    selectors:
      max_tier: component
`)
	expectFail(t, validateGroupsYAML(path), "max_tier is removed")
	path = writeYAML(t, "groups.yaml", `
version: 1
groups:
  empty-bound:
    description: A gate that keeps none of the group's tiers.
    selectors:
      gate: merge
      tiers: [e2e_kind]
      include:
        - tier: chaos
          subset: core
`)
	expectFail(t, validateGroupsYAML(path), "keeps none of the tiers", "e2e_kind, chaos")
	path = writeYAML(t, "groups.yaml", `
version: 1
groups:
  shared-bound:
    description: A gate that keeps one of the group's tiers.
    selectors:
      gate: area
      tiers: [unit, e2e_kind]
`)
	expectPass(t, validateGroupsYAML(path))
}

func TestValidateGroupsYAMLDescriptionRequiredForNonGate(t *testing.T) {
	path := writeYAML(t, "groups.yaml", `
version: 1
groups:
  nightly:
    selectors:
      tiers: [unit]
`)
	expectFail(t, validateGroupsYAML(path), "nightly", "missing description")
}

func TestValidateGroupsYAMLPhaseGateSkipsDescription(t *testing.T) {
	path := writeYAML(t, "groups.yaml", `
version: 1
groups:
  phase-7-gate:
    selectors:
      tiers: [unit]
`)
	expectPass(t, validateGroupsYAML(path))
}

func TestValidateGroupsYAMLMissing(t *testing.T) {
	expectFail(t, validateGroupsYAML("/nonexistent/path"), "could not read")
}

// ---- groups.subsets.yaml ------------------------------------------

func TestValidateGroupsSubsetsYAMLHappy(t *testing.T) {
	path := writeYAML(t, "groups.subsets.yaml", `
version: 1
subsets:
  critical-path:
    tier: e2e_kind
    tests:
      - tests/e2e_kind/foo_test.go
  bundled-runtimes:
    tier: conformance
    runtimes: [echo]
  load-ref:
    tier: load_kind
    scenarios_ref: full-system
  load-with-scenarios:
    tier: load_kind
    scenarios:
      - tests/load_kind/scenarios/foo.go
  load-local-ref:
    tier: load_local
    scenarios:
      - tests/load_local/scenarios/foo/scenario.go
  load-cloud-ref:
    tier: load_cloud
    scenarios:
      - tests/load_cloud/scenarios/foo/main.js
  matrix:
    tier: integration
    run: TestX|TestY
`)
	expectPass(t, validateGroupsSubsetsYAML(path))
}

func TestValidateGroupsSubsetsYAMLNoContent(t *testing.T) {
	path := writeYAML(t, "groups.subsets.yaml", `
version: 1
subsets:
  empty:
    tier: unit
`)
	expectFail(t, validateGroupsSubsetsYAML(path), "empty", "no tests")
}

func TestValidateGroupsSubsetsYAMLUnknownTier(t *testing.T) {
	path := writeYAML(t, "groups.subsets.yaml", `
version: 1
subsets:
  wrong:
    tier: madeup
    tests: [foo]
`)
	expectFail(t, validateGroupsSubsetsYAML(path), "wrong", "madeup")
}

func TestValidateGroupsSubsetsYAMLAcceptsAllSentinel(t *testing.T) {
	path := writeYAML(t, "groups.subsets.yaml", `
version: 1
subsets:
  full-cloud:
    tier: e2e_cloud
    tests: all
`)
	expectPass(t, validateGroupsSubsetsYAML(path))
}

// ---- flake-budget.yaml --------------------------------------------

// flakeEntry renders one quarantine entry with every required field,
// leaving out the fields named in omit.
func flakeEntry(test, eta string, omit ...string) string {
	fields := []struct{ key, value string }{
		{"test", test},
		{"package", "pkg/foo"},
		{"owner", "alice"},
		{"reason", "fails one run in twenty when the scheduler is loaded"},
		{"issue", "https://github.com/lennylabs/lenny/issues/42"},
		{"eta", eta},
		{"root_cause", "flaky-time"},
	}
	var b strings.Builder
	for i, f := range fields {
		if contains(omit, f.key) {
			continue
		}
		prefix := "    "
		if i == 0 {
			prefix = "  - "
		}
		fmt.Fprintf(&b, "%s%s: %s\n", prefix, f.key, f.value)
	}
	return b.String()
}

func futureETA(days int) string {
	return time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02")
}

func TestValidateFlakeBudgetHappy(t *testing.T) {
	path := writeYAML(t, "flake-budget.yaml", "version: 1\ncap: 2\nquarantined:\n"+flakeEntry("TestFlaky", futureETA(30)))
	expectPass(t, validateFlakeBudgetYAML(path))
}

func TestValidateFlakeBudgetEmpty(t *testing.T) {
	path := writeYAML(t, "flake-budget.yaml", `
version: 1
cap: 5
quarantined: []
`)
	r := validateFlakeBudgetYAML(path)
	expectPass(t, r)
	if !strings.Contains(r.detail, "0 quarantined") || !strings.Contains(r.detail, "cap of 5") {
		t.Errorf("detail should say 0 quarantined of a cap of 5: %s", r.detail)
	}
}

func TestValidateFlakeBudgetRefusesAQuarantineOverTheCap(t *testing.T) {
	path := writeYAML(t, "flake-budget.yaml", "version: 1\ncap: 1\nquarantined:\n"+
		flakeEntry("TestA", futureETA(7))+flakeEntry("TestB", futureETA(7)))
	expectFail(t, validateFlakeBudgetYAML(path), "exceed the cap of 1")
}

func TestValidateFlakeBudgetRequiresACap(t *testing.T) {
	for _, body := range []string{"version: 1\nquarantined: []\n", "version: 1\ncap: 0\nquarantined: []\n"} {
		path := writeYAML(t, "flake-budget.yaml", body)
		expectFail(t, validateFlakeBudgetYAML(path), "cap must be a positive quarantine cap")
	}
}

func TestValidateFlakeBudgetRequiresAnOwnerAndAReason(t *testing.T) {
	for _, field := range []string{"owner", "reason"} {
		path := writeYAML(t, "flake-budget.yaml", "version: 1\ncap: 5\nquarantined:\n"+flakeEntry("TestX", futureETA(7), field))
		expectFail(t, validateFlakeBudgetYAML(path), "missing "+field)
	}
}

func TestValidateFlakeBudgetExpiredETA(t *testing.T) {
	path := writeYAML(t, "flake-budget.yaml", "version: 1\ncap: 5\nquarantined:\n"+flakeEntry("TestStale", futureETA(-2)))
	expectFail(t, validateFlakeBudgetYAML(path), "has passed")
}

func TestValidateFlakeBudgetBadIssueURL(t *testing.T) {
	body := strings.Replace(flakeEntry("TestX", futureETA(7)), "https://github.com/lennylabs/lenny/issues/42", "http://example.com/issue/1", 1)
	path := writeYAML(t, "flake-budget.yaml", "version: 1\ncap: 5\nquarantined:\n"+body)
	expectFail(t, validateFlakeBudgetYAML(path), "https")
}

func TestValidateFlakeBudgetBadETAFormat(t *testing.T) {
	path := writeYAML(t, "flake-budget.yaml", "version: 1\ncap: 5\nquarantined:\n"+flakeEntry("TestX", "tomorrow"))
	expectFail(t, validateFlakeBudgetYAML(path), "tomorrow")
}

func TestValidateFlakeBudgetAbsent(t *testing.T) {
	r := validateFlakeBudgetYAML(filepath.Join(t.TempDir(), "missing.yaml"))
	expectPass(t, r)
	if !strings.Contains(r.detail, "absent") {
		t.Errorf("detail should say absent: %s", r.detail)
	}
}

// ---- parity-matrix.yaml -------------------------------------------

func TestValidateParityMatrixHappy(t *testing.T) {
	path := writeYAML(t, "parity-matrix.yaml", `
version: 1
providers: [gke, eks, aks]
capabilities:
  - name: cloud_kms
    spec_section: "13"
    status:
      gke: validated
      eks: planned
      aks:
        state: skip
        reason: Azure Key Vault binding still being scoped.
`)
	expectPass(t, validateParityMatrixYAML(path))
}

func TestValidateParityMatrixUnknownProvider(t *testing.T) {
	path := writeYAML(t, "parity-matrix.yaml", `
version: 1
providers: [gke, eks]
capabilities:
  - name: cloud_kms
    status:
      gke: validated
      digitalocean: validated
`)
	expectFail(t, validateParityMatrixYAML(path), "digitalocean")
}

func TestValidateParityMatrixSkipRequiresReason(t *testing.T) {
	path := writeYAML(t, "parity-matrix.yaml", `
version: 1
providers: [gke]
capabilities:
  - name: cloud_kms
    status:
      gke:
        state: skip
`)
	expectFail(t, validateParityMatrixYAML(path), "skip requires a reason")
}

func TestValidateParityMatrixUnknownState(t *testing.T) {
	path := writeYAML(t, "parity-matrix.yaml", `
version: 1
providers: [gke]
capabilities:
  - name: cloud_kms
    status:
      gke: maybe
`)
	expectFail(t, validateParityMatrixYAML(path), "maybe")
}

func TestValidateParityMatrixEmptyStatus(t *testing.T) {
	path := writeYAML(t, "parity-matrix.yaml", `
version: 1
providers: [gke]
capabilities:
  - name: cloud_kms
    status: {}
`)
	expectFail(t, validateParityMatrixYAML(path), "empty status")
}

func TestValidateParityMatrixEmptyProviders(t *testing.T) {
	path := writeYAML(t, "parity-matrix.yaml", `
version: 1
providers: []
capabilities:
  - name: cloud_kms
    status:
      gke: validated
`)
	expectFail(t, validateParityMatrixYAML(path), "providers list is empty")
}

func TestValidateParityMatrixAbsent(t *testing.T) {
	r := validateParityMatrixYAML(filepath.Join(t.TempDir(), "missing.yaml"))
	expectPass(t, r)
}

// ---- the shared register contract ---------------------------------
//
// These cases carry no `// spec:` annotation, matching the validator
// cases they sit beside: the register contract is test infrastructure
// rather than a spec behavior. Every gate that exempts anything lands
// green by seeding its register, so a ratchet rule that is silently a
// no-op would certify an exempted tree indefinitely, and each rule
// therefore carries a case of its own.

// testRegisterRules pins the two injected dependencies: a fixed clock
// and an open-item domain holding one identifier.
func testRegisterRules() registerRules {
	return registerRules{
		now: time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC),
		openItem: func(blocker string) bool {
			return blocker == "POOL-I12"
		},
	}
}

// wellFormedRegister is one entry that satisfies every rule under
// testRegisterRules.
const wellFormedRegister = `
kind: exception-register
version: 1
entries:
  - subject: pkg/gateway/binding/registry.go
    verdict: tracked
    owner: alice
    opened_at: 2026-07-01
    expiry: 2026-09-30
    blocker: POOL-I12
    reason: The citation resolves once the section split lands.
`

func TestCheckRegisterWellFormed(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", wellFormedRegister)
	r := checkRegister("register", path, []string{"pkg/gateway/binding/registry.go"}, testRegisterRules())
	expectPass(t, r)
}

func TestCheckRegisterUnregisteredViolationFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", wellFormedRegister)
	r := checkRegister("register", path,
		[]string{"pkg/gateway/binding/registry.go", "pkg/adapter/controlchannel.go"},
		testRegisterRules())
	expectFail(t, r, "unregistered violation", "pkg/adapter/controlchannel.go")
}

func TestCheckRegisterPassedExpiryFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: tracked
    owner: alice
    opened_at: 2026-01-01
    expiry: 2026-07-30
    blocker: POOL-I12
    reason: Stale entry.
`)
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()), "expiry 2026-07-30 has passed")
}

func TestCheckRegisterBlockerWithNoOpenItemFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: tracked
    owner: alice
    opened_at: 2026-07-01
    expiry: 2026-09-30
    blocker: POOL-I99
    reason: Blocked on work that is already closed.
`)
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()),
		"POOL-I99", "does not resolve to an open item")
}

// TestCheckRegisterNilResolverFailsClosed pins that a register read
// with no open-item resolver rejects every blocker rather than
// accepting each one.
func TestCheckRegisterNilResolverFailsClosed(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", wellFormedRegister)
	rules := registerRules{now: testRegisterRules().now}
	expectFail(t, checkRegister("register", path, nil, rules), "does not resolve to an open item")
}

// TestCheckRegisterNilClockFailsClosed pins that a register read with
// no clock fails rather than accepting every entry. A zero clock places
// every expiry in the future, so the expiry ratchet would silently stop
// running and certify stale entries indefinitely.
func TestCheckRegisterNilClockFailsClosed(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: tracked
    owner: alice
    opened_at: 2026-01-01
    expiry: 2026-07-30
    blocker: POOL-I12
    reason: Stale entry a clockless read would accept.
`)
	rules := registerRules{openItem: testRegisterRules().openItem}
	expectFail(t, checkRegister("register", path, nil, rules), "no clock")
}

func TestCheckRegisterMissingFileFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yaml")
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()), "read register")
}

func TestCheckRegisterMalformedFileFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", "kind: exception-register\nversion: 1\nentries: [oops\n")
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()), "parse register")
}

func TestCheckRegisterWrongVersionFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", "kind: exception-register\nversion: 2\nentries: []\n")
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()), "expected version 1")
}

// TestCheckRegisterUndeclaredKindFails pins that a file the shared
// contract is asked to read must declare that it uses the shared entry
// schema. A file that declares nothing is not an empty exception
// register; reading it as one would apply the shared rules to a
// document written for another schema.
func TestCheckRegisterUndeclaredKindFails(t *testing.T) {
	path := writeYAML(t, "other-exceptions.yaml", "version: 1\nentries: []\n")
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()), "expected kind", "exception-register")
}

// TestCheckRegisterVerdictIsTheExemptionDisposition pins the entry
// schema's verdict domain: an entry records why the violation is
// exempt, using intentional, tracked, or deferred. A harness verdict
// such as FAIL is not a disposition and is rejected, so a register
// cannot be written in a vocabulary that loses the distinction between
// a deliberate carve-out and work still queued.
func TestCheckRegisterVerdictIsTheExemptionDisposition(t *testing.T) {
	entry := func(verdict string) string {
		return fmt.Sprintf(`
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: %s
    owner: alice
    opened_at: 2026-07-01
    expiry: 2026-09-30
    blocker: POOL-I12
    reason: One disposition per case.
`, verdict)
	}
	for _, verdict := range []string{"intentional", "tracked", "deferred"} {
		path := writeYAML(t, "exceptions-spec-citations.yaml", entry(verdict))
		expectPass(t, checkRegister("register", path, nil, testRegisterRules()))
	}
	for _, verdict := range []string{"FAIL", "UNVERIFIED", "PASS"} {
		path := writeYAML(t, "exceptions-spec-citations.yaml", entry(verdict))
		expectFail(t, checkRegister("register", path, nil, testRegisterRules()),
			"verdict must be one of", "intentional, tracked, deferred")
	}
}

func TestCheckRegisterIncompleteEntryFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: unclear
`)
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()),
		"verdict must be", "missing owner", "missing opened_at", "missing expiry")
}

func TestCheckRegisterDuplicateSubjectFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: tracked
    owner: alice
    opened_at: 2026-07-01
    expiry: 2026-09-30
    blocker: POOL-I12
    reason: First.
  - subject: pkg/adapter/controlchannel.go
    verdict: intentional
    owner: bob
    opened_at: 2026-07-01
    expiry: 2026-09-30
    blocker: POOL-I12
    reason: Second.
`)
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()), "already declared")
}

func TestValidateRegistersDirAcceptsWellFormedRegister(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", wellFormedRegister)
	r := validateRegistersDir(filepath.Dir(path), testRegisterRules())
	expectPass(t, r)
	if !strings.Contains(r.detail, "1 register") {
		t.Errorf("detail should count the register: %s", r.detail)
	}
}

func TestValidateRegistersDirReportsBadRegister(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", "kind: exception-register\nversion: 1\nentries: [oops\n")
	expectFail(t, validateRegistersDir(filepath.Dir(path), testRegisterRules()),
		"exceptions-spec-citations.yaml", "parse register")
}

// TestValidateRegistersDirMissingDirectoryFails pins that a register
// directory that is not there fails rather than reporting an empty set
// of registers as a clean tree.
func TestValidateRegistersDirMissingDirectoryFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	expectFail(t, validateRegistersDir(dir, testRegisterRules()), "could not read directory")
}

// TestValidateRegistersDirHoldsEveryFileDeclaringTheSharedSchema pins
// that the sweep selects by the kind a file declares rather than by its
// filename. A register that carries the shared entry schema under any
// name is held to the ratchet rules, so an expired entry fails the tier
// instead of going unseen because the file was named outside a
// convention.
func TestValidateRegistersDirHoldsEveryFileDeclaringTheSharedSchema(t *testing.T) {
	path := writeYAML(t, "other-exceptions.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter
    verdict: deferred
    owner: alice
    opened_at: 2026-01-01
    expiry: 2026-07-30
    blocker: POOL-I12
    reason: Named outside the filename convention.
`)
	expectFail(t, validateRegistersDir(filepath.Dir(path), testRegisterRules()),
		"other-exceptions.yaml", "expiry 2026-07-30 has passed")
}

// TestValidateRegistersDirLeavesFilesDeclaringNoSharedKind pins that
// the shared contract imposes no document key on the schemas it does
// not own. A line-citation baseline keyed per file, a resolution
// baseline keyed by file and citation text, and a residual register
// keyed by member and class all carry no kind key, because the schemas
// are specified by their keying alone. Each is validated by the gate
// that reads it, so the sweep passes over them instead of failing the
// tier for a key their schema never states.
func TestValidateRegistersDirLeavesFilesDeclaringNoSharedKind(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"line-citations.yaml": "version: 1\nfiles:\n  spec/10_gateway.md: 14\n",
		"resolutions.yaml":    readFixture(t, "registers/line-citation-resolution.yaml"),
		"residual-line-citations.yaml": `version: 1
entries:
  - member: spec/10_gateway.md
    class: line-citations
    disposition: excluded
    reason: The record states findings as they were written.
`,
		"exceptions-a.yaml": wellFormedRegister,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	r := validateRegistersDir(dir, testRegisterRules())
	expectPass(t, r)
	if !strings.Contains(r.detail, "1 register") {
		t.Errorf("only the exception register is held to the shared contract: %s", r.detail)
	}
}

// TestValidateRegistersDirRejectsEmptyRegister pins that a register
// carrying no document fails rather than being read as a file of
// another schema. A truncated or emptied register exempts nothing, and
// a sweep that passed over it would report a clean directory while the
// gate that reads the file went green over a register nobody
// validated.
func TestValidateRegistersDirRejectsEmptyRegister(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"exceptions-a.yaml": wellFormedRegister,
		"exceptions-b.yaml": "",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	expectFail(t, validateRegistersDir(dir, testRegisterRules()),
		"exceptions-b.yaml", "carries no document")
}

// TestValidateRegistersDirRejectsEntriesWithNoDeclaredKind pins that a
// register whose entries carry the shared schema cannot leave the
// contract by losing its kind key. The subject key paired with a
// blocker or an expiry belongs to no other schema in the directory, so
// a file carrying it and declaring no kind is an edit that dropped the
// declaration rather than a schema of its own.
func TestValidateRegistersDirRejectsEntriesWithNoDeclaredKind(t *testing.T) {
	dir := t.TempDir()
	body := `version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: tracked
    owner: alice
    opened_at: 2026-07-01
    expiry: 2026-09-30
    blocker: POOL-I12
    reason: The kind declaration was dropped in an edit.
`
	if err := os.WriteFile(filepath.Join(dir, "exceptions-spec-citations.yaml"), []byte(body), 0o644); err != nil {
		t.Fatalf("write register: %v", err)
	}
	expectFail(t, validateRegistersDir(dir, testRegisterRules()),
		"declares no kind", "exception-register")
}

// TestValidateRegistersDirReadsBothYAMLExtensions pins that the sweep
// reads a register written with either YAML filename extension. A
// register the sweep never globs is validated by nothing, so the tier
// would go green over an entry whose expiry had passed.
func TestValidateRegistersDirReadsBothYAMLExtensions(t *testing.T) {
	dir := t.TempDir()
	body := `kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: tracked
    owner: alice
    opened_at: 2026-07-01
    expiry: 2026-07-30
    blocker: POOL-I12
    reason: The entry has outlived its expiry.
`
	if err := os.WriteFile(filepath.Join(dir, "exceptions-spec-citations.yml"), []byte(body), 0o644); err != nil {
		t.Fatalf("write register: %v", err)
	}
	expectFail(t, validateRegistersDir(dir, testRegisterRules()),
		"exceptions-spec-citations.yml", "expiry 2026-07-30 has passed")
}

// TestValidateRegistersDirLeavesNonMappingDocuments pins that a
// register whose document is a sequence rather than a mapping is left
// to the gate that reads it. Such a document can carry no top-level
// kind key at all, so treating the absent key as a violation would fail
// the tier for a schema the shared contract does not own.
func TestValidateRegistersDirLeavesNonMappingDocuments(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"skip-reasons.yaml": "- file: tests/e2e/gateway_test.go\n  call_site: TestDrain\n  reason: host capability absent\n",
		"exceptions-a.yaml": wellFormedRegister,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	expectPass(t, validateRegistersDir(dir, testRegisterRules()))
}

// TestValidateRegistersDirSkipsRegistersWithTheirOwnSchema pins that
// the shared entry schema ranges over the registers that declare it
// rather than over every file the directory holds. A residual register,
// a baseline keyed for the rewrite it drives, and a sense map keyed by
// file and occurrence carry no subject, verdict, owner, expiry, or
// blocker, and the gate that reads each of them validates it against
// its own schema.
func TestValidateRegistersDirSkipsRegistersWithTheirOwnSchema(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"residual-line-citations.yaml": `
kind: residual-register
version: 1
entries:
  - member: spec/10_gateway.md
    class: line-citations
    disposition: excluded
    reason: The record states findings as they were written.
`,
		"line-citations.yaml": `
kind: baseline
version: 1
entries:
  - file: spec/10_gateway.md
    citations: 14
`,
		"identifier-senses.yaml": readFixture(t, "registers/identifier-senses.yaml"),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	r := validateRegistersDir(dir, testRegisterRules())
	expectPass(t, r)
	if !strings.Contains(r.detail, "0 register") {
		t.Errorf("a residual register, a baseline, and a sense map hold no shared-contract entry: %s", r.detail)
	}
}

func TestCheckRegisterNonDateFieldsFail(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: intentional
    owner: alice
    opened_at: yesterday
    expiry: soon
    blocker: POOL-I12
    reason: Dates written in prose.
`)
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()),
		"opened_at \"yesterday\" not YYYY-MM-DD", "expiry \"soon\" not YYYY-MM-DD")
}

func TestCheckRegisterMissingSubjectFails(t *testing.T) {
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - verdict: tracked
    owner: alice
    opened_at: 2026-07-01
    expiry: 2026-09-30
    blocker: POOL-I12
    reason: No subject.
`)
	expectFail(t, checkRegister("register", path, nil, testRegisterRules()), "missing subject")
}

// TestRepoRegisterRulesResolveTrackedOpenIssues pins that the rules
// the harness runs with read a real open-item domain, so the blocker
// rule is not a no-op against the tracked tree.
func TestRepoRegisterRulesResolveTrackedOpenIssues(t *testing.T) {
	rules := repoRegisterRules(repoRoot())
	if rules.openItem == nil {
		t.Fatal("harness rules must carry an open-item resolver")
	}
	open := openIssueIDs(repoRoot())
	if len(open) == 0 {
		t.Skip("not-yet-applicable: the tracked tree carries no open or planned issue")
	}
	for id := range open {
		if !rules.resolvesBlocker(id) {
			t.Errorf("the open or planned issue %s must resolve", id)
		}
		break
	}
	if rules.resolvesBlocker("no-such-issue") {
		t.Error("an identifier no record carries must not resolve")
	}
}

// writeIssueRecord writes one issue record under root/issues/<code>/
// with the given front matter, creating the code directory.
func writeIssueRecord(t *testing.T, root, code, name, front string) {
	t.Helper()
	dir := filepath.Join(root, "issues", code)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	body := "---\n" + front + "---\n\n# Title\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// TestOpenIssueIDsReadsOpenAndPlannedIssues pins that an issue enters
// the open-item domain when its front matter names an id and a status
// of open or planned, and that a closed issue, a record under
// issues/closed/, a record with no front matter, a record whose front
// matter names no id or no status, and prose that names an identifier
// declare nothing.
func TestOpenIssueIDsReadsOpenAndPlannedIssues(t *testing.T) {
	root := t.TempDir()
	writeIssueRecord(t, root, "POOL", "POOL-I1-open.md", "id: POOL-I1\nstatus: open            # open | planned | closed\n")
	writeIssueRecord(t, root, "POOL", "POOL-I2-planned.md", "id: POOL-I2\nstatus: planned\nchange: 0113.S4\n")
	writeIssueRecord(t, root, "POOL", "POOL-I3-closed.md", "id: POOL-I3\nstatus: closed\nclosed: fixed\n")
	writeIssueRecord(t, root, "POOL", "POOL-I4-no-status.md", "id: POOL-I4\n")
	writeIssueRecord(t, root, "POOL", "POOL-I5-no-id.md", "status: open\n")
	writeIssueRecord(t, root, filepath.Join("closed", "POOL"), "POOL-I6-moved.md", "id: POOL-I6\nstatus: open\n")
	if err := os.WriteFile(filepath.Join(root, "issues", "POOL", "POOL-I7-bare.md"),
		[]byte("# POOL-I7 names POOL-I8 in prose\n"), 0o644); err != nil {
		t.Fatalf("write bare record: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "issues", "README.md"),
		[]byte("---\nid: POOL-I9\nstatus: open\n---\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	open := openIssueIDs(root)
	for _, want := range []string{"POOL-I1", "POOL-I2"} {
		if !open[want] {
			t.Errorf("%s is open or planned and must be an open item: %v", want, open)
		}
	}
	for _, id := range []string{"POOL-I3", "POOL-I4", "POOL-I5", "POOL-I6", "POOL-I7", "POOL-I8", "POOL-I9"} {
		if open[id] {
			t.Errorf("%s must not be an open item: %v", id, open)
		}
	}
	if len(open) != 2 {
		t.Errorf("only the open and planned issues are open items: %v", open)
	}
}

// TestOpenIssueIDsWithNoIssuesDirectoryIsEmpty pins that a tree with
// no issues/ directory contributes no open item rather than failing.
func TestOpenIssueIDsWithNoIssuesDirectoryIsEmpty(t *testing.T) {
	if open := openIssueIDs(t.TempDir()); len(open) != 0 {
		t.Errorf("a tree with no issues/ directory declares no open item: %v", open)
	}
}

// TestEveryBlockerOfTheTrackedRegistersResolves pins the open-item
// domain against the tracked tree: every issue under issues/ whose
// status is open or planned resolves as a blocker, and an issue the
// tracked deployment-boundary register names as a blocker is one of
// them while its entry stands.
func TestEveryBlockerOfTheTrackedRegistersResolves(t *testing.T) {
	root := repoRoot()
	rules := repoRegisterRules(root)
	issues := openIssueIDs(root)
	body, err := os.ReadFile(filepath.Join(root, "tests", "registers", "exceptions-deployment-boundary.yaml"))
	if err != nil {
		t.Fatalf("read the deployment-boundary register: %v", err)
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*blocker:\s*"?([^"\s#]+)`).FindAllStringSubmatch(string(body), -1) {
		if !issues[m[1]] {
			t.Errorf("the deployment-boundary blocker %s names no open or planned issue", m[1])
		}
	}
	// The expiry rule is pinned to a date before every tracked expiry, so
	// this case measures the blockers alone; validate measures the
	// expiries against the wall clock.
	blockersOnly := registerRules{now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), openItem: rules.openItem}
	expectPass(t, validateRegistersDir(filepath.Join(root, "tests", "registers"), blockersOnly))
}

// blockerDomainRoot builds a tree carrying one open issue, POOL-I3, a
// closed issue, POOL-I4, the frozen gap records BUILD-GAPS.md and
// TEST-GAPS.md each with a finding marked OPEN, and a proposals
// directory whose documents declare headings of their own in a
// hyphenated spelling and in the spelling a retired remediation plan
// gave its steps. Neither a gap-record finding nor a heading a proposal
// document declares is an issue record, so none of them is an open item.
func blockerDomainRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeIssueRecord(t, root, "POOL", "POOL-I3-open.md", "id: POOL-I3\nstatus: open\n")
	writeIssueRecord(t, root, "POOL", "POOL-I4-closed.md", "id: POOL-I4\nstatus: closed\nclosed: fixed\n")
	for name, finding := range map[string]string{"BUILD-GAPS.md": "F-1.2.3", "TEST-GAPS.md": "T-1.2.3"} {
		body := "### - [ ] " + finding + " — Something is missing [High] — OPEN\n"
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "proposals"), 0o755); err != nil {
		t.Fatalf("mkdir proposals: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "proposals", "0001_new_x.md"), []byte(
		"- **Status:** Approved.\n"+
			"### XX-1. A heading a proposal document declares\n"+
			"### 4.2 YY-2: another heading a proposal document declares\n"+
			"### R7. A heading spelled the way a plan spelled a step\n",
	), 0o644); err != nil {
		t.Fatalf("write proposal: %v", err)
	}
	return root
}

// TestOpenItemDomainHoldsOpenIssuesOnly pins the domain a blocker
// resolves against to the issues whose status is open or planned. A
// closed issue, a finding the frozen gap records mark OPEN, and a
// heading declared by a document that stages work rather than tracking
// it are not open items. A gap record is frozen, so its OPEN marker
// never changes and a blocker naming a finding would outlive the work.
func TestOpenItemDomainHoldsOpenIssuesOnly(t *testing.T) {
	root := blockerDomainRoot(t)
	rules := repoRegisterRules(root)
	if !rules.resolvesBlocker("POOL-I3") {
		t.Error("an open issue is an open item")
	}
	for _, id := range []string{"POOL-I4", "F-1.2.3", "T-1.2.3", "XX-1", "0001:XX-1", "YY-2", "0001:YY-2", "R7"} {
		if rules.resolvesBlocker(id) {
			t.Errorf("%s must not be an open item", id)
		}
	}
}

// TestRegisterBlockerNamingGapRecordFindingFails pins the third ratchet
// rule over the frozen gap records: a blocker naming a finding that
// BUILD-GAPS.md or TEST-GAPS.md marks OPEN does not resolve, so an entry
// names an issue whose closure retires it.
func TestRegisterBlockerNamingGapRecordFindingFails(t *testing.T) {
	root := blockerDomainRoot(t)
	for _, finding := range []string{"F-1.2.3", "T-1.2.3"} {
		path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: deferred
    owner: alice
    opened_at: 2026-07-01
    expiry: 2099-01-01
    blocker: `+finding+`
    reason: Blocked on a finding a frozen gap record marks open.
`)
		expectFail(t, checkRegister("register", path, nil, repoRegisterRules(root)),
			finding, "does not resolve to an open item")
	}
}

// TestRegisterBlockerNamingProposalHeadingFails pins the third ratchet
// rule against the identifiers a proposal document declares, in the
// qualified form that names the document alongside the heading. Those
// identifiers name staged work rather than an outstanding item, so the
// entry fails.
func TestRegisterBlockerNamingProposalHeadingFails(t *testing.T) {
	root := blockerDomainRoot(t)
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: deferred
    owner: alice
    opened_at: 2026-07-01
    expiry: 2099-01-01
    blocker: 0001:XX-1
    reason: Blocked on a heading a proposal document declares.
`)
	expectFail(t, checkRegister("register", path, nil, repoRegisterRules(root)),
		"0001:XX-1", "does not resolve to an open item")
}

// TestRegisterBlockerNamingBareProposalHeadingFails pins the same rule
// over the bare spelling: a blocker is measured against the open and
// planned issues alone, so an identifier only a proposal document
// declares fails whether or not it is qualified.
func TestRegisterBlockerNamingBareProposalHeadingFails(t *testing.T) {
	root := blockerDomainRoot(t)
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: deferred
    owner: alice
    opened_at: 2026-07-01
    expiry: 2099-01-01
    blocker: XX-1
    reason: Blocked on a heading named without any issue.
`)
	expectFail(t, checkRegister("register", path, nil, repoRegisterRules(root)),
		"XX-1", "does not resolve to an open item")
}

// retiredLineCitation matches a citation naming a specification file
// and a line number. The migration replaces every such citation with an
// anchored one, and the gates that drive it measure every tracked file
// outside a small exclusion list, so a citation written as a fixture
// enters the measured population with no route out other than deleting
// the fixture.
var retiredLineCitation = regexp.MustCompile(`spec/[0-9A-Za-z_./-]+\.md line [0-9]+`)

// TestRegisterContractSourcesCarryNoLineCitation pins that neither the
// register directory nor the contract's own cases seed the population
// the citation migration measures. The register subject field is opaque
// to the validator, so a case that needs a subject writes one in any
// other vocabulary, and the directory's documentation models that
// vocabulary for every register seeded later.
func TestRegisterContractSourcesCarryNoLineCitation(t *testing.T) {
	root := repoRoot()
	paths := []string{filepath.Join("cmd", "lenny-test", "cmd_validate_yaml_test.go")}
	entries, err := os.ReadDir(filepath.Join(root, "tests", "registers"))
	if err != nil {
		t.Fatalf("read tests/registers: %v", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			paths = append(paths, filepath.Join("tests", "registers", e.Name()))
		}
	}
	for _, rel := range paths {
		body, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if m := retiredLineCitation.FindString(string(body)); m != "" {
			t.Errorf("%s carries the retired citation form %q; write the subject in another vocabulary", rel, m)
		}
	}
}

// TestRegisterBlockerNamingOpenIssueResolves pins that a blocker naming
// the open issue whose change step retires the entry resolves. A gate
// lands green by seeding its register with such an entry.
func TestRegisterBlockerNamingOpenIssueResolves(t *testing.T) {
	root := blockerDomainRoot(t)
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: tracked
    owner: alice
    opened_at: 2026-07-01
    expiry: 2099-01-01
    blocker: POOL-I3
    reason: Blocked on the issue whose change step retires the entry.
`)
	expectPass(t, checkRegister("register", path, nil, repoRegisterRules(root)))
}

// TestRegisterBlockerNamingClosedIssueFails pins the third ratchet rule
// over the issue namespace: an issue leaves the domain when it is
// closed, so an entry still blocked on it fails.
func TestRegisterBlockerNamingClosedIssueFails(t *testing.T) {
	root := blockerDomainRoot(t)
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/carrier/carrier.go
    verdict: deferred
    owner: alice
    opened_at: 2026-07-01
    expiry: 2099-01-01
    blocker: POOL-I4
    reason: Blocked on an issue that is closed.
`)
	expectFail(t, checkRegister("register", path, nil, repoRegisterRules(root)),
		"POOL-I4", "does not resolve to an open item")
}

// TestRegisterBlockerNamingRetiredPlanStepFails pins that a blocker
// spelled the way the retired remediation plan named its steps no longer
// resolves, so an entry cannot name work that no tracked record owns.
func TestRegisterBlockerNamingRetiredPlanStepFails(t *testing.T) {
	root := blockerDomainRoot(t)
	path := writeYAML(t, "exceptions-spec-citations.yaml", `
kind: exception-register
version: 1
entries:
  - subject: pkg/adapter/controlchannel.go
    verdict: deferred
    owner: alice
    opened_at: 2026-07-01
    expiry: 2099-01-01
    blocker: R7
    reason: Blocked on a plan-spelled step no tracked record declares.
`)
	expectFail(t, checkRegister("register", path, nil, repoRegisterRules(root)),
		"R7", "does not resolve to an open item")
}

// TestOpenIssueIDsRefusesMisnamedAndClosedRecords pins that a record
// counts only under its own code directory and file name, and that a
// record left open beside a closed record of the same id does not count.
func TestOpenIssueIDsRefusesMisnamedAndClosedRecords(t *testing.T) {
	root := t.TempDir()
	writeIssueRecord(t, root, "POOL", "POOL-I3-open.md", "id: POOL-I3\nstatus: open\n")
	writeIssueRecord(t, root, "GATE", "GATE-I99-copy.md", "id: POOL-I5\nstatus: open\n")
	writeIssueRecord(t, root, "POOL", "POOL-I6-other.md", "id: POOL-I7\nstatus: open\n")
	writeIssueRecord(t, root, "POOL", "POOL-I8-left.md", "id: POOL-I8\nstatus: open\n")
	writeIssueRecord(t, root, "POOL", "R12-step.md", "id: R12\nstatus: open\n")
	writeIssueRecord(t, root, filepath.Join("closed", "POOL"), "POOL-I8-left.md", "id: POOL-I8\nstatus: closed\nclosed: fixed\n")
	got := openIssueIDs(root)
	if !got["POOL-I3"] {
		t.Errorf("POOL-I3 is an open record under its own name and must count")
	}
	for _, id := range []string{"POOL-I5", "POOL-I7", "POOL-I8", "R12"} {
		if got[id] {
			t.Errorf("%s must not count as an open issue", id)
		}
	}
}
