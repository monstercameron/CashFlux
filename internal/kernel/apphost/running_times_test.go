// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// A month or a year that runs is compared with the same days of the one before, on every page: in a tile, in the
// figures for the time before, in the report behind the tile, on Home and by the assistant.
func TestRunningTimesAreComparedAlikeOnEveryPage(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewPCG(28, 12))
	days := []time.Time{c52Day(2026, 12, 28), c52Day(2026, 12, 1), c52Day(2026, 12, 31), c52Day(2026, 3, 31), c52Day(2026, 2, 28), c52Day(2028, 2, 29)}
	for range 4 {
		days = append(days, c52Day(2026, 1, 1).AddDate(0, 0, rnd.IntN(1000)))
	}
	compared := 0
	for _, today := range days {
		e, _ := lateRefunds(t, rnd, today)
		for i := range 25 { // so that all of the year before is on record
			e.addTxn(transactions.Draft{ID: fmt.Sprint("old", i), AccountID: "a", Day: today.AddDate(-2, 0, 30*i), Payee: "Long ago", Amount: c52Money(1000+rnd.Int64N(9000), "USD"), CategoryID: "food"})
		}
		for _, member := range []string{"", "ana", "ben"} {
			e.runningTime(member, studio.ThisMonth, reports.Month, sameDays(today, 1))
			e.runningTime(member, studio.OnPage, reports.Month, sameDays(today, 1))
			e.runningTime(member, studio.ThisYear, reports.Year, sameDays(today, 12))
		}
		compared += e.homeAndAssistant(sameDays(today, 1))
	}
	if compared < len(days) {
		t.Errorf("Home and the assistant compared only %d of %d months", compared, 2*len(days))
	}
}

// sameDays counts by hand which days of the month or the year before are compared with those up to today.
func sameDays(today time.Time, months int) lookback.Period {
	first := c52Day(today.Year()-1, 1, 1)
	if months == 1 {
		first = c52Day(today.Year(), today.Month()-1, 1)
	}
	last := first
	for next := first; (months == 12 || next.Month() == first.Month()) && next.Year() == first.Year(); next = next.AddDate(0, 0, 1) {
		if months == 12 && (next.Month() > today.Month() || next.Month() == today.Month() && next.Day() > today.Day()) || months == 1 && next.Day() > today.Day() {
			break
		}
		last = next
	}
	return lookback.Period{From: first, To: last}
}

func (e *c52Env) runningTime(member string, over studio.Time, kind reports.TimeKind, before lookback.Period) {
	e.t.Helper()
	where := fmt.Sprintf("%s, person %q, %s", e.now.Format(time.DateOnly), member, over)
	page, now := e.inReports(member, reports.Time{Kind: kind})
	_, was := e.inReports(member, reports.Time{Kind: reports.Days, From: before.From, To: before.To})
	comparedWith := func(what string, span *reports.Span) {
		if span == nil || !span.From.Equal(before.From) || !span.To.Equal(before.To) {
			e.t.Errorf("%s, %s: compared with %+v, want %v", where, what, span, before)
		}
	}
	comparedWith("Reports", page.Before)
	same := func(what string, got, want money.Money) {
		if got != want {
			e.t.Errorf("%s, %s: %v, in Reports %v", where, what, got, want)
		}
	}
	show := func(name string) studio.Shown {
		shown, err := e.host.Studio.Preview(e.ctx, studio.Draft{ID: "custom:x", Title: name, Kind: studio.Figure, Time: over, Width: studio.Half,
			Lines: []studio.Line{{Formula: name, Compare: true}}}, studio.View{MemberID: member})
		if err != nil || len(shown.Lines) != 1 {
			e.t.Fatalf("%s, %s: %v, %+v", where, name, err, shown)
		}
		return shown
	}
	for name, want := range now {
		if name == "assistant_spend_mtd" && over == studio.ThisYear {
			continue // it is about the month
		}
		line := show(name).Lines[0]
		same(name, line.Value.Money, want)
		if line.Before == nil {
			e.t.Fatalf("%s, %s is compared with nothing", where, name)
		}
		same(name+" before", line.Before.Money, was[name])
	}
	for name, as := range map[string]string{"report_prev_income": "income", "report_prev_spend": "expense", "report_prev_net": "cashflow_net"} {
		same(name, show(name).Lines[0].Value.Money, was[as])
	}
	if over != studio.ThisYear {
		same("assistant_spend_pace", show("assistant_spend_pace").Lines[0].Value.Money, was["expense"])
		link := show("expense").Link
		behind, _ := e.inReports(member, reports.Time{Kind: reports.Days, From: link.From, To: link.To})
		comparedWith("the report behind the tile", behind.Before)
	}
}

// homeAndAssistant compares what Home and the assistant say of this month with Reports, and says how many of the two
// had something to compare.
func (e *c52Env) homeAndAssistant(before lookback.Period) (compared int) {
	e.t.Helper()
	_, now := e.inReports("", reports.Time{Kind: reports.Month})
	_, was := e.inReports("", reports.Time{Kind: reports.Days, From: before.From, To: before.To})
	want := now["expense"].Amount - was["expense"].Amount
	home, err := e.host.Dashboard.Page(e.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: {}}})
	if err != nil {
		e.t.Fatal(err)
	}
	said, err := e.host.Assistant.Insights(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	check := func(who string, any, more bool, difference money.Money) {
		if !any {
			return
		}
		compared++
		if more != (want > 0) || difference.Amount != max(want, -want) {
			e.t.Errorf("%s, %s: more is %v, by %v, in Reports %d", e.now.Format(time.DateOnly), who, more, difference, want)
		}
	}
	check("Home", home.Tiles.Month.Compared != dashboard.NotCompared, home.Tiles.Month.Compared == dashboard.More, home.Tiles.Month.Difference)
	check("the assistant", said.Month.Compared != assistant.NotCompared, said.Month.Compared == assistant.More, said.Month.Difference)
	if !said.Month.Before.Equal(before.To) {
		e.t.Errorf("%s: the assistant compares with the days up to %v, want %v", e.now.Format(time.DateOnly), said.Month.Before, before.To)
	}
	return compared
}
