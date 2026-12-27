// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A weekly budget of $60 becomes $120 on 16 June. A month of it is $260 and then $520, so June allows
// $130 and $260: $390, not the $260 of its first day.
func TestAYearCountsAWeeklyAmountThatChangesDuringAMonth(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	b := domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodWeekly, Limit: money.New(12000, "USD"),
		LimitHistory: map[string]int64{"2026-01-01": 6000, "2026-06-16": 12000}}
	grid, err := BuildAnnualGrid([]domain.Budget{b}, nil, 2026, rates, time.Monday, time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	for month, want := range map[time.Month]int64{time.May: 26000, time.June: 39000, time.July: 52000} {
		if got := grid.Rows[0].Cells[month-1].Plan; got != money.New(want, "USD") {
			t.Errorf("%s allows %v, want %v", month, got, money.New(want, "USD"))
		}
	}
	if want := money.New(5*26000+39000+6*52000, "USD"); grid.GrandPlan != want {
		t.Errorf("the year allows %v, want %v", grid.GrandPlan, want)
	}
}
