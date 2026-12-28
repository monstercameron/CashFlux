// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAnnualProjectionUsesCanonicalGoalCoverageAndUnknownErrors(t *testing.T) {
	now := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	budgets := []domain.Budget{budget("food", 1000)}
	build := BuildAnnual(budgets, nil, []domain.Category{{ID: "c", Name: "Food", Kind: domain.KindExpense}}, 2026, usd(), time.Monday, now)
	goal := domain.Goal{ID: "goal", CategoryID: "c", TargetAmount: money.New(1000, "USD"), CurrentAmount: money.New(100, "USD"), TargetDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Allocations: []domain.GoalAllocation{{Amount: money.New(400, "EUR")}}}
	euros := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	projection := ProjectAnnual(build.Grid, budgets, nil, build.Covers, nil, worked(t, goal, now, euros), now, euros)
	// $1 is lacking in October and has to be there by December 1st: 50 cents in each of the two months, as on Goals.
	if projection.Err != nil || projection.Totals[10] != 50 || projection.PerBudget["food"][10] != 50 || worked(t, goal, now, euros)[0].Part.Amount != 50 {
		t.Fatalf("annual grid lost converted goal reservations: %+v", projection)
	}
	unknown := ProjectAnnual(build.Grid, budgets, nil, build.Covers, nil, worked(t, goal, now, usd()), now, usd())
	if unknown.Err == nil {
		t.Fatal("annual grid presented missing goal FX as a zero spending plan")
	}
}

func worked(t *testing.T, goal domain.Goal, today time.Time, rates currency.Rates) []goalplan.Goal {
	t.Helper()
	all, err := goalplan.All([]domain.Goal{goal}, rates, today)
	if err != nil {
		t.Fatal(err)
	}
	return all
}
