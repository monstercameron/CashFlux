// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/intl"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// one returns the only element a selector matches.
func one(t *testing.T, dom *testkit.TestDOM, selector string) *testkit.TestEl {
	t.Helper()
	found := dom.QueryAll(selector)
	if len(found) != 1 {
		t.Fatalf("%s matched %d elements, want 1 in:\n%s", selector, len(found), dom.HTML())
	}
	return found[0]
}

func attr(t *testing.T, el *testkit.TestEl, name, want string) {
	t.Helper()
	if got, _ := el.Attr(name); got != want {
		t.Errorf("%s is %q, want %q", name, got, want)
	}
}

func TestBottomBarHasLinksAndASheetButton(t *testing.T) {
	open, pressed := rx.New(false), 0
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return BottomBar(ctx, BottomBarOpts{Common: kit.Common{ID: "bar"}, Label: kit.Lit("Main"), Items: []BottomBarItem{
			{ID: "home", Label: kit.Lit("Home"), Href: "/"},
			{ID: "txns", Label: kit.Lit("Transactions"), Href: "/transactions", Badge: kit.Lit("3")},
			{ID: "more", Label: kit.Lit("More"), Open: open.Get, OnClick: func() { pressed++; open.Set(!open.Peek()) }},
		}})
	})
	attr(t, one(t, dom, "#bar"), "aria-label", "Main")
	attr(t, one(t, dom, "#bar-txns"), "href", "/transactions")
	if got := one(t, dom, "#bar-txns").Text(); !strings.Contains(got, "3") {
		t.Errorf("badge missing from %q", got)
	}
	more := one(t, dom, "#bar-more")
	attr(t, more, "aria-expanded", "false")
	more.Click()
	dom.Flush()
	attr(t, more, "aria-expanded", "true")
	if pressed != 1 {
		t.Errorf("pressed %d times, want 1", pressed)
	}
}

func TestTargetMeterPlacesTheTickAndStopsAtTheEnd(t *testing.T) {
	spent := rx.New(50.0)
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return TargetMeter(ctx, TargetMeterOpts{Common: kit.Common{ID: "m"}, Label: kit.Lit("Food"), Value: spent.Get, Max: 200,
			Target: rx.Const(80.0), TargetText: kit.Lit("Day 12 of 30"), ValueText: kit.Lit("$50 of $200"), Tone: rx.Const(widgets.ToneWarning)})
	})
	meter := one(t, dom, "#m")
	attr(t, meter, "role", "meter")
	attr(t, meter, "aria-valuenow", "50")
	attr(t, meter, "aria-valuemax", "200")
	attr(t, meter, "aria-valuetext", "$50 of $200")
	attr(t, meter, "aria-describedby", "m-target")
	if got, _ := one(t, dom, "#m [data-target]").CSSVar("--c-target"); got != "40%" {
		t.Errorf("tick at %q, want 40%%", got)
	}
	fill := one(t, dom, `#m [data-tone="warning"]`)
	for _, tc := range []struct {
		value     float64
		now, fill string
	}{{500, "200", "100%"}, {-3, "0", "0%"}, {math.NaN(), "0", "0%"}} {
		spent.Set(tc.value)
		dom.Flush()
		attr(t, meter, "aria-valuenow", tc.now)
		if got, _ := fill.CSSVar("--c-value"); got != tc.fill {
			t.Errorf("value %v fills %q, want %q", tc.value, got, tc.fill)
		}
	}
}

func TestWholePercentsAddUpToAHundred(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []float64
		want   []int
	}{
		{"thirds", []float64{1, 1, 1}, []int{34, 33, 33}},
		{"largest remainder wins", []float64{1, 2, 4}, []int{14, 29, 57}},
		{"one part", []float64{7}, []int{100}},
		{"nothing", []float64{0, 0}, []int{0, 0}},
		{"empty", nil, []int{}},
		{"negative and NaN count as nothing", []float64{-5, math.NaN(), 3}, []int{0, 0, 100}},
		{"huge", []float64{math.MaxFloat64, math.MaxFloat64}, []int{50, 50}},
	} {
		if got := wholePercents(tc.values); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestShareBarFollowsItsData(t *testing.T) {
	shares := rx.NewEqual([]Share{{ID: "a", Label: "Rent", Value: 75, Text: "$750"}, {ID: "b", Label: "Food", Value: 25}}, slices.Equal[[]Share])
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return ShareBar(ctx, ShareBarOpts{Common: kit.Common{ID: "s"}, Label: kit.Lit("Spending"), Shares: shares.Get})
	})
	if got := one(t, dom, "#s ul").Text(); !strings.Contains(got, "$750 (75%)") || !strings.Contains(got, "Food25%") {
		t.Errorf("legend reads %q", got)
	}
	shares.Set([]Share{{ID: "b", Label: "Food", Value: 25}})
	dom.Flush()
	if got := one(t, dom, "#s ul").Text(); strings.Contains(got, "Rent") || !strings.Contains(got, "100%") {
		t.Errorf("legend after the change reads %q", got)
	}
}

func TestShareBarColoursByToneAndReportsPicks(t *testing.T) {
	picked := ""
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return ShareBar(ctx, ShareBarOpts{Common: kit.Common{ID: "s"}, Label: kit.Lit("Budgets"), OnPick: func(id string) { picked = id },
			Shares: rx.Const([]Share{{ID: "ok", Label: "On track", Value: 3, Tone: widgets.ToneSuccess}, {ID: "over", Label: "Over", Value: 1}})})
	})
	if n := len(dom.QueryAll(`#s [data-slot="success"]`)); n != 2 {
		t.Errorf("%d parts use the success colour, want the bar and its swatch", n)
	}
	if n := len(dom.QueryAll(`#s [data-slot="2"]`)); n != 2 {
		t.Errorf("%d parts use the second chart colour, want 2", n)
	}
	dom.QueryAll("#s button")[1].Click()
	if picked != "over" {
		t.Errorf("picked %q, want over", picked)
	}
}

func TestShowMoreOpensAndCloses(t *testing.T) {
	items := rx.NewEqual([]string{"a", "b", "c", "d"}, slices.Equal[[]string])
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return ShowMore(ctx, ShowMoreOpts[string]{Common: kit.Common{ID: "l"}, Items: items.Get, Key: func(s string) string { return s }, Limit: 2,
			MoreLabel: func(n int) string { return "Show " + number(float64(n)) + " more" }, LessLabel: kit.Lit("Show less"),
			Render: func(_ context.Context, item rx.Read[string]) h.Node { return h.Text(item.Get) }})
	})
	rows := func(want int) {
		t.Helper()
		dom.Flush()
		if got := len(dom.QueryAll("#l li")); got != want {
			t.Errorf("%d rows, want %d", got, want)
		}
	}
	rows(2)
	toggle := one(t, dom, "#l-toggle")
	attr(t, toggle, "aria-expanded", "false")
	if got := toggle.Text(); !strings.Contains(got, "Show 2 more") {
		t.Errorf("button reads %q", got)
	}
	toggle.Click()
	rows(4)
	attr(t, toggle, "aria-expanded", "true")
	if got := toggle.Text(); !strings.Contains(got, "Show less") {
		t.Errorf("open button reads %q", got)
	}
	items.Set([]string{"a", "b"})
	rows(2)
	if n := len(dom.QueryAll("#l-toggle")); n != 0 {
		t.Errorf("%d buttons with nothing hidden, want 0", n)
	}
}

func TestSectionNavMarksTheSectionBeingRead(t *testing.T) {
	var nav *SectionNav
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		nav = NewSectionNav(ctx, []SectionLink{{ID: "one", Label: kit.Lit("One")}, {ID: "two", Label: kit.Lit("Two")}})
		return h.Div(nav.Node(ctx, kit.Lit("On this page")), h.Section(nav.Mark("one")), h.Section(nav.Mark("two")))
	})
	see := func(id string, on bool, want string) {
		t.Helper()
		dom.Env().Observers().TriggerIntersection(nav.refs[id], observers.IntersectionEntry{IsIntersecting: on})
		dom.Flush()
		if got := nav.Current(rx.Untracked()); got != want {
			t.Errorf("after %s=%t the current section is %q, want %q", id, on, got, want)
		}
	}
	if got := nav.Current(rx.Untracked()); got != "" {
		t.Errorf("current section %q before any report, want none", got)
	}
	see("one", true, "one")
	see("two", true, "one") // both in view: the earlier one
	see("one", false, "two")
	see("two", false, "two") // between sections the last one stays
	attr(t, one(t, dom, `a[href="#two"]`), "aria-current", "true")
	one(t, dom, `a[href="#one"]`).Click()
	if got := dom.FocusedID(); got != "one" {
		t.Errorf("focus went to %q, want the section", got)
	}
}

func TestBackToTopShowsOnlyAwayFromTheTop(t *testing.T) {
	var b *BackToTop
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		b = NewBackToTop(ctx)
		return h.Div(b.Top(), b.Button(ctx, kit.Lit("Back to top")))
	})
	shown := func(want bool) {
		t.Helper()
		dom.Flush()
		if got := len(dom.QueryAll("button")) == 1; got != want {
			t.Errorf("button shown %t, want %t", got, want)
		}
	}
	shown(false) // before the browser's first report
	report := func(near bool) {
		dom.Env().Observers().TriggerIntersection(b.top, observers.IntersectionEntry{IsIntersecting: near})
	}
	report(true)
	shown(false)
	report(false)
	shown(true)
	one(t, dom, "button").Click()
	report(true)
	shown(false)
}

func TestAgeUsesTheLargestUnitThatFits(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		ago  time.Duration
		n    int
		unit intl.RelativeTimeUnit
	}{
		{0, 0, intl.UnitMinute}, {59 * time.Second, 0, intl.UnitMinute}, {time.Minute, -1, intl.UnitMinute},
		{119 * time.Minute, -1, intl.UnitHour}, {47 * time.Hour, -1, intl.UnitDay}, {59 * 24 * time.Hour, -59, intl.UnitDay},
		{60 * 24 * time.Hour, -2, intl.UnitMonth}, {800 * 24 * time.Hour, -2, intl.UnitYear}, {-3 * time.Hour, 3, intl.UnitHour},
	} {
		if n, unit := age(now.Add(-tc.ago), now); n != tc.n || unit != tc.unit {
			t.Errorf("%v ago: got %d %s, want %d %s", tc.ago, n, unit, tc.n, tc.unit)
		}
	}
}

func TestRelativeTimeSaysHowLongAgo(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	at := rx.NewEqual(time.Time{}, time.Time.Equal)
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return RelativeTime(ctx, RelativeTimeOpts{At: at.Get, Now: func() time.Time { return now }, NowLabel: kit.Lit("just now"),
			Wrap: func(s string) string { return "Updated " + s }})
	})
	if n := len(dom.QueryAll("time")); n != 0 {
		t.Errorf("%d times shown with no moment, want 0", n)
	}
	at.Set(now)
	dom.Flush()
	el := one(t, dom, "time")
	if got := el.Text(); got != "Updated just now" {
		t.Errorf("got %q", got)
	}
	at.Set(now.Add(-4 * time.Minute))
	dom.Flush()
	if got := el.Text(); got != "Updated 4 minutes ago" {
		t.Errorf("got %q", got)
	}
	attr(t, el, "datetime", "2026-12-21T11:56:00Z")
}

func TestSpotlightRingsOneControlAtATime(t *testing.T) {
	var s *Spotlight
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		s = NewSpotlight(ctx)
		return h.Div(h.Button(h.ID("a"), s.Target("add")), h.Button(h.ID("b"), s.Target("export")), h.Div(h.ID("note"), s.Note(ctx, kit.Lit("Close"))))
	})
	s.Point("export", "Export is here")
	dom.Flush()
	attr(t, one(t, dom, "#a"), "data-spotlight", "")
	attr(t, one(t, dom, "#b"), "data-spotlight", "on")
	if got := one(t, dom, "#note").Text(); !strings.Contains(got, "Export is here") {
		t.Errorf("note reads %q", got)
	}
	one(t, dom, "#note button").Click()
	dom.Flush()
	attr(t, one(t, dom, "#b"), "data-spotlight", "")
	if got := one(t, dom, "#note").Text(); got != "" {
		t.Errorf("note still reads %q", got)
	}
}

func TestSpotlightGoesOffWhenThePageChanges(t *testing.T) {
	// The hydrated page supplies a working router. The spotlight is mounted beside
	// it, because the test kit does not redraw a hydrated page after navigating.
	var rc *router.Context
	page := func(_ context.Context, c *router.Context) h.Node {
		rc = c
		return h.Div()
	}
	mux := router.New()
	mux.Handle("/", page)
	mux.Handle("/budgets", func(context.Context, *router.Context) h.Node { return h.Div() })
	testkit.New(t, testkit.WithApp(app.New(mux))).HydrateSSR("/")

	var s *Spotlight
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		s = NewSpotlight(router.WithContext(ctx, rc))
		return h.Div(h.ID("note"), s.Note(ctx, kit.Lit("Close")))
	})
	s.Point("add", "Add is here")
	dom.Flush()
	if got := one(t, dom, "#note").Text(); !strings.Contains(got, "Add is here") {
		t.Fatalf("note reads %q", got)
	}
	rc.Navigate("/budgets")
	dom.Flush()
	if got := rc.Path(rx.Untracked()); got != "/budgets" {
		t.Fatalf("still on %q", got)
	}
	if got := one(t, dom, "#note").Text(); got != "" {
		t.Errorf("on the next page the note still reads %q", got)
	}
}

func TestReadAmount(t *testing.T) {
	for _, tc := range []struct {
		in       string
		decimals int
		want     int64
		ok       bool
	}{
		{"12", 2, 1200, true}, {"1,234.56", 2, 123456, true}, {"12+8.50", 2, 2050, true}, {"(12+8)*2", 2, 4000, true},
		{"10/3", 2, 333, true}, {"100*3", 0, 300, true}, {"0.1+0.2", 2, 30, true},
		{"10-20", 2, 0, false}, {"1/0", 2, 0, false}, {"abc", 2, 0, false}, {"", 2, 0, false}, {"1.234", 2, 0, false},
		{"99999999999999999*9999", 2, 0, false},
	} {
		if got, ok := readAmount(tc.in, tc.decimals); got != tc.want || ok != tc.ok {
			t.Errorf("readAmount(%q, %d) = %d, %t, want %d, %t", tc.in, tc.decimals, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCalcFieldWorksOutASum(t *testing.T) {
	value := rx.New(int64(500))
	var changes []int64
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return CalcField(ctx, CalcFieldOpts{Common: kit.Common{ID: "amt"}, Label: kit.Lit("Amount"), Value: value, Decimals: 2, Error: kit.Lit("Enter an amount"),
			OnChange: func(v int64) { changes = append(changes, v) }})
	})
	in := one(t, dom, "#amt")
	if got := in.Value(); got != "5.00" {
		t.Errorf("starts as %q, want 5.00", got)
	}
	in.Input("1200+34.5")
	dom.Flush()
	if got := one(t, dom, "#amt-answer").Text(); got != "= 1,234.50" {
		t.Errorf("answer reads %q", got)
	}
	if value.Peek() != 500 {
		t.Errorf("value changed to %d while typing", value.Peek())
	}
	in.Change("1200+34.5")
	dom.Flush()
	if value.Peek() != 123450 || in.Value() != "1234.50" || !slices.Equal(changes, []int64{123450}) {
		t.Errorf("after committing: value %d, field %q, changes %v", value.Peek(), in.Value(), changes)
	}
	in.Input("lots")
	in.Change("lots")
	dom.Flush()
	if value.Peek() != 123450 || in.Value() != "lots" {
		t.Errorf("a bad entry gave value %d, field %q", value.Peek(), in.Value())
	}
	attr(t, in, "aria-invalid", "true")
	value.Set(700)
	dom.Flush()
	if got := in.Value(); got != "7.00" {
		t.Errorf("after a change from outside the field reads %q", got)
	}
}

func TestFlowStepsIsAnOrderedList(t *testing.T) {
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return FlowSteps(ctx, FlowStepsOpts{Common: kit.Common{ID: "f"}, Label: kit.Lit("Flow"), Steps: []FlowStep{
			{Kind: FlowStart, Label: kit.Lit("A bill is due")}, {Kind: FlowCondition, Label: kit.Lit("if over $100")}, {Label: kit.Lit("Add a to-do"), Link: kit.Lit("yes")}}})
	})
	if got := one(t, dom, "#f").Text(); got != "A bill is dueif over $100yesAdd a to-do" {
		t.Errorf("reads %q", got)
	}
	if n := len(dom.QueryAll("#f li")); n != 3 {
		t.Errorf("%d steps, want 3", n)
	}
}

func TestMonthGridPicksMovesAndSumsWeeks(t *testing.T) {
	month, picked := rx.New("2026-12-10"), rx.New("")
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return MonthGrid(ctx, MonthGridOpts{Common: kit.Common{ID: "g"}, Label: kit.Lit("December"), Month: month.Get, WeekStart: time.Monday, Today: "2026-12-21", Selected: picked,
			WeekLabel: kit.Lit("Total"),
			Week: func(_ context.Context, days []time.Time) h.Node {
				return h.T(days[0].Format(time.DateOnly) + "/" + days[len(days)-1].Format(time.DateOnly))
			}})
	})
	day := func(d string) *testkit.TestEl { return one(t, dom, `[data-day="`+d+`"]`) }
	if got := len(dom.QueryAll("[data-day]")); got != 35 {
		t.Errorf("%d days, want 5 weeks", got)
	}
	if got := dom.QueryAll(`[role="cell"][data-week]`)[0].Text(); got != "2026-11-30/2026-12-06" {
		t.Errorf("first week covers %q", got)
	}
	attr(t, day("2026-12-21"), "aria-current", "date")
	attr(t, day("2026-12-21"), "tabindex", "0")
	attr(t, day("2026-11-30"), "data-outside", "true")
	day("2026-12-24").Click()
	dom.Flush()
	attr(t, day("2026-12-24"), "aria-pressed", "true")
	attr(t, day("2026-12-24"), "tabindex", "0")
	attr(t, day("2026-12-21"), "tabindex", "-1")
	for _, step := range []struct{ key, want string }{{"ArrowDown", "g-2026-12-31"}, {"Home", "g-2026-12-28"}, {"ArrowUp", "g-2026-12-21"}, {"ArrowLeft", "g-2026-12-20"}} {
		from := strings.TrimPrefix(dom.FocusedID(), "g-")
		if from == "" {
			from = "2026-12-24"
		}
		day(from).KeyDown(step.key)
		if got := dom.FocusedID(); got != step.want {
			t.Errorf("%s from %s went to %q, want %q", step.key, from, got, step.want)
		}
	}
	month.Set("2027-02-01")
	dom.Flush()
	attr(t, day("2027-02-01"), "tabindex", "0")
	month.Set("not a date")
	dom.Flush()
	if got := len(dom.QueryAll("[data-day]")); got != 0 {
		t.Errorf("%d days for a bad month, want 0", got)
	}
}

func TestMoveDay(t *testing.T) {
	from := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC) // a Wednesday
	for _, tc := range []struct {
		key  string
		week time.Weekday
		want string
	}{
		{"ArrowLeft", time.Sunday, "2026-12-22"}, {"ArrowRight", time.Sunday, "2026-12-24"},
		{"ArrowUp", time.Sunday, "2026-12-16"}, {"ArrowDown", time.Sunday, "2026-12-30"},
		{"Home", time.Sunday, "2026-12-20"}, {"End", time.Sunday, "2026-12-26"},
		{"Home", time.Monday, "2026-12-21"}, {"End", time.Monday, "2026-12-27"}, {"x", time.Sunday, ""},
	} {
		got, ok := moveDay(from, tc.key, tc.week)
		if ok != (tc.want != "") || ok && got.Format(time.DateOnly) != tc.want {
			t.Errorf("%s with weeks from %s: got %s, %t, want %q", tc.key, tc.week, got.Format(time.DateOnly), ok, tc.want)
		}
	}
}

func markdownHTML(t *testing.T, src string) string {
	t.Helper()
	dom := testkit.Mount(t, func(ctx context.Context) h.Node { return Markdown(ctx, MarkdownOpts{Text: rx.Const(src)}) })
	return dom.HTML()
}

func TestMarkdownRendersTheCommonForms(t *testing.T) {
	html := markdownHTML(t, "# Plan\n\nPay **rent** and *save* ~~nothing~~ `now`.\n\n3. third\n4. fourth\n\n- a\n- b\n\n> quote\n\n| Item | Cost |\n|---|--:|\n| Tea | $3 |\n\n```\nx < y\n```\n\nAT&amp;T \\*not bold\\*")
	for _, want := range []string{"<h3", "Plan", "<strong", "<em", "<s", "<code", `start="3"`, "<ul", "<blockquote", "<th", `data-align="right"`, "$3", "x &lt; y", "AT&amp;T *not bold*"} {
		if !strings.Contains(html, want) {
			t.Errorf("no %q in:\n%s", want, html)
		}
	}
}

func TestMarkdownNeverRunsOrLoadsAnything(t *testing.T) {
	for _, src := range []string{
		"<script>alert(1)</script>", "hi <img src=x onerror=alert(1)> there", "[x](javascript:alert(1))", "[x](javascript&#58;alert(1))",
		"[x](JaVaScRiPt:alert(1))", "[x](data:text/html,<script>1</script>)", "[x](//evil.example/a)", `[x](/\evil.example)`, "![pixel](https://evil.example/p.png)",
	} {
		html := markdownHTML(t, src)
		for _, bad := range []string{"<script", "<img", `href="javascript`, `href="JaVa`, `href="data`, `href="//`, `href="/\`} {
			if strings.Contains(html, bad) {
				t.Errorf("%q gave %s in:\n%s", src, bad, html)
			}
		}
	}
	if html := markdownHTML(t, strings.Repeat("> ", 5000)+"deep"); strings.Count(html, "<blockquote") > maxMarkdownDepth {
		t.Errorf("nesting is not limited")
	}
}

func TestSafeLink(t *testing.T) {
	for _, tc := range []struct {
		in           string
		external, ok bool
	}{
		{"https://example.com/a?b=c", true, true}, {"HTTP://example.com", true, true}, {"mailto:help@example.com", true, true},
		{"/budgets?month=2", false, true}, {"budgets", false, false}, {"", false, false}, {"https:", false, false},
		{"//example.com", false, false}, {`/\example.com`, false, false}, {"javascript:alert(1)", false, false}, {"file:///etc", false, false},
	} {
		if _, external, ok := safeLink(tc.in); ok != tc.ok || ok && external != tc.external {
			t.Errorf("safeLink(%q) = external %t, ok %t, want %t, %t", tc.in, external, ok, tc.external, tc.ok)
		}
	}
}

func TestThemeScopeFollowsTheConfiguration(t *testing.T) {
	accent, mode := rx.New("#123456"), rx.New("light")
	dom := testkit.Mount(t, func(context.Context) h.Node {
		return ThemeScope(func(t *rx.Track) ds.Config { return ds.Config{Accent: ds.Pair{Light: accent.Get(t), Dark: "#abcdef"}} }, mode.Get, h.ID("scope"))
	})
	want := func(value string) {
		t.Helper()
		dom.Flush()
		if got, _ := one(t, dom, "#scope").CSSVar("--fw-blue"); got != value {
			t.Errorf("--fw-blue is %q, want %q", got, value)
		}
	}
	want("#123456")
	accent.Set("#654321")
	want("#654321")
	mode.Set("dark")
	want("#abcdef")
}
