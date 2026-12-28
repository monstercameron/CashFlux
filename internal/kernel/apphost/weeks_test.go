// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
)

// finished is what every page says of the months of 2026 before this one, by the page and the month. Budgets, Health and
// the assistant judge a month by the period in which it ended. While that one still runs, it is not finished.
func (w *weeksHome) finished() map[string]string {
	w.t.Helper()
	t, ctx, h, out := w.t, w.ctx, w.h, map[string]string{}
	say := func(where string, what ...any) {
		raw, err := json.Marshal(what)
		must(t, err)
		out[where] = string(raw)
	}
	year := answered(h.Budgets.Year(ctx, 2026, ""))(t)
	for month := time.January; month < w.today().Month(); month++ {
		first, last := utcDay(2026, month, 1), utcDay(2026, month+1, 0)
		page := answered(h.Budgets.Page(ctx, budgets.View{From: first, To: last}))(t)
		for _, line := range page.Budgets {
			if line.Stamp = ""; !line.To.After(last) {
				say(fmt.Sprint("Budgets, ", month), line, page.Planned, page.Spent, page.Unassigned, page.Opening)
			}
		}
		say(fmt.Sprint("Budgets, the end of ", month), answered(h.Budgets.Closing(ctx, first, ""))(t))
		say(fmt.Sprint("Budgets, the year, ", month), year.Months[month-1], year.Budgets[0].Months[month-1])
		report := answered(h.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: first}}))(t)
		say(fmt.Sprint("Reports, ", month), report.In, report.Out, report.Kept, report.Went, report.Answer, report.Checks)
		if _, end := w.paper.around(last); !end.After(w.today()) {
			say(fmt.Sprint("the assistant, ", month), answered(h.Assistant.Answer(ctx, fmt.Sprintf("How did my food budget do in %s?", month)))(t))
		}
		tile := answered(h.Studio.Preview(ctx, studio.Draft{ID: "x", Title: "Spent", Kind: studio.Records, List: studio.List{Of: studio.Transactions, Rows: 10}}, studio.View{From: first, To: last}))(t)
		say(fmt.Sprint("Studio, ", month), tile)
	}
	running, _ := w.paper.around(w.today())
	for _, past := range answered(h.Budgets.Why(ctx, "food", w.today()))(t).Earlier {
		if past.To.Before(running) {
			say("Why, from "+past.From.Format(time.DateOnly), past)
		}
	}
	_, ended := w.paper.around(utcDay(2026, w.today().Month(), 0))
	if health := answered(h.Health.Page(ctx))(t); health.Budgets != nil && health.Budgets.Last && !ended.After(w.today()) {
		say("Health, last month", health.Budgets)
	}
	say("wins", answered(h.Notifications.Wins(ctx))(t))
	if pace := answered(h.Planning.Purchase(ctx, planning.PurchaseTry{}))(t).Pace; pace != nil {
		say("Planning, the months behind the pace", pace.Before, pace.Income, pace.Debts, pace.Months)
	}
	home := answered(h.Dashboard.Page(ctx, dashboard.View{}))(t)
	say("Home, this month against the last one", home.Tiles.Month)
	return out
}

func (w *weeksHome) sameMonths(before map[string]string) {
	w.t.Helper()
	now, listed := w.finished(), 0
	for _, where := range slices.Sorted(maps.Keys(before)) {
		if strings.HasPrefix(where, "Why") {
			if listed++; listed == 1 && now[where] == "" && len(answered(w.h.Budgets.Why(w.ctx, "food", w.today()))(w.t).Earlier) == 6 {
				continue // It lists six periods, and the part of the one that was cut takes the place of the oldest.
			}
		}
		if now[where] != before[where] {
			w.t.Errorf("%s\n%s said\n%s\nand says\n%s", w.did, where, before[where], now[where])
			return
		}
	}
}

// monthlyFood is a household with a budget of 600 dollars a month since January 1 that spends all of it on the 20th. It
// earns 3000 on the 3rd.
func monthlyFood(t *testing.T, period budgets.Period, carry bool, today time.Time) *weeksHome {
	t.Helper()
	w := newWeeksHome(t, utcDay(2026, 1, 1))
	must(t, w.app.PutCategory(domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome}))
	w.add(period, 600_00, carry, 0)
	for month := time.January; month <= today.Month(); month++ {
		for _, day := range []int{3, 20, 27} {
			if at := utcDay(2026, month, day); at.After(today) {
				continue
			} else if w.now = at.Add(12 * time.Hour); day == 3 {
				must(t, w.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("pay", month), AccountID: "chk", CategoryID: "pay", Payee: "Work", Desc: "Pay", Date: at, Amount: money.New(3000_00, "USD")}))
			} else {
				w.spend(at, int64(month)*10_07+int64(day)*17_00)
			}
		}
	}
	w.now = today.Add(12 * time.Hour)
	return w
}

// A budget for every month gets 280 dollars every two weeks in April. When the weeks begin on Monday after that, the
// months before keep 600 dollars, and the budget keeps its new rhythm.
func TestFinishedMonthsKeepTheirRhythmWithOtherWeeks(t *testing.T) {
	for _, carry := range []bool{false, true} {
		for _, period := range []budgets.Period{budgets.Monthly, budgets.TwiceAMonth} {
			w := monthlyFood(t, period, carry, utcDay(2026, 4, 8))
			w.setRhythm(budgets.EveryTwoWeeks, 280_00)
			before := w.finished()
			w.setWeeks(plainWeeks{first: time.Monday})
			w.check(w.h, true)
			w.sameMonths(before)
			if form := answered(w.h.Budgets.Form(w.ctx, "food", w.today()))(t); form.Draft.Period != budgets.EveryTwoWeeks || form.Draft.Amount != dollars(280_00) {
				t.Errorf("the budget has %v %s now", form.Draft.Amount, form.Draft.Period)
			}
		}
	}
}

// After another payday the first days of a new rhythm have its amount, and not that of the one before.
func TestFirstDaysOfARhythmHaveItsAmountWithAnotherPayday(t *testing.T) {
	for _, payday := range []int{16, 17} {
		w := monthlyFood(t, budgets.Monthly, false, utcDay(2026, 4, 1))
		w.setRhythm(budgets.EveryTwoWeeks, 280_00) // Two weeks began on March 22, so April 1 to 4 are 4 days of 14.
		w.now = utcDay(2026, 4, 20).Add(12 * time.Hour)
		w.setWeeks(plainWeeks{first: time.Sunday, payday: utcDay(2026, 4, payday)})
		want := plainLine{From: "2026-04-01", To: "2026-04-04", Base: 80_00, Limit: 80_00, Left: 80_00}
		if is := w.line(w.h, utcDay(2026, 4, 1)); is != want {
			t.Errorf("payday April %d: %+v, want %+v", payday, is, want)
		}
		w.check(w.h, true)
	}
}

// A budget for two weeks that never had another rhythm keeps its finished months as well, with any payday.
func TestTwoWeeksOfFinishedMonthsStayWithAnotherPayday(t *testing.T) {
	for _, day := range []int{1, 2, 3, 9, 20, 30} {
		w := monthlyFood(t, budgets.EveryTwoWeeks, true, utcDay(2026, 4, day))
		w.raise(utcDay(2026, 4, day), 25_00)
		before := w.finished()
		for back := range 5 {
			w.setWeeks(plainWeeks{first: time.Sunday, payday: w.today().AddDate(0, 0, -3*back-1)})
			w.sameMonths(before)
			w.check(w.h, true)
		}
	}
}

// Every change of rhythm, on days that cut a month in different places, then other weeks and paydays, on the same day
// and in the month after. No finished month changes on any page, each period has what a sum on paper gives,
// and Undo leaves the very same records.
func TestEveryRhythmWithOtherWeeks(t *testing.T) {
	t.Parallel()
	for _, was := range allRhythms {
		for _, next := range allRhythms {
			t.Run(fmt.Sprint(was, " to ", next), func(t *testing.T) {
				t.Parallel()
				for _, day := range []int{1, 8, 16, 29} {
					w := monthlyFood(t, was, day != 8, utcDay(2026, 4, day))
					if was != next {
						w.setRhythm(next, 280_00)
					}
					for _, later := range []int{0, 5} {
						w.now = w.now.AddDate(0, 0, later)
						w.everyGrid()
					}
				}
			})
		}
	}
}

// everyGrid changes the weeks in several ways, and undoes each.
func (w *weeksHome) everyGrid() {
	w.t.Helper()
	today, weeks, paper, did := w.today(), w.weeks, *w.paper, w.did
	for _, next := range []plainWeeks{{first: time.Monday}, {first: time.Saturday}, {payday: today}, {payday: today.AddDate(0, 0, -5)}, {payday: today.AddDate(0, 0, -12)}} {
		before, records := w.finished(), dumpNonHistoryTables(w.t, w.ctx, w.app)
		receipt := w.setWeeks(next)
		if w.check(w.h, true) {
			w.sameMonths(before)
		}
		answered(w.h.Kernel.Undo(w.ctx, receipt))(w.t)
		assertTablesEqual(w.t, w.did+"\nand undone", records, dumpNonHistoryTables(w.t, w.ctx, w.app))
		if w.t.Failed() {
			return
		}
		again := paper
		w.weeks, w.paper, w.did = weeks, &again, did
	}
}
