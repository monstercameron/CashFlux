// SPDX-License-Identifier: MIT

package budgetplan

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A year plan asked anew each month as if nothing had been saved since: $1,200 by the end of December
// came to more than $3,000 from June on, and an amount a month went on after the goal was reached (#731).
func TestAGoalNeverGetsMoreThanItLacks(t *testing.T) {
	december := time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)
	goal := func(change func(*domain.Goal)) domain.Goal {
		g := domain.Goal{ID: "g", CategoryID: "food", TargetAmount: usd(1200_00), CurrentAmount: usd(0), TargetDate: december}
		if change != nil {
			change(&g)
		}
		return g
	}
	for name, c := range map[string]struct {
		goal domain.Goal
		want MonthAmounts
	}{
		// $1,200 in seven months, rounded up to the cent; the last month gets what is left.
		"by its day":             {goal(nil), MonthAmounts{5: 171_43, 171_43, 171_43, 171_43, 171_43, 171_43, 171_42}},
		"with an amount a month": {goal(func(g *domain.Goal) { g.MonthlyContribution = usd(500_00) }), MonthAmounts{5: 500_00, 500_00, 200_00}},
		"some of June is there": {goal(func(g *domain.Goal) {
			g.CurrentAmount, g.MonthlyContribution = usd(100_00), usd(500_00)
			g.Contributions = []domain.GoalContribution{{ID: "c", Amount: usd(100_00), At: time.Date(2026, time.June, 3, 0, 0, 0, 0, time.UTC)}}
		}), MonthAmounts{5: 500_00, 500_00, 200_00}},
		"paused until August 15th": {goal(func(g *domain.Goal) { g.PausedUntil = time.Date(2026, time.August, 15, 0, 0, 0, 0, time.UTC) }),
			MonthAmounts{7: 240_00, 240_00, 240_00, 240_00, 240_00}},
		"paused into the next year": {goal(func(g *domain.Goal) { g.PausedUntil = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC) }), MonthAmounts{}},
		"its day has passed":        {goal(func(g *domain.Goal) { g.TargetDate = time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC) }), MonthAmounts{5: 1200_00}},
		"no end in sight":           {goal(func(g *domain.Goal) { g.TargetAmount, g.MonthlyContribution = usd(0), usd(10_00) }), MonthAmounts{5: 10_00, 10_00, 10_00, 10_00, 10_00, 10_00, 10_00}},
	} {
		got := ProjectWithGoalRates(nil, []domain.Goal{c.goal}, 2026, 5, "USD", currency.Rates{Base: "USD"})
		if got.Error != nil || got.GoalsByCategory["food"] != c.want {
			t.Errorf("%s: %v, %v; want %v", name, got.GoalsByCategory["food"], got.Error, c.want)
		}
	}
}

func TestWhatAYearBringsIsWhatIsLacking(t *testing.T) {
	random := rand.New(rand.NewPCG(12, 31))
	for range 2000 {
		target := 1 + random.Int64N(1_000_000)
		has := random.Int64N(target)
		day := time.Date(2026, time.Month(1+random.IntN(12)), 1+random.IntN(28), 0, 0, 0, 0, time.UTC)
		g := domain.Goal{ID: "g", CategoryID: "food", TargetAmount: usd(target), CurrentAmount: money.New(has, "USD"), TargetDate: day}
		from := random.IntN(12)
		got := ProjectWithGoalRates(nil, []domain.Goal{g}, 2026, from, "USD", currency.Rates{Base: "USD"})
		if got.Error != nil || sumMonths(got.GoalsByCategory["food"]) != target-has {
			t.Fatalf("%d is lacking and the year from month %d brings %v (%v)", target-has, from, got.GoalsByCategory["food"], got.Error)
		}
	}
}
