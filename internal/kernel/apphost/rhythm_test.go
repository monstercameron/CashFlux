// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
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

// way is one way to change the budget for food for good, on the page of a day.
type way struct {
	name string
	to   budgets.Period // empty for a new amount
	do   func(context.Context, *Host, time.Time) (kernel.Receipt, error)
}

// waysToChange are all of them: an amount from each place that gives one, another category, and each rhythm.
func waysToChange(rhythms []budgets.Period) []way {
	form := func(change func(*budgets.Draft)) func(context.Context, *Host, time.Time) (kernel.Receipt, error) {
		return func(ctx context.Context, h *Host, day time.Time) (kernel.Receipt, error) {
			form, err := h.Budgets.Form(ctx, "food", day)
			if err != nil {
				return kernel.Receipt{}, err
			}
			change(&form.Draft)
			return h.Budgets.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
		}
	}
	ways := []way{
		{name: "form", do: form(func(d *budgets.Draft) { d.Amount.Amount += 70_00 })},
		{name: "raise", do: func(ctx context.Context, h *Host, day time.Time) (kernel.Receipt, error) {
			form, err := h.Budgets.Form(ctx, "food", day)
			if err != nil {
				return kernel.Receipt{}, err
			}
			return h.Budgets.Raise(ctx, budgets.Raise{ID: "food", Stamp: form.Stamp, Day: day, Amount: money.New(70_00, "USD"), ForGood: true})
		}},
		{name: "adjust all", do: func(ctx context.Context, h *Host, day time.Time) (kernel.Receipt, error) {
			change := budgets.Adjustment{Day: day, Hundredths: 1000, ForGood: true}
			preview, err := h.Budgets.AdjustPreview(ctx, change)
			if err != nil {
				return kernel.Receipt{}, err
			}
			change.Stamps = preview.Stamps
			done, err := h.Budgets.AdjustAll(ctx, change)
			return done.Receipt, err
		}},
		{name: "plan", do: func(ctx context.Context, h *Host, day time.Time) (kernel.Receipt, error) {
			form, err := h.Budgets.Form(ctx, "food", day)
			if err != nil {
				return kernel.Receipt{}, err
			}
			form.Draft.Amount.Amount += 70_00
			return h.Budgets.SavePlan(ctx, budgets.Plan{Day: day, Changes: []budgets.Change{{ID: "food", Stamp: form.Stamp, Amount: form.Draft.Amount}}})
		}},
		{name: "count another category", do: form(func(d *budgets.Draft) { d.CategoryIDs = append(d.CategoryIDs, "fun") })},
	}
	for _, to := range rhythms {
		ways = append(ways, way{name: "form, to " + string(to), to: to, do: form(func(d *budgets.Draft) { d.Period, d.Amount.Amount = to, 360_00 })})
	}
	return ways
}

// A change holds from the page on which a person makes it: that of a month that is over, of the running one or of one
// that is to come. Whatever is changed, and in whatever way, the months before keep what was planned for them. Only an
// amount for a quarter or a year holds for all of it.
func TestAChangeHoldsFromItsPageOn(t *testing.T) {
	rhythms := []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks, budgets.TwiceAMonth, budgets.Monthly, budgets.Quarterly, budgets.Yearly}
	ways := waysToChange(rhythms)
	for _, was := range rhythms {
		for _, day := range []time.Time{utcOn(2026, 5, 1), utcOn(2026, 7, 14), utcOn(2026, 9, 1)} {
			t.Run(fmt.Sprint(was, " on the page of ", day.Month()), func(t *testing.T) {
				ctx, h := t.Context(), firstMonth(t, utcOn(2026, 1, 1), utcOn(2026, 7, 14))
				edited(t, h.Kernel, func(tx *kernel.Tx) error {
					b, err := kernel.Require(tx, kernel.Budgets, "food")
					if err != nil {
						return err
					}
					b.Period = domain.Period(was)
					if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense}); err != nil {
						return err
					}
					return kernel.Put(tx, kernel.Budgets, b)
				})
				planned := func() (out []string) {
					for month := time.February; month < day.Month(); month++ {
						page := answered(h.Budgets.Page(ctx, budgets.View{From: utcOn(2026, month, 1), To: utcOn(2026, month+1, 0)}))(t)
						out = append(out, fmt.Sprint(month, " has ", page.Planned.Amount, " and the period from ", page.Budgets[0].From.Format(time.DateOnly)))
					}
					return out
				}
				before, stored := planned(), fmt.Sprint(storedFood(t, h))
				for _, way := range ways {
					if way.to == was {
						continue
					}
					receipt := answered(way.do(ctx, h, day))(t)
					kept := len(before)
					if way.to == "" { // An amount holds for all of a quarter or a year.
						switch was {
						case budgets.Quarterly:
							kept -= (int(day.Month()) - 1) % 3
						case budgets.Yearly:
							kept = 0
						}
					}
					if is := planned(); !slices.Equal(is[:kept], before[:kept]) {
						t.Errorf("%s: before the page of %v\n%v, and it was\n%v", way.name, day.Month(), is[:kept], before[:kept])
					}
					answered(h.Kernel.Undo(ctx, receipt))(t)
					if is := fmt.Sprint(storedFood(t, h)); is != stored {
						t.Fatalf("%s: after Undo the budget is\n%s, want\n%s", way.name, is, stored)
					}
				}
			})
		}
	}
}

// $70 a week come to $303.33 in April. Somebody tries every other rhythm on April 8 and takes the week back: the page
// says the same again, and the budget is the same record. One that an older version saved says by then by which weeks it
// counts, which are those that it had.
func TestAnotherRhythmAndBackChangesNothing(t *testing.T) {
	for _, older := range []bool{false, true} {
		t.Run(fmt.Sprint("of an older version ", older), func(t *testing.T) { rhythmAndBack(t, older) })
	}
}

func rhythmAndBack(t *testing.T, older bool) {
	weeks := budgeting.Grid{WeekStart: time.Sunday}
	ctx, h := t.Context(), firstMonth(t, utcOn(2026, 1, 1), utcOn(2026, 4, 8))
	change := func(period budgets.Period, minor int64) {
		form := answered(h.Budgets.Form(ctx, "food", time.Time{}))(t)
		form.Draft.Period, form.Draft.Amount = period, money.New(minor, "USD")
		answered(h.Budgets.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}))(t)
	}
	page := func() budgets.Page {
		return answered(h.Budgets.Page(ctx, budgets.View{From: utcOn(2026, 4, 1), To: utcOn(2026, 4, 30)}))(t)
	}
	edited(t, h.Kernel, func(tx *kernel.Tx) error {
		b, err := kernel.Require(tx, kernel.Budgets, "food")
		if err != nil {
			return err
		}
		b.Period, b.Limit, b.LimitHistory = domain.PeriodWeekly, money.New(70_00, "USD"), map[string]int64{"2026-01-01": 70_00}
		if !older {
			b = budgeting.WithGrid(b, weeks)
		}
		return kernel.Put(tx, kernel.Budgets, b)
	})
	was, planned := fmt.Sprint(budgeting.WithGrid(storedFood(t, h), weeks)), page().Planned.Amount
	if planned != money.New(303_33, "USD") {
		t.Fatalf("April has %v", planned)
	}
	for _, to := range []budgets.Period{budgets.EveryTwoWeeks, budgets.TwiceAMonth, budgets.Monthly, budgets.Quarterly, budgets.Yearly} {
		change(to, 300_00)
		change(budgets.Weekly, 70_00)
		if is := page().Planned.Amount; is != planned || fmt.Sprint(storedFood(t, h)) != was {
			t.Errorf("after %s and back April has %v:\n%+v\nand it was\n%s", to, is, storedFood(t, h), was)
		}
	}
}
