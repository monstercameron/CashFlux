// SPDX-License-Identifier: MIT

package goalcoach

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The silences are the feature: a tracker that commented on every goal would become one you stop
// opening. The rest is told from the money that is there, whatever currency it is in.
func TestOnlyAGoalThatNeedsADecisionCounts(t *testing.T) {
	now := time.Date(2026, time.August, 16, 12, 0, 0, 0, time.UTC)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	// $1,000 by December 16th is $200.00 a month from August to December, as on the Goals page. The first
	// day of December comes before that day, so December counts. This test had $250.00 for four months,
	// which was the old rule beside the one of the Goals page (#731).
	goal := func(saved, monthly money.Money) domain.Goal {
		return domain.Goal{ID: "g", Name: "Car", TargetAmount: usd(100_000), CurrentAmount: saved, MonthlyContribution: monthly,
			TargetDate: time.Date(2026, time.December, 16, 0, 0, 0, 0, time.UTC)}
	}
	with := func(g domain.Goal, edit func(*domain.Goal)) domain.Goal { edit(&g); return g }
	behind := goal(usd(0), usd(10_000))
	cases := []struct {
		name  string
		goal  domain.Goal
		kind  Kind
		extra int64
		count int
	}{
		{"behind", behind, KindBehind, 10_000, 1},
		{"no planned amount", goal(usd(0), usd(0)), KindUnfunded, 0, 1},
		{"reached", goal(usd(100_000), usd(0)), KindReached, 0, 1},
		{"in time", goal(usd(0), usd(25_000)), KindAhead, 0, 0},
		{"early", goal(usd(0), usd(90_000)), KindAhead, 0, 0},
		{"in time with money set aside", with(goal(usd(40_000), usd(100)), func(g *domain.Goal) {
			g.Allocations = []domain.GoalAllocation{{AccountID: "a", Amount: usd(59_900)}}
		}), KindAhead, 0, 0},
		{"in time with euros", goal(money.New(50_000, "EUR"), usd(10_000)), KindAhead, 0, 0},
		{"a currency without a rate", goal(money.New(50_000, "GBP"), usd(10_000)), KindUnavailable, 0, 0},
		{"paused", with(behind, func(g *domain.Goal) { g.PausedUntil = now.AddDate(0, 2, 0) }), KindSilent, 0, 0},
		{"no date", with(behind, func(g *domain.Goal) { g.TargetDate = time.Time{} }), KindSilent, 0, 0},
		{"date passed", with(behind, func(g *domain.Goal) { g.TargetDate = now.AddDate(0, -1, 0) }), KindSilent, 0, 0},
		{"archived", with(behind, func(g *domain.Goal) { g.Archived = true }), KindSilent, 0, 0},
		{"reviewed two days ago", with(behind, func(g *domain.Goal) { g.LastReviewedAt = now.AddDate(0, 0, -2) }), KindSilent, 0, 0},
		{"reviewed a month ago", with(behind, func(g *domain.Goal) { g.LastReviewedAt = now.AddDate(0, 0, -30) }), KindBehind, 10_000, 1},
		{"reached, and said so an hour ago", with(goal(usd(100_000), usd(0)), func(g *domain.Goal) { g.LastReviewedAt = now.Add(-time.Hour) }), KindSilent, 0, 0},
	}
	var all []domain.Goal
	total := 0
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			reviews := ReviewAll([]domain.Goal{tt.goal}, nil, rates, now)
			if r := reviews[0]; r.Kind != tt.kind || r.Extra.Amount != tt.extra {
				t.Errorf("kind %d and %v more a month, want %d and %d", r.Kind, r.Extra, tt.kind, tt.extra)
			}
			got, left := Undecided(reviews)
			if got != tt.count {
				t.Errorf("%d goals need a decision, want %d", got, tt.count)
			}
			if (len(left) == 1) != (tt.kind == KindUnavailable) {
				t.Errorf("left out %+v", left)
			}
		})
		all = append(all, tt.goal)
		total += tt.count
	}
	reviews := ReviewAll(all, nil, rates, now)
	if got, left := Undecided(reviews); got != total || len(left) != 1 || !slices.Equal(left[0].Missing, []string{"GBP"}) {
		t.Errorf("%d of all the goals need a decision, want %d, and %+v left out", got, total, left)
	}
	if reviews[0].Kind != KindUnavailable || reviews[1].Kind != KindBehind || reviews[len(reviews)-1].Kind != KindSilent {
		t.Error("what matters most does not come first")
	}
}

func TestWhatAGoalIsMissing(t *testing.T) {
	now := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)
	yen := domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(100_000, "USD"), CurrentAmount: money.New(1000, "JPY"),
		MonthlyContribution: money.New(500, "CHF"), TargetDate: now.AddDate(1, 0, 0)}
	trip := domain.Goal{ID: "t", Name: "Trip", TargetAmount: money.New(300_000, "JPY"), CurrentAmount: money.New(50_000, "USD"),
		TargetDate: now.AddDate(1, 0, 0)}
	huge := yen
	huge.CurrentAmount, huge.MonthlyContribution = money.New(1, "USD"), money.Money{}
	huge.Allocations = []domain.GoalAllocation{{Amount: money.New(math.MaxInt64, "USD")}}
	for name, c := range map[string]struct {
		goal domain.Goal
		want []string
	}{
		"rates":                      {yen, []string{"CHF", "JPY"}},
		"target without a rate":      {trip, []string{"JPY"}},
		"amounts that do not add up": {huge, nil},
	} {
		if r := ReviewGoal(c.goal, goals.TaskSummary{}, currency.Rates{Base: "USD"}, now); r.Kind != KindUnavailable || !slices.Equal(r.Missing, c.want) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
