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
	}{{"over", time.February, 0, 0}, {"future", time.April, 1000, 9000}} {
		in.Period = ViewPeriod{Anchor: time.Date(2026, tc.month, 1, 0, 0, 0, 0, time.UTC), Now: time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)}
		v := EvaluateViewBudget(b, in)
		if v.RestPerDay != tc.perDay || v.Committed.Required.Amount != tc.bill || v.FreeAfterCommitted.Amount != 30000-tc.bill {
			t.Errorf("%s: %d a day, bills %v, free %v; want %d and %d", tc.name, v.RestPerDay, v.Committed.Required, v.FreeAfterCommitted, tc.perDay, tc.bill)
		}
	}
}
