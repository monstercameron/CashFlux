// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

var dollars = currency.Rates{Base: "USD"}

func TestMonthlyNeeded(t *testing.T) {
	aside := func(day string, amount int64) func(*domain.Goal) {
		return func(g *domain.Goal) {
			g.CurrentAmount.Amount += amount
			g.Contributions = append(g.Contributions, domain.GoalContribution{ID: day, At: mustDate(day), Amount: usd(amount)})
		}
	}
	for _, c := range []struct {
		name         string
		today, day   string
		target, have int64
		change       func(*domain.Goal)
		want         int64 // zero when nothing is asked for
	}{
		{"January to December are 12: 1,200 / 12", "2026-01-01", "2027-01-01", 1200_00, 0, nil, 100_00},
		{"3 months, rounded up: 100 / 3 = 33.33", "2026-01-01", "2026-04-01", 100_00, 0, nil, 33_34},
		{"half is there: 600 / 12", "2026-01-01", "2027-01-01", 1200_00, 600_00, nil, 50_00},
		{"January to April are 4: 400 / 4", "2026-01-15", "2026-04-20", 400_00, 0, nil, 100_00},
		// The old rule left the last month out when its day comes before today's: 3 months, 400.00.
		{"March to June are 4, though the 10th comes before the 18th: 1,200 / 4", "2026-03-18", "2026-06-10", 1200_00, 0, nil, 300_00},
		// The old rule shared out what was left after it: 900 / 3 = 300.00 by 10 June, and 900 / 4 = 225.00 by
		// 30 June.
		{"what was set aside this month is a part of it: 1,200 / 4", "2026-03-18", "2026-06-30", 1200_00, 0, aside("2026-03-05", 300_00), 300_00},
		{"what was set aside before it is not: (1,200 - 300) / 4 = 225", "2026-03-18", "2026-06-30", 1200_00, 0, aside("2026-02-28", 300_00), 225_00},
		// The old rule asked for nothing after the day, while the Goals page asked for all that is missing.
		{"the day has passed: 1,200 - 200", "2026-03-18", "2026-02-01", 1200_00, 200_00, nil, 1000_00},
		{"the day is today: 1,200", "2026-03-18", "2026-03-18", 1200_00, 0, nil, 1200_00},
		{"another amount a month does not change it", "2026-01-01", "2027-01-01", 1200_00, 0, func(g *domain.Goal) { g.MonthlyContribution = usd(5_00) }, 100_00},
		{"it has all", "2026-01-01", "2027-01-01", 100_00, 100_00, nil, 0},
		{"it has no day", "2026-01-01", "", 100_00, 0, nil, 0},
		{"it is a habit", "2026-01-01", "2027-01-01", 100_00, 0, func(g *domain.Goal) { g.Kind = domain.GoalKindHabit }, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := goal(c.target, c.have)
			if c.day != "" {
				g.TargetDate = mustDate(c.day)
			}
			if c.change != nil {
				c.change(&g)
			}
			got, ok, err := MonthlyNeeded(g, dollars, mustDate(c.today))
			if err != nil || ok != (c.want > 0) || got.Amount != c.want {
				t.Fatalf("got %v, %v, %v, want %d", got, ok, err, c.want)
			}
			e := EvaluateGoal(g, TaskSummary{}, dollars, mustDate(c.today))
			if e.Err != nil || e.HasMonthlyNeeded != ok || e.MonthlyNeeded != got {
				t.Errorf("the evaluation says %v, %v, %v", e.MonthlyNeeded, e.HasMonthlyNeeded, e.Err)
			}
		})
	}
}

// The evening of 31 March in New York is still March.
func TestMonthlyNeededCountsTheMonthOfThePlace(t *testing.T) {
	g := goal(1200_00, 0)
	g.TargetDate = mustDate("2026-06-30")
	evening := time.Date(2026, time.March, 31, 22, 0, 0, 0, time.FixedZone("New York", -4*60*60))
	if got, _, err := MonthlyNeeded(g, dollars, evening); err != nil || got.Amount != 300_00 {
		t.Errorf("got %v, %v, want 300.00", got, err)
	}
}

// Growth does its part, as on the Goals page. goalplan has the proof of the amount.
func TestMonthlyNeededCountsOnGrowth(t *testing.T) {
	g := goal(1200_00, 0)
	g.TargetDate, g.ExpectedReturnBips = mustDate("2027-01-01"), 700
	plan, err := goalplan.Of(g, dollars, mustDate("2026-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := MonthlyNeeded(g, dollars, mustDate("2026-01-01")); err != nil || got != *plan.ByDay || got.Amount >= 100_00 {
		t.Errorf("got %v, %v, and the plan says %v; without growth it is 100.00", got, err, plan.ByDay)
	}
}

func TestMonthlyNeededInAnotherCurrency(t *testing.T) {
	g := domain.Goal{ID: "g", TargetAmount: money.New(1200, "JPY"), CurrentAmount: money.Zero("JPY"), TargetDate: mustDate("2027-01-01")}
	from := mustDate("2026-01-01")
	// Yen have no rate, and need none among themselves.
	if got, ok, err := MonthlyNeeded(g, dollars, from); err != nil || !ok || got != money.New(100, "JPY") {
		t.Errorf("got %v, %v, %v", got, ok, err)
	}
	g.Allocations = []domain.GoalAllocation{{AccountID: "a", Amount: usd(5)}}
	if _, ok, err := MonthlyNeeded(g, dollars, from); ok || !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("dollars set aside for a goal in yen: %v, %v", ok, err)
	}
	// Nobody knows what it had when the month began.
	g.Allocations, g.Contributions = nil, []domain.GoalContribution{{ID: "c", At: from, Amount: usd(5)}}
	if e := EvaluateGoal(g, TaskSummary{}, dollars, from); !errors.Is(e.Err, currency.ErrUnknownRate) || e.HasMonthlyNeeded || e.Complete {
		t.Errorf("got %+v", e)
	}
}

func TestMonthlyNeededThatDoesNotFit(t *testing.T) {
	g := goal(math.MaxInt64, -1)
	g.TargetDate = mustDate("2027-01-01")
	if _, ok, err := MonthlyNeeded(g, dollars, mustDate("2026-01-01")); ok || !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v, %v", ok, err)
	}
}
