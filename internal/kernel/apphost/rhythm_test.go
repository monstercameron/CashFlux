// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// monthsBefore is what the pages say of the months before July, by the place where they say it.
func monthsBefore(t *testing.T, h *Host) map[string]string {
	t.Helper()
	ctx, out := t.Context(), map[string]string{}
	say := func(where string, what ...any) {
		raw, err := json.Marshal(what)
		if err != nil {
			t.Fatal(err)
		}
		out[where] = string(raw)
	}
	year := answered(h.Budgets.Year(ctx, 2026, ""))(t)
	for month := time.February; month < time.July; month++ {
		day := utcOn(2026, month, 1)
		page := answered(h.Budgets.Page(ctx, budgets.View{From: day, To: utcOn(2026, month+1, 0)}))(t)
		for i := range page.Budgets {
			page.Budgets[i].Stamp = ""
		}
		say(fmt.Sprint("the page of ", month), page.Budgets, page.Planned, page.Spent, page.Unassigned, page.Opening)
		say(fmt.Sprint("the end of ", month), answered(h.Budgets.Closing(ctx, day, ""))(t))
		say(fmt.Sprint(month, " in the year"), year.Months[month-1], year.Budgets[0].Months[month-1])
	}
	why := answered(h.Budgets.Why(ctx, "food", time.Time{}))(t)
	for _, past := range why.Earlier { // The last six periods: a new one pushes January out.
		if past.From.Month() > time.January && past.To.Before(utcOn(2026, 7, 1)) {
			say("Why of "+past.From.Format(time.DateOnly), past)
		}
	}
	return out
}

// A budget that starts again in another rhythm keeps the amounts and the rhythm of the months before, as its form
// says. That holds after a second change, after a backup is read, and Undo brings back the very same record.
func TestAnotherRhythmKeepsThePast(t *testing.T) {
	const july = "2026-07-01"
	for _, method := range []budgets.Method{budgets.Simple, budgets.Envelope} {
		for _, to := range []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks, budgets.TwiceAMonth, budgets.Quarterly, budgets.Yearly} {
			t.Run(fmt.Sprint(method, " to ", to), func(t *testing.T) {
				ctx, h := t.Context(), firstMonth(t, utcOn(2026, 1, 1), utcOn(2026, 7, 14))
				answered(h.Budgets.SetMethod(ctx, method))(t)
				before, first := monthsBefore(t, h), storedFood(t, h)
				change := func(period budgets.Period, minor int64) kernel.Receipt {
					form := answered(h.Budgets.Form(ctx, "food", time.Time{}))(t)
					form.Draft.Period, form.Draft.Amount = period, money.New(minor, "USD")
					receipt := answered(h.Budgets.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}))(t)
					for where, was := range before {
						if is := monthsBefore(t, h)[where]; is != was {
							t.Fatalf("%s after the change to %v said\n%s\nand says\n%s", where, period, was, is)
						}
					}
					if form = answered(h.Budgets.Form(ctx, "food", time.Time{}))(t); form.Draft.Period != period || form.Draft.Amount != money.New(minor, "USD") {
						t.Fatalf("the form has %v %v", form.Draft.Amount, form.Draft.Period)
					}
					return receipt
				}
				receipt := change(to, 210_00)
				again := storedFood(t, h)
				if again.PeriodHistory[july] == "" && again.PeriodHistory["2026-07-12"] == "" && again.PeriodHistory["2026-07-05"] == "" || again.Period != domain.Period(to) {
					t.Errorf("the budget has the rhythm %v since %v", again.Period, again.PeriodHistory)
				}
				second := change(budgets.Monthly, 880_00)
				for _, r := range []kernel.Receipt{second, receipt} {
					answered(h.Kernel.Undo(ctx, r))(t)
				}
				if undone := storedFood(t, h); fmt.Sprint(undone) != fmt.Sprint(first) {
					t.Errorf("after Undo the budget is\n%+v, want\n%+v", undone, first)
				}
				raw, err := store.Export(store.Dataset{Budgets: []domain.Budget{again}})
				if err != nil {
					t.Fatal(err)
				}
				read, err := store.Import(raw)
				if err != nil || fmt.Sprint(read.Budgets[0].PeriodHistory) != fmt.Sprint(again.PeriodHistory) {
					t.Errorf("a backup gives back %v, %v, want %v", read.Budgets, err, again.PeriodHistory)
				}
			})
		}
	}
}

func storedFood(t *testing.T, h *Host) domain.Budget {
	t.Helper()
	return answered(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Budget, error) { return kernel.Require(r, kernel.Budgets, "food") }))(t)
}
