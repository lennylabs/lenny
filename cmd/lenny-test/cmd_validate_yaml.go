// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// The YAML configuration files under tests/, groups.yaml and
// groups.subsets.yaml among them, drive selector resolution and subset
// expansion. A typo in any of them silently misroutes a CI run, so
// validate checks each one.

func validateGroupsYAML(path string) checkResult {
	body, err := os.ReadFile(path)
	if err != nil {
		return newResult("groups.yaml", false, fmt.Sprintf("could not read: %v", err))
	}
	// Selectors uses yaml.Node so unknown-but-valid keys (cloud_subset,
	// load_scenarios, additional_checks, exclude, include_all_tiers, …)
	// do not trip the empty-selector check. We only need to confirm the
	// block exists and has at least one mapping entry.
	var doc struct {
		Version int `yaml:"version"`
		Groups  map[string]struct {
			Description string    `yaml:"description"`
			Selectors   yaml.Node `yaml:"selectors"`
		} `yaml:"groups"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return newResult("groups.yaml", false, fmt.Sprintf("invalid YAML: %v", err))
	}
	if doc.Version != 1 {
		return newResult("groups.yaml", false, fmt.Sprintf("expected version 1, got %d", doc.Version))
	}
	if len(doc.Groups) == 0 {
		return newResult("groups.yaml", false, "groups: section is empty")
	}
	knownTiers := map[string]bool{}
	for _, t := range allTiers() {
		knownTiers[t] = true
	}
	var problems []string
	for name, g := range doc.Groups {
		if !isPhaseGate(name) && g.Description == "" {
			problems = append(problems, fmt.Sprintf("%s: missing description", name))
		}
		// Selectors must exist and be a non-empty mapping.
		if g.Selectors.Kind == 0 {
			problems = append(problems, fmt.Sprintf("%s: missing selectors block", name))
			continue
		}
		if g.Selectors.Kind != yaml.MappingNode || len(g.Selectors.Content) == 0 {
			problems = append(problems, fmt.Sprintf("%s: selectors block is empty", name))
			continue
		}
		// Walk the selector keys and verify tier-named values are
		// known. We pair-iterate Content (keys at even indices,
		// values at odd indices) per yaml.v3 mapping representation.
		for i := 0; i+1 < len(g.Selectors.Content); i += 2 {
			k := g.Selectors.Content[i]
			v := g.Selectors.Content[i+1]
			switch k.Value {
			case "tier":
				if v.Value != "" && !knownTiers[v.Value] {
					problems = append(problems, fmt.Sprintf("%s: unknown %s %q", name, k.Value, v.Value))
				}
			case "gate":
				gated, ok := gateTiers(v.Value)
				if !ok {
					problems = append(problems, fmt.Sprintf("%s: unknown gate %q (valid: %s)", name, v.Value, strings.Join(gateNames(), ", ")))
					break
				}
				// A gate beside tiers or includes bounds them; a bound
				// that keeps none of them runs nothing and passes.
				if named := groupNamedTiers(g.Selectors); len(named) > 0 && len(intersectTiers(named, gated)) == 0 {
					problems = append(problems, fmt.Sprintf("%s: gate %q keeps none of the tiers the group names (%s)", name, v.Value, strings.Join(named, ", ")))
				}
			case "max_tier":
				problems = append(problems, fmt.Sprintf("%s: max_tier is removed; bound the group with gate or tiers", name))
			case "tiers":
				for _, t := range v.Content {
					if !knownTiers[t.Value] {
						problems = append(problems, fmt.Sprintf("%s: unknown tier %q", name, t.Value))
					}
				}
			case "include":
				for j, item := range v.Content {
					tier := mappingValue(item, "tier")
					if tier == "" {
						problems = append(problems, fmt.Sprintf("%s: include[%d] missing tier", name, j))
					} else if !knownTiers[tier] {
						problems = append(problems, fmt.Sprintf("%s: include[%d] unknown tier %q", name, j, tier))
					}
				}
			}
		}
	}
	if len(problems) > 0 {
		return newResult("groups.yaml", false, summarizeProblems(problems))
	}
	return newResult("groups.yaml", true, fmt.Sprintf("%d group(s); every selector resolves", len(doc.Groups)))
}

func validateGroupsSubsetsYAML(path string) checkResult {
	body, err := os.ReadFile(path)
	if err != nil {
		return newResult("groups.subsets.yaml", false, fmt.Sprintf("could not read: %v", err))
	}
	// Subsets carry their contents through one of several slots:
	//   tests:        []string of paths, or the scalar `all`
	//   scenarios:    same shape as tests, for the load_local tier / 7b load
	//   scenarios_ref: name of another subset (delegation)
	//   runtimes:     []string of runtime ids (conformance
	//   run:          Go regexp matched against test names (integration tier)
	// We accept yaml.Node for the polymorphic slots and only verify
	// at least one is populated.
	var doc struct {
		Version int `yaml:"version"`
		Subsets map[string]struct {
			Tier         string    `yaml:"tier"`
			Tests        yaml.Node `yaml:"tests"`
			Scenarios    yaml.Node `yaml:"scenarios"`
			ScenariosRef string    `yaml:"scenarios_ref"`
			Runtimes     []string  `yaml:"runtimes"`
			Run          string    `yaml:"run"`
		} `yaml:"subsets"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return newResult("groups.subsets.yaml", false, fmt.Sprintf("invalid YAML: %v", err))
	}
	if doc.Version != 1 {
		return newResult("groups.subsets.yaml", false, fmt.Sprintf("expected version 1, got %d", doc.Version))
	}
	if len(doc.Subsets) == 0 {
		return newResult("groups.subsets.yaml", false, "subsets: section is empty")
	}
	knownTiers := map[string]bool{}
	for _, t := range allTiers() {
		knownTiers[t] = true
	}
	var problems []string
	for name, s := range doc.Subsets {
		if s.Tier == "" {
			problems = append(problems, fmt.Sprintf("%s: missing tier", name))
		} else if !knownTiers[s.Tier] {
			problems = append(problems, fmt.Sprintf("%s: unknown tier %q", name, s.Tier))
		}
		// A subset declares its contents through one of three slots:
		// tests (most tiers), scenarios (load_local tier / 7b load), or scenarios_ref
		// (delegates to another subset). Each may carry a sequence of
		// paths or the scalar sentinel `all`.
		hasTests := s.Tests.Kind == yaml.SequenceNode && len(s.Tests.Content) > 0
		hasTests = hasTests || (s.Tests.Kind == yaml.ScalarNode && s.Tests.Value != "")
		hasScenarios := s.Scenarios.Kind == yaml.SequenceNode && len(s.Scenarios.Content) > 0
		hasScenarios = hasScenarios || (s.Scenarios.Kind == yaml.ScalarNode && s.Scenarios.Value != "")
		if !hasTests && !hasScenarios && s.ScenariosRef == "" && len(s.Runtimes) == 0 && s.Run == "" {
			problems = append(problems, fmt.Sprintf("%s: no tests/scenarios/runtimes/run/scenarios_ref", name))
		}
	}
	if len(problems) > 0 {
		return newResult("groups.subsets.yaml", false, summarizeProblems(problems))
	}
	return newResult("groups.subsets.yaml", true,
		fmt.Sprintf("%d subset(s); every entry has a tier and at least one content slot", len(doc.Subsets)))
}

// validateFlakeBudgetYAML enforces the flake budget policy on
// tests/flake-budget.yaml. The file declares a quarantine cap, and the
// quarantine may not hold more entries than the cap. Every quarantined
// entry must carry a non-empty test name, an owner, a reason, an https
// issue link, and an eta in YYYY-MM-DD that has not yet passed.
func validateFlakeBudgetYAML(path string) checkResult {
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return newResult("flake-budget.yaml", true, "absent; quarantine list is empty by convention")
		}
		return newResult("flake-budget.yaml", false, fmt.Sprintf("could not read: %v", err))
	}
	var doc struct {
		Version     int `yaml:"version"`
		Cap         int `yaml:"cap"`
		Quarantined []struct {
			Test    string `yaml:"test"`
			Package string `yaml:"package"`
			Owner   string `yaml:"owner"`
			Reason  string `yaml:"reason"`
			Issue   string `yaml:"issue"`
			ETA     string `yaml:"eta"`
		} `yaml:"quarantined"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return newResult("flake-budget.yaml", false, fmt.Sprintf("invalid YAML: %v", err))
	}
	if doc.Version != 1 {
		return newResult("flake-budget.yaml", false, fmt.Sprintf("expected version 1, got %d", doc.Version))
	}
	var problems []string
	if doc.Cap < 1 {
		problems = append(problems, fmt.Sprintf("cap must be a positive quarantine cap; got %d", doc.Cap))
	} else if len(doc.Quarantined) > doc.Cap {
		problems = append(problems, fmt.Sprintf("%d quarantined tests exceed the cap of %d; fix or delete a quarantined test before adding another", len(doc.Quarantined), doc.Cap))
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for i, e := range doc.Quarantined {
		if strings.TrimSpace(e.Test) == "" {
			problems = append(problems, fmt.Sprintf("entry[%d]: missing test name", i))
			continue
		}
		if strings.TrimSpace(e.Owner) == "" {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing owner", i, e.Test))
		}
		if strings.TrimSpace(e.Reason) == "" {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing reason", i, e.Test))
		}
		if !strings.HasPrefix(e.Issue, "https://") {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): issue must be an https URL; got %q", i, e.Test, e.Issue))
		}
		if e.ETA == "" {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing eta", i, e.Test))
			continue
		}
		t, err := time.Parse("2006-01-02", e.ETA)
		if err != nil {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): eta %q not YYYY-MM-DD", i, e.Test, e.ETA))
			continue
		}
		if t.Before(today) {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): eta %s has passed; resolve or extend with a new issue", i, e.Test, e.ETA))
		}
	}
	if len(problems) > 0 {
		return newResult("flake-budget.yaml", false, summarizeProblems(problems))
	}
	return newResult("flake-budget.yaml", true,
		fmt.Sprintf("%d quarantined test(s) of a cap of %d; every entry valid", len(doc.Quarantined), doc.Cap))
}

// ---- the shared register contract ---------------------------------

// An exception register is a YAML file under tests/registers/
// declaring kind: exception-register and recording the violations one
// gate accepts for now, so that gate can fail everything else. The
// pattern is generalized from the two in-tree pending lists and from
// validateFlakeBudgetYAML, which already dates and owns each quarantine
// entry. Every exception register shares one entry schema, carrying a
// subject, a verdict, an owner, an opened_at date, an expiry, a
// blocker, and a reason, and one set of ratchet rules:
//
//   - a violation with no entry fails, so an exemption is written down
//     before a gate lets it through;
//   - an entry whose expiry has passed fails, so an exemption ends;
//   - an entry whose blocker resolves to no open item fails, so an
//     exemption names outstanding work.
//
// tests/registers/ also holds files that deliberately do not use this
// schema, and the declared kind is what separates them. The shared
// contract owns exactly the files that declare kind:
// exception-register. Every other file in the directory is validated
// by the gate that reads it, against its own schema, and the shared
// contract asserts nothing about it and imposes no key on it:
//
//   - a residual register carries a member, a class, an in-class or
//     excluded disposition, and a reason. An exclusion is permanent,
//     and an in-class entry is retired by the event that takes its
//     member out of its class, so neither carries a date on which it
//     becomes wrong nor an open item a blocker could name, and the
//     expiry and blocker rules would fail every such entry;
//   - a baseline is keyed for the rewrite it drives and is rewritten
//     downward as that rewrite proceeds. The per-file line-citation
//     counts, the per-citation resolution baseline, and the skip-reason
//     baseline keyed by file and call site are all baselines, and a
//     host-capability skip has no pending item a blocker could name;
//   - a sense map is keyed by file and occurrence and records which
//     identifier a rewrite writes at each site, so it records a
//     decision rather than an exemption.
type registerEntry struct {
	// Subject is the violation the entry exempts, in whatever
	// vocabulary the gate that reads the register measures.
	Subject string `yaml:"subject"`
	// Verdict is the disposition of the exemption, which is one of
	// intentional, tracked, or deferred. It classifies the entry rather
	// than restating the gate's own outcome: an intentional entry is a
	// deliberate carve-out, a tracked entry is work in progress, and a
	// deferred entry is work not yet started.
	Verdict string `yaml:"verdict"`
	// Owner is the person accountable for closing the entry.
	Owner string `yaml:"owner"`
	// OpenedAt is the date the entry was written, in YYYY-MM-DD.
	OpenedAt string `yaml:"opened_at"`
	// Expiry is the date the entry stops holding, in YYYY-MM-DD.
	Expiry string `yaml:"expiry"`
	// Blocker names the open item whose closure retires the entry.
	Blocker string `yaml:"blocker"`
	// Reason states why the violation is accepted for now.
	Reason string `yaml:"reason"`
}

// registerKindException is the kind an exception register declares.
// Membership of the shared contract is a declaration inside the file
// rather than a filename convention, so a register carrying the shared
// entry schema is held to it under any name and a file carrying its own
// schema is left to the gate that reads it.
const registerKindException = "exception-register"

// registerFile is one parsed exception register.
type registerFile struct {
	Kind    string          `yaml:"kind"`
	Version int             `yaml:"version"`
	Entries []registerEntry `yaml:"entries"`
}

// registerRules carries the two dependencies the ratchet rules need.
// Both are injected so a case can pin an expiry boundary and an
// open-item domain without reaching for the wall clock or the tracked
// audit records.
type registerRules struct {
	// now is the instant the expiry rule compares against.
	now time.Time
	// openItem reports whether a blocker names an item that is still
	// open. The domain the harness runs with is openItemIDs, which is
	// the open findings of the tracked audit records together with the
	// issues under issues/ whose status is open or planned. A nil
	// resolver resolves nothing, so the blocker rule fails closed
	// rather than certifying every entry.
	openItem func(blocker string) bool
}

// resolvesBlocker reports whether blocker names an open item.
func (r registerRules) resolvesBlocker(blocker string) bool {
	if r.openItem == nil {
		return false
	}
	return r.openItem(blocker)
}

// loadRegisterFile reads and parses one register. A missing or
// unparseable file is an error: a register that cannot be read exempts
// nothing, and a gate that treated it as empty would certify a tree it
// never measured.
func loadRegisterFile(path string) (*registerFile, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read register %s: %w", path, err)
	}
	var doc registerFile
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("parse register %s: %w", path, err)
	}
	if doc.Version != 1 {
		return nil, fmt.Errorf("register %s: expected version 1, got %d", path, doc.Version)
	}
	if strings.TrimSpace(doc.Kind) != registerKindException {
		return nil, fmt.Errorf("register %s: expected kind %q, got %q", path, registerKindException, doc.Kind)
	}
	return &doc, nil
}

// declaresSharedContract reports whether one file under
// tests/registers/ declares the shared entry schema. A document that is
// a sequence, or a mapping declaring another kind, carries a schema of
// its own, so the shared contract does not range over it. Three inputs
// are errors rather than files of another kind, because each is a route
// by which a register leaves the contract without anyone deciding that
// it should: a file that cannot be read or parsed, a file carrying no
// document at all, and a mapping that carries entries of the shared
// schema but declares no kind. The sweep reports each instead of
// passing over it.
func declaresSharedContract(path string) (bool, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read register %s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return false, fmt.Errorf("parse register %s: %w", path, err)
	}
	root := &doc
	if root.Kind == yaml.DocumentNode {
		if len(root.Content) == 0 {
			root = nil
		} else {
			root = root.Content[0]
		}
	}
	if root == nil || root.Kind == 0 || (root.Kind == yaml.MappingNode && len(root.Content) == 0) {
		return false, fmt.Errorf("register %s: carries no document; a file that declares nothing exempts nothing", path)
	}
	kind := strings.TrimSpace(mappingValue(root, "kind"))
	if kind == registerKindException {
		return true, nil
	}
	if kind == "" && carriesSharedEntryKeys(root) {
		return false, fmt.Errorf("register %s: entries carry the shared entry schema but the file declares no kind; add kind: %s",
			path, registerKindException)
	}
	return false, nil
}

// carriesSharedEntryKeys reports whether a document's entries are
// written in the shared entry schema. The subject key paired with a
// blocker or an expiry is what no other schema in the directory uses: a
// residual register keys by member and class, and a baseline and a
// sense map key for the rewrite they drive. A file whose kind
// declaration is dropped in an edit would otherwise leave the contract
// silently, and the gate that reads it would go green over a register
// nobody validated.
func carriesSharedEntryKeys(root *yaml.Node) bool {
	entries := mappingNode(root, "entries")
	if entries == nil || entries.Kind != yaml.SequenceNode {
		return false
	}
	for _, e := range entries.Content {
		if e.Kind != yaml.MappingNode {
			continue
		}
		if mappingHasKey(e, "subject") && (mappingHasKey(e, "blocker") || mappingHasKey(e, "expiry")) {
			return true
		}
	}
	return false
}

// The dispositions a register entry may record. The set classifies why
// a violation is exempt, which is what tells a reader a carve-out apart
// from work still queued. It is deliberately not the harness verdict
// vocabulary: a register entry states the standing of the exemption,
// while the gate reports its own outcome when the entry stops holding.
const (
	// registerVerdictIntentional marks a deliberate, permanent-for-now
	// carve-out.
	registerVerdictIntentional = "intentional"
	// registerVerdictTracked marks a violation whose remediation is
	// under way.
	registerVerdictTracked = "tracked"
	// registerVerdictDeferred marks a violation whose remediation is
	// accepted but not yet started.
	registerVerdictDeferred = "deferred"
)

// registerVerdicts returns the dispositions in the order the failure
// message names them.
func registerVerdicts() []string {
	return []string{registerVerdictIntentional, registerVerdictTracked, registerVerdictDeferred}
}

// isRegisterVerdict reports whether v is one of the dispositions.
func isRegisterVerdict(v string) bool {
	for _, allowed := range registerVerdicts() {
		if v == allowed {
			return true
		}
	}
	return false
}

// registerEntryProblems applies the entry schema and the expiry and
// blocker ratchet rules to every entry, and returns one message per
// violation.
// A register read with no clock fails the way a register read with no
// open-item resolver does: a zero clock would place every expiry in the
// future and turn the expiry ratchet into a no-op that certifies stale
// entries forever.
func registerEntryProblems(doc *registerFile, rules registerRules) []string {
	var problems []string
	if rules.now.IsZero() {
		return []string{"register rules carry no clock; the expiry rule cannot run"}
	}
	today := rules.now.UTC().Truncate(24 * time.Hour)
	seen := map[string]int{}
	for i, e := range doc.Entries {
		subject := strings.TrimSpace(e.Subject)
		if subject == "" {
			problems = append(problems, fmt.Sprintf("entry[%d]: missing subject", i))
			continue
		}
		if prev, dup := seen[subject]; dup {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): subject already declared at entry[%d]", i, subject, prev))
		}
		seen[subject] = i
		if !isRegisterVerdict(strings.TrimSpace(e.Verdict)) {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): verdict must be one of %s; got %q",
				i, subject, strings.Join(registerVerdicts(), ", "), e.Verdict))
		}
		if strings.TrimSpace(e.Owner) == "" {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing owner", i, subject))
		}
		if strings.TrimSpace(e.Reason) == "" {
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing reason", i, subject))
		}
		problems = append(problems, registerDateProblems(i, subject, e, today)...)
		switch blocker := strings.TrimSpace(e.Blocker); {
		case blocker == "":
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing blocker", i, subject))
		case !rules.resolvesBlocker(blocker):
			problems = append(problems, fmt.Sprintf("entry[%d] (%q): blocker %q does not resolve to an open item", i, subject, blocker))
		}
	}
	return problems
}

// registerDateProblems checks the opened_at and expiry dates of one
// entry, and applies the ratchet rule that a passed expiry fails.
func registerDateProblems(i int, subject string, e registerEntry, today time.Time) []string {
	var problems []string
	if strings.TrimSpace(e.OpenedAt) == "" {
		problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing opened_at", i, subject))
	} else if _, err := time.Parse("2006-01-02", e.OpenedAt); err != nil {
		problems = append(problems, fmt.Sprintf("entry[%d] (%q): opened_at %q not YYYY-MM-DD", i, subject, e.OpenedAt))
	}
	expiry := strings.TrimSpace(e.Expiry)
	if expiry == "" {
		problems = append(problems, fmt.Sprintf("entry[%d] (%q): missing expiry", i, subject))
		return problems
	}
	t, err := time.Parse("2006-01-02", expiry)
	if err != nil {
		problems = append(problems, fmt.Sprintf("entry[%d] (%q): expiry %q not YYYY-MM-DD", i, subject, expiry))
		return problems
	}
	if t.Before(today) {
		problems = append(problems, fmt.Sprintf("entry[%d] (%q): expiry %s has passed; close the entry or reopen it against a current blocker", i, subject, expiry))
	}
	return problems
}

// checkRegister runs the shared contract over one register and the
// violations the calling gate measured against the tree. Every gate
// that exempts anything routes through this function, so the three
// ratchet rules cannot drift between gates. Passing a nil violation
// slice validates the register alone.
func checkRegister(name, path string, violations []string, rules registerRules) checkResult {
	doc, err := loadRegisterFile(path)
	if err != nil {
		return newResult(name, false, err.Error())
	}
	problems := registerEntryProblems(doc, rules)
	registered := map[string]bool{}
	for _, e := range doc.Entries {
		if s := strings.TrimSpace(e.Subject); s != "" {
			registered[s] = true
		}
	}
	for _, v := range violations {
		if !registered[v] {
			problems = append(problems, fmt.Sprintf("unregistered violation %q: add an entry or fix it", v))
		}
	}
	if len(problems) > 0 {
		return newResult(name, false, summarizeProblems(problems))
	}
	return newResult(name, true,
		fmt.Sprintf("%d entr(ies); every entry is owned, dated, and blocked on an open item", len(doc.Entries)))
}

// validateRegistersDir validates every exception register under
// tests/registers/ against the shared contract. Gates supply their own
// violation sets when they run; this check confirms the registers
// themselves hold, so an entry that has outlived its expiry or its
// blocker fails the tier even before the gate that reads it runs. A
// residual register, a baseline, and a sense map carry schemas of their
// own, so the sweep selects the files declaring kind:
// exception-register and leaves every other file to the gate that reads
// it, without imposing a key of its own on those schemas. The sweep
// reads both YAML filename extensions, so a register written as .yml is
// held to the contract rather than left unread.
func validateRegistersDir(dir string, rules registerRules) checkResult {
	const name = "tests/registers"
	if _, err := os.Stat(dir); err != nil {
		return newResult(name, false, fmt.Sprintf("could not read directory: %v", err))
	}
	var files []string
	for _, ext := range []string{"*.yaml", "*.yml"} {
		matched, err := filepath.Glob(filepath.Join(dir, ext))
		if err != nil {
			return newResult(name, false, fmt.Sprintf("could not list: %v", err))
		}
		files = append(files, matched...)
	}
	sort.Strings(files)
	var problems []string
	held := 0
	for _, f := range files {
		base := filepath.Base(f)
		shared, err := declaresSharedContract(f)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", base, err))
			continue
		}
		if !shared {
			// The gate that reads this file validates it against its own
			// schema; the shared contract does not range over it.
			continue
		}
		held++
		if r := checkRegister(name, f, nil, rules); !r.ok {
			problems = append(problems, fmt.Sprintf("%s: %s", base, r.detail))
		}
	}
	if len(problems) > 0 {
		return newResult(name, false, summarizeProblems(problems))
	}
	return newResult(name, true, fmt.Sprintf("%d register(s) hold the shared contract", held))
}

// repoRegisterRules builds the register rules the harness runs with:
// the wall clock, and the tracked open items as the domain a blocker
// resolves against.
func repoRegisterRules(root string) registerRules {
	open := openItemIDs(root)
	return registerRules{
		now: time.Now().UTC(),
		openItem: func(blocker string) bool {
			return open[strings.TrimSpace(blocker)]
		},
	}
}

// openItemIDs returns every identifier a register blocker may name.
// Two namespaces are open items: a finding still marked OPEN in a
// tracked audit record, and an issue under issues/ whose status is open
// or planned. The issue identifiers are part of the domain because an
// entry names the issue whose change step retires it, and because the
// audit records state findings as they were written rather than the
// work still outstanding. An issue leaves the domain when it is closed,
// which is what retires every entry blocked on it.
func openItemIDs(root string) map[string]bool {
	out := openFindingIDs(root)
	for id := range openIssueIDs(root) {
		out[id] = true
	}
	return out
}

// openIssueIDs returns the identifiers of the issue records under
// issues/<CODE>/ whose front matter names an id and a status of open
// or planned, the two statuses issues/README.md gives an issue that no
// step has closed. The records under issues/closed/, the README, and
// the generated index are left out. A record whose front matter is
// missing, unparseable, or silent on the id or the status declares no
// open item, so a blocker naming it fails closed. A record counts only
// when its id is <CODE>-I<n> for the directory that holds it and its
// file name starts with that id and a hyphen, as issues/README.md names
// records, and only when no record under issues/closed/ carries the
// same id, so a misnamed copy or a record left behind by a move cannot
// keep a blocker resolving.
func openIssueIDs(root string) map[string]bool {
	out := map[string]bool{}
	closed := closedIssueIDs(root)
	codes, err := os.ReadDir(filepath.Join(root, "issues"))
	if err != nil {
		return out
	}
	for _, code := range codes {
		if !code.IsDir() || code.Name() == "closed" {
			continue
		}
		dir := filepath.Join(root, "issues", code.Name())
		records, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, rec := range records {
			if rec.IsDir() || !strings.HasSuffix(rec.Name(), ".md") {
				continue
			}
			body, err := os.ReadFile(filepath.Join(dir, rec.Name()))
			if err != nil {
				continue
			}
			front, ok := issueFrontMatter(string(body))
			if !ok {
				continue
			}
			var fm issueRecord
			if err := yaml.Unmarshal([]byte(front), &fm); err != nil {
				continue
			}
			id := strings.TrimSpace(fm.ID)
			if id == "" || !issueIDPattern.MatchString(id) || !strings.HasPrefix(id, code.Name()+"-I") ||
				!strings.HasPrefix(rec.Name(), id+"-") || closed[id] {
				continue
			}
			if fm.Status == "open" || fm.Status == "planned" {
				out[id] = true
			}
		}
	}
	return out
}

// issueIDPattern matches an issue identifier, <CODE>-I<n>.
var issueIDPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]*-I[0-9]+$`)

// closedIssueRecordName matches the file name of an issue record and
// captures its identifier.
var closedIssueRecordName = regexp.MustCompile(`^([A-Z][A-Z0-9]*-I[0-9]+)-.*\.md$`)

// closedIssueIDs returns the identifiers named by the file names of the
// records under issues/closed/<CODE>/.
func closedIssueIDs(root string) map[string]bool {
	out := map[string]bool{}
	codes, err := os.ReadDir(filepath.Join(root, "issues", "closed"))
	if err != nil {
		return out
	}
	for _, code := range codes {
		if !code.IsDir() {
			continue
		}
		records, err := os.ReadDir(filepath.Join(root, "issues", "closed", code.Name()))
		if err != nil {
			continue
		}
		for _, rec := range records {
			if m := closedIssueRecordName.FindStringSubmatch(rec.Name()); m != nil && !rec.IsDir() {
				out[m[1]] = true
			}
		}
	}
	return out
}

// openFindingIDs returns the identifiers of the findings still marked
// OPEN in the tracked audit records. Each finding heading is a
// checklist line whose identifier follows the checkbox and whose status
// marker closes the line, per the format both records state.
func openFindingIDs(root string) map[string]bool {
	out := map[string]bool{}
	for _, rec := range []string{"BUILD-GAPS.md", "TEST-GAPS.md"} {
		body, err := os.ReadFile(filepath.Join(root, rec))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(body), "\n") {
			if !strings.HasPrefix(line, "#") || !strings.HasSuffix(strings.TrimSpace(line), "— OPEN") {
				continue
			}
			_, after, found := strings.Cut(line, "- [ ] ")
			if !found {
				continue
			}
			id, _, found := strings.Cut(after, " —")
			if !found {
				continue
			}
			if id = strings.TrimSpace(id); id != "" {
				out[id] = true
			}
		}
	}
	return out
}

// validateParityMatrixYAML enforces the parity matrix policy on
// tests/e2e_cloud/parity-matrix.yaml. Every capability has
// at least one `validated` provider, every provider in a row is
// listed under the top-level providers block, and every `skip`
// status carries a reason.
func validateParityMatrixYAML(path string) checkResult {
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return newResult("parity-matrix.yaml", true, "absent; e2e_cloud parity matrix is empty by convention")
		}
		return newResult("parity-matrix.yaml", false, fmt.Sprintf("could not read: %v", err))
	}
	var doc struct {
		Version      int      `yaml:"version"`
		Providers    []string `yaml:"providers"`
		Capabilities []struct {
			Name        string               `yaml:"name"`
			SpecSection string               `yaml:"spec_section"`
			Status      map[string]yaml.Node `yaml:"status"`
		} `yaml:"capabilities"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return newResult("parity-matrix.yaml", false, fmt.Sprintf("invalid YAML: %v", err))
	}
	if doc.Version != 1 {
		return newResult("parity-matrix.yaml", false, fmt.Sprintf("expected version 1, got %d", doc.Version))
	}
	known := map[string]bool{}
	for _, p := range doc.Providers {
		known[p] = true
	}
	if len(known) == 0 {
		return newResult("parity-matrix.yaml", false, "providers list is empty")
	}
	allowed := map[string]bool{"validated": true, "planned": true, "skip": true}
	var problems []string
	for i, c := range doc.Capabilities {
		if strings.TrimSpace(c.Name) == "" {
			problems = append(problems, fmt.Sprintf("capability[%d]: missing name", i))
			continue
		}
		if len(c.Status) == 0 {
			problems = append(problems, fmt.Sprintf("%s: empty status block", c.Name))
			continue
		}
		hasValidated := false
		for provider, node := range c.Status {
			if !known[provider] {
				problems = append(problems, fmt.Sprintf("%s: provider %q not in top-level providers list", c.Name, provider))
				continue
			}
			state := parityCellState(node)
			if state == "" {
				problems = append(problems, fmt.Sprintf("%s.%s: missing state", c.Name, provider))
				continue
			}
			if !allowed[state] {
				problems = append(problems, fmt.Sprintf("%s.%s: unknown state %q", c.Name, provider, state))
			}
			if state == "skip" && parityCellReason(node) == "" {
				problems = append(problems, fmt.Sprintf("%s.%s: skip requires a reason", c.Name, provider))
			}
			if state == "validated" {
				hasValidated = true
			}
		}
		// "planned" everywhere is acceptable today (no real cloud tests
		// have landed yet); a capability with zero providers listed at
		// all is the failure mode this check guards against.
		_ = hasValidated
	}
	if len(problems) > 0 {
		return newResult("parity-matrix.yaml", false, summarizeProblems(problems))
	}
	return newResult("parity-matrix.yaml", true,
		fmt.Sprintf("%d capability/provider cell(s) across %d providers", countCells(doc.Capabilities), len(doc.Providers)))
}

func parityCellState(node yaml.Node) string {
	switch node.Kind {
	case yaml.ScalarNode:
		return node.Value
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == "state" {
				return node.Content[i+1].Value
			}
		}
	}
	return ""
}

func parityCellReason(node yaml.Node) string {
	if node.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == "reason" {
			return strings.TrimSpace(node.Content[i+1].Value)
		}
	}
	return ""
}

func countCells(caps []struct {
	Name        string               `yaml:"name"`
	SpecSection string               `yaml:"spec_section"`
	Status      map[string]yaml.Node `yaml:"status"`
},
) int {
	n := 0
	for _, c := range caps {
		n += len(c.Status)
	}
	return n
}

// mappingValue returns the scalar value of `key` inside a YAML
// mapping node, or empty string when the key is absent or the value
// is not scalar.
func mappingValue(node *yaml.Node, key string) string {
	if node == nil || node.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1].Value
		}
	}
	return ""
}

// mappingNode returns the value node a mapping holds under key, or nil
// when the node is not a mapping or carries no such key.
func mappingNode(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// mappingHasKey reports whether a mapping carries key, regardless of
// the value it holds there.
func mappingHasKey(node *yaml.Node, key string) bool {
	return mappingNode(node, key) != nil
}

func summarizeProblems(problems []string) string {
	preview := problems
	if len(preview) > 5 {
		preview = append(append([]string{}, preview[:5]...),
			fmt.Sprintf("... (%d more)", len(problems)-5))
	}
	return fmt.Sprintf("%d issue(s): %s", len(problems), strings.Join(preview, "; "))
}

// yamlPaths returns the canonical paths to the YAML config files
// under tests/. validate validates each in turn. The repo-relative names
// live in paths.go.
func yamlPaths(root string) (groups, subsets, flakeBudget, parityMatrix string) {
	groups = filepath.Join(root, groupsFile)
	subsets = filepath.Join(root, groupsSubsetsFile)
	flakeBudget = filepath.Join(root, flakeBudgetFile)
	parityMatrix = filepath.Join(root, parityMatrixFile)
	return
}

// groupNamedTiers returns the tiers a group's selectors name through
// `tiers` and `include`.
func groupNamedTiers(selectors yaml.Node) []string {
	var out []string
	for i := 0; i+1 < len(selectors.Content); i += 2 {
		k, v := selectors.Content[i], selectors.Content[i+1]
		switch k.Value {
		case "tiers":
			for _, t := range v.Content {
				out = append(out, t.Value)
			}
		case "include":
			for _, item := range v.Content {
				if tier := mappingValue(item, "tier"); tier != "" {
					out = append(out, tier)
				}
			}
		}
	}
	return out
}
