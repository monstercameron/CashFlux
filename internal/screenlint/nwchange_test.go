// SPDX-License-Identifier: MIT

package screenlint

import (
	"go/parser"
	"go/printer"
	"go/token"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// ─── C341 net-worth-change ratchets ──────────────────────────────────────────
//
// The V-sweep found the same question — "how far has net worth moved this
// month?" — answered three different ways in the first viewport of three money
// pages: the dashboard hero said ▲ $2,840.00, /accounts said "No change this
// month", /reports and /networth said ▲ $1,350.43 (they were quietly reporting
// LAST month's step under a "this period" label). Each surface had hand-rolled
// its own two-cutoff read.
//
// internal/nwchange is now the one definition and screens.nwChangeSub the one
// sentence. These guards fail if a fifth definition grows back.

// mtdDeltaHandRoll matches the shape of the bug: a NetWorthSeries read whose
// cutoff list is built from a month start — i.e. someone deriving the
// month-to-date delta themselves instead of asking nwchange for it.
var mtdDeltaHandRoll = regexp.MustCompile(`NetWorthSeries\([^)]*\[\]time\.Time\{[^}]*MonthStart`)

// nwSentenceHandRoll matches a net-worth-change sentence being ASSEMBLED — an
// arrow glyph and the words "this month" inside one string literal, one
// Sprintf format, or one concatenation chain. The four surfaces that disagreed
// each built their own. Comments are stripped before scanning, so a doc comment
// may still quote the shape it is describing.
var nwSentenceHandRoll = regexp.MustCompile(
	`"[▲▼■][^"\n]*this month|"[▲▼■][^"\n]*"\s*\+[^\n]*"[^"\n]*this month`)

// codeOnly returns the source with every comment removed, so a guard scanning
// for a code shape is not tripped by prose describing that shape (this file's
// own header, and the doc comments on the surfaces that were fixed, both quote
// the sentence they exist to talk about). Falls back to the raw source if the
// file does not parse — a parse failure is someone else's test to fail.
func codeOnly(t *testing.T, path, src string) string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0) // no ParseComments → comments dropped
	if err != nil {
		return src
	}
	var buf strings.Builder
	if err := printer.Fprint(&buf, fset, f); err != nil {
		return src
	}
	return buf.String()
}

// nwchangeOwners are the files allowed to compute a month-to-date net-worth
// delta from cutoffs directly: the seam itself, and nothing else.
var nwchangeOwners = map[string]bool{
	"nwchange/nwchange.go": true,
}

// TestMonthToDateNetWorthDeltaHasOneDefinition keeps the arithmetic singular.
func TestMonthToDateNetWorthDeltaHasOneDefinition(t *testing.T) {
	files := readInternal(t)
	var offenders []string
	for path, src := range files {
		if nwchangeOwners[path] {
			continue
		}
		if mtdDeltaHandRoll.MatchString(src) {
			offenders = append(offenders, path)
		}
	}
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Errorf("these files derive a month-to-date net-worth delta from raw cutoffs instead of "+
			"nwchange.MonthToDateChange, which is how four surfaces came to disagree (C341):\n  %s",
			strings.Join(offenders, "\n  "))
	}
}

// TestNetWorthChangeSentenceHasOneAuthor keeps the wording singular.
//
// Four surfaces each Sprintf'd their own "▲ %d%% (+%s) this month" line, so the
// arrow, the parentheses, the sign and the window name could all drift apart —
// and three of them baked the English in, unreachable by the language setting.
// The sentence now lives in screens.nwChangeSub over i18n keys.
func TestNetWorthChangeSentenceHasOneAuthor(t *testing.T) {
	files := readInternal(t)
	var offenders []string
	for path, src := range files {
		if path == "screens/networth_change.go" || strings.HasPrefix(path, "i18n/") {
			continue
		}
		if nwSentenceHandRoll.MatchString(codeOnly(t, path, src)) {
			offenders = append(offenders, path)
		}
	}
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Errorf("these files build a net-worth change sentence themselves instead of calling "+
			"nwChangeSub, so the wording and the window label can drift (C341):\n  %s",
			strings.Join(offenders, "\n  "))
	}
}

// TestNwChangeSeamIsActuallyUsed stops the guards above from passing vacuously:
// if the surfaces stopped importing the seam, the regexes would find nothing to
// complain about and the ratchet would silently protect nothing.
func TestNwChangeSeamIsActuallyUsed(t *testing.T) {
	files := readInternal(t)
	want := []string{
		"screens/dashboard_page.go",
		"screens/accounts_tiles.go",
		"engineenv/networthvars.go",
	}
	for _, path := range want {
		src, ok := files[path]
		if !ok {
			t.Errorf("%s not found — has it moved? the C341 guard needs updating", path)
			continue
		}
		if !strings.Contains(src, "nwchange.") {
			t.Errorf("%s no longer reads net-worth change through internal/nwchange (C341)", path)
		}
	}
	// The Builder delegates its string and series preparation to a native model.
	// Keep the route adapter thin while ensuring that model still uses nwchange's
	// canonical MonthToDate window for the Builder's net-worth string source.
	builder := files["screens/widget_builder.go"]
	if !strings.Contains(builder, "widgetbuilderdata.Prepare(") {
		t.Error("widget builder no longer delegates its prepared snapshot to the native builder data model")
	}
	builderData, ok := files["widgetbuilderdata/prepare.go"]
	if !ok {
		t.Error("widgetbuilderdata/prepare.go not found — the C341 guard needs updating")
	} else if !strings.Contains(builderData, "nwchange.MonthToDateChange(") || !strings.Contains(builderData, "ledger.NetWorthSeries(") {
		t.Error("widget builder data model no longer uses the canonical net-worth change and series seams")
	}
	// The hero shows the kernel's movement through dashboard_page.go, and the kernel takes its
	// window from nwchange.
	if !strings.Contains(files["screens/dashboard_hero.go"], "worthChange(") || !strings.Contains(files["kernel/dashboard/old_lists.go"], "nwchange.") {
		t.Error("dashboard hero no longer reads the canonical net-worth window through the kernel")
	}
}

// ─── C342/C343 window-stamp ratchets ─────────────────────────────────────────

// TestBadgeMapsAreDisjointAndReal keeps the dashboard's window story coherent.
//
// C343: a reader could not tell a "this month" figure from a "this period" one
// from a trailing-three-month one while all three sat on the same screen. Tiles
// now fall into exactly two camps — current-state tiles that wear a "Today" chip
// when the dashboard is paged away, and windowed tiles that always wear the
// selected period. A tile in both maps would claim to be both; a tile in neither
// is a figure with no window at all, which is the bug.
func TestBadgeMapsAreDisjointAndReal(t *testing.T) {
	src, ok := readInternal(t)["ui/widget.go"]
	if !ok {
		t.Fatal("ui/widget.go not found")
	}
	today := badgeMapIDs(t, src, "todayBadgeWidgets")
	windowed := badgeMapIDs(t, src, "periodWindowedWidgets")
	if len(today) == 0 || len(windowed) == 0 {
		t.Fatal("one of the badge maps came back empty — this guard would pass vacuously")
	}
	for id := range windowed {
		if today[id] {
			t.Errorf("tile %q is in BOTH badge maps: it cannot be current-state and "+
				"period-windowed at once (C343)", id)
		}
	}

	// Every windowed id must be a tile that actually exists, or the chip silently
	// never renders and the ticket reads as done while nothing was stamped.
	dash := readInternal(t)
	var declared strings.Builder
	for path, text := range dash {
		if strings.HasPrefix(path, "screens/dashboard") {
			declared.WriteString(text)
		}
	}
	for id := range windowed {
		if !strings.Contains(declared.String(), `ID: "`+id+`"`) &&
			!strings.Contains(declared.String(), `"`+id+`":`) {
			t.Errorf("periodWindowedWidgets names %q, which no dashboard tile declares — "+
				"its period chip would never render (C343)", id)
		}
	}
}

// badgeMapIDs pulls the quoted keys out of one `var name = map[string]bool{…}`.
func badgeMapIDs(t *testing.T, src, name string) map[string]bool {
	t.Helper()
	i := strings.Index(src, "var "+name+" = map[string]bool{")
	if i < 0 {
		t.Fatalf("%s has moved or been renamed; update this guard rather than deleting it", name)
	}
	rest := src[i:]
	end := strings.Index(rest, "\n}")
	if end < 0 {
		t.Fatalf("could not delimit the %s map literal", name)
	}
	out := map[string]bool{}
	for _, m := range regexp.MustCompile(`"([a-z0-9-]+)":`).FindAllStringSubmatch(rest[:end], -1) {
		out[m[1]] = true
	}
	return out
}

// TestHealthFactorsRenderTheirWindow keeps C342 closed.
//
// The dashboard's 60% savings rate (selected period) and /health's 31% (trailing
// three full months) were both right and neither said so. The model now carries
// the window; this fails if the view stops showing it, or goes back to naming
// only the savings factor.
func TestHealthFactorsRenderTheirWindow(t *testing.T) {
	src, ok := readInternal(t)["screens/health.go"]
	if !ok {
		t.Fatal("screens/health.go not found")
	}
	// healthValue returns the value and its window together, for every factor.
	if !strings.Contains(src, "value, window := healthValue(p.Page, p.Kind)") || !strings.Contains(src, `"hf-period-"+key), window)`) {
		t.Error("the health factor tile no longer renders its measurement window (C342)")
	}
	if strings.Contains(src, `key == "savings"`) || strings.Contains(src, `p.Kind == health.KeptFactor`) {
		t.Error("the window caption is gated on the savings factor again — every factor " +
			"carries a Window now, and a value shown without one is what made 31% and 60% " +
			"read as a contradiction (C342)")
	}
}

// ─── C340 dual-bill-identity ratchet ─────────────────────────────────────────

// TestNoSurfaceProjectsRawBillOccurrences keeps the dedupe unforgettable.
//
// C340: a liability's statement bill and the recurring flow that pays it are one
// real payment. The collapse existed, but as an opt-in wrapper — and three of its
// four callers had not applied it, so /bills totalled "$8,814.00 due soon",
// double-badged the calendar, and inflated every count built on the projection.
// The projection now dedupes itself; this fails if a raw variant is exported for
// a caller to forget again.
func TestNoSurfaceProjectsRawBillOccurrences(t *testing.T) {
	files := readInternal(t)
	src, ok := files["bills/occurrences.go"]
	if !ok {
		t.Fatal("bills/occurrences.go not found")
	}
	if !strings.Contains(src, "return DedupeObligations(occurrencesRaw(") {
		t.Error("OccurrencesWithin no longer dedupes its own output (C340)")
	}
	if strings.Contains(src, "func OccurrencesRaw") || strings.Contains(src, "func OccurrencesWithinRaw") {
		t.Error("an undeduped projection has been exported — that is the shape three " +
			"callers already got wrong once (C340)")
	}
	// UpcomingAll must use the same rule, not a second one with the opposite
	// survivor (which is how /bills and the agenda came to disagree about which
	// identity a merged obligation wears).
	bl, ok := files["bills/bills.go"]
	if !ok {
		t.Fatal("bills/bills.go not found")
	}
	if !strings.Contains(bl, "out = DedupeObligations(out, recurring)") {
		t.Error("UpcomingAll no longer routes through DedupeObligations — two merge rules " +
			"with opposite survivors is what C340 was about")
	}
}

// ─── C352 goal-pace ratchet ──────────────────────────────────────────────────

// TestGoalPaceBadgeIsFundingDerived keeps the badge and the assistant agreeing.
//
// C352: a Goals card read "On track" for a baby fund needing $1,840/mo while the
// Smart strip said only ~$462/mo was realistically free. The badge was derived
// from calendar runway — a dated goal with a far deadline read on-track whether
// or not it was being funded fast enough — so it was making a claim it had never
// checked. It now comes from goals.AssessHealth, the same required-vs-available
// comparison the assistant uses, which is what makes the two agree by
// construction rather than by both being careful.
func TestGoalPaceBadgeIsFundingDerived(t *testing.T) {
	src, ok := readInternal(t)["screens/goals.go"]
	if !ok {
		t.Fatal("screens/goals.go not found")
	}
	i := strings.Index(src, "func goalPaceBadge(")
	if i < 0 {
		t.Fatal("goalPaceBadge has moved; update this guard rather than deleting it")
	}
	end := strings.Index(src[i:], "\n}")
	if end < 0 {
		t.Fatal("could not delimit goalPaceBadge")
	}
	body := src[i : i+end]
	if !strings.Contains(body, "goalsvc.HealthOnTrack") {
		t.Error("the on-track badge is no longer gated on the funding verdict — a goal " +
			"the assistant calls unaffordable would read \"On track\" again (C352)")
	}
	for _, risk := range []string{"goalsvc.HealthAtRisk", "goalsvc.HealthWatch"} {
		if !strings.Contains(body, risk) {
			t.Errorf("goalPaceBadge no longer renders %s — the badge would have no way to "+
				"disagree with an optimistic deadline (C352)", risk)
		}
	}
	// AssessHealth must still be what produces that verdict.
	if !strings.Contains(src, "goalsvc.AssessHealth(") &&
		!(strings.Contains(src, "goalview.Build(") && strings.Contains(readInternal(t)["goalview/goalview.go"], "goals.AssessHealth(")) {
		t.Error("goal screen no longer delegates to the funding-derived goals.AssessHealth model (C352)")
	}
}

// ─── C353 abstract-axis ratchet ──────────────────────────────────────────────

// TestAllocateScoresAreNotPrintedAsRates keeps /allocate's meters honest.
//
// C353: the criterion axes are normalized 0–100 scores, and they were rendered
// with a percent sign — so "Pay down Mortgage · RETURNS 27%" sat next to a 4.1%
// mortgage and read as a claim about the mortgage's rate, while "RETURNS 100%"
// read as an impossible one. A score on an abstract axis gets no percent sign,
// and the Returns chip carries the real APR beside it.
func TestAllocateScoresAreNotPrintedAsRates(t *testing.T) {
	src, ok := readInternal(t)["screens/allocate_rows.go"]
	if !ok {
		t.Fatal("screens/allocate_rows.go not found")
	}
	code := codeOnly(t, "allocate_rows.go", src)
	i := strings.Index(code, "func allocBreakdownChip(")
	if i < 0 {
		t.Fatal("allocBreakdownChip has moved; update this guard rather than deleting it")
	}
	end := strings.Index(code[i:], "\n}")
	body := code[i : i+end]
	if strings.Contains(body, `"%d%%"`) || strings.Contains(body, `"%.0f%%"`) {
		t.Error("a criterion chip formats its score with a percent sign again — the axis " +
			"is a ranking score, not a rate (C353)")
	}
	if !strings.Contains(body, `uistate.T("allocate.scoreOutOf"`) {
		t.Error("the criterion chip no longer renders its value as a score out of 100 (C353)")
	}
	if !strings.Contains(code, "func allocRealRate(") {
		t.Error("the real APR beside the Returns score is gone — the whole point was that " +
			"the number the reader was reaching for should actually be there (C353)")
	}
}

// ─── C359 page-job ratchet ───────────────────────────────────────────────────

// TestDebtDoesNotRenderTheWholeCreditPage keeps two pages from doing one job.
//
// C359: /debt embedded CreditHealthPanel in full, so the credit page's content
// appeared verbatim on the payoff page and neither surface declared what it was
// for. /debt shows the headline as context and hands off; the panel's Summary
// prop is what makes that a shared component rather than a second copy.
func TestDebtDoesNotRenderTheWholeCreditPage(t *testing.T) {
	src, ok := readInternal(t)["screens/debt_tiles.go"]
	if !ok {
		t.Fatal("screens/debt_tiles.go not found")
	}
	if strings.Contains(src, "CreditHealthPanelProps{}") {
		t.Error("/debt renders the FULL credit panel again — the same content on two " +
			"pages, with neither able to say what it is for (C359)")
	}
	if !strings.Contains(src, "CreditHealthPanelProps{Summary: true}") {
		t.Error("/debt no longer renders the credit summary — the payoff plan needs the " +
			"headline as context even though the detail belongs elsewhere (C359)")
	}
}

// ─── C360 follow-up: a jump link must have somewhere to jump ─────────────────

// TestCategoryMapLinksHaveTargets pins the half of C360 that shipped broken.
//
// The category map's chips became `href="#cat-row-<id>"` jump links, but the
// matching id never landed on the ledger row — so every chip was a link to an
// element that does not exist, and the map still did nothing while reading as
// navigation. An anchor and its target are one change; this fails if they come
// apart again.
func TestCategoryMapLinksHaveTargets(t *testing.T) {
	src, ok := readInternal(t)["screens/categories.go"]
	if !ok {
		t.Fatal("screens/categories.go not found")
	}
	linksTo := strings.Contains(src, `Href("#cat-row-"+`)
	hasTarget := strings.Contains(src, `Attr("id", "cat-row-"+`)
	switch {
	case linksTo && !hasTarget:
		t.Error("the category map links to #cat-row-<id> but no row carries that id — " +
			"every chip is a link to nowhere (C360)")
	case hasTarget && !linksTo:
		t.Error("category rows carry a #cat-row-<id> anchor nothing links to (C360)")
	case !linksTo && !hasTarget:
		t.Error("the category map is no longer navigation — both the links and their " +
			"targets are gone (C360)")
	}
}

// ─── C548 merge-sweep ratchet ────────────────────────────────────────────────

// TestCategoryMergeSweepsTheOutOfStoreClasses keeps the sweep total.
//
// C548: everything a category can hide in EXCEPT two classes lives in the store,
// so the original sweep read them all and looked complete. The learn-from-
// corrections tally is a UI-layer KV blob and saved widget specs live inside
// custom pages — both survived a merge pointing at a retired id, and neither
// failed loudly. This fails if either is dropped from the reference snapshot or
// the write-back disappears.
func TestCategoryMergeSweepsTheOutOfStoreClasses(t *testing.T) {
	files := readInternal(t)
	ops, ok := files["appstate/catmerge_ops.go"]
	if !ok {
		t.Fatal("appstate/catmerge_ops.go not found")
	}
	for _, want := range []string{"Tally:   loadLearnTally()", "Widgets: a.pageWidgetSpecs()"} {
		if !strings.Contains(ops, want) {
			t.Errorf("categoryRefs no longer collects %q — that class survives a merge "+
				"pointing at a retired id, silently (C548)", want)
		}
	}
	if n := strings.Count(ops, "a.saveSweptExtras(after)"); n < 2 {
		t.Errorf("saveSweptExtras is called %d time(s); both MergeCategories AND "+
			"reassign-on-delete must write the swept classes back (C548)", n)
	}
	// And the pure side must still know about them.
	cm, ok := files["catmerge/catmerge.go"]
	if !ok {
		t.Fatal("catmerge/catmerge.go not found")
	}
	for _, want := range []string{"Tally learntally.Tally", "Widgets []domain.WidgetSpec"} {
		if !strings.Contains(cm, want) {
			t.Errorf("catmerge.Refs no longer carries %q (C548)", want)
		}
	}
}

// ─── C524 deep-link ratchet ──────────────────────────────────────────────────

// TestSpendReportLinkLandsOnItsSection keeps the link and the lander together.
//
// C524's real finding was discoverability, not capability: the per-category
// spend report already existed and nothing pointed at it. The link shipped
// without a fragment because the report's numbered sections are not in the DOM
// when a browser processes one, so "#rpta-04" scrolled nowhere — a broken link
// is worse than a link to the top. The report waits for its own target now;
// this fails if either half goes away and leaves the other pretending.
func TestSpendReportLinkLandsOnItsSection(t *testing.T) {
	files := readInternal(t)
	link, ok := files["screens/budgets_tiles.go"]
	if !ok {
		t.Fatal("screens/budgets_tiles.go not found")
	}
	rpt, ok := files["screens/reports_annual.go"]
	if !ok {
		t.Fatal("screens/reports_annual.go not found")
	}
	linksToSection := strings.Contains(link, `RoutePath("/reports")+"#rpta-04"`)
	reportLands := strings.Contains(rpt, `strings.TrimPrefix(loc.Get("hash").String(), "#")`)
	switch {
	case linksToSection && !reportLands:
		t.Error("the spend link carries a #rpta- fragment but the report no longer waits " +
			"for the target — the sections are not in the DOM when the browser would " +
			"process it, so the link scrolls nowhere (C524)")
	case reportLands && !linksToSection:
		t.Error("the report lands fragments nothing sends any more (C524)")
	case !linksToSection && !reportLands:
		t.Error("the spend report is unreachable from /budgets again (C524)")
	}
}

// ─── C410 alert-label ratchet ────────────────────────────────────────────────

// TestEveryAlertRuleHasALabel keeps the humanized fallback a safety net.
//
// C410: an alert rule with no mapped label was handed straight to the
// translator, which returns an unknown key unchanged — so the settings row
// rendered the literal string "default-unusual". A humanized id is a label
// rather than a leak, but it is still not real copy, and it should never be
// what a shipped rule shows. This fails when a rule is added without one.
func TestEveryAlertRuleHasALabel(t *testing.T) {
	files := readInternal(t)
	rules, ok := files["notify/candidate.go"]
	if !ok {
		t.Fatal("notify/candidate.go not found")
	}
	settings, ok := files["app/settings.go"]
	if !ok {
		t.Fatal("app/settings.go not found")
	}
	ids := regexp.MustCompile(`Rule[A-Za-z]+\s*=\s*"(default-[a-z-]+)"`).FindAllStringSubmatch(rules, -1)
	if len(ids) == 0 {
		t.Fatal("found no default rule ids — this guard would pass vacuously")
	}
	for _, m := range ids {
		if !strings.Contains(settings, `case "`+m[1]+`":`) {
			t.Errorf("alert rule %q has no label case in alertLabelKey — its settings row "+
				"would fall back to a humanized id instead of real copy (C410)", m[1])
		}
	}
	// And the fallback must still exist, or a future rule leaks its id again.
	if !strings.Contains(settings, "func humanizeRuleID(") {
		t.Error("the humanized fallback is gone; an unmapped rule would render its raw id")
	}
}
