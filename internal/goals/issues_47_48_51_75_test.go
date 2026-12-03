// SPDX-License-Identifier: MIT

package goals

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestHabitDeduplicatesSamePeriodCheckIns(t *testing.T) {
	day := time.Date(2026, time.November, 29, 10, 0, 0, 0, time.UTC)
	g := domain.Goal{
		ID:           "h1",
		Kind:         domain.GoalKindHabit,
		HabitCadence: domain.CadenceWeekly,
		HabitTarget:  4,
		CheckIns:     []time.Time{day, day.Add(time.Minute), day.Add(2 * time.Minute), day.Add(3 * time.Minute)},
	}
	p := EvaluateProgress(g, nil, day.Add(5*time.Minute))
	if p.Done != 1 || p.Complete || p.Streak != 1 {
		t.Fatalf("4 same-day check-ins gave %+v, want Done=1 Complete=false Streak=1", p)
	}
	if !HabitCheckedInForPeriod(g, day.Add(time.Hour)) {
		t.Fatal("HabitCheckedInForPeriod = false on same week")
	}
	if HabitCheckedInForPeriod(g, day.AddDate(0, 0, 7)) {
		t.Fatal("HabitCheckedInForPeriod = true on next week")
	}
}

func TestSliderRangeAlignsAnchorToStepGrid(t *testing.T) {
	now := time.Date(2026, time.November, 29, 0, 0, 0, 0, time.UTC)
	g := domain.Goal{
		ID:                  "ef",
		TargetAmount:        money.New(2000000, "USD"),
		CurrentAmount:       money.New(600000, "USD"),
		MonthlyContribution: money.New(70000, "USD"),
		TargetDate:          now.AddDate(0, 20, 0),
	}
	ev := EvaluateGoal(g, TaskSummary{}, currency.Rates{Base: "USD"}, now)
	lo, hi, step, ok := ev.SliderRange(g, currency.Rates{Base: "USD"})
	if !ok || step.Amount <= 0 {
		t.Fatalf("SliderRange failed: lo=%+v hi=%+v step=%+v ok=%v", lo, hi, step, ok)
	}
	if (ev.MonthlyNeeded.Amount-lo.Amount)%step.Amount != 0 {
		t.Fatalf("anchor %d not aligned to lo=%d step=%d", ev.MonthlyNeeded.Amount, lo.Amount, step.Amount)
	}
}

func TestAcceptsMoneyAndAssignmentWithSource(t *testing.T) {
	if AcceptsMoney(domain.Goal{Kind: domain.GoalKindHabit}) {
		t.Fatal("habit goal must not accept money")
	}
	if AcceptsMoney(domain.Goal{Kind: domain.GoalKindFinancial, Archived: true}) {
		t.Fatal("archived financial goal must not accept money")
	}
	if !AcceptsMoney(domain.Goal{Kind: domain.GoalKindFinancial}) {
		t.Fatal("active financial goal must accept money")
	}

	now := time.Date(2026, time.November, 29, 0, 0, 0, 0, time.UTC)
	noPlan := domain.Goal{
		ID:           "baby",
		TargetAmount: money.New(1000000, "USD"),
		TargetDate:   now.AddDate(0, 10, 0),
	}
	ev := EvaluateGoal(noPlan, TaskSummary{}, currency.Rates{Base: "USD"}, now)
	_, src, err := ev.AssignmentWithSource(noPlan, currency.Rates{Base: "USD"})
	if err != nil || src != AssignmentRequiredPace {
		t.Fatalf("noPlan AssignmentWithSource = (%v, %v), want AssignmentRequiredPace", src, err)
	}
}
