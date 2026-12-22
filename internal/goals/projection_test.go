// SPDX-License-Identifier: MIT

package goals

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestProjectWithGrowth(t *testing.T) {
	from := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)

	t.Run("already at target is zero months", func(t *testing.T) {
		p := ProjectWithGrowth(100000, 100000, 5000, 700, from)
		if !p.Reachable || p.Months != 0 {
			t.Fatalf("got %+v, want reachable in 0 months", p)
		}
	})

	t.Run("no growth: pure contribution pace", func(t *testing.T) {
		// $1,200 at $100 a month is twelve amounts. The first is saved in July, so the last one is
		// in June, as Project says for the same goal.
		p := ProjectWithGrowth(0, 120000, 10000, 0, from)
		g := domain.Goal{TargetAmount: money.New(120000, "USD"), CurrentAmount: money.New(0, "USD")}
		plain, ok, err := Project(g, money.New(10000, "USD"), from)
		if err != nil || !ok {
			t.Fatal(plain, ok, err)
		}
		if !p.Reachable || p.Months != 11 || !p.Date.Equal(plain) {
			t.Errorf("got %+v, want 11 months and %v", p, plain)
		}
	})

	t.Run("growth reaches the target sooner than no-growth", func(t *testing.T) {
		// A long-horizon goal where compounding matters: $10k now, $500k target,
		// $1000/mo, 7% APR. It must be reachable, and reach sooner than 0% would.
		p := ProjectWithGrowth(1_000_000, 50_000_000, 100_000, 700, from)
		if !p.Reachable {
			t.Fatalf("expected reachable, got %+v", p)
		}
		if p.MonthsNoGrowth <= p.Months {
			t.Errorf("growth (%d mo) should beat no-growth (%d mo)", p.Months, p.MonthsNoGrowth)
		}
	})

	t.Run("no contribution and no growth under target is unreachable", func(t *testing.T) {
		p := ProjectWithGrowth(1000, 100000, 0, 0, from)
		if p.Reachable {
			t.Errorf("expected unreachable, got %+v", p)
		}
	})

	t.Run("growth alone (no contribution) can still reach", func(t *testing.T) {
		// $100k at 10% APR with no contribution reaches $110k within ~12 months.
		p := ProjectWithGrowth(10_000_000, 11_000_000, 0, 1000, from)
		if !p.Reachable {
			t.Fatalf("growth alone should reach, got %+v", p)
		}
		if p.Months <= 0 || p.Months > 14 {
			t.Errorf("months = %d, want ~12", p.Months)
		}
	})
}

func saving(target, saved, monthly int64) domain.Goal {
	return domain.Goal{ID: "g", Kind: domain.GoalKindFinancial, TargetAmount: money.New(target, "USD"),
		CurrentAmount: money.New(saved, "USD"), MonthlyContribution: money.New(monthly, "USD")}
}

// Two amounts of a goal begun on 31 January are saved in January and February, not in March.
func TestAGoalFinishesInAShortMonth(t *testing.T) {
	now := time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC)
	want := time.Date(2026, time.February, 28, 0, 0, 0, 0, time.UTC)
	g := saving(200_000, 0, 100_000)
	if got, ok, err := Project(g, g.MonthlyContribution, now); err != nil || !ok || !got.Equal(want) {
		t.Errorf("Project: %v %v %v, want %v", got, ok, err, want)
	}
	e := EvaluateGoal(g, TaskSummary{}, currency.Rates{Base: "USD"}, now)
	if got, ok, err := e.Project(g, g.MonthlyContribution, now); err != nil || !ok || !got.Equal(want) {
		t.Errorf("Evaluation.Project: %v %v %v, want %v", got, ok, err, want)
	}
	if got := ProjectWithGrowth(0, 200_000, 100_000, 100, now).Date; !got.Equal(want) {
		t.Errorf("ProjectWithGrowth: %v, want %v", got, want)
	}
	if got := PausedUntilFrom(now, 1); !got.Equal(want) {
		t.Errorf("a pause of one month ends %v, want %v", got, want)
	}
}

func TestProjectWithYield(t *testing.T) {
	now := time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	g := saving(5_000_000, 1_000_000, 50_000)
	e := EvaluateGoal(g, TaskSummary{}, rates, now)

	p, date, ok, err := e.ProjectWithYield(g, g.MonthlyContribution, 4.5, now)
	if err != nil || !ok || !date.Equal(now.AddDate(0, p.Months, 0)) || p.InterestMinor <= 0 {
		t.Fatalf("%+v on %v: %v %v", p, date, ok, err)
	}
	// Without a yield it is the plain projection.
	plain, _, _ := e.Project(g, g.MonthlyContribution, now)
	if _, none, ok, err := e.ProjectWithYield(g, g.MonthlyContribution, 0, now); err != nil || !ok || !none.Equal(plain) {
		t.Errorf("without a yield %v, want %v (%v %v)", none, plain, ok, err)
	}
	// Nothing is saved during a pause.
	g.PausedUntil = now.AddDate(0, 6, 0)
	if _, later, ok, err := e.ProjectWithYield(g, g.MonthlyContribution, 4.5, now); err != nil || !ok || !later.Equal(date.AddDate(0, 6, 0)) {
		t.Errorf("after a pause of six months %v, want six months after %v (%v %v)", later, date, ok, err)
	}
	if _, _, ok, err := e.ProjectWithYield(g, money.New(1, "EUR"), 4.5, now); ok || err == nil {
		t.Error("an amount in another currency was accepted")
	}
	g.TargetAmount = money.New(5_000_000, "EUR")
	unknown := EvaluateGoal(g, TaskSummary{}, rates, now)
	if _, _, ok, err := unknown.ProjectWithYield(g, money.New(1, "EUR"), 4.5, now); ok || err == nil {
		t.Error("a goal without an exchange rate has a date")
	}
}

func TestLinkedYieldIsTheFirstOne(t *testing.T) {
	g := domain.Goal{AccountIDs: []string{"none", "first", "second"}}
	accounts := []domain.Account{{ID: "second", APY: 5}, {ID: "first", APY: 4}, {ID: "none"}, {ID: "other", APY: 9}}
	if apy, ok := LinkedYield(g, accounts); !ok || apy != 4 {
		t.Errorf("got %v %v, want 4", apy, ok)
	}
	if apy, ok := LinkedYield(domain.Goal{}, accounts); ok || apy != 0 {
		t.Errorf("a goal without accounts has a yield of %v", apy)
	}
}
