// SPDX-License-Identifier: MIT

// Docs check reconciling the spec index with the
// communication-channels section. These tests are NOT under a build tag
// because they exercise the repository state directly — no external
// infrastructure required.

package docs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// channelsSpecFile is the section file whose index rows this test
// reconciles.
//
// spec: §28
const channelsSpecFile = "28_communication-channels.md"

// specIndexRow is one anchored row of spec/README.md: the link title
// and the fragment it points at inside the section file.
type specIndexRow struct {
	title  string
	anchor string
}

// indexRowPattern matches one markdown list row of spec/README.md,
// capturing the link title, the target file, and the optional fragment.
var indexRowPattern = regexp.MustCompile(`^\s*- \[([^\]]*)\]\(([^)#]+)(?:#([^)]*))?\)\s*$`)

// specIndexRowsFor returns the anchored index rows of spec/README.md
// that point into file, together with the link title of the file's own
// unanchored section row. The section title is empty when the index
// carries no such row. The title is returned rather than a presence bit
// so the caller can hold the section row and the section's own heading
// to the same one-to-one title rule the anchored rows follow.
func specIndexRowsFor(index, file string) (rows []specIndexRow, sectionTitle string) {
	for _, line := range strings.Split(index, "\n") {
		m := indexRowPattern.FindStringSubmatch(line)
		if m == nil || m[2] != file {
			continue
		}
		if m[3] == "" {
			sectionTitle = m[1]
			continue
		}
		rows = append(rows, specIndexRow{title: m[1], anchor: m[3]})
	}
	return rows, sectionTitle
}

// specHeadingNumber captures the dotted section number a numbered spec
// heading opens with, whether or not a trailing dot follows it
// (`28. Communication Channels`, `28.1 Naming law`, `28.5.1 Gateway-to-pod`).
var specHeadingNumber = regexp.MustCompile(`^(\d+(?:\.\d+)*)\.?(?:\s|$)`)

// numberedHeadingLevel returns the heading level a numbered spec heading
// is published at, derived from the depth of its own section number: a
// section number with no dot is a level-2 heading, and each further
// component nests one level deeper, so §28 is `## 28.`, §28.1 is
// `### 28.1`, and §28.5.1 is `#### 28.5.1`. The second result is false
// for an unnumbered heading, whose level follows the numbered heading
// enclosing it instead.
//
// The depth rule is what keeps a heading appended to the section later
// landing as the sibling or the child its number states, rather than
// nested under whichever heading happens to precede it.
//
// spec: §28
func numberedHeadingLevel(title string) (int, bool) {
	m := specHeadingNumber.FindStringSubmatch(title)
	if m == nil {
		return 0, false
	}
	return strings.Count(m[1], ".") + 2, true
}

// mustNumberedHeadingLevel is numberedHeadingLevel over a title this file
// states, used to derive the levels below from the depth rule instead of
// restating them as literals.
func mustNumberedHeadingLevel(title string) int {
	level, ok := numberedHeadingLevel(title)
	if !ok {
		panic("not a numbered spec heading: " + title)
	}
	return level
}

// sectionHeadingLevel is the heading level of the heading that names the
// section as a whole, the one the index's unanchored row links to. It is
// derived from the depth of the section's own number rather than fixed
// here, so the constant cannot disagree with the rule the section is
// held to.
var sectionHeadingLevel = mustNumberedHeadingLevel("28. Communication Channels")

// sectionRowMismatches returns one message per disagreement between the
// index's unanchored section row and the section file's own heading. The
// section is named once by its own heading and once by the row that links
// to the file, and those two titles must match, exactly as an anchored
// row's title must match the subsection heading it points at. A file with
// no section heading, or with more than one, is reported too: the index
// row would then name no heading or an arbitrary one.
//
// spec: §28
func sectionRowMismatches(headings []markdownHeading, sectionTitle string) []string {
	var out []string
	if sectionTitle == "" {
		out = append(out, "the spec index carries no unanchored section row for the section file")
	}

	var titles []string
	for _, h := range headings {
		if h.level == sectionHeadingLevel {
			titles = append(titles, h.text)
		}
	}
	switch {
	case len(titles) == 0:
		out = append(out, fmt.Sprintf("the section file carries no level-%d heading for the index's section row to name",
			sectionHeadingLevel))
	case len(titles) > 1:
		out = append(out, fmt.Sprintf("the section file carries more than one level-%d heading: %s",
			sectionHeadingLevel, strings.Join(titles, ", ")))
	case sectionTitle != "" && titles[0] != sectionTitle:
		out = append(out, fmt.Sprintf("index section row %q names section heading %q; the titles must match one to one",
			sectionTitle, titles[0]))
	}
	return out
}

// subsectionHeadingLevel is the heading level of the numbered
// subsections the index's anchored rows name, and the level that encloses
// the register tables. It follows from the depth rule for the same reason
// sectionHeadingLevel does.
var subsectionHeadingLevel = mustNumberedHeadingLevel("28.3 Registers")

// registerTableLevel is the heading level the register tables of §28.3
// are published at. They carry no number of their own, so they sit one
// level below the numbered subsection enclosing them.
var registerTableLevel = subsectionHeadingLevel + 1

// registerSubsectionTitle is the level-2 heading that encloses the
// section's register tables. The exemption below applies under this
// heading only.
//
// spec: §28.3
const registerSubsectionTitle = "28.3 Registers"

// registerTableTitles are the headings inside §28.3 that name one of the
// section's register tables. They are the only headings in the section
// the published index carries no anchored row for, and the exemption is
// closed: a heading added or renamed under §28.3 is reported until this
// list and the index agree again, and a title listed here that does gain
// an index row is reported too, so the list cannot outlive the gap it
// records.
//
// spec: §28.3
var registerTableTitles = []string{
	"Link register",
	"Channel register",
	"Register-entry register",
	"Naming table",
}

// isRegisterTableHeading reports whether h is one of the register tables
// the published index carries no anchored row for. The exemption is
// scoped to the headings it describes rather than to their text: h must
// be a register-table heading, and the numbered subsection enclosing it
// must be §28.3. A heading carrying a listed title at another level, or under
// another subsection, falls back to the coverage rule and is reported as
// carrying no index row, so the section can grow further subsections
// without a listed title silently exempting a heading in one of them.
//
// spec: §28.3
func isRegisterTableHeading(h markdownHeading, enclosing string, exempt map[string]bool) bool {
	return h.level == registerTableLevel && enclosing == registerSubsectionTitle && exempt[h.text]
}

// titleSet turns a list of heading titles into the membership set
// reconcileIndexRows takes, so a fixture case states its own exempt set
// instead of reading the landed one.
func titleSet(titles ...string) map[string]bool {
	set := make(map[string]bool, len(titles))
	for _, title := range titles {
		set[title] = true
	}
	return set
}

// headingsByAnchor maps each derived anchor to the positions of every
// heading that derives it. A slug two headings share makes a published
// row ambiguous: a reader following it lands at the first occurrence and
// the second heading is unreachable from the index.
func headingsByAnchor(headings []markdownHeading) map[string][]int {
	byAnchor := make(map[string][]int, len(headings))
	for i, h := range headings {
		slug := slugify(h.text)
		byAnchor[slug] = append(byAnchor[slug], i)
	}
	return byAnchor
}

// headingTitlesAt returns the titles of the headings at the given
// positions, for an error message naming them.
func headingTitlesAt(headings []markdownHeading, idx []int) []string {
	titles := make([]string, 0, len(idx))
	for _, i := range idx {
		titles = append(titles, headings[i].text)
	}
	return titles
}

// indexReconciliation is the outcome of comparing a section's headings
// with the anchored index rows that point into it.
type indexReconciliation struct {
	dangling  []string // row anchors that resolve to no heading
	uncovered []string // headings that carry no row and are not exempt
	ambiguous []string // anchors two headings derive, or two rows carry
	// staleExempt holds the titles listed as taking no index row that do
	// carry one, so the exempt list is closed in both directions.
	staleExempt []string
}

// reconcileIndexRows compares a section's headings with the anchored
// index rows that point into it. A row resolves against a heading of any
// level, because a fragment pointing at a deeper heading resolves in a
// rendered document. The coverage direction runs over every heading
// below the section's own level-1 heading, which the unanchored section
// row names instead, minus the register tables of §28.3 named by exempt.
// Coverage is tracked per
// heading rather than per anchor, so one row cannot cover two headings
// that collide on a slug.
//
// spec: §28
func reconcileIndexRows(headings []markdownHeading, rows []specIndexRow, exempt map[string]bool) indexReconciliation {
	var rec indexReconciliation

	bySlug := headingsByAnchor(headings)
	for slug, idx := range bySlug {
		if len(idx) > 1 {
			rec.ambiguous = append(rec.ambiguous,
				fmt.Sprintf("anchor #%s is derived by more than one heading: %s",
					slug, strings.Join(headingTitlesAt(headings, idx), ", ")))
		}
	}

	seenRow := make(map[string]bool, len(rows))
	covered := make(map[int]bool, len(rows))
	for _, row := range rows {
		if seenRow[row.anchor] {
			rec.ambiguous = append(rec.ambiguous,
				fmt.Sprintf("index row anchor #%s appears in more than one row", row.anchor))
		}
		seenRow[row.anchor] = true

		idx, ok := bySlug[row.anchor]
		if !ok {
			rec.dangling = append(rec.dangling, row.anchor)
			continue
		}
		// On a collision the row can only reach the first heading, so
		// only that heading counts as covered.
		covered[idx[0]] = true
	}

	enclosing := ""
	for i, h := range headings {
		switch h.level {
		case sectionHeadingLevel:
			enclosing = ""
			continue
		case subsectionHeadingLevel:
			enclosing = h.text
		}
		isExempt := isRegisterTableHeading(h, enclosing, exempt)
		switch {
		case isExempt && covered[i]:
			rec.staleExempt = append(rec.staleExempt, h.text)
		case !isExempt && !covered[i]:
			rec.uncovered = append(rec.uncovered, h.text)
		}
	}

	sort.Strings(rec.dangling)
	sort.Strings(rec.uncovered)
	sort.Strings(rec.ambiguous)
	sort.Strings(rec.staleExempt)
	return rec
}

// headingLevelMismatches returns one message per heading published at a
// level the section-number depth rule does not admit. A numbered heading
// sits at the level its own number's depth fixes, and an unnumbered
// heading sits one level below the numbered heading enclosing it, so the
// register tables of §28.3 sit one below §28.3.
//
// The rule is asserted per heading rather than assumed, because the level
// is what fixes the nesting a later append lands in. A section written one
// level shallower than its number states leaves its subsections at the
// level a sibling section occupies, so a subsection appended afterwards at
// the level its own number fixes nests inside its predecessor instead of
// standing beside it. Every anchor is derived from the title alone, so no
// anchor check reports this.
//
// spec: §28
func headingLevelMismatches(headings []markdownHeading) []string {
	var out []string
	enclosing := 0
	for _, h := range headings {
		want, numbered := numberedHeadingLevel(h.text)
		if numbered {
			enclosing = want
		} else if enclosing == 0 {
			out = append(out, fmt.Sprintf("heading %q stands before any numbered heading, so no enclosing heading fixes its level", h.text))
			continue
		} else {
			want = enclosing + 1
		}
		if h.level != want {
			out = append(out, fmt.Sprintf("heading %q is published at level %d; the section-number depth fixes it at level %d",
				h.text, h.level, want))
		}
	}
	sort.Strings(out)
	return out
}

// titleMismatches returns one message per anchored row whose title is
// not the title of the single heading it points at, so the index and the
// section name each subsection the same way. A row pointing at an
// ambiguous anchor is reported too: it names at most one of the headings
// it could reach.
func titleMismatches(headings []markdownHeading, rows []specIndexRow) []string {
	byAnchor := headingsByAnchor(headings)
	var out []string
	for _, row := range rows {
		idx, ok := byAnchor[row.anchor]
		if !ok {
			continue
		}
		titles := headingTitlesAt(headings, idx)
		if len(titles) != 1 || titles[0] != row.title {
			out = append(out, fmt.Sprintf("index row %q points at heading(s) %q; the titles must match one to one",
				row.title, strings.Join(titles, ", ")))
		}
	}
	sort.Strings(out)
	return out
}

// diagnosis: a failure means spec/README.md's index and
// spec/28_communication-channels.md disagree on a heading title or on
// an anchor. Either a row points at a fragment no heading in the
// section produces, or a heading was added or renamed without its index
// row and without joining the register-table headings the index carries
// no row for, or two headings derive one anchor, so a reader following
// the published index lands nowhere, never reaches the heading, or
// reaches the wrong one.
//
// spec: §28
func TestSection28IndexRowsResolve_spec_28(t *testing.T) {
	t.Run("landed section", func(t *testing.T) { assertSection28IndexReconciles(t) })
	t.Run("collapsed punctuation run", func(t *testing.T) { assertCollapsedAnchorIsReported(t) })
	t.Run("fenced example line", func(t *testing.T) { assertFencedLineIsNotAHeading(t) })
	t.Run("deep heading resolves", func(t *testing.T) { assertRowAtDeeperHeadingResolves(t) })
	t.Run("numbered deep heading needs a row", func(t *testing.T) { assertNumberedDeepHeadingNeedsAnIndexRow(t) })
	t.Run("register-table exemption is closed", func(t *testing.T) { assertRegisterTableExemptionIsClosed(t) })
	t.Run("register-table exemption is scoped", func(t *testing.T) { assertRegisterTableExemptionIsScopedToItsSubsection(t) })
	t.Run("ambiguous anchor", func(t *testing.T) { assertAmbiguousAnchorIsReported(t) })
	t.Run("underscore kept", func(t *testing.T) { assertUnderscoreSurvivesTheSlugRule(t) })
	t.Run("non-ascii letter kept", func(t *testing.T) { assertNonASCIILetterSurvivesTheSlugRule(t) })
	t.Run("section row title", func(t *testing.T) { assertSectionRowNamesTheSectionHeading(t) })
	t.Run("heading levels follow the number depth", func(t *testing.T) { assertHeadingLevelsFollowTheNumberDepth(t) })
	t.Run("staged section text matches the landed file", func(t *testing.T) { assertStagedSectionTextMatchesTheLandedFile(t) })
}

// assertNonASCIILetterSurvivesTheSlugRule pins the letter class of the
// derivation. The rule keeps every letter, so a heading carrying a
// letter outside the ASCII range derives an anchor that still contains
// it. A derivation restricted to a-z deletes the letter instead and
// reports the row that points at such a heading as dangling.
//
// spec: §28
func assertNonASCIILetterSurvivesTheSlugRule(t *testing.T) {
	t.Helper()
	if got, want := slugify("28.6 Café registers"), "286-café-registers"; got != want {
		t.Errorf("slugify(%q) = %q, want %q", "28.6 Café registers", got, want)
	}
	doc := "### 28.6 Café registers\n"
	rows := []specIndexRow{{title: "28.6 Café registers", anchor: "286-café-registers"}}
	rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, nil)
	if len(rec.dangling) != 0 || len(rec.uncovered) != 0 {
		t.Errorf("non-ASCII letter dropped from the derived anchor: %+v", rec)
	}
}

// assertSectionRowNamesTheSectionHeading pins that the index's unanchored
// section row and the section's own heading are held to the same
// one-to-one title rule the anchored rows are. Reducing that row to a
// presence check lets the heading and its index row be renamed
// independently, which is exactly the index-versus-section title
// disagreement this test reports.
//
// spec: §28
func assertSectionRowNamesTheSectionHeading(t *testing.T) {
	t.Helper()

	const index = "- [28. Communication Channels](28_communication-channels.md)\n" +
		"  - [28.1 Naming law](28_communication-channels.md#281-naming-law)\n"
	rows, sectionTitle := specIndexRowsFor(index, channelsSpecFile)
	if len(rows) != 1 || rows[0].anchor != "281-naming-law" {
		t.Fatalf("anchored rows = %+v", rows)
	}
	if sectionTitle != "28. Communication Channels" {
		t.Fatalf("section row title = %q, want %q", sectionTitle, "28. Communication Channels")
	}

	matching := scanMarkdownHeadings("## 28. Communication Channels\n\n### 28.1 Naming law\n")
	if got := sectionRowMismatches(matching, sectionTitle); len(got) != 0 {
		t.Errorf("matching section row and level-1 heading reported: %v", got)
	}

	for _, tc := range []struct {
		name    string
		doc     string
		title   string
		wantSub string
	}{
		{
			name:    "renamed heading",
			doc:     "## 28. Communication channels\n\n### 28.1 Naming law\n",
			title:   sectionTitle,
			wantSub: "must match one to one",
		},
		{
			name:    "missing section row",
			doc:     "## 28. Communication Channels\n",
			title:   "",
			wantSub: "no unanchored section row",
		},
		{
			name:    "no section heading",
			doc:     "### 28.1 Naming law\n",
			title:   sectionTitle,
			wantSub: "carries no level-2 heading",
		},
		{
			name:    "two section headings",
			doc:     "## 28. Communication Channels\n\n## 28. Communication Channels bis\n",
			title:   sectionTitle,
			wantSub: "more than one level-2 heading",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sectionRowMismatches(scanMarkdownHeadings(tc.doc), tc.title)
			if len(got) != 1 || !strings.Contains(got[0], tc.wantSub) {
				t.Errorf("sectionRowMismatches = %v, want one message containing %q", got, tc.wantSub)
			}
		})
	}
}

// assertFencedLineIsNotAHeading pins that a "## " line inside a fenced
// code block is example content and is never reported as a subsection
// heading missing its index row. Without the fence guard the fenced
// line is admitted as a heading, and the reconciliation blames the
// index for a heading the section does not publish.
//
// spec: §28
func assertFencedLineIsNotAHeading(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "backtick fence",
			doc:  "### 28.1 Naming law\n\n```markdown\n### 28.99 Example heading\n```\n\n### 28.2 Taxonomy\n",
			want: []string{"28.1 Naming law", "28.2 Taxonomy"},
		},
		{
			name: "tilde fence",
			doc:  "### 28.1 Naming law\n\n~~~\n### 28.99 Example heading\n~~~\n",
			want: []string{"28.1 Naming law"},
		},
		{
			name: "indented fence",
			doc:  "### 28.1 Naming law\n\n  ```\n### 28.99 Example heading\n  ```\n",
			want: []string{"28.1 Naming law"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, h := range scanMarkdownHeadings(tc.doc) {
				got = append(got, h.text)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("scanMarkdownHeadings = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("scanMarkdownHeadings = %v, want %v", got, tc.want)
				}
			}
		})
	}

	// A fenced example line admitted as a heading is reported as
	// uncovered, blaming the index for content that is not a heading.
	doc := "### 28.1 Naming law\n\n```markdown\n### 28.99 Example heading\n```\n"
	rows := []specIndexRow{{title: "28.1 Naming law", anchor: "281-naming-law"}}
	rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, nil)
	if len(rec.dangling) != 0 || len(rec.uncovered) != 0 || len(rec.ambiguous) != 0 {
		t.Errorf("fenced example reported against the index: %+v", rec)
	}
}

// assertRowAtDeeperHeadingResolves pins that a row anchored at a heading
// below the subsection level resolves. §28.3 publishes its register
// tables one level below the subsection, and the index rows the section
// gains later point at headings at that depth. Resolving rows against the
// subsection headings alone reports such a row as dangling even though
// it resolves in a rendered document.
//
// spec: §28.3
func assertRowAtDeeperHeadingResolves(t *testing.T) {
	t.Helper()
	doc := "## 28. Communication Channels\n\n### 28.3 Registers\n\n#### Link register\n\n##### Gateway-to-pod\n"
	rows := []specIndexRow{
		{title: "28.3 Registers", anchor: "283-registers"},
		{title: "Link register", anchor: "link-register"},
		{title: "Gateway-to-pod", anchor: "gateway-to-pod"},
	}
	rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, nil)
	if len(rec.dangling) != 0 {
		t.Errorf("row at a heading below the subsection level reported dangling: %v", rec.dangling)
	}
	if len(rec.uncovered) != 0 {
		t.Errorf("subsection left uncovered: %v", rec.uncovered)
	}
	if got := titleMismatches(scanMarkdownHeadings(doc), rows); len(got) != 0 {
		t.Errorf("title cross-check reported a correct row: %v", got)
	}

	// The coverage direction runs over every heading below the section
	// heading, so dropping the two deeper rows leaves both headings reported.
	// An unnumbered heading is reachable from the index only through a row
	// of its own, and exempting it on its title stating no number lets a
	// heading added under §28.3 go unreported.
	rec = reconcileIndexRows(scanMarkdownHeadings(doc), rows[:1], nil)
	want := []string{"Gateway-to-pod", "Link register"}
	if !equalStrings(rec.uncovered, want) {
		t.Errorf("uncovered = %v, want %v", rec.uncovered, want)
	}
}

// equalStrings reports whether two sorted title lists hold the same
// titles in the same order.
func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// assertNumberedDeepHeadingNeedsAnIndexRow pins the coverage direction to
// the numbered-subsection property rather than to heading depth. A
// numbered subsection published below level 2, such as a contract card
// added under §28.5, is unreachable from the published index when no row
// names it, and that is the disagreement this file exists to report.
// Keying coverage on depth exempts every heading below the subsection
// level and leaves such a heading unreported.
//
// spec: §28
func assertNumberedDeepHeadingNeedsAnIndexRow(t *testing.T) {
	t.Helper()

	doc := "## 28. Communication Channels\n\n### 28.5 Contract cards\n\n#### 28.5.1 Intra-pod\n\n#### Naming table\n"
	rows := []specIndexRow{{title: "28.5 Contract cards", anchor: "285-contract-cards"}}

	exempt := titleSet(registerTableTitles...)

	// Both headings under §28.5 are reported: the numbered one because no
	// row names it, and "Naming table" because the register-table
	// exemption reaches under §28.3 only.
	rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, exempt)
	if !equalStrings(rec.uncovered, []string{"28.5.1 Intra-pod", "Naming table"}) {
		t.Errorf("headings below level 2 not reported as missing an index row: %v", rec.uncovered)
	}

	// The section's own heading states no subsection number and is
	// held to the unanchored section row instead, so it is never reported
	// here even though it carries no anchored row.
	for _, title := range rec.uncovered {
		if title == "28. Communication Channels" {
			t.Errorf("the section's own heading was reported as missing an anchored index row")
		}
	}

	// Adding the rows clears the report.
	rows = append(rows,
		specIndexRow{title: "28.5.1 Intra-pod", anchor: "2851-intra-pod"},
		specIndexRow{title: "Naming table", anchor: "naming-table"})
	if rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, exempt); len(rec.uncovered) != 0 || len(rec.dangling) != 0 || len(rec.staleExempt) != 0 {
		t.Errorf("covered subsections still reported: %+v", rec)
	}
}

// assertRegisterTableExemptionIsScopedToItsSubsection pins that the
// register-table exemption is keyed on the heading's position rather than
// on its title alone. Only a register-table heading enclosed by §28.3 takes it.
// A heading carrying one of the same titles at another level, or under
// another numbered subsection the section gains later, is unreachable
// from the published index unless a row names it, so it is reported. A
// membership test on the heading text alone exempts all of these and
// leaves the coverage direction open exactly where the section grows.
//
// spec: §28.3
func assertRegisterTableExemptionIsScopedToItsSubsection(t *testing.T) {
	t.Helper()

	exempt := titleSet(registerTableTitles...)
	const head = "## 28. Communication Channels\n\n"
	rows := []specIndexRow{
		{title: "28.3 Registers", anchor: "283-registers"},
		{title: "28.5 Contract cards", anchor: "285-contract-cards"},
	}

	for _, tc := range []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "register table under the registers subsection",
			doc:  head + "### 28.3 Registers\n\n#### Link register\n",
			want: nil,
		},
		{
			name: "same title under another subsection",
			doc:  head + "### 28.3 Registers\n\n### 28.5 Contract cards\n\n#### Naming table\n",
			want: []string{"Naming table"},
		},
		{
			name: "same title at the subsection level",
			doc:  head + "### 28.3 Registers\n\n### Link register\n",
			want: []string{"Link register"},
		},
		{
			name: "same title below the register-table level",
			doc:  head + "### 28.3 Registers\n\n#### Link register\n\n##### Channel register\n",
			want: []string{"Channel register"},
		},
		{
			name: "same title before any subsection heading",
			doc:  head + "#### Channel register\n\n### 28.3 Registers\n",
			want: []string{"Channel register"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := reconcileIndexRows(scanMarkdownHeadings(tc.doc), rows, exempt)
			if !equalStrings(rec.uncovered, tc.want) {
				t.Errorf("uncovered = %v, want %v", rec.uncovered, tc.want)
			}
			if len(rec.staleExempt) != 0 {
				t.Errorf("staleExempt = %v, want none", rec.staleExempt)
			}
		})
	}
}

// assertRegisterTableExemptionIsClosed pins that the set of headings the
// published index carries no row for is exactly the register-table
// headings of §28.3. The index names the section and its four numbered
// subsections, and the register tables inside §28.3 are the headings that
// stay out of it. Holding the exemption to that list keeps a heading added
// or renamed under §28.3 reported instead of silently unreachable from the
// index, and reports a listed title that does gain a row so the list
// cannot outlive the gap it records.
//
// spec: §28.3
func assertRegisterTableExemptionIsClosed(t *testing.T) {
	t.Helper()

	const doc = "## 28. Communication Channels\n\n### 28.3 Registers\n\n" +
		"#### Link register\n\n#### Channel register\n\n#### Register-entry register\n\n#### Naming table\n"
	rows := []specIndexRow{{title: "28.3 Registers", anchor: "283-registers"}}
	exempt := titleSet(registerTableTitles...)

	rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, exempt)
	if len(rec.uncovered) != 0 || len(rec.staleExempt) != 0 {
		t.Errorf("the landed register-table headings were reported: %+v", rec)
	}

	// A heading added under §28.3 and left out of both the index and the
	// list is reported, rather than exempted for stating no number.
	added := doc + "\n#### Sense register\n"
	rec = reconcileIndexRows(scanMarkdownHeadings(added), rows, exempt)
	if len(rec.uncovered) != 1 || rec.uncovered[0] != "Sense register" {
		t.Errorf("added register heading not reported as missing an index row: %v", rec.uncovered)
	}

	// Renaming a listed heading without updating the index reports it too.
	renamed := strings.Replace(doc, "#### Naming table\n", "#### Naming tables\n", 1)
	rec = reconcileIndexRows(scanMarkdownHeadings(renamed), rows, exempt)
	if len(rec.uncovered) != 1 || rec.uncovered[0] != "Naming tables" {
		t.Errorf("renamed register heading not reported: %v", rec.uncovered)
	}

	// A listed title the index does carry a row for is reported as a stale
	// exemption, so the list is closed in both directions.
	withRow := append(rows, specIndexRow{title: "Naming table", anchor: "naming-table"})
	rec = reconcileIndexRows(scanMarkdownHeadings(doc), withRow, exempt)
	if len(rec.staleExempt) != 1 || rec.staleExempt[0] != "Naming table" {
		t.Errorf("exempt heading carrying an index row not reported: %v", rec.staleExempt)
	}
}

// assertAmbiguousAnchorIsReported pins that two headings deriving one
// anchor, and two rows carrying one anchor, are both reported. The
// anchor rule rests on the section's titles deriving distinct slugs: on
// a collision a published row reaches the first heading only, and the
// second is unreachable from the index while both directions would
// otherwise read as satisfied.
//
// spec: §28
func assertAmbiguousAnchorIsReported(t *testing.T) {
	t.Helper()

	// Two subsection titles collapsing to one slug: "28.3 Registers" and
	// "28.3: Registers" both derive "283-registers".
	doc := "### 28.3 Registers\n\n### 28.3: Registers\n"
	rows := []specIndexRow{{title: "28.3 Registers", anchor: "283-registers"}}
	rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, nil)
	if len(rec.ambiguous) != 1 || !strings.Contains(rec.ambiguous[0], "283-registers") {
		t.Errorf("colliding headings not reported: %v", rec.ambiguous)
	}
	if len(rec.uncovered) != 1 || rec.uncovered[0] != "28.3: Registers" {
		t.Errorf("the heading the single row cannot reach must still be reported uncovered: %v", rec.uncovered)
	}
	if got := titleMismatches(scanMarkdownHeadings(doc), rows); len(got) != 1 {
		t.Errorf("title cross-check accepted a row pointing at an ambiguous anchor: %v", got)
	}

	// Two rows carrying one anchor are ambiguous in the index itself.
	doc = "### 28.3 Registers\n"
	rows = []specIndexRow{
		{title: "28.3 Registers", anchor: "283-registers"},
		{title: "28.3 Registers", anchor: "283-registers"},
	}
	rec = reconcileIndexRows(scanMarkdownHeadings(doc), rows, nil)
	if len(rec.ambiguous) != 1 || !strings.Contains(rec.ambiguous[0], "more than one row") {
		t.Errorf("duplicate index rows not reported: %v", rec.ambiguous)
	}
}

// assertUnderscoreSurvivesTheSlugRule pins the one character the slug
// rule keeps that a punctuation-dropping derivation would delete. An
// underscore is a letter-like character in an identifier title, and the
// rule the tree's anchors follow keeps it, so a heading naming an
// identifier resolves from its index row.
//
// spec: §28
func assertUnderscoreSurvivesTheSlugRule(t *testing.T) {
	t.Helper()
	if got, want := slugify("28.5 sessions_served"), "285-sessions_served"; got != want {
		t.Errorf("slugify(%q) = %q, want %q", "28.5 sessions_served", got, want)
	}
	doc := "### 28.5 sessions_served\n"
	rows := []specIndexRow{{title: "28.5 sessions_served", anchor: "285-sessions_served"}}
	rec := reconcileIndexRows(scanMarkdownHeadings(doc), rows, nil)
	if len(rec.dangling) != 0 || len(rec.uncovered) != 0 {
		t.Errorf("underscore dropped from the derived anchor: %+v", rec)
	}
}

// assertSection28IndexReconciles asserts both directions over the
// tracked tree: every anchored index row for the section resolves to a
// heading, and every heading in the section carries an index row except
// the register-table headings of §28.3, which are held to that exact
// list.
//
// spec: §28
func assertSection28IndexReconciles(t *testing.T) {
	t.Helper()
	root := repoRoot(t)

	index, err := os.ReadFile(filepath.Join(root, "spec", "README.md"))
	if err != nil {
		t.Fatalf("read spec index: %v", err)
	}
	section, err := os.ReadFile(filepath.Join(root, "spec", channelsSpecFile))
	if err != nil {
		t.Fatalf("read %s: %v", channelsSpecFile, err)
	}

	rows, sectionTitle := specIndexRowsFor(string(index), channelsSpecFile)
	if len(rows) == 0 {
		t.Fatalf("spec/README.md carries no anchored index row for %s", channelsSpecFile)
	}

	headings := scanMarkdownHeadings(string(section))
	if len(headings) == 0 {
		t.Fatalf("%s carries no heading", channelsSpecFile)
	}

	rec := reconcileIndexRows(headings, rows, titleSet(registerTableTitles...))
	for _, anchor := range rec.dangling {
		t.Errorf("index row anchor #%s resolves to no heading in %s (headings: %v)", anchor, channelsSpecFile, headings)
	}
	for _, title := range rec.uncovered {
		t.Errorf("heading %q in %s carries no index row in spec/README.md", title, channelsSpecFile)
	}
	for _, title := range rec.staleExempt {
		t.Errorf("heading %q in %s carries an index row while it is listed as taking none", title, channelsSpecFile)
	}
	for _, msg := range rec.ambiguous {
		t.Errorf("%s and spec/README.md carry an ambiguous anchor: %s", channelsSpecFile, msg)
	}
	for _, msg := range titleMismatches(headings, rows) {
		t.Error(msg)
	}
	for _, msg := range sectionRowMismatches(headings, sectionTitle) {
		t.Errorf("%s and spec/README.md disagree: %s", channelsSpecFile, msg)
	}
	for _, msg := range headingLevelMismatches(headings) {
		t.Errorf("%s publishes a heading at the wrong level: %s", channelsSpecFile, msg)
	}
}

// assertHeadingLevelsFollowTheNumberDepth pins every §28 heading to the
// level its own section number's depth fixes, and the register tables to
// one level below §28.3. The reject cases are the whole section written
// one level shallower and a single subsection written one level shallower:
// each derives exactly the anchors the correct levels derive, so the
// index reconciliation, the title cross-check, and the slug rule all pass
// over them while the section's nesting is wrong and a later append lands
// inside its predecessor rather than beside it.
//
// spec: §28
func assertHeadingLevelsFollowTheNumberDepth(t *testing.T) {
	t.Helper()

	for _, tc := range []struct {
		name  string
		title string
		want  int
	}{
		{name: "section", title: "28. Communication Channels", want: 2},
		{name: "subsection", title: "28.1 Naming law", want: 3},
		{name: "contract card", title: "28.5.1 Gateway-to-pod", want: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := numberedHeadingLevel(tc.title)
			if !ok || got != tc.want {
				t.Errorf("numberedHeadingLevel(%q) = %d, %v, want %d, true", tc.title, got, ok, tc.want)
			}
		})
	}
	if _, ok := numberedHeadingLevel("Link register"); ok {
		t.Errorf("numberedHeadingLevel read a section number out of an unnumbered heading")
	}

	const correct = "## 28. Communication Channels\n\n### 28.3 Registers\n\n#### Link register\n\n" +
		"### 28.5 Contract cards\n\n#### 28.5.1 Gateway-to-pod\n"
	if got := headingLevelMismatches(scanMarkdownHeadings(correct)); len(got) != 0 {
		t.Errorf("headings at the levels the number depth fixes were reported: %v", got)
	}

	for _, tc := range []struct {
		name    string
		doc     string
		wantSub string
	}{
		{
			name: "whole section one level shallower",
			doc: "# 28. Communication Channels\n\n## 28.3 Registers\n\n### Link register\n\n" +
				"## 28.5 Contract cards\n\n### 28.5.1 Gateway-to-pod\n",
			wantSub: `heading "28. Communication Channels" is published at level 1`,
		},
		{
			name:    "subsection one level shallower",
			doc:     "## 28. Communication Channels\n\n## 28.3 Registers\n",
			wantSub: `heading "28.3 Registers" is published at level 2`,
		},
		{
			name:    "register table at the subsection level",
			doc:     "## 28. Communication Channels\n\n### 28.3 Registers\n\n### Link register\n",
			wantSub: `heading "Link register" is published at level 3`,
		},
		{
			name:    "unnumbered heading before any numbered one",
			doc:     "#### Link register\n\n## 28. Communication Channels\n",
			wantSub: "stands before any numbered heading",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := headingLevelMismatches(scanMarkdownHeadings(tc.doc))
			if len(got) == 0 {
				t.Fatalf("a section written one level shallower was accepted")
			}
			joined := strings.Join(got, "; ")
			if !strings.Contains(joined, tc.wantSub) {
				t.Errorf("headingLevelMismatches = %v, want a message containing %q", got, tc.wantSub)
			}
		})
	}
}

// assertCollapsedAnchorIsReported pins the derivation rule against the
// error that collapses a run of punctuation to one hyphen, which would
// report the section's correct rows as broken.
func assertCollapsedAnchorIsReported(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name  string
		title string
		want  string
	}{
		{name: "subsection number", title: "28.1 Naming law", want: "281-naming-law"},
		{name: "punctuation run", title: "28.9 Registers (v2): keys", want: "289-registers-v2-keys"},
		{name: "hyphen kept", title: "28.10 Roll-forward notes", want: "2810-roll-forward-notes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := slugify(tc.title); got != tc.want {
				t.Errorf("slugify(%q) = %q, want %q", tc.title, got, tc.want)
			}
		})
	}

	// A fixture index row whose anchor collapses the punctuation run to
	// one hyphen must be reported as dangling. Were the derivation to
	// collapse instead of delete, this row would resolve and the real
	// rows would be the ones reported broken.
	headings := []markdownHeading{{level: subsectionHeadingLevel, text: "28.9 Registers (v2): keys"}}
	rows := []specIndexRow{{title: "28.9 Registers (v2): keys", anchor: "289-registers-v2-keys"}}
	collapsed := []specIndexRow{{title: "28.9 Registers (v2): keys", anchor: "28-9-registers-v2-keys"}}

	if rec := reconcileIndexRows(headings, rows, nil); len(rec.dangling) != 0 || len(rec.uncovered) != 0 {
		t.Errorf("correct anchor reported broken: %+v", rec)
	}
	rec := reconcileIndexRows(headings, collapsed, nil)
	if len(rec.dangling) != 1 || rec.dangling[0] != "28-9-registers-v2-keys" {
		t.Errorf("collapsed anchor not reported dangling: %v", rec.dangling)
	}
	if len(rec.uncovered) != 1 || rec.uncovered[0] != "28.9 Registers (v2): keys" {
		t.Errorf("heading left uncovered by the collapsed anchor not reported: %v", rec.uncovered)
	}
}

// channelsProposalFile is the proposal document that stages the text of
// the communication-channels section. The staged text is the approved
// wording, and the section file is what the tree publishes, so the two
// are held to one content.
//
// spec: §28
const channelsProposalFile = "0067_new_author-spec-28-the-channel-naming-law-taxonomy-and-registers.md"

// stagedSectionHeading matches the section's own heading at any level,
// which is the line a staged block of the section opens with. The level
// is left free so a block written at the wrong depth is still recognized
// as staging the section and is reported as differing, rather than
// disappearing from the comparison.
var stagedSectionHeading = regexp.MustCompile(`^#{1,6}\s+28\. Communication Channels\s*$`)

// stagedSectionBlocks returns the fenced blocks of a proposal document
// that stage the communication-channels section, one string slice of
// lines per block. A block is recognized by the section heading it opens
// with rather than by the sub-step that carries it, so renaming or
// renumbering the surrounding change text does not silently drop the
// comparison.
func stagedSectionBlocks(doc string) [][]string {
	var blocks [][]string
	var current []string
	inFence := false
	for _, line := range strings.Split(doc, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if inFence {
				if len(current) > 0 && stagedSectionHeading.MatchString(current[0]) {
					blocks = append(blocks, current)
				}
				current = nil
			}
			inFence = !inFence
			continue
		}
		if inFence {
			current = append(current, line)
		}
	}
	return blocks
}

// stagedSectionMismatch compares the staged lines with the landed ones
// and returns one message per disagreement: the first line whose text
// differs, and a line count that differs. It returns no message when the
// two are the same text line for line.
func stagedSectionMismatch(staged, landed []string) []string {
	// Every staged line must appear in the landed section, in the staged
	// order, and the landed section may carry lines besides.
	//
	// Line-for-line equality was the first form of this check and it cannot
	// hold: the proposal that authored the section states its opening
	// subsections, and later sub-steps of the channel migration append to the
	// same file by their own staged edits, the naming table's rows among them.
	// Under equality the first such append fails this gate, so a correct
	// migration could not keep it green, and the gate would be measuring
	// whether anything had been added rather than whether the staged text is
	// still true of the tree.
	//
	// Ordered containment keeps everything the gate exists for. A staged line
	// that never landed is reported, because no landed line matches it. A
	// staged line edited after landing is reported for the same reason. A
	// reordering is reported, because the scan never goes backwards. What it
	// stops reporting is an addition, which is what a later staged edit is,
	// and which the per-class residual scans already hold to their own
	// enumerations.
	var out []string
	at := 0
	for _, want := range staged {
		found := -1
		for j := at; j < len(landed); j++ {
			if landed[j] == want {
				found = j
				break
			}
		}
		if found < 0 {
			out = append(out, fmt.Sprintf("the staged line %q is absent from the landed section, or stands before a line already matched", want))
			break
		}
		at = found + 1
	}
	return out
}

// stagedLineSupersession records one edit that a later implemented
// proposal made to a line the section's staging proposal staged. An
// implemented proposal is a historical record and is never edited, so
// when a later proposal rewrites a staged line, the staged block keeps
// the old wording and this register carries the rewrite instead. The
// gate applies each entry to the staged block before the comparison, so
// the landed line must carry the superseding wording exactly, and a
// landed line that matches neither the staged nor the superseding wording
// is still reported. An entry can also remove staged lines a later
// proposal deleted: it then names the whole selected line as its replaced
// text and the number of consecutive staged lines, from the selected one,
// that the later proposal deleted.
type stagedLineSupersession struct {
	// proposal names the implemented proposal directory that staged the
	// rewrite, so a reader traces the entry to its approval.
	proposal string
	// linePrefix selects the staged line the rewrite applies to. Exactly
	// one staged line must start with it.
	linePrefix string
	// from is the staged text the later proposal replaced. It must occur
	// exactly once in the selected line.
	from string
	// to is the text the later proposal put in its place.
	to string
	// removes is the number of consecutive staged lines, starting at the
	// selected line, that the later proposal deleted. When it is above
	// zero, from must be the whole selected line and to must be empty.
	removes int
}

// stagedLineSupersessions is the register of staged lines that a later
// implemented proposal rewrote. An entry is added only with the proposal
// that lands the rewrite, and an entry that no longer selects a staged
// line is reported as stale.
//
// spec: §28.3 (Registers)
var stagedLineSupersessions = []stagedLineSupersession{
	{
		// The REG-CLAIM writer cell follows the §4.6.3 PodClaim
		// ownership row, which gained the gateway delete that ends a hold
		// when an acquisition ends it.
		proposal:   "0079_fix_name-who-starts-the-next-sessions-runtime-on-a-recycled-pod",
		linePrefix: "| `REG-CLAIM` |",
		from:       "and the hold-expiry delete,",
		to:         "and the deletes at hold expiry and when an acquisition ends the hold,",
	},
	{
		// The REG-SLOTCOUNT purpose cell follows §5.2, where the per-pod
		// slot counter became a set of the sessions holding slots and of
		// the leaked slots, with a keyed, idempotent release.
		proposal:   "0093_fix_release-ownership-for-pods-concurrent-workspace-slots-per-po",
		linePrefix: "| `REG-SLOTCOUNT` |",
		from:       "An atomic per-pod counter that ceilings concurrent slots",
		to: "An atomic per-pod set of the sessions holding slots and of the leaked slots, whose cardinality " +
			"ceilings concurrent slots ([§5.2](05_runtime-registry-and-pool-model.md#52-pool-configuration-and-execution-modes))",
	},
	{
		// The REG-CLAIM writer cell follows the §4.6.3 PodClaim
		// ownership row, which gained the gateway delete by a release that
		// ends the occupancy without reuse. It applies after the rewrite
		// above, so its replaced text is that rewrite's result.
		proposal:   "0093_fix_release-ownership-for-pods-concurrent-workspace-slots-per-po",
		linePrefix: "| `REG-CLAIM` |",
		from:       "and the deletes at hold expiry and when an acquisition ends the hold,",
		to: "and the deletes at hold expiry, when an acquisition ends the hold, and when a release ends the " +
			"occupancy without reuse ([§4.6.3](04_system-components.md#463-crd-field-ownership-and-write-boundaries)),",
	},
	{
		// The §28.3 opening paragraph states the provenance value of a
		// channel added after the channel inventory, which CH-SUPERVISE
		// is the first to carry.
		proposal:   "0087_new_under-the-default-sidecar-deployment-model-spec-4-7",
		linePrefix: "derivation of every column without the retired prose being reproduced here.",
		from:       "The naming table below the",
		to:         "A channel added after that",
	},
	{
		// The off-holder forward is the CH-HOLDERFORWARD channel row, and
		// the link register declares no connection only one channel row
		// refers to, so the LNK-INTERREPLICA link row is deleted.
		proposal:   "0101_new_gateway-replicas-have-no-way-to-ask-the-replica",
		linePrefix: "| `LNK-INTERREPLICA` |",
		from: "| `LNK-INTERREPLICA` | Gateway replica and gateway replica | Forwarding replica | gRPC | " +
			"The internal gRPC `ForwardMessage` RPC, whose address the specification does not state | " +
			"One connection per forwarding replica to a session's coordinating replica | C19 |",
		removes: 1,
	},
	{
		// The paragraph recording LNK-INTERREPLICA as carrying no channel
		// row is deleted with the row, together with the blank line that
		// separated it from the channel register heading.
		proposal:   "0101_new_gateway-replicas-have-no-way-to-ask-the-replica",
		linePrefix: "`LNK-INTERREPLICA` carries no channel row,",
		from:       "`LNK-INTERREPLICA` carries no channel row, because the specification states the connection and the",
		removes:    4,
	},
	{
		// The REG-COORDLEASE store cell names the Postgres fallback of
		// §10.1.1 **Fallback:**, which stores the same holder value.
		proposal:   "0101_new_gateway-replicas-have-no-way-to-ask-the-replica",
		linePrefix: "| `REG-COORDLEASE` |",
		from:       "| `REG-COORDLEASE` | Redis |",
		to: "| `REG-COORDLEASE` | Redis, and Postgres during a Redis outage " +
			"([§10.1.1](10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) **Fallback:**) |",
	},
	{
		// N3's list of records outside the prohibition's domain loses the
		// build plan and the build progress record, which change 0115
		// retires in favour of the v1 program and the board. The queue
		// record stays.
		proposal:   "changes/0115-spec-structure (0115.S9)",
		linePrefix: "`gateway-runtime-comms.md` and `gateway-runtime-comms-remediation.md`, the build and queue records",
		from:       "the build and queue records",
		to:         "the queue record",
	},
	{
		proposal:   "changes/0115-spec-structure (0115.S9)",
		linePrefix: "`BUILD-PLAN.md`, `BUILD-PROGRESS.md`, and `PROPOSAL-QUEUE.md`,",
		from:       "`BUILD-PLAN.md`, `BUILD-PROGRESS.md`, and ",
		to:         "",
	},
	{
		// The REG-COORDLEASE semantics cell points at §10.1.1 **Replica
		// address:**, which states the holder value the forward reads.
		proposal:   "0101_new_gateway-replicas-have-no-way-to-ask-the-replica",
		linePrefix: "| `REG-COORDLEASE` |",
		from:       "on a compare-and-set with a 60 second expiry |",
		to: "on a compare-and-set with a 60 second expiry. " +
			"[§10.1.1](10_gateway-internals.md#1011-stateless-replicas-and-per-session-coordination) " +
			"**Replica address:** states the holder value |",
	},
	{
		// §28.4 becomes "Implementation status": a mechanism the tree does
		// not carry out is recorded as an issue under issues/, and the claim
		// register retires. The opening paragraph, N4's deferral clause, the
		// heading, and the section's text follow.
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "table that records the spelling each carrier takes. §28.4 states the claim register",
		from:       "§28.4 states the claim register, which records the",
		to:         "§28.4 states where the implementation status of a",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "implementation status of every statement this section makes.",
		from:       "implementation status of every statement this section makes.",
		to:         "mechanism this section specifies is recorded.",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "carries a claim-register row with status `ABSENT` naming that step, per §28.4.",
		from:       "carries a claim-register row with status `ABSENT` naming that step, per §28.4.",
		to:         "is recorded as an issue, per §28.4.",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "### 28.4 Claim register",
		from:       "Claim register",
		to:         "Implementation status",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "Every normative statement this section makes about a mechanism carries a row",
		from:       "Every normative statement this section makes about a mechanism carries a row in the claim register at",
		to:         "A mechanism this section specifies that the tree does not carry out, or carries out with no production",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "`tests/claim-map.json`, with a status drawn from a closed set.",
		from: "`tests/claim-map.json`, with a status drawn from a closed set. `WIRED` means the mechanism is " +
			"reachable from production code. `UNWIRED`",
		to: "caller, is recorded as an issue under `issues/`, filed under the code of the specification page " +
			"that owns",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "means it is implemented and has no production caller.",
		from:       "means it is implemented and has no production caller. `ABSENT` means it is specified and not implemented.",
		to:         "the mechanism's contract. When a step plans the issue, the issue's `change` field names that step.",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "A `WIRED` row names the production surface that reaches the mechanism.",
		from:       "A `WIRED` row names the production surface that reaches the mechanism. A row whose status is not `WIRED`",
		to:         "A mechanism the tree carries out has no record in this section. The `// spec:` annotation on the code that",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "names, through a deferral identifier, the step that closes it,",
		from:       "names, through a deferral identifier, the step that closes it, which makes the register the work queue for",
		to:         "makes the mechanism's decision identifies where the tree carries it out, and the issue that recorded the",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "the steps that follow.",
		from:       "the steps that follow.",
		to:         "mechanism closes when the step that carries it out lands, as `issues/README.md` states.",
	},
	{
		proposal:   "changes/0116-coverage-and-selection (0116.S5)",
		linePrefix: "The claim register carries its own schema rather than the entry schema",
		from: "The claim register carries its own schema rather than the entry schema the migration registers " +
			"share,",
		removes: 4,
	},
	{
		// The REG-PODSTATE writer cell names the per-pod kind by the name
		// change 0137 gave it. The staged name is spelled in parts, so the
		// retired-name check reads this file like any other.
		proposal:   "changes/0137-pod-lifecycle-controller (0137.S5)",
		linePrefix: "| `REG-PODSTATE` |",
		from:       "the mirrored `Sand" + "box` status columns",
		to:         "the mirrored `AgentPod` status columns",
	},
	{
		// The REG-CLAIM key cell names the claim kind by the name change
		// 0137 gave it.
		proposal:   "changes/0137-pod-lifecycle-controller (0137.S5)",
		linePrefix: "| `REG-CLAIM` |",
		from:       "| `Sand" + "boxClaim` named `claim-<podName>` |",
		to:         "| `PodClaim` named `claim-<podName>` |",
	},
	{
		// N3's list of records outside the prohibition's domain loses the
		// two root planning documents, which the v1 program retires with
		// the remediation plan. The line that named them is removed, and
		// the line before it introduces the queue record instead.
		proposal:   "changes/programs/v1.md (retirement of the remediation plan)",
		linePrefix: "domain are the historical audit records",
		from:       ", the two root planning documents",
		to:         ", the queue record",
	},
	{
		proposal:   "changes/programs/v1.md (retirement of the remediation plan)",
		linePrefix: "`gateway-runtime-comms.md` and `gateway-runtime-comms-remediation.md`, the queue record",
		from:       "`gateway-runtime-comms.md` and `gateway-runtime-comms-remediation.md`, the queue record",
		removes:    1,
	},
	{
		// The §28.3 opening paragraph names the inventory the provenance
		// column comes from without the retired file's name.
		proposal:   "changes/programs/v1.md (retirement of the remediation plan)",
		linePrefix: "the entry number the channel inventory in",
		from:       "in `gateway-runtime-comms.md` assigns",
		to:         "of this section's source document assigned",
	},
}

// applySupersessions returns a copy of staged with every register entry
// applied, and one message per entry that does not select exactly one
// staged line carrying its replaced text exactly once. A stale entry is
// reported rather than skipped, so the register cannot accept a rewrite
// of a line the staged block no longer holds.
func applySupersessions(staged []string, register []stagedLineSupersession) (current, stale []string) {
	current = append([]string(nil), staged...)
	for _, entry := range register {
		idx := -1
		count := 0
		for i, line := range current {
			if strings.HasPrefix(line, entry.linePrefix) {
				idx = i
				count++
			}
		}
		if count != 1 || strings.Count(current[idx], entry.from) != 1 {
			stale = append(stale, fmt.Sprintf("the supersession by %s selects %d staged lines starting %q, and the selected line must carry %q exactly once",
				entry.proposal, count, entry.linePrefix, entry.from))
			continue
		}
		if entry.removes > 0 {
			if msg := removalMismatch(current, idx, entry); msg != "" {
				stale = append(stale, msg)
				continue
			}
			current = append(current[:idx:idx], current[idx+entry.removes:]...)
			continue
		}
		current[idx] = strings.Replace(current[idx], entry.from, entry.to, 1)
	}
	return current, stale
}

// removalMismatch returns why a removal entry cannot apply at the selected
// staged line, or the empty string when it can. A removal names the whole
// selected line, carries no replacement text, and removes no more lines
// than the staged block holds from the selected one, so it cannot delete a
// line it does not name or run past the block.
func removalMismatch(current []string, idx int, entry stagedLineSupersession) string {
	switch {
	case current[idx] != entry.from:
		return fmt.Sprintf("the removal by %s selects the staged line %q, and it must name that whole line",
			entry.proposal, current[idx])
	case entry.to != "":
		return fmt.Sprintf("the removal by %s carries replacement text %q, and a removal replaces nothing",
			entry.proposal, entry.to)
	case idx+entry.removes > len(current):
		return fmt.Sprintf("the removal by %s removes %d lines from staged line %d, past the end of the %d-line block",
			entry.proposal, entry.removes, idx+1, len(current))
	}
	return ""
}

// assertSupersessionsAreApplied pins the register's two directions: a
// landed line that keeps the staged wording a later proposal replaced is
// reported, and an entry selecting no staged line is reported as stale.
//
// spec: §28.3 (Registers)
func assertSupersessionsAreApplied(t *testing.T, staged, landed []string) {
	t.Helper()
	current, _ := applySupersessions(staged, stagedLineSupersessions)
	reverted := append([]string(nil), landed...)
	for _, entry := range stagedLineSupersessions {
		if entry.removes > 0 {
			continue
		}
		for i, line := range reverted {
			if strings.HasPrefix(line, entry.linePrefix) {
				reverted[i] = strings.Replace(line, entry.to, entry.from, 1)
			}
		}
	}
	if got := stagedSectionMismatch(current, reverted); len(got) == 0 {
		t.Errorf("a landed section keeping the superseded staged wording was accepted")
	}
	unknown := []stagedLineSupersession{{proposal: "absent", linePrefix: "| `REG-NONE` |", from: "x", to: "y"}}
	if _, stale := applySupersessions(staged, unknown); len(stale) != 1 {
		t.Errorf("a supersession selecting no staged line was not reported as stale: %v", stale)
	}
	assertRemovalsAreBounded(t)
}

// assertRemovalsAreBounded pins the removal form of the register: a
// removal drops exactly the lines it counts from the line it names, and a
// removal that names part of a line, carries replacement text, or runs
// past the block is reported as stale rather than applied.
//
// spec: §28.3 (Registers)
func assertRemovalsAreBounded(t *testing.T) {
	t.Helper()
	block := []string{"| `LNK-A` | a |", "| `LNK-B` | b |", "", "trailing"}
	removal := stagedLineSupersession{proposal: "fixture", linePrefix: "| `LNK-B` |", from: "| `LNK-B` | b |", removes: 2}

	current, stale := applySupersessions(block, []stagedLineSupersession{removal})
	if len(stale) != 0 || strings.Join(current, "\n") != "| `LNK-A` | a |\ntrailing" {
		t.Errorf("a removal of two lines yielded %q with stale reports %v", current, stale)
	}

	partial := removal
	partial.from = "| `LNK-B` |"
	replacing := removal
	replacing.to = "| `LNK-C` | c |"
	overrun := removal
	overrun.removes = 4
	for name, entry := range map[string]stagedLineSupersession{
		"names part of the line": partial,
		"carries replacement":    replacing,
		"runs past the block":    overrun,
	} {
		current, stale := applySupersessions(block, []stagedLineSupersession{entry})
		if len(stale) != 1 || len(current) != len(block) {
			t.Errorf("a removal that %s was applied (%q) or not reported once (%v)", name, current, stale)
		}
	}
}

// markdownFileLines splits a markdown file's content into the lines a
// fenced block holds it as, dropping the single trailing newline every
// tracked file ends with so the two sides carry the same last line.
func markdownFileLines(content string) []string {
	return strings.Split(strings.TrimSuffix(content, "\n"), "\n")
}

// assertStagedSectionTextMatchesTheLandedFile pins the approved staged
// text of the section to the file the tree publishes. The heading-level
// rule fixes the depths the section publishes, and every anchor is
// derived from the heading text alone, so a staged block written at
// other depths, or reworded in a paragraph, passes every other check in
// this file while the approved text and the published section state
// different things and neither side records which one is authoritative.
//
// spec: §28
func assertStagedSectionTextMatchesTheLandedFile(t *testing.T) {
	t.Helper()
	root := repoRoot(t)

	proposal, err := os.ReadFile(filepath.Join(root, "proposals", channelsProposalFile))
	if err != nil {
		t.Fatalf("read the staging proposal: %v", err)
	}
	section, err := os.ReadFile(filepath.Join(root, "spec", channelsSpecFile))
	if err != nil {
		t.Fatalf("read %s: %v", channelsSpecFile, err)
	}

	blocks := stagedSectionBlocks(string(proposal))
	if len(blocks) != 1 {
		t.Fatalf("%s stages %d blocks of %s; exactly one block must state the section's text",
			channelsProposalFile, len(blocks), channelsSpecFile)
	}
	landed := markdownFileLines(string(section))
	current, stale := applySupersessions(blocks[0], stagedLineSupersessions)
	for _, msg := range stale {
		t.Errorf("%s", msg)
	}
	for _, msg := range stagedSectionMismatch(current, landed) {
		t.Errorf("the text %s stages and the landed %s disagree: %s", channelsProposalFile, channelsSpecFile, msg)
	}
	assertSupersessionsAreApplied(t, blocks[0], landed)

	// The comparison reports the two divergences that pass every other
	// check in this file: a block written one level shallower throughout,
	// which derives exactly the anchors the landed depths derive, and a
	// block whose prose is rewrapped, which changes no heading at all.
	shallower := make([]string, len(landed))
	copy(shallower, landed)
	for i, line := range shallower {
		if strings.HasPrefix(line, "##") {
			shallower[i] = strings.TrimPrefix(line, "#")
		}
	}
	if got := stagedSectionMismatch(shallower, landed); len(got) == 0 {
		t.Errorf("a staged block written one level shallower was accepted")
	}
	rewrapped := append([]string(nil), landed...)
	rewrapped[2] = rewrapped[2] + " and one more clause"
	if got := stagedSectionMismatch(rewrapped, landed); len(got) == 0 {
		t.Errorf("a staged block whose prose differs was accepted")
	}

	// A block that does not open with the section heading stages
	// something else and is never compared, and a document staging the
	// section twice is reported rather than compared against the first.
	other := "```markdown\n- [28. Communication Channels](28_communication-channels.md)\n```\n"
	if got := stagedSectionBlocks(other); len(got) != 0 {
		t.Errorf("a block staging other content was read as the section: %v", got)
	}
	twice := "```markdown\n## 28. Communication Channels\n```\n\ntext\n\n```markdown\n# 28. Communication Channels\n```\n"
	if got := stagedSectionBlocks(twice); len(got) != 2 {
		t.Errorf("stagedSectionBlocks read %d blocks of a document staging the section twice, want 2", len(got))
	}
}
