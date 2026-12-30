// SPDX-License-Identifier: MIT

package budgetplan

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestProjectUsesConvertedRemainingWithoutMutation(t *testing.T) {
	goal := domain.Goal{ID: "goal", CategoryID: "food", TargetAmount: usd(1000), CurrentAmount: usd(100), TargetDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Allocations: []domain.GoalAllocation{{AccountID: "foreign", Amount: money.New(400, "EUR")}}}
	before := goal
	before.Allocations = append([]domain.GoalAllocation(nil), goal.Allocations...)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	projection := projected(t, nil, []domain.Goal{goal}, 2026, 10, rates)
	if projection.Error != nil || projection.GoalsByCategory["food"][10] != 100 || projection.GoalsByCategory["food"][11] != 0 {
		t.Fatalf("rate-aware remaining should require $1 in November: %+v", projection)
	}
	if !reflect.DeepEqual(goal, before) {
		t.Fatal("projection normalized and rewrote raw goal money")
	}
	goal.Allocations[0].Amount = money.New(450, "EUR")
	complete := projected(t, nil, []domain.Goal{goal}, 2026, 10, rates)
	if complete.Error != nil || sumMonths(complete.GoalsByCategory["food"]) != 0 {
		t.Fatalf("covered goal still asks for derived contributions: %+v", complete)
	}
}

func TestProjectReportsUnknownCoverageInsteadOfZero(t *testing.T) {
	goal := domain.Goal{ID: "unknown", CategoryID: "food", TargetAmount: usd(1000), CurrentAmount: usd(100), TargetDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Allocations: []domain.GoalAllocation{{Amount: money.New(2000, "EUR")}}}
	projection := projected(t, nil, []domain.Goal{goal}, 2026, 10, usdRates)
	if projection.Error == nil {
		t.Fatal("unknown goal funding became a known zero monthly projection")
	}
	if _, err := projection.PerBudget([]string{"food"}, map[string]map[string]bool{"food": {"food": true}}); err == nil {
		t.Fatal("partial projection was exposed as a complete budget forecast")
	}
}

// An amount a month that a person set is no exception: Goals and Home name the currency too, and no amount.
func TestAGoalThatIsNotKnownAsksForNothingAndSaysSo(t *testing.T) {
	goal := domain.Goal{ID: "explicit", CategoryID: "food", TargetAmount: usd(1000), CurrentAmount: usd(100), MonthlyContribution: usd(100),
		Allocations: []domain.GoalAllocation{{Amount: money.New(200, "JPY")}}}
	if got := projected(t, nil, []domain.Goal{goal}, 2026, 10, usdRates); got.Error == nil || sumMonths(got.GoalsByCategory["food"]) != 0 {
		t.Fatalf("%v, %v; want no amounts and an error", got.GoalsByCategory["food"], got.Error)
	}
	yen := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"JPY": 0.01})}
	if got := projected(t, nil, []domain.Goal{goal}, 2026, 10, yen); got.Error != nil || got.GoalsByCategory["food"][10] != 100 || got.GoalsByCategory["food"][11] != 100 {
		t.Fatalf("with a rate: %v, %v; want 100 in November and December", got.GoalsByCategory["food"], got.Error)
	}
}

// projected is Project for goals as they are saved, on the first day of the month in which it begins.
func projected(t *testing.T, recs []domain.Recurring, goals []domain.Goal, year, fromMonth int, rates currency.Rates) Projection {
	t.Helper()
	return projectedOn(t, recs, goals, year, fromMonth, rates, time.Date(year, time.Month(fromMonth+1), 1, 0, 0, 0, 0, time.UTC))
}

func projectedOn(t *testing.T, recs []domain.Recurring, goals []domain.Goal, year, fromMonth int, rates currency.Rates, today time.Time) Projection {
	t.Helper()
	worked, err := goalplan.All(goals, rates, today)
	if err != nil {
		t.Fatal(err)
	}
	return Project(recs, worked, Counting{}, year, fromMonth, "USD", rates, today)
}
