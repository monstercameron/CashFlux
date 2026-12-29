// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A month that has not begun is spread over its own days, and one that is over owes nothing.
func TestViewBudgetOutsideTheCurrentPeriod(t *testing.T) {
	b := domain.Budget{ID: "home", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(30000, "USD")}
	in := ViewInput{
		Base: "USD", Rates: currency.Rates{Base: "USD"},
		Recurring: []domain.Recurring{{ID: "rent", CategoryID: "home", Amount: money.New(-9000, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)}},
	}
	for _, tc := range []struct {
		name         string
		month        time.Month
		perDay, bill int64
	}{
		{"over", time.February, 0, 0},
		// April has 30 days and a 9000 bill, so what is free is (30000 - 9000) / 30 = 700 a day.
		{"future", time.April, 700, 9000},
	} {
		in.Period = ViewPeriod{Anchor: time.Date(2026, tc.month, 1, 0, 0, 0, 0, time.UTC), Now: time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)}
		v := EvaluateViewBudget(b, in)
		if v.RestPerDay != tc.perDay || v.Committed.Required.Amount != tc.bill || v.FreeAfterCommitted.Amount != 30000-tc.bill {
			t.Errorf("%s: %d a day, bills %v, free %v; want %d and %d", tc.name, v.RestPerDay, v.Committed.Required, v.FreeAfterCommitted, tc.perDay, tc.bill)
		}
	}
}

func TestABudgetIsMeasuredFromTheDayItBegan(t *testing.T) {
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	view := ViewPeriod{Anchor: day(3, 1), Now: day(5, 4), WeekStart: time.Monday}
	for _, c := range []struct {
		begins, at time.Time
		ok         bool
	}{
		{time.Time{}, day(3, 1), true}, {day(2, 1), day(3, 1), true}, {day(3, 1), day(3, 1), true},
		{day(3, 23), day(3, 23), true}, {day(3, 31).Add(9 * time.Hour), day(3, 31), true}, {day(4, 1), day(4, 1), false},
	} {
		at, ok := view.For(domain.Budget{EffectiveFrom: c.begins}, day(4, 1))
		if ok != c.ok || !at.Anchor.Equal(c.at) || !at.Now.Equal(view.Now) || at.WeekStart != view.WeekStart {
			t.Errorf("a budget from %v is measured at %+v, %v", c.begins, at, ok)
		}
		if begun := !c.begins.After(view.Anchor); view.Begun(domain.Budget{EffectiveFrom: c.begins}) != begun {
			t.Errorf("a budget from %v has begun: %v", c.begins, !begun)
		}
	}
}
