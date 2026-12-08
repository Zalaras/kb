package kb

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanFeatures_ParsesTheFeaturesHeaderAndFailsWhenAbsent(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, root, "plans/a/plan.md", "# Plan\n\n**Status**: open\n**Features**: catalog, terminal\n")
	got, err := PlanFeatures(filepath.Join(root, "plans/a/plan.md"))
	require.NoError(t, err)
	assert.Equal(t, []string{"catalog", "terminal"}, got)

	mustWriteFile(t, root, "plans/b/plan.md", "# Plan\n\nno header\n")
	_, err = PlanFeatures(filepath.Join(root, "plans/b/plan.md"))
	require.EqualError(t, err, "no **Features**: header")

	_, err = PlanFeatures(filepath.Join(root, "plans/c/plan.md"))
	require.Error(t, err)
}

func packFixture(t *testing.T) (string, *Index) {
	t.Helper()
	root := newKBRoot(t)
	mustWriteFile(t, root, "docs/conventions.md", "# Conventions\n\nAlways wrap errors.\n")
	mustWriteFile(t, root, "docs/rules/global-rule.md", "---\nid: global-rule\ntype: rule\nstatus: active\ndate: 2026-08-30\nsummary: Applies everywhere.\n---\nGlobal body.\n")
	mustWriteFile(t, root, "docs/rules/catalog-rule.md", "---\nid: catalog-rule\ntype: rule\nstatus: active\ndate: 2026-08-30\nsummary: Applies to catalog.\nfeatures: [catalog]\n---\nScoped body.\n")
	mustWriteFile(t, root, "docs/rules/draft-rule.md", "---\nid: draft-rule\ntype: rule\nstatus: draft\ndate: 2026-08-30\nsummary: Not yet.\n---\n")
	mustWriteFile(t, root, "docs/adr/proposed-here.md", "---\nid: proposed-here\ntype: decision\nstatus: proposed\ndate: 2026-09-01\nsummary: Proposed by this plan.\nfeatures: [catalog]\nrefs: [plan:this-plan]\n---\n")
	mustWriteFile(t, root, "docs/adr/earlier.md", "---\nid: earlier\ntype: decision\nstatus: accepted\ndate: 2026-07-01\nsummary: An earlier decision.\nfeatures: [catalog]\n---\n")
	mustWriteFile(t, root, "docs/lessons/web-only.md", "---\nid: web-only\ntype: lesson\nstatus: active\ndate: 2026-08-30\nsummary: For web agents.\nroles: [ui-impl]\n---\n")
	mustWriteFile(t, root, "docs/lessons/other-feature.md", "---\nid: other-feature\ntype: lesson\nstatus: active\ndate: 2026-08-30\nsummary: Scoped elsewhere.\nroles: [impl]\nfeatures: [other]\n---\n")
	mustWriteFile(t, root, "docs/features/other/spec.md", "---\nid: other\ntype: spec\nstatus: active\ndate: 2026-08-30\nsummary: Other feature.\nfeatures: [other]\n---\nOther spec body.\n")
	mustWriteFile(t, root, "docs/runbooks/rotate.md", "---\nid: rotate\ntype: runbook\nstatus: active\ndate: 2026-08-30\nsummary: Rotate the thing.\nfeatures: [catalog]\n---\nStep one.\n")
	mustWriteFile(t, root, "plans/this-plan/plan.md", "# Plan\n\n**Features**: catalog\n")
	ix, findings := loadFixture(t, root)
	require.Empty(t, findings)
	return root, ix
}

func runPack(t *testing.T, ix *Index, role string, features ...string) (string, int) {
	t.Helper()
	var buf bytes.Buffer
	n, err := Pack(ix, PackOptions{Plan: "this-plan", Role: role, Features: features}, &buf)
	require.NoError(t, err)
	return buf.String(), n
}

func TestPack_OpensWithTheWordCountThenEmitsSectionsInTheFixedOrder(t *testing.T) {
	_, ix := packFixture(t)
	out, n := runPack(t, ix, "impl", "catalog")
	marker := "<!-- kb:pack plan=this-plan role=impl features=catalog -->\n"
	assert.True(t, strings.HasPrefix(out, marker), out)
	order := []string{"\nkb: pack ",
		"\n# Rules\n", "Always wrap errors.", "## rule global-rule", "## rule catalog-rule",
		"\n# Feature: catalog\n", "The catalog feature keeps the list ordered.", "# catalog — protocol contract", "### 3.10",
		"\n# Decisions\n", "## decision earlier", "## decision pin-order",
		"\n# Facts\n", "## fact refresh-cadence — ", "verified 1.2.0..1.4.0",
		"\n# Lessons\n", "## lesson flush-twice",
		"\n# Runbooks\n", "## runbook rotate"}
	last := -1
	for _, s := range order {
		idx := strings.Index(out, s)
		require.NotEqual(t, -1, idx, "missing %q", s)
		assert.Greater(t, idx, last, "%q out of order", s)
		last = idx
	}
	assert.Contains(t, out, "_accepted · 2026-08-30 · features: catalog · files: internal/catalog/** · cite: kb:adr/pin-order_")

	// The summary sits between the marker and the body, and the count covers the marker and
	// the body only — the block reports on the pack without inflating it.
	summary, body, ok := strings.Cut(strings.TrimPrefix(out, marker), "\n# Rules\n")
	require.True(t, ok, out)
	assert.Regexp(t, `^kb: pack \d+ words \(budget 30000\)\nkb: sections — `, summary)
	assert.Equal(t, len(strings.Fields(marker))+len(strings.Fields("\n# Rules\n"+body)), n)

	assert.NotContains(t, out, "# Decisions (proposed for this plan)", "only review and planner see proposals")
	assert.NotContains(t, out, "kb:generated", "the contract header line is stripped")
}

func TestPackToFile_WritesThePackWholeAndPrintsWhereEachSectionSits(t *testing.T) {
	_, ix := packFixture(t)
	whole, n := runPack(t, ix, "impl", "catalog")
	path := filepath.Join(t.TempDir(), "packs", "impl.md")
	var buf bytes.Buffer
	got, err := PackToFile(ix, PackOptions{Plan: "this-plan", Role: "impl", Features: []string{"catalog"}}, path, []string{"lessons"}, &buf)
	require.NoError(t, err)
	assert.Equal(t, n, got)
	file, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, whole, string(file), "the file is the pack stdout would have carried, byte for byte")

	out := buf.String()
	head, _, ok := strings.Cut(whole, "\n# Rules\n")
	require.True(t, ok, whole)
	require.True(t, strings.HasPrefix(out, head+"kb: pack written to "), "the marker and the summary open stdout: %s", out)
	lines := strings.Split(strings.TrimRight(whole, "\n"), "\n")
	assert.Contains(t, out, fmt.Sprintf("\nkb: pack written to %s (%d lines)\n", path, len(lines)))

	row := regexp.MustCompile(`(?m)^kb: lines — (.+)$`).FindStringSubmatch(out)
	require.NotNil(t, row, out)
	ranges := map[string][2]int{}
	var labels []string
	for _, r := range strings.Split(row[1], " · ") {
		var label string
		var first, last int
		_, err = fmt.Sscanf(r, "%s %d-%d", &label, &first, &last)
		require.NoError(t, err, r)
		ranges[label] = [2]int{first, last}
		labels = append(labels, label)
	}
	assert.Equal(t, []string{"rules", "features", "diagrams", "decisions", "facts", "lessons", "runbooks"}, labels, "a section with no text has no range")
	for label, heading := range map[string]string{"rules": "# Rules", "features": "# Feature: catalog", "diagrams": "# Diagrams", "decisions": "# Decisions", "facts": "# Facts", "lessons": "# Lessons", "runbooks": "# Runbooks"} {
		assert.Equal(t, heading, lines[ranges[label][0]-1], "%s starts on its heading", label)
	}
	assert.Equal(t, len(lines), ranges["runbooks"][1], "the last section ends on the last line")
	assert.Equal(t, ranges["lessons"][0]-2, ranges["facts"][1], "one blank line parts two sections")

	lessons := strings.Join(lines[ranges["lessons"][0]-1:ranges["lessons"][1]], "\n") + "\n"
	assert.True(t, strings.HasSuffix(out, "\n\n"+lessons), "the inlined section closes stdout, as the file has it: %s", out)
	assert.NotContains(t, out, "# Runbooks", "nothing else is printed in full")

	_, err = PackToFile(ix, PackOptions{Plan: "this-plan", Role: "impl", Features: []string{"catalog"}}, path, []string{"lesson"}, &buf)
	require.EqualError(t, err, `unknown section "lesson" (want one of: rules, design, features, touched, diagrams, decisions, proposed, facts, lessons, runbooks)`)
}

func TestPack_BreakdownRowsAndTheMarkerSumToTheReportedTotal(t *testing.T) {
	_, ix := packFixture(t)
	for _, role := range []string{"impl", "review"} {
		out, n := runPack(t, ix, role, "catalog", "other")
		rows := regexp.MustCompile(`(?m)^kb: sections — (.+)$`).FindStringSubmatch(out)
		require.NotNil(t, rows, out)
		sum := 0
		var labels []string
		for _, row := range strings.Split(rows[1], " · ") {
			var label string
			var words int
			_, err := fmt.Sscanf(row, "%s %d", &label, &words)
			require.NoError(t, err, row)
			labels = append(labels, label)
			sum += words
		}
		assert.Equal(t, []string{"rules", "design", "features", "touched", "diagrams", "decisions", "proposed", "facts", "lessons", "runbooks"}, labels,
			"one row per section writer, in write order")
		marker, _, ok := strings.Cut(out, "\n")
		require.True(t, ok, out)
		assert.Equal(t, n, sum+len(strings.Fields(marker)), "role %s: rows plus the marker must account for every word", role)
	}
}

func TestPack_IncludesOnlyLessonsMatchingTheRoleAndDecisionsThatAreAccepted(t *testing.T) {
	_, ix := packFixture(t)
	out, _ := runPack(t, ix, "impl", "catalog")
	assert.Contains(t, out, "## lesson flush-twice")
	assert.NotContains(t, out, "## lesson web-only")
	assert.NotContains(t, out, "## lesson other-feature", "scoped to a feature outside the plan")
	assert.NotContains(t, out, "## decision old-pin", "superseded")
	assert.NotContains(t, out, "## decision proposed-here", "proposed, and not a review pack")

	out, _ = runPack(t, ix, "ui-impl", "catalog")
	assert.Contains(t, out, "## lesson web-only")
	assert.NotContains(t, out, "## lesson flush-twice")

	out, _ = runPack(t, ix, "review", "catalog")
	idx := strings.Index(out, "\n# Decisions (proposed for this plan)\n")
	require.NotEqual(t, -1, idx)
	assert.Greater(t, idx, strings.Index(out, "## decision pin-order"))
	assert.Less(t, idx, strings.Index(out, "\n# Facts\n"))
	assert.Contains(t, out[idx:], "## decision proposed-here")

	out, _ = runPack(t, ix, "impl", "other")
	assert.Contains(t, out, "## lesson other-feature")
	assert.Contains(t, out, "## lesson flush-twice", "a global lesson always applies")
	assert.NotContains(t, out, "## decision pin-order")
	assert.Contains(t, out, "No protocol surface.")
}

func TestPack_IncludesGlobalRulesBeforeFeatureScopedOnes(t *testing.T) {
	_, ix := packFixture(t)
	out, _ := runPack(t, ix, "impl", "catalog")
	assert.Less(t, strings.Index(out, "## rule global-rule"), strings.Index(out, "## rule catalog-rule"))
	assert.NotContains(t, out, "draft-rule")
	out, _ = runPack(t, ix, "impl", "other")
	assert.Contains(t, out, "## rule global-rule")
	assert.NotContains(t, out, "## rule catalog-rule")
}

func TestPack_IsByteIdenticalAcrossRuns(t *testing.T) {
	_, ix := packFixture(t)
	a, _ := runPack(t, ix, "review", "catalog", "other")
	b, _ := runPack(t, ix, "review", "catalog", "other")
	assert.Equal(t, a, b)
	assert.Less(t, strings.Index(a, "# Feature: catalog"), strings.Index(a, "# Feature: other"), "plan order, not alphabetical")
}

func TestPack_WarnsButDoesNotFailOverTheWordBudget(t *testing.T) {
	root, _ := packFixture(t)
	mustWriteFile(t, root, "docs/conventions.md", strings.Repeat("word ", defaultBudgets.PackWords+1)+"\n")
	ix, _ := loadFixture(t, root)
	out, n := runPack(t, ix, "impl", "catalog")
	assert.Greater(t, n, ix.Config.Budgets.PackWords)
	head, _, _ := strings.Cut(out, "\n# Rules\n")
	assert.Contains(t, head, fmt.Sprintf("kb: WARN pack exceeds budget of %d words\n", ix.Config.Budgets.PackWords),
		"the warning opens the pack, where it can still change what the reader does")
}

func TestPack_UnderBudgetReportsTheCountWithNoWarning(t *testing.T) {
	_, ix := packFixture(t)
	out, n := runPack(t, ix, "impl", "catalog")
	require.Less(t, n, ix.Config.Budgets.PackWords)
	assert.Contains(t, out, fmt.Sprintf("kb: pack %d words (budget %d)\n", n, ix.Config.Budgets.PackWords))
	assert.NotContains(t, out, "WARN")
}

func TestPack_RejectsAnUnknownRoleOrFeature(t *testing.T) {
	_, ix := packFixture(t)
	_, err := Pack(ix, PackOptions{Plan: "p", Role: "ceo", Features: []string{"catalog"}}, &bytes.Buffer{})
	require.EqualError(t, err, `unknown role "ceo" (want one of: `+strings.Join(ix.Config.Roles, ", ")+")")
	_, err = Pack(ix, PackOptions{Plan: "p", Role: "review", Features: []string{"nope"}}, &bytes.Buffer{})
	require.EqualError(t, err, `feature "nope" has no docs/features/nope/spec.md`)
}

func TestPack_RendersAcceptedDecisionsAsTheDecisionParagraphOnly(t *testing.T) {
	root, _ := packFixture(t)
	mustWriteFile(t, root, "docs/adr/four-paragraphs.md", "---\nid: four-paragraphs\ntype: decision\nstatus: accepted\ndate: 2026-08-31\nsummary: s\nfeatures: [catalog]\n---\n**Context.** The situation.\n\n**Options.** (A) one. (B) two.\n\n**Decision.** B.\n\n**Consequences.** It follows.\n")
	ix, _, err := Load(root)
	require.NoError(t, err)
	out, _ := runPack(t, ix, "impl", "catalog")
	assert.Contains(t, out, "## decision four-paragraphs — s")
	assert.Contains(t, out, "**Decision.** B.\n_context, options and consequences: kb show four-paragraphs_")
	assert.NotContains(t, out, "**Context.** The situation.")
	assert.NotContains(t, out, "**Options.**")
	assert.NotContains(t, out, "**Consequences.** It follows.", "the decision binds; its consequences are one kb show away")
	assert.Contains(t, out, "## decision pin-order", "a body without the bold lead still renders whole")
}

func TestPack_ScopesDecisionsAndFactsByRole(t *testing.T) {
	_, ix := packFixture(t)
	for _, role := range []string{"impl", "e2e", "review", "planner", "orchestrator"} {
		out, _ := runPack(t, ix, role, "catalog")
		assert.Contains(t, out, "## decision earlier", role)
		assert.Contains(t, out, "## fact refresh-cadence", role)
	}
	for _, role := range ix.Config.Pack.DecisionlessRoles {
		out, _ := runPack(t, ix, role, "catalog")
		assert.Contains(t, out, "\n# Decisions\n", role)
		assert.NotContains(t, out, "## decision earlier", role)
		assert.Contains(t, out, "_decisions: `kb ls --type decision --status accepted --feature <f>` — not packed for this role_", role)
	}
	for _, role := range ix.Config.Pack.FactlessRoles {
		out, _ := runPack(t, ix, role, "catalog")
		assert.Contains(t, out, "\n# Facts\n", role)
		assert.NotContains(t, out, "## fact refresh-cadence", role)
		assert.Contains(t, out, "_facts: `kb ls --type fact --feature <f>` — not packed for this role_", role)
	}
	assert.NotContains(t, ix.Config.Pack.DecisionlessRoles, "e2e", "e2e keeps the decisions as a safety net for the behaviour it asserts")
	out, _ := runPack(t, ix, "ui-impl", "catalog")
	assert.Contains(t, out, "## decision earlier", "ui-impl keeps decisions and drops only facts")
}

func TestPack_TouchedFeaturesPackSpecAndContractOnlyExceptForReview(t *testing.T) {
	root, _ := packFixture(t)
	mustWriteFile(t, root, "docs/adr/other-decision.md", "---\nid: other-decision\ntype: decision\nstatus: accepted\ndate: 2026-08-30\nsummary: Settled for other.\nfeatures: [other]\n---\n**Decision.** Other binds.\n")
	mustWriteFile(t, root, "docs/facts/other-fact.md", "---\nid: other-fact\ntype: fact\nstatus: active\ndate: 2026-08-30\nsummary: Measured for other.\nfeatures: [other]\nverified: [1.2.0, 1.4.0]\nguard: TestOtherFact\n---\nOther fact body.\n")
	mustWriteFile(t, root, "internal/catalog/other_test.go", "package catalog\n\nfunc TestOtherFact() {}\n")
	ix, _, err := Load(root)
	require.NoError(t, err)

	var buf bytes.Buffer
	_, err = Pack(ix, PackOptions{Plan: "this-plan", Role: "impl", Features: []string{"catalog"}, Touches: []string{"other"}}, &buf)
	require.NoError(t, err)
	impl := buf.String()
	assert.True(t, strings.HasPrefix(impl, "<!-- kb:pack plan=this-plan role=impl features=catalog touches=other -->\n"), impl)
	assert.Contains(t, impl, "\n# Touched: other\n\nOther spec body.\n")
	assert.Contains(t, impl, "No protocol surface.", "the touched feature's contract slice rides along")
	assert.NotContains(t, impl, "# Feature: other")
	assert.NotContains(t, impl, "## decision other-decision", "a touched feature's decisions are not packed")
	assert.NotContains(t, impl, "## fact other-fact", "nor its facts")
	assert.NotContains(t, impl, "## lesson other-feature", "nor its feature-scoped lessons")
	assert.Less(t, strings.Index(impl, "# Feature: catalog"), strings.Index(impl, "# Touched: other"))
	assert.Less(t, strings.Index(impl, "# Touched: other"), strings.Index(impl, "\n# Decisions\n"))
	assert.Regexp(t, `kb: sections — rules \d+ · design \d+ · features \d+ · touched \d+ ·`, impl)

	buf.Reset()
	_, err = Pack(ix, PackOptions{Plan: "this-plan", Role: "review", Features: []string{"catalog"}, Touches: []string{"other"}}, &buf)
	require.NoError(t, err)
	review := buf.String()
	assert.True(t, strings.HasPrefix(review, "<!-- kb:pack plan=this-plan role=review features=catalog,other -->\n"), review)
	assert.Contains(t, review, "# Feature: other", "the correctness reviewer reads a touched feature in full")
	assert.NotContains(t, review, "# Touched:")
	assert.Contains(t, review, "## decision other-decision")
	assert.Contains(t, review, "## fact other-fact")

	buf.Reset()
	_, err = Pack(ix, PackOptions{Plan: "this-plan", Role: "ui-tests", Features: []string{"catalog", "other"}, Touches: []string{"other"}}, &buf)
	require.NoError(t, err)
	assert.NotContains(t, buf.String(), "# Touched:", "a feature in both headers is a Features one")

	_, err = Pack(ix, PackOptions{Plan: "p", Role: "impl", Features: []string{"catalog"}, Touches: []string{"nope"}}, &bytes.Buffer{})
	require.EqualError(t, err, `feature "nope" has no docs/features/nope/spec.md`)
}

func TestPlanTouches_ReadsTheOptionalHeader(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, root, "plans/a/plan.md", "# Plan\n\n**Features**: catalog\n**Touches**: other, search\n")
	got, err := PlanTouches(filepath.Join(root, "plans/a/plan.md"))
	require.NoError(t, err)
	assert.Equal(t, []string{"other", "search"}, got)

	mustWriteFile(t, root, "plans/b/plan.md", "# Plan\n\n**Features**: catalog\n")
	got, err = PlanTouches(filepath.Join(root, "plans/b/plan.md"))
	require.NoError(t, err)
	assert.Empty(t, got, "no Touches header is an empty list, not an error")

	_, err = PlanTouches(filepath.Join(root, "plans/c/plan.md"))
	require.Error(t, err)
}

func TestPack_CarriesTheDesignDocsToTheWebRolesOnly(t *testing.T) {
	root, _ := packFixture(t)
	mustWriteFile(t, root, "docs/design/design-system.md", "# Design system\n\nPreamble.\n\n## 1. Tokens\n\nToken rule.\n\n## 6. Honesty rules\n\nHonesty rule.\n\n## 7. Terminal rules\n\nTerminal rule.\n\n## 8. Deferred\n\nDeferred note.\n")
	mustWriteFile(t, root, "docs/design/ux-flows.md", "# UX flows\n\n## 1. New-item flow\n\nFlow rule.\n")
	ix, _, err := Load(root)
	require.NoError(t, err)

	web, _ := runPack(t, ix, "ui-impl", "catalog")
	assert.Contains(t, web, "\n# Design\n")
	assert.Contains(t, web, "<!-- docs/design/design-system.md -->")
	for _, s := range []string{"Token rule.", "Honesty rule.", "Terminal rule.", "Deferred note.", "Flow rule."} {
		assert.Contains(t, web, s, "ui-impl packs both design documents whole")
	}
	assert.Less(t, strings.Index(web, "\n# Rules\n"), strings.Index(web, "\n# Design\n"))
	assert.Less(t, strings.Index(web, "\n# Design\n"), strings.Index(web, "\n# Feature: catalog\n"))

	browser, _ := runPack(t, ix, "review-ui", "catalog")
	assert.Contains(t, browser, "Honesty rule.")
	assert.Contains(t, browser, "Terminal rule.")
	assert.Contains(t, browser, "Flow rule.")
	assert.NotContains(t, browser, "Token rule.", "the browser reviewer reads §6 and §7 only")
	assert.NotContains(t, browser, "Deferred note.")

	for _, role := range []string{"impl", "ui-tests", "review", "review-shape"} {
		out, _ := runPack(t, ix, role, "catalog")
		assert.NotContains(t, out, "\n# Design\n", role)
		assert.NotContains(t, out, "Honesty rule.", role)
	}
}

func TestPack_IncludesOnlyTheConventionsSectionsForTheRole(t *testing.T) {
	root, _ := packFixture(t)
	mustWriteFile(t, root, "docs/conventions.md", "# Code conventions\n\nPreamble.\n\n## Go\n\nGo rule.\n\n## TypeScript / web\n\nTS rule.\n\n## Design\n\nDesign rule.\n\n## Testing (both sides)\n\nTest rule.\n\n## Comments\n\nComment rule.\n")
	ix, _, err := Load(root)
	require.NoError(t, err)
	impl, _ := runPack(t, ix, "impl", "catalog")
	assert.Contains(t, impl, "Preamble.")
	assert.Contains(t, impl, "Go rule.")
	assert.Contains(t, impl, "Design rule.", "the design: lines an implementer writes answer to § Design")
	assert.NotContains(t, impl, "Comment rule.", "the comment pass enforces comments on the diff; no role reads the section")
	assert.NotContains(t, impl, "TS rule.")
	assert.NotContains(t, impl, "Test rule.")
	tests, _ := runPack(t, ix, "ui-tests", "catalog")
	assert.Contains(t, tests, "Test rule.")
	assert.Contains(t, tests, "Design rule.", "reuse before add binds test helpers too")
	assert.NotContains(t, tests, "Go rule.")
	dtests, _ := runPack(t, ix, "tests", "catalog")
	assert.Contains(t, dtests, "Test rule.")
	assert.Contains(t, dtests, "Go rule.", "the Go test style is settled in § Go, so the pack carries it")
	assert.Contains(t, dtests, "Design rule.")
	assert.NotContains(t, dtests, "TS rule.")
	planner, _ := runPack(t, ix, "planner", "catalog")
	for _, s := range []string{"Go rule.", "TS rule.", "Design rule.", "Test rule.", "Comment rule."} {
		assert.Contains(t, planner, s)
	}
	maint, _ := runPack(t, ix, "review-shape", "catalog")
	assert.Contains(t, maint, "Design rule.")
	assert.Contains(t, maint, "Go rule.")
	assert.NotContains(t, maint, "Test rule.", "the maintainability reviewer judges shape, not test strategy")
	review, _ := runPack(t, ix, "review", "catalog")
	assert.Contains(t, review, "Go rule.")
	assert.Contains(t, review, "Test rule.")
	assert.NotContains(t, review, "Design rule.", "shape is the maintainability reviewer's")
	browser, _ := runPack(t, ix, "review-ui", "catalog")
	assert.Contains(t, browser, "Test rule.")
	assert.NotContains(t, browser, "Go rule.")
	assert.NotContains(t, browser, "Design rule.")
}

func TestPack_CarriesFeatureDiagramsToEveryRoleAndSystemDiagramsToPlanningRolesOnly(t *testing.T) {
	_, ix := packFixture(t)
	impl, _ := runPack(t, ix, "impl", "catalog")
	assert.Contains(t, impl, "\n# Diagrams\n")
	assert.Contains(t, impl, "## diagram catalog-state — The catalog state machine.\n_active · 2026-09-15 · kind: state · features: catalog · files: internal/catalog/** · cite: kb:diagram/catalog-state_")
	assert.Contains(t, impl, "```mermaid\nstateDiagram-v2\n", "the fence rides along — the diagram is the point")
	assert.NotContains(t, impl, "system-container", "an implementation pack skips the system-wide diagrams")
	assert.Less(t, strings.Index(impl, "# Feature: catalog"), strings.Index(impl, "\n# Diagrams\n"))
	assert.Less(t, strings.Index(impl, "\n# Diagrams\n"), strings.Index(impl, "\n# Decisions\n"))

	for _, role := range []string{"planner", "review", "orchestrator", "review-shape"} {
		out, _ := runPack(t, ix, role, "catalog")
		assert.Contains(t, out, "## diagram system-container", role)
	}
	other, _ := runPack(t, ix, "ui-impl", "other")
	assert.NotContains(t, other, "# Diagrams", "no diagram, no heading")
}

func TestPack_ProposedDecisionRolesComeFromTheConfig(t *testing.T) {
	root, _ := packFixture(t)
	mustWriteFile(t, root, ConfigPath, fixtureConfigCore+fixtureRefsConfig+"pack:\n  proposed_decision_roles: [impl]\n")
	mustWriteFile(t, root, "docs/adr/pending.md", "---\nid: pending\ntype: decision\nstatus: proposed\ndate: 2026-08-31\nsummary: Not yet.\nfeatures: [catalog]\nrefs: [plan:this-plan]\n---\nBody.\n")
	ix, _, err := Load(root)
	require.NoError(t, err)
	out, _ := runPack(t, ix, "impl", "catalog")
	assert.Contains(t, out, "# Decisions (proposed for this plan)")
	assert.Contains(t, out, "## decision pending")
	out, _ = runPack(t, ix, "review", "catalog")
	assert.NotContains(t, out, "# Decisions (proposed for this plan)", "review is no longer listed, so it no longer reads them")
}
