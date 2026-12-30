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

// On 27 December $40 is spent. The $25 that is dated the 29th, and the $10 of 2027, are not spent yet.
func TestAYearLeavesOutPaymentsDatedAfterToday(t *testing.T) {
	spent := func(id string, day time.Time, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", CategoryID: "food", Date: day, Amount: money.New(-amount, "USD")}
	}
	december := func(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) }
	ledger := NewNettedLedger([]domain.Transaction{spent("a", december(27), 4000), spent("b", december(29), 2500), spent("c", december(32), 1000)})
	b := domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(5000, "USD")}
	for _, tt := range []struct {
		year int
		now  time.Time
		want int64
	}{{2026, december(27).Add(20 * time.Hour), 4000}, {2026, december(29), 6500}, {2027, december(27), 0}, {2027, december(32), 1000}} {
		grid, err := BuildAnnualGrid([]domain.Budget{b}, ledger, tt.year, currency.Rates{Base: "USD"}, time.Monday, tt.now, nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := money.New(tt.want, "USD"); grid.GrandActual != want || grid.Rows[0].ActualTotal != want {
			t.Errorf("%d on %s: spent %v, the budget %v, want %v", tt.year, tt.now.Format(time.DateOnly), grid.GrandActual, grid.Rows[0].ActualTotal, want)
		}
	}
}
