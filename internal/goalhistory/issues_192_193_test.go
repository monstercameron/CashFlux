package goalhistory

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestOpeningBalanceExcludedFromMonthlyContributions192(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	g := domain.Goal{
		ID:            "g-opening",
		TargetAmount:  money.New(100000, "USD"),
		CurrentAmount: money.New(27500, "USD"),
		CreatedAt:     now,
		Contributions: []domain.GoalContribution{
			{Amount: money.New(25000, "USD"), At: now, Opening: true},
			{Amount: money.New(2500, "USD"), At: now},
		},
	}
	pts, err := SeriesChecked(g, 15000, 12, now)
	if err != nil {
		t.Fatalf("SeriesChecked: %v", err)
	}
	dec := pts[len(pts)-1]
	if dec.Month != "2026-12" {
		t.Fatalf("last point month = %q, want 2026-12", dec.Month)
	}
	if dec.ActualMinor != 2500 {
		t.Fatalf("Dec 2026 ActualMinor = %d, want 2500 (opening $250 must not count as monthly contribution)", dec.ActualMinor)
	}
}

func TestNewlyCreatedGoalHasNoPriorMissedMonths193(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	g := domain.Goal{
		ID:            "g-new",
		TargetAmount:  money.New(100000, "USD"),
		CurrentAmount: money.New(10000, "USD"),
		CreatedAt:     now,
		Contributions: []domain.GoalContribution{
			{Amount: money.New(10000, "USD"), At: now},
		},
	}
	pts, err := SeriesChecked(g, 10000, 12, now)
	if err != nil {
		t.Fatalf("SeriesChecked: %v", err)
	}
	sum, err := SummarizeChecked(pts)
	if err != nil {
		t.Fatalf("SummarizeChecked: %v", err)
	}
	if sum.MissedMonths != 0 {
		t.Fatalf("expected 0 missed months for goal created in Dec 2026, got %d (shortfall %d)", sum.MissedMonths, sum.ShortfallMinor)
	}
	if !sum.OnPlan() {
		t.Fatalf("expected goal created in Dec 2026 with $100 contributed to be OnPlan, got %+v", sum)
	}
}
