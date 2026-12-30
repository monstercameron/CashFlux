// SPDX-License-Identifier: MIT

package goals

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAttain(t *testing.T) {
	today := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	aside := func(amounts ...money.Money) (out []domain.GoalAllocation) {
		for _, amount := range amounts {
			out = append(out, domain.GoalAllocation{AccountID: "a", Amount: amount})
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		goal  domain.Goal
		tasks TaskSummary
		want  Attained
	}{
		{"money from everywhere", domain.Goal{TargetAmount: usd(1000), CurrentAmount: usd(100), Allocations: aside(money.New(250, "EUR"))}, TaskSummary{}, Attained{Have: usd(600), Percent: 60}},
		{"a cent short", domain.Goal{TargetAmount: usd(1000), CurrentAmount: usd(999)}, TaskSummary{}, Attained{Have: usd(999), Percent: 99}},
		{"reached", domain.Goal{TargetAmount: usd(1000), CurrentAmount: usd(1000)}, TaskSummary{}, Attained{Have: usd(1000), Percent: 100, Reached: true}},
		{"a part without a rate", domain.Goal{TargetAmount: usd(1000), CurrentAmount: usd(1000), Allocations: aside(money.New(1, "CHF"))}, TaskSummary{}, Attained{Missing: []string{"CHF"}, Have: usd(0)}},
		{"its own currency without a rate", domain.Goal{TargetAmount: money.New(1000, "CHF"), CurrentAmount: money.New(1000, "CHF")}, TaskSummary{}, Attained{Missing: []string{"CHF"}, Have: money.Zero("CHF")}},
		{"steps", domain.Goal{Kind: domain.GoalKindChecklist}, TaskSummary{Done: 1, Total: 2}, Attained{Percent: 50, Done: 1, Total: 2}},
		{"all steps", domain.Goal{Kind: domain.GoalKindChecklist}, TaskSummary{Done: 2, Total: 2}, Attained{Percent: 100, Reached: true, Done: 2, Total: 2}},
		{"a habit", domain.Goal{Kind: domain.GoalKindHabit, HabitTarget: 4, HabitCadence: "weekly", CheckIns: []time.Time{today}}, TaskSummary{}, Attained{Percent: 25, Done: 1, Total: 4, Streak: 1}},
	} {
		got, err := Attain(tc.goal, tc.tasks, rates, today)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, %v, want %+v", tc.name, got, err, tc.want)
		}
		if got.Known() != (len(tc.want.Missing) == 0) {
			t.Errorf("%s: known %v", tc.name, got.Known())
		}
	}
	const most = 1<<63 - 1
	if got, err := Attain(domain.Goal{TargetAmount: usd(1), CurrentAmount: usd(most), Allocations: aside(usd(1))}, TaskSummary{}, rates, today); err == nil {
		t.Errorf("more than fits came to %+v", got)
	}
	if p, err := PercentOf(0, 0); err != nil || p != 100 {
		t.Errorf("nothing of nothing is %d%%, %v", p, err)
	}
}
