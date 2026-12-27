// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// saved fails the test when a change was refused.
func saved(t *testing.T) func(kernel.Receipt, error) {
	return func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

// 1 April 2026 is a Wednesday, so its week and its pair of weeks begin in March. On 25 March somebody plans
// April in each of the ways there are. March, its line in the year and the week that runs keep every figure.
// The new amount counts from 5 April and the page of April shows it.
func TestAPlanForNextMonthLeavesThisMonthAlone(t *testing.T) {
	april := date(time.April, 1)
	edit := func(t *testing.T, api budgets.API) {
		f := form(t, api, "b", april)
		f.Draft.Amount, f.Draft.Day = usd(25000), april
		saved(t)(api.Edit(t.Context(), budgets.Edit{Draft: f.Draft, Stamp: f.Stamp}))
	}
	ways := map[string]func(*testing.T, budgets.API){
		"form": edit,
		"plan everything": func(t *testing.T, api budgets.API) {
			got := propose(t, api, budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"b": usd(25000)}})
			saved(t)(api.SavePlan(t.Context(), got.Plan))
			if again := propose(t, api, budgets.PlanAsk{Day: april}); !reflect.DeepEqual(again.Total, page(t, api, monthView(time.April, "")).Planned) || len(again.Plan.Changes) != 0 {
				t.Errorf("planned again: %+v", again)
			}
		},
		"all at once": func(t *testing.T, api budgets.API) {
			ask := budgets.Adjustment{Day: april, Hundredths: 10000, ForGood: true, Stamps: map[string]kernel.Stamp{"b": form(t, api, "b", april).Stamp}}
			for range 2 { // At most twice the amount each time: 200, then with 25% on top 250.
				if _, err := api.AdjustAll(t.Context(), ask); err != nil {
					t.Fatal(err)
				}
				ask.Hundredths, ask.Stamps = 2500, map[string]kernel.Stamp{"b": form(t, api, "b", april).Stamp}
			}
		},
		"raise": func(t *testing.T, api budgets.API) {
			f := form(t, api, "b", april)
			saved(t)(api.Raise(t.Context(), budgets.Raise{ID: "b", Stamp: f.Stamp, Day: april, Amount: usd(15000), ForGood: true}))
		},
	}
	for name, plan := range ways {
		for _, period := range []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly} {
			t.Run(name+"/"+string(period), func(t *testing.T) {
				b := limit("b", 10000)
				b.Period = period
				f, api := small(t, b)
				f.Clock.Set(date(time.March, 25))
				figures := func() []any {
					march := page(t, api, monthView(time.March, ""))
					year, err := api.Year(t.Context(), 2026, "")
					if err != nil {
						t.Fatal(err)
					}
					why, err := api.Why(t.Context(), "b", date(time.March, 25))
					if err != nil {
						t.Fatal(err)
					}
					shown := line(t, march, "b")
					shown.Stamp, why.Line.Stamp = "", "" // Every change of a record renews it.
					return []any{march.Planned, march.Unassigned, shown, year.Months[:3], why.Line}
				}
				before := figures()
				plan(t, api)
				if after := figures(); !reflect.DeepEqual(before, after) {
					t.Errorf("March was\n%+v\nand is\n%+v", before, after)
				}
				if got := line(t, page(t, api, monthView(time.April, "")), "b"); got.Limit != usd(25000) || got.From.Before(april) {
					t.Errorf("April: %v from %s, want $250.00", got.Limit, got.From.Format(time.DateOnly))
				}
				if got := form(t, api, "b", april); got.Amount != usd(25000) || got.CountsFrom.Before(april) {
					t.Errorf("the form of April: %v from %s", got.Amount, got.CountsFrom)
				}
				if got := form(t, api, "b", date(time.March, 25)); got.Amount != usd(10000) {
					t.Errorf("the form of March: %v", got.Amount)
				}
			})
		}
	}
}

// On 2 April the week that began on 29 March runs. A new amount holds at once, March keeps its figures, and
// the form says so.
func TestANewAmountHoldsInTheWeekThatRuns(t *testing.T) {
	b := limit("b", 10000)
	b.Period = domain.PeriodWeekly
	f, api := small(t, b)
	f.Clock.Set(date(time.April, 2))
	march := page(t, api, monthView(time.March, "")).Planned
	open := form(t, api, "b", date(time.April, 2))
	if !open.CountsFrom.Equal(date(time.April, 2)) {
		t.Errorf("counts from %s", open.CountsFrom)
	}
	open.Draft.Amount = usd(4000)
	saved(t)(api.Edit(t.Context(), budgets.Edit{Draft: open.Draft, Stamp: open.Stamp}))
	if got := line(t, page(t, api, monthView(time.April, "")), "b"); got.Limit != usd(4000) {
		t.Errorf("the week that runs allows %v", got.Limit)
	}
	if got := page(t, api, monthView(time.March, "")).Planned; !reflect.DeepEqual(got, march) {
		t.Errorf("March planned %v, was %v", got, march)
	}
	f.Clock.Set(date(time.April, 8))
	if got := line(t, page(t, api, monthView(time.April, "")), "b"); got.Limit != usd(4000) {
		t.Errorf("the week after allows %v", got.Limit)
	}
}

// A weekly budget that is added for April in March is no part of March. One added on 2 April works at once.
func TestAWeeklyBudgetForNextMonthBeginsInIt(t *testing.T) {
	for _, tt := range []struct{ now, day, begins time.Time }{
		{date(time.March, 25), date(time.April, 1), date(time.April, 5)},
		{date(time.April, 2), date(time.April, 2), date(time.March, 29)},
	} {
		f, api := small(t)
		f.Clock.Set(tt.now)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
		if _, err := api.Add(t.Context(), budgets.Draft{ID: "b", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"food"}, Period: budgets.Weekly, Amount: usd(10000), Day: tt.day}); err != nil {
			t.Fatal(err)
		}
		if got := stored(t, f, "b"); !got.EffectiveFrom.Equal(tt.begins) {
			t.Errorf("added on %s: begins on %s, want %s", tt.now, got.EffectiveFrom, tt.begins)
		}
	}
}
