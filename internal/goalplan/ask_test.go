// SPDX-License-Identifier: MIT

package goalplan

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalinterest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestWhatIsAskedForReachesTheGoalByItsDay looks at random goals on every day of a year: the amount a
// goal asks for, paid every month, reaches it in a month that begins before its day, and one unit less
// every month does not. The last payment is exactly what is missing, so one unit less in it does not
// reach the goal either.
func TestWhatIsAskedForReachesTheGoalByItsDay(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1, "JPY": 0.0064, "KWD": 3.25})}
	codes := []string{"USD", "EUR", "JPY", "KWD"}
	grew, waited := 0, 0
	for today := date(2026, time.January, 1); today.Year() == 2026; today = today.AddDate(0, 0, 1) {
		for range 12 {
			code := codes[random.IntN(len(codes))]
			some := func(most int64) money.Money { return money.New(random.Int64N(most)+1, code) }
			goal := domain.Goal{TargetAmount: some(10_000_000), TargetDate: today.AddDate(0, 0, random.IntN(4000)+1)}
			goal.CurrentAmount = money.New(random.Int64N(goal.TargetAmount.Amount), code)
			if random.IntN(2) == 0 {
				goal.ExpectedReturnBips = random.IntN(3000) + 1
				grew++
			}
			if random.IntN(3) == 0 { // some of it was set aside this month
				goal.Contributions = []domain.GoalContribution{{Amount: money.New(random.Int64N(goal.CurrentAmount.Amount+1), code), At: dateutil.MonthStart(today)}}
			}
			if random.IntN(4) == 0 {
				goal.PausedUntil = today.AddDate(0, 0, random.IntN(200)+1)
				waited++
			}
			g, err := Of(goal, rates, today)
			if err != nil {
				t.Fatal(err)
			}
			if !g.Known() || g.ByDay == nil {
				t.Fatalf("%+v asks for nothing", g)
			}
			from := g.StartsOn(today)
			months := MonthsLeft(from, goal.TargetDate)

			saver, err := g.Saver(g.ByDay.Amount)
			if err != nil {
				t.Fatal(err)
			}
			balances, reached, err := Path(saver)
			if err != nil || !reached {
				t.Fatalf("%s: %+v never gets there with %v: %v", today.Format(time.DateOnly), goal, g.ByDay, err)
			}
			// A day in the month it starts in, or before that, leaves that one month.
			last := dateutil.AddMonths(from, len(balances)-1)
			if !last.Before(goal.TargetDate) && !last.Equal(from) || int64(len(balances)) > months {
				t.Fatalf("%s: with %v it is reached in %s, after %s: %+v", today.Format(time.DateOnly), g.ByDay, last.Format("2006-01"), goal.TargetDate.Format(time.DateOnly), goal)
			}
			before := saver.Have
			if n := len(balances); n > 1 {
				if before, err = grown(balances[n-2], saver.Growth); err != nil {
					t.Fatal(err)
				}
			}
			if paid := saver.Target - before; paid > 0 && balances[len(balances)-1] != before+paid {
				t.Fatalf("the last payment is not %d, what was missing: %v", paid, balances)
			}
			if g.ByDay.Amount == 0 || g.Aside.Amount >= g.ByDay.Amount {
				continue // growth alone is enough, or this month got more than its part already
			}
			less, err := g.Saver(g.ByDay.Amount - 1)
			if err != nil {
				t.Fatal(err)
			}
			if short, reached, err := Path(less); err != nil || reached && int64(len(short)) <= months {
				t.Fatalf("%s: one unit less than %v is enough too: %+v, %v", today.Format(time.DateOnly), g.ByDay, goal, err)
			}
		}
	}
	if grew < 1000 || waited < 500 {
		t.Errorf("only %d grew and %d waited", grew, waited)
	}
}

// Somebody who sets aside what is asked for in each month, as it is worked out then, has the target
// before the day, and is asked for the same all the time but for one unit.
func TestDoingWhatIsAskedEveryMonth(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 5))
	for start := date(2026, time.January, 1); start.Year() == 2026; start = start.AddDate(0, 0, 1) {
		goal := domain.Goal{TargetAmount: usd(random.Int64N(1_000_000) + 1), TargetDate: start.AddDate(0, 0, random.IntN(1500)+31)}
		goal.CurrentAmount = usd(random.Int64N(goal.TargetAmount.Amount))
		goal.Allocations = []domain.GoalAllocation{{AccountID: "a", Amount: usd(0)}}
		first := of(t, goal, start).Needs.Amount
		for today := start; ; today = dateutil.AddMonths(dateutil.MonthStart(today), 1) {
			g := of(t, goal, today)
			if g.Reached() {
				break
			}
			if !today.Before(goal.TargetDate) {
				t.Fatalf("%s: %v is still missing on the day: %+v", start.Format(time.DateOnly), g.ToGo, goal)
			}
			if g.Needs.Amount > first || g.Needs.Amount < first-1 {
				t.Fatalf("%s: %d was asked for first and now %d", start.Format(time.DateOnly), first, g.Needs.Amount)
			}
			goal = aside(goal, today, g.Needs.Amount)
		}
	}
}

// The example of docs/adr/0002-money.md: $7,500.00 become $80,000.00 in 35 months at 5% a year. The
// first amount is set aside now and the last one 34 months from now, and only what is there by then grows.
func TestTheExampleOfTheStandard(t *testing.T) {
	growth, err := goalinterest.Return(500)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Least(750000, 8000000, 35, growth); err != nil || got != 190184 {
		t.Errorf("with growth it is %d, %v", got, err)
	}
	for each, last := range map[int64]int64{190184: 8000004, 190183: 7999968} {
		// A target out of reach leaves every balance as it is.
		balances, _, err := Path(Saver{Have: 750000, Target: 100_000_000, First: each, Monthly: each, Growth: growth})
		if err != nil || balances[34] != last {
			t.Errorf("%d a month make %d, %v, want %d", each, balances[34], err, last)
		}
	}
	if got, err := Least(750000, 8000000, 35, money.Rate{}); err != nil || got != 207143 {
		t.Errorf("without growth it is %d, %v", got, err)
	}
}

// goal-ask.tsv is what formal/lean/generate/GoalAsk.lean wrote from the definitions that "reaches the
// target in time" and "any smaller one does not" are proved about, using the twelfth-root monthly
// growth factor required by ADR 0002 rule 13.
func TestLeastMatchesTheProvedModel(t *testing.T) {
	for _, line := range lines(t, "goal-ask.tsv") {
		n := numbers(t, line...)
		growth, err := goalinterest.Return(int(n[3]))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Least(n[0], n[1], n[2], growth)
		if err != nil || got != n[4] {
			t.Fatalf("%v: %d, %v", line, got, err)
		}
		if flat, err := Least(n[0], n[1], n[2], money.Rate{}); err != nil || flat != n[5] || flat < got {
			t.Fatalf("%v: %d without growth, %v", line, flat, err)
		}
	}
}

func TestLeast(t *testing.T) {
	for name, c := range map[string]struct {
		have, target, months int64
		growth               money.Rate
		want                 int64
	}{
		"the house of the sample":        {750_000, 8_000_000, 35, money.Rate{}, 207_143},
		"in one month":                   {100, 1000, 1, growth(t, 10), 900},
		"interest on what is there":      {1000, 1210, 2, growth(t, 10), 53},
		"the interest alone":             {1000, 1100, 2, growth(t, 10), 0},
		"there already":                  {1000, 1000, 5, growth(t, 10), 0},
		"nothing yet, a cent":            {0, 1, 5, growth(t, 10), 1},
		"less than nothing":              {-100, 100, 2, growth(t, 10), 100},
		"more than fits after the years": {0, 1 << 62, 1201, growth(t, 50), 1},
	} {
		if got, err := Least(c.have, c.target, c.months, c.growth); err != nil || got != c.want {
			t.Errorf("%s: %d, want %d: %v", name, got, c.want, err)
		}
	}
	if _, err := Least(-1<<62, 1<<62, 1, money.Rate{}); err == nil {
		t.Error("more than fits is missing, and an amount was named")
	}
}
