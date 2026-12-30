// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func dec(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) }

func dayRange(from, to int) []time.Time {
	var out []time.Time
	step := 1
	if to < from {
		step = -1
	}
	for d := from; ; d += step {
		out = append(out, dec(d))
		if d == to {
			break
		}
	}
	return out
}

func TestPressDays(t *testing.T) {
	ctrl := pressModifiers{ctrl: true}
	shift := pressModifiers{shift: true}
	ctrlShift := pressModifiers{ctrl: true, shift: true}
	tests := []struct {
		name       string
		current    []time.Time
		anchor     time.Time
		pressed    time.Time
		mod        pressModifiers
		want       []time.Time
		wantAnchor time.Time
	}{
		{"plain replaces", []time.Time{dec(4), dec(10)}, dec(4), dec(18), pressModifiers{}, []time.Time{dec(18)}, dec(18)},
		{"ctrl adds", []time.Time{dec(4)}, dec(4), dec(10), ctrl, []time.Time{dec(4), dec(10)}, dec(10)},
		{"ctrl removes", []time.Time{dec(4), dec(10)}, dec(4), dec(10), ctrl, []time.Time{dec(4)}, dec(10)},
		{"ctrl removes last leaves none", []time.Time{dec(10)}, dec(10), dec(10), ctrl, nil, dec(10)},
		{"shift forward over week", []time.Time{dec(4)}, dec(4), dec(12), shift, dayRange(4, 12), dec(4)},
		{"shift backwards over week", []time.Time{dec(12)}, dec(12), dec(4), shift, dayRange(4, 12), dec(12)},
		{"shift replaces prior selection", []time.Time{dec(2), dec(10)}, dec(10), dec(12), shift, dayRange(10, 12), dec(10)},
		{"shift without anchor picks nearest chosen", []time.Time{dec(4), dec(10)}, time.Time{}, dec(12), shift, dayRange(10, 12), dec(10)},
		{"shift without anchor tie picks earlier", []time.Time{dec(4), dec(10)}, time.Time{}, dec(7), shift, dayRange(4, 7), dec(4)},
		{"shift without anchor and none chosen", nil, time.Time{}, dec(12), shift, []time.Time{dec(12)}, dec(12)},
		{"ctrl+shift adds run to chosen", []time.Time{dec(2), dec(10)}, dec(10), dec(12), ctrlShift, []time.Time{dec(2), dec(10), dec(11), dec(12)}, dec(10)},
		{"ctrl+shift backwards adds run", []time.Time{dec(2), dec(10)}, dec(10), dec(8), ctrlShift, []time.Time{dec(2), dec(8), dec(9), dec(10)}, dec(10)},
		{"shift capped at max days forward", []time.Time{dec(1)}, dec(1), dec(1).AddDate(0, 0, 70), shift, func() []time.Time {
			out := make([]time.Time, transactions.MaxCalendarDays)
			for i := range out {
				out[i] = dec(1).AddDate(0, 0, i)
			}
			return out
		}(), dec(1)},
		{"shift capped at max days backward", []time.Time{dec(1).AddDate(0, 0, 70)}, dec(1).AddDate(0, 0, 70), dec(1), shift, func() []time.Time {
			end := dec(1).AddDate(0, 0, 70)
			out := make([]time.Time, transactions.MaxCalendarDays)
			for i := range out {
				out[i] = end.AddDate(0, 0, -(transactions.MaxCalendarDays-1)+i)
			}
			return out
		}(), dec(1).AddDate(0, 0, 70)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, gotAnchor := pressDays(tc.current, tc.anchor, tc.pressed, tc.mod)
			if !slices.Equal(got, tc.want) {
				t.Errorf("days: got %v, want %v", formatDays(got), formatDays(tc.want))
			}
			if !gotAnchor.Equal(tc.wantAnchor) {
				t.Errorf("anchor: got %s, want %s", gotAnchor.Format(time.DateOnly), tc.wantAnchor.Format(time.DateOnly))
			}
		})
	}
	// Ctrl+adding a 63rd day leaves the 62 already chosen intact.
	full := make([]time.Time, transactions.MaxCalendarDays)
	for i := range full {
		full[i] = dec(1).AddDate(0, 0, i)
	}
	extra := dec(1).AddDate(0, 0, 80)
	got, _ := pressDays(full, dec(1), extra, ctrl)
	if len(got) != transactions.MaxCalendarDays || slices.Contains(got, extra) {
		t.Errorf("ctrl at limit: len=%d containsExtra=%v", len(got), slices.Contains(got, extra))
	}
}

func TestCalendarDayAddress(t *testing.T) {
	if got := parseDays([]string{"2026-12-18"}); !slices.Equal(got, []time.Time{dec(18)}) {
		t.Errorf("single: %v", got)
	}
	if got := formatDays(parseDays([]string{"2026-12-18,bad, 2026-12-04 ,2026-12-18,"})); got != "2026-12-04,2026-12-18" {
		t.Errorf("mixed: got %q", got)
	}
	raw := make([]string, transactions.MaxCalendarDays+10)
	for i := range raw {
		raw[i] = dec(1).AddDate(0, 0, i).Format(time.DateOnly)
	}
	got := parseDays([]string{strings.Join(raw, ",")})
	if len(got) != transactions.MaxCalendarDays {
		t.Errorf("limit: got %d, want %d", len(got), transactions.MaxCalendarDays)
	}
	if roundTrip := formatDays(parseDays([]string{formatDays(got)})); roundTrip != formatDays(got) {
		t.Errorf("round-trip mismatch")
	}
}

func TestCalendarDayTitle(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	today := dec(22)
	if got := chosenDayTitle(ctx, []time.Time{dec(4), dec(5), dec(6)}, today); got != "Dec\u00a04 to Dec\u00a06" {
		t.Errorf("run title: got %q", got)
	}
	if got := chosenDayTitle(ctx, []time.Time{dec(4), dec(6), dec(10), dec(18)}, today); got != "4 days" {
		t.Errorf("count title: got %q", got)
	}
	cross := []time.Time{time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC), time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)}
	if got := chosenDayTitle(ctx, cross, today); got != "Dec\u00a031,\u00a02026 to Jan\u00a01,\u00a02027" {
		t.Errorf("cross-year title: got %q", got)
	}
}

func openCal(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/transactions", address, Page(Example()), Copy)
}

func cellOf(t *testing.T, s *webuitest.Screen, iso string) *testkit.TestEl {
	t.Helper()
	s.WaitFor("cell "+iso, func() bool { return len(s.QueryAll(`td[data-date="`+iso+`"]`)) == 1 })
	return s.QueryAll(`td[data-date="` + iso + `"]`)[0]
}

func clickDay(t *testing.T, s *webuitest.Screen, iso string, mod testkit.EventData) {
	t.Helper()
	cell := cellOf(t, s, iso)
	cell.DispatchEventData("pointerdown", mod)
	cell.Click()
	s.Flush()
}

func chosenCells(s *webuitest.Screen) []string {
	var out []string
	for _, chunk := range strings.Split(s.HTML(), "<td") {
		cell, _, _ := strings.Cut(chunk, "</td>")
		if !strings.Contains(cell, "data-"+design.ChosenDayAttr+"=") {
			continue
		}
		_, rest, ok := strings.Cut(cell, `data-date="`)
		if !ok {
			continue
		}
		if iso, _, ok := strings.Cut(rest, `"`); ok {
			out = append(out, iso)
		}
	}
	return out
}

func TestCalendarMultiSelect(t *testing.T) {
	s := openCal(t, "/transactions?view=calendar")
	s.WaitFor("empty hint", func() bool {
		return strings.Contains(s.Text(), "Choose a day to see what is on it") &&
			strings.Contains(s.Text(), "Hold Shift for several days in a row, or Ctrl to add single days.")
	})
	if len(s.QueryAll(`[`+`data-`+design.CalendarHelpAttr+`]`)) != 1 {
		t.Error("expected mouse help sentence under calendar")
	}
	if len(s.QueryAll(`#clear-days`)) != 0 {
		t.Error("Clear button must not appear with no days chosen")
	}

	// Plain press chooses one day: no Clear button, no groups.
	clickDay(t, s, "2026-12-22", testkit.EventData{})
	s.WaitFor("single day", func() bool { return strings.Contains(s.Text(), "Corner Market") })
	if got := chosenCells(s); !slices.Equal(got, []string{"2026-12-22"}) {
		t.Fatalf("after plain click: %v", got)
	}
	if len(s.QueryAll(`#clear-days`)) != 0 {
		t.Error("Clear button must not appear for a single chosen day")
	}

	// Ctrl+press adds a day without transactions; it is still marked and announced as chosen.
	clickDay(t, s, "2026-12-24", testkit.EventData{CtrlKey: true})
	s.WaitFor("two chosen days", func() bool {
		return slices.Equal(chosenCells(s), []string{"2026-12-22", "2026-12-24"}) && strings.Contains(s.Text(), "2 days")
	})
	if label, _ := cellOf(t, s, "2026-12-24").Attr("aria-label"); !strings.Contains(label, "chosen") {
		t.Errorf("empty chosen day aria-label missing 'chosen': %q", label)
	}
	if len(s.QueryAll(`[data-group="2026-12-24"]`)) != 0 {
		t.Error("empty chosen day must not have a group")
	}
	if len(s.QueryAll(`#clear-days`)) != 1 {
		t.Error("expected Clear button when several days are chosen")
	}

	// Meta+press (Cmd on Mac) adds another day with transactions; groups appear newest first.
	clickDay(t, s, "2026-12-18", testkit.EventData{MetaKey: true})
	s.WaitFor("three chosen days", func() bool {
		return slices.Equal(chosenCells(s), []string{"2026-12-18", "2026-12-22", "2026-12-24"}) &&
			strings.Contains(s.Text(), "3 days") &&
			strings.Contains(s.Text(), "Bluebird Coffee")
	})
	groups := s.QueryAll(`[data-group]`)
	if len(groups) != 2 {
		t.Fatalf("got %d groups, want 2 (empty Dec 24 omitted)", len(groups))
	}
	g0, _ := groups[0].Attr("data-group")
	g1, _ := groups[1].Attr("data-group")
	if g0 != "2026-12-22" || g1 != "2026-12-18" {
		t.Errorf("groups order: got [%s, %s], want [2026-12-22, 2026-12-18]", g0, g1)
	}

	// Ctrl+Shift+press adds run backwards from anchor (Dec 18) to Dec 16.
	clickDay(t, s, "2026-12-16", testkit.EventData{CtrlKey: true, ShiftKey: true})
	s.WaitFor("ctrl+shift run added", func() bool {
		return slices.Equal(chosenCells(s), []string{"2026-12-16", "2026-12-17", "2026-12-18", "2026-12-22", "2026-12-24"})
	})

	// Clear removes all chosen days.
	s.Press("button", "Clear")
	s.WaitFor("cleared", func() bool { return len(chosenCells(s)) == 0 && strings.Contains(s.Text(), "Choose a day") })

	// Shift+press replaces with unbroken run; title shows range.
	clickDay(t, s, "2026-12-18", testkit.EventData{})
	clickDay(t, s, "2026-12-22", testkit.EventData{ShiftKey: true})
	s.WaitFor("range title", func() bool {
		return strings.Contains(s.Text(), "Dec 18 to today") &&
			slices.Equal(chosenCells(s), []string{"2026-12-18", "2026-12-19", "2026-12-20", "2026-12-21", "2026-12-22"})
	})

	// Ctrl+press removes one day; Ctrl+press on the last chosen day (even when it is Value) leaves none.
	clickDay(t, s, "2026-12-20", testkit.EventData{})
	clickDay(t, s, "2026-12-20", testkit.EventData{CtrlKey: true})
	s.WaitFor("deselected last", func() bool { return len(chosenCells(s)) == 0 && strings.Contains(s.Text(), "Choose a day") })
}

func TestCalendarKeyboardModifiers(t *testing.T) {
	s := openCal(t, "/transactions?view=calendar&day=2026-12-18")
	s.WaitFor("initial day", func() bool { return slices.Equal(chosenCells(s), []string{"2026-12-18"}) })

	cellOf(t, s, "2026-12-22").DispatchEventData("keydown", testkit.EventData{Key: "Enter", CtrlKey: true})
	s.Flush()
	s.WaitFor("ctrl+enter added", func() bool {
		return slices.Equal(chosenCells(s), []string{"2026-12-18", "2026-12-22"})
	})

	cellOf(t, s, "2026-12-20").DispatchEventData("keydown", testkit.EventData{Key: " ", ShiftKey: true})
	s.Flush()
	s.WaitFor("shift+space range", func() bool {
		return slices.Equal(chosenCells(s), []string{"2026-12-20", "2026-12-21", "2026-12-22"})
	})

	cellOf(t, s, "2026-12-22").DispatchEventData("keydown", testkit.EventData{Key: " ", CtrlKey: true})
	s.Flush()
	s.WaitFor("ctrl+space removed", func() bool {
		return slices.Equal(chosenCells(s), []string{"2026-12-20", "2026-12-21"})
	})
}

func TestCalendarChangeMonthClearsDays(t *testing.T) {
	// Clicking the header period's Next month button clears the chosen days.
	s := openCal(t, "/transactions?view=calendar&day=2026-12-18,2026-12-22")
	s.WaitFor("two days", func() bool { return len(chosenCells(s)) == 2 })
	s.Press("button", "Next month")
	s.WaitFor("cleared on period month change", func() bool { return len(chosenCells(s)) == 0 && strings.Contains(s.Text(), "Choose a day") })

	// Clicking the calendar widget's own Next month button also clears the chosen days.
	s = openCal(t, "/transactions?view=calendar&day=2026-12-18,2026-12-22")
	s.WaitFor("two days", func() bool { return len(chosenCells(s)) == 2 })
	next := s.QueryAll(`#month button[aria-label="Next month"]`)
	if len(next) != 1 {
		t.Fatalf("expected 1 calendar Next month button, got %d", len(next))
	}
	s.User.Click(next[0])
	s.WaitFor("cleared on calendar month change", func() bool { return len(chosenCells(s)) == 0 && strings.Contains(s.Text(), "Choose a day") })
}

func TestCalendarOutOfMonthClickKeepsSelection(t *testing.T) {
	s := openCal(t, "/transactions?view=calendar")
	s.WaitFor("december mounted", func() bool { return len(s.QueryAll(`td[data-date="2027-01-01"]`)) == 1 })
	clickDay(t, s, "2027-01-01", testkit.EventData{})
	s.WaitFor("jan 1 stays selected in january", func() bool {
		return slices.Equal(chosenCells(s), []string{"2027-01-01"}) &&
			s.Router().PeekQuery("month") == "2027-01" &&
			s.Router().PeekQuery("day") == "2027-01-01"
	})
}

func hasClearButton(s *webuitest.Screen) bool {
	return slices.ContainsFunc(s.QueryAll("button"), func(el *testkit.TestEl) bool {
		return strings.TrimSpace(el.Text()) == "Clear"
	})
}

func TestCalendarAllEmptyManyDays(t *testing.T) {
	// Today in Example() is Tuesday Dec 22, 2026, so Dec 24-25 render as "Thursday to Friday".
	s := openCal(t, "/transactions?view=calendar&day=2026-12-24,2026-12-25")
	s.WaitFor("empty many", func() bool {
		return strings.Contains(s.Text(), "Thursday to Friday") &&
			strings.Contains(s.Text(), "Nothing on these days") &&
			hasClearButton(s)
	})
	s.Press("button", "Clear")
	s.WaitFor("cleared empty many", func() bool {
		return len(chosenCells(s)) == 0 && strings.Contains(s.Text(), "Choose a day to see what is on it")
	})
}

func TestCalendarCSSWired(t *testing.T) {
	mux := router.New()
	mux.Handle("/transactions", Page(Example()))
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/transactions?view=calendar")
	if !strings.Contains(strings.ReplaceAll(page.CSS, " ", ""), "td:has([data-chosen-day])") {
		t.Error("calendar chosen-day CSS rule not present")
	}
}

func TestCalendarMissingRatesShown(t *testing.T) {
	// Dec 19 in Example() has a CHF transaction with no exchange rate.
	s := openCal(t, "/transactions?view=calendar")
	cell := cellOf(t, s, "2026-12-19")
	label, _ := cell.Attr("aria-label")
	if !strings.Contains(label, "without CHF, because there is no exchange rate") {
		t.Errorf("day aria-label hid missing currency: %q", label)
	}
	if !strings.Contains(s.Text(), "without CHF") {
		t.Errorf("week total hid missing currency: %s", s.Text())
	}
}

func TestCalendarPhoneWeekLabel(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := Page(Example())
	s := webuitest.New(t).Open(t, "/transactions", "/transactions?view=calendar", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, Copy)
	s.WaitFor("phone week total", func() bool { return strings.Contains(s.Text(), "Week total") })
	if strings.Contains(s.Text(), "This week") {
		t.Errorf("phone calendar still says 'This week': %s", s.Text())
	}
}

func TestStripInkedShowsMissingIncomeRates(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	zero := money.Zero("USD")
	days := []transactions.DaySum{
		{Day: dec(1), Count: 1, Spent: kernel.Total{Amount: zero}, In: kernel.Total{Amount: zero, Missing: []string{"CHF"}}},
		{Day: dec(2), Count: 2, Spent: kernel.Total{Amount: zero}, In: kernel.Total{Amount: money.New(50_00, "USD"), Missing: []string{"CHF"}}},
		{Day: dec(3), Count: 2, Spent: kernel.Total{Amount: zero, Missing: []string{"CHF"}}, In: kernel.Total{Amount: zero, Missing: []string{"CHF"}}},
		{Day: dec(4), Count: 2, Spent: kernel.Total{Amount: zero, Missing: []string{"CHF"}}, In: kernel.Total{Amount: zero, Missing: []string{"JPY"}}},
	}
	got := inked(ctx, days)
	if !strings.Contains(got[0].Note, "without CHF") {
		t.Errorf("unrated income only: note=%q", got[0].Note)
	}
	if !strings.Contains(got[1].Note, "$50 came in") || !strings.Contains(got[1].Note, "without CHF") {
		t.Errorf("rated+unrated income: note=%q", got[1].Note)
	}
	if got[2].Open != "No exchange rate for CHF" || strings.Contains(got[2].Note, "without CHF") {
		t.Errorf("same missing currency on spent and in: open=%q note=%q", got[2].Open, got[2].Note)
	}
	if got[3].Open != "No exchange rate for CHF" || !strings.Contains(got[3].Note, "without JPY") {
		t.Errorf("different missing currencies on spent and in: open=%q note=%q", got[3].Open, got[3].Note)
	}
}

type satCalendarAPI struct {
	transactions.API
	weekStart time.Weekday
	days      []transactions.DaySum
	weeks     []transactions.DaySum
	month     time.Time
}

func (a satCalendarAPI) Calendar(ctx context.Context, view transactions.View) (transactions.Calendar, error) {
	c, err := a.API.Calendar(ctx, view)
	if err != nil {
		return c, err
	}
	c.WeekStart = a.weekStart
	if !a.month.IsZero() {
		c.Month = a.month
	}
	if a.days != nil {
		c.Days = a.days
	}
	if a.weeks != nil {
		c.Weeks = a.weeks
	}
	return c, nil
}

func TestCalendarSaturdayWeekStartShowsTotalsAndFirstColumn(t *testing.T) {
	api := satCalendarAPI{
		API:       Example(),
		weekStart: time.Saturday,
		month:     dec(1),
		days: []transactions.DaySum{
			{Day: dec(5), Count: 2, Total: kernel.Total{Amount: money.New(-120_00, "USD")}, Spent: kernel.Total{Amount: money.New(120_00, "USD")}, In: kernel.Total{Amount: money.Zero("USD")}},
			{Day: dec(12), Count: 1, Total: kernel.Total{Amount: money.New(344_00, "USD")}, Spent: kernel.Total{Amount: money.Zero("USD")}, In: kernel.Total{Amount: money.New(344_00, "USD")}},
		},
		weeks: []transactions.DaySum{
			{Day: dec(5), Count: 2, Total: kernel.Total{Amount: money.New(-120_00, "USD")}},
			{Day: dec(12), Count: 1, Total: kernel.Total{Amount: money.New(344_00, "USD")}},
		},
	}
	s := webuitest.New(t).Open(t, "/transactions", "/transactions?view=calendar", Page(api), Copy)
	s.WaitFor("saturday calendar", func() bool { return len(s.QueryAll("th")) > 0 })
	firstHead := strings.TrimSpace(s.QueryAll("th")[0].Text())
	if !strings.HasPrefix(firstHead, "Sa") {
		t.Errorf("first column header = %q, want Saturday (Sat/Sa)", firstHead)
	}
	if !strings.Contains(s.Text(), "−$120") || !strings.Contains(s.Text(), "$344") {
		t.Errorf("expected Saturday week totals -$120 and $344, got:\n%s", s.Text())
	}
}

func TestCalendarEdgeDayAndMonthStripFilter(t *testing.T) {
	oct1 := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	nov1 := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	cal := transactions.Calendar{
		Month:     oct1,
		WeekStart: time.Sunday,
		Days: []transactions.DaySum{
			{Day: time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC), Count: 1, Total: kernel.Total{Amount: money.New(-250_00, "USD")}, Spent: kernel.Total{Amount: money.New(250_00, "USD")}, In: kernel.Total{Amount: money.Zero("USD")}},
			{Day: nov1, Count: 4, Total: kernel.Total{Amount: money.New(5520_00, "USD")}, Spent: kernel.Total{Amount: money.Zero("USD")}, In: kernel.Total{Amount: money.New(5520_00, "USD")}},
		},
		Weeks: []transactions.DaySum{
			{Day: nov1, Count: 5, Total: kernel.Total{Amount: money.New(4542_00, "USD")}},
		},
	}
	// Day strip filters out Nov 1 so October's strip only shows October days.
	if got := monthDays(cal); len(got) != 1 || got[0].Day.Month() != time.October {
		t.Fatalf("monthDays leaked edge day: %+v", got)
	}
	api := satCalendarAPI{API: Example(), weekStart: time.Sunday, month: oct1, days: cal.Days, weeks: cal.Weeks}
	s := webuitest.New(t).Open(t, "/transactions", "/transactions?view=calendar&month=2026-10", Page(api), Copy)
	cell := cellOf(t, s, "2026-11-01")
	label, _ := cell.Attr("aria-label")
	if !strings.Contains(label, "4 transactions") || !strings.Contains(label, "$5,520.00") {
		t.Errorf("Nov 1 cell label on October calendar = %q, want 4 transactions and $5,520.00", label)
	}
	if !strings.Contains(s.Text(), "$4,542") {
		t.Errorf("Nov 1 week total on October calendar missing $4,542:\n%s", s.Text())
	}
}

func TestSpanishDayHeadingsAndFutureNoteHaveNoArticle(t *testing.T) {
	before := design.Language()
	design.SetLanguage("es")
	defer design.SetLanguage(before)

	es := i18n.Catalog{Messages: map[string]string{
		"web.transactions.cal.day":        "{day}",
		"web.transactions.note.later.day": "{day}, aún sin contar",
	}}
	esCopy := design.JoinCopy(Copy, es)
	s := webuitest.New(t).Open(t, "/transactions", "/transactions?view=calendar&day=2026-12-15", Page(Example()), esCopy)
	s.WaitFor("day heading", func() bool { return strings.Contains(strings.ReplaceAll(s.Text(), "\u00a0", " "), "15 dic") })
	if plain := strings.ReplaceAll(s.Text(), "\u00a0", " "); strings.Contains(plain, "El 15 dic") {
		t.Errorf("calendar single-day heading prepended article: %s", s.Text())
	}
	jan5 := time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC)
	var got string
	draw := func(ctx context.Context) h.Node {
		got = note(ctx, sheet{look: look{layout: listing, by: transactions.ByDay}, Today: dec(22)}, transactions.Row{Day: jan5, Mark: transactions.MarkLater})
		return h.Div(h.T(got))
	}
	webuitest.New(t).Open(t, "/transactions", "/transactions", func(ctx context.Context, _ *router.Context) h.Node { return draw(ctx) }, esCopy)
	plainGot := strings.ReplaceAll(got, "\u00a0", " ")
	if strings.HasPrefix(plainGot, "El ") {
		t.Errorf("future note prepended article: %q", got)
	}
	if !strings.Contains(plainGot, "5 ene 2027") {
		t.Errorf("future note = %q, want 5 ene 2027", got)
	}
}

func TestCalendarHidesOwnHeadOnlyWhenPageHasMonthSwitch(t *testing.T) {
	hasAttr := func(s *webuitest.Screen) bool {
		els := s.QueryAll("[data-" + design.CalendarDaysAttr + "]")
		if len(els) != 1 {
			return false
		}
		v, ok := els[0].Attr("data-" + design.CalendarNoHeadAttr)
		return ok && v == "true"
	}

	s := openCal(t, "/transactions?view=calendar")
	s.WaitFor("calendar mounted", func() bool { return len(s.QueryAll(`#month button[aria-label="Previous month"]`)) == 1 })
	if !hasAttr(s) {
		t.Error("view=calendar should mark data-" + design.CalendarNoHeadAttr + "=\"true\" so the page switch is the only visible one")
	}
	// Page switch stands outside #month.
	allPrev := s.QueryAll(`button[aria-label="Previous month"]`)
	calPrev := s.QueryAll(`#month button[aria-label="Previous month"]`)
	if len(allPrev)-len(calPrev) != 1 {
		t.Errorf("view=calendar page Previous month buttons = %d, want 1", len(allPrev)-len(calPrev))
	}

	// All dates, year, and custom date ranges have no month switch of the page: calendar keeps its own.
	for _, addr := range []string{
		"/transactions?view=calendar&months=all",
		"/transactions?view=calendar&year=2026",
		"/transactions?view=calendar&from=2026-12-01&to=2026-12-15",
	} {
		s = openCal(t, addr)
		s.WaitFor("calendar mounted at "+addr, func() bool { return len(s.QueryAll(`#month button[aria-label="Previous month"]`)) == 1 })
		if hasAttr(s) {
			t.Errorf("%s should keep calendar head visible (no page month switch)", addr)
		}
		if got := len(s.QueryAll(`button[aria-label="Previous month"]`)); got != 1 {
			t.Errorf("%s Previous month buttons = %d, want 1 (calendar's own)", addr, got)
		}
	}

	// CSS rule is emitted in global stylesheet.
	mux := router.New()
	mux.Handle("/transactions", Page(Example()))
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/transactions?view=calendar")
	compactCSS := strings.ReplaceAll(page.CSS, " ", "")
	if !strings.Contains(compactCSS, `[data-`+design.CalendarNoHeadAttr+`="true"]`) || !strings.Contains(compactCSS, `div:has(>[id$="-month"])`) {
		t.Error("calendar no-head CSS rule not present in global CSS")
	}
}
