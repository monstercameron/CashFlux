// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNegativeRolloverLimitIsOverAndUnstartedPaceIsZero(t *testing.T) {
	limit := money.New(-187000, "USD")
	spent := money.Zero("USD")
	if got := classify(spent, limit, DefaultNearThreshold); got != StateOver {
		t.Fatalf("classify(0, -$1870) = %q, want %q", got, StateOver)
	}
	if got := percent(spent, limit); got != 100 {
		t.Fatalf("percent(0, -$1870) = %d, want 100", got)
	}
	// Unstarted month must not predict overspending (#39).
	start := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.November, 29, 0, 0, 0, 0, time.UTC)
	st := Status{Budget: domain.Budget{ID: "b1"}, Spent: spent, Limit: limit, Remaining: limit, State: StateOver}
	pace := ProjectBudgetPace(st, money.Zero("USD"), money.Zero("USD"), 0, start, end, now)
	if pace.OverBy.Amount != 0 || !pace.OnTrack {
		t.Fatalf("unstarted period pace = %+v, want OverBy=0 and OnTrack=true", pace)
	}
}

func TestSavingBudgetIgnoresOrdinaryExpenses(t *testing.T) {
	start := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	b := domain.Budget{ID: "sav-hoa", CategoryID: "hoa", Period: domain.PeriodMonthly, Limit: money.New(100, "USD"), Direction: domain.DirectionSave}
	bill := domain.Transaction{ID: "tx1", CategoryID: "hoa", Date: start.AddDate(0, 0, 2), Amount: money.New(-38000, "USD")}
	st, err := Evaluate(b, []domain.Transaction{bill}, start, end, currency.Rates{Base: "USD"}, DefaultNearThreshold)
	if err != nil {
		t.Fatal(err)
	}
	if st.Spent.Amount != 0 || st.State != StateOver {
		t.Fatalf("ordinary expense counted as saving: %+v", st)
	}
}

func TestAnnualGridTelescopesExactYearlyTotal(t *testing.T) {
	b := domain.Budget{ID: "yr", Name: "Annual insurance", CategoryID: "ins", Period: domain.PeriodYearly, Limit: money.New(100000, "USD")}
	grid, err := BuildAnnualGrid([]domain.Budget{b}, nil, 2026, currency.Rates{Base: "USD"}, time.Monday, time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	if grid.GrandPlan.Amount != 100000 || grid.Rows[0].PlanTotal.Amount != 100000 {
		t.Fatalf("GrandPlan=%d RowPlan=%d, want exact 100000", grid.GrandPlan.Amount, grid.Rows[0].PlanTotal.Amount)
	}
}
