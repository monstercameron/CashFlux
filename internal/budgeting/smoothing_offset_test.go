// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestSmoothingLandingOffset: in the landing period the posted smoothed bill is
// offset (so the row reads on-pace); unposted bills and off periods offset
// nothing; non-smoothed recurrings never offset.
func TestSmoothingLandingOffset(t *testing.T) {
	juneStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	julyStart := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	augStart := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)

	budget := domain.Budget{ID: "b1", CategoryID: "insurance", Limit: money.New(20000, "USD"), Period: domain.PeriodMonthly}
	annual := domain.Recurring{
		ID: "r1", Label: "Car insurance", CategoryID: "insurance",
		Amount: money.New(-60000, "USD"), Cadence: domain.CadenceYearly,
		NextDue: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), SmoothIntoBudgets: true,
	}
	posted := []domain.Transaction{
		{ID: "t1", CategoryID: "insurance", Amount: money.New(-60000, "USD"),
			Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)},
	}

	// Landing month, bill posted: full magnitude offsets.
	if got, _ := checkedSmoothingLandingItems(t, budget, []domain.Recurring{annual}, posted, juneStart, julyStart); got != 60000 {
		t.Errorf("landing offset = %d, want 60000", got)
	}
	// Landing month, bill NOT posted yet: nothing offsets (never hide real spending).
	if got, _ := checkedSmoothingLandingItems(t, budget, []domain.Recurring{annual}, nil, juneStart, julyStart); got != 0 {
		t.Errorf("unposted offset = %d, want 0", got)
	}
	// Off month: no landing, no offset.
	if got, _ := checkedSmoothingLandingItems(t, budget, []domain.Recurring{annual}, posted, julyStart, augStart); got != 0 {
		t.Errorf("off-month offset = %d, want 0", got)
	}
	// Flag off: never offsets.
	plain := annual
	plain.SmoothIntoBudgets = false
	if got, _ := checkedSmoothingLandingItems(t, budget, []domain.Recurring{plain}, posted, juneStart, julyStart); got != 0 {
		t.Errorf("non-smoothed offset = %d, want 0", got)
	}
}

// TestApplySmoothingOffset: figures shift, percent/state re-derive, and money that
// came back besides the bill stays.
func TestApplySmoothingOffset(t *testing.T) {
	st := Status{
		Limit:     money.New(20000, "USD"),
		Spent:     money.New(70000, "USD"), // $700 spent (annual bill landed)
		Remaining: money.New(-50000, "USD"),
		Percent:   350,
		State:     StateOver,
	}
	adj := checkedApplySmoothingOffset(t, st, 60000, DefaultNearThreshold)
	if adj.Spent.Amount != 10000 || adj.Remaining.Amount != 10000 {
		t.Errorf("adjusted = spent %d remaining %d, want 10000/10000", adj.Spent.Amount, adj.Remaining.Amount)
	}
	if adj.State != StateOK || adj.Percent != 50 {
		t.Errorf("adjusted state/percent = %s/%d, want ok/50", adj.State, adj.Percent)
	}
	// $600 for the bill, and $20 came back for something else: the $20 are left.
	back := st
	back.Spent, back.Remaining = money.New(58000, "USD"), money.New(-38000, "USD")
	if back = checkedApplySmoothingOffset(t, back, 60000, DefaultNearThreshold); back.Spent.Amount != -2000 || back.Remaining.Amount != 22000 || back.State != StateOK {
		t.Errorf("with money back = %+v, want -$20 spent and $220 left", back)
	}
	// Zero offset is a no-op.
	same := checkedApplySmoothingOffset(t, st, 0, DefaultNearThreshold)
	if same.Spent != st.Spent || same.Remaining != st.Remaining || same.State != st.State {
		t.Errorf("zero offset changed the status")
	}
}

func TestApplySmoothingOffsetUsesBudgetDirection(t *testing.T) {
	st := Status{Budget: domain.Budget{Direction: domain.DirectionSave}, Limit: money.New(50000, "USD"), Spent: money.New(10000, "USD"), Remaining: money.New(40000, "USD"), Percent: 20, State: StateOK}
	got := checkedApplySmoothingOffset(t, st, 1, DefaultNearThreshold)
	if got.State != StateOver {
		t.Fatalf("saving budget below its target should remain short after offset; got state %s", got.State)
	}
}
func checkedSmoothingLandingItems(t *testing.T, budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, start, end time.Time) (int64, []CommittedItem) {
	t.Helper()
	offset, items, err := SmoothingLandingItemsWithRates(budget, recurrings, posted, nil, start, end, currency.Rates{Base: budget.Limit.Currency})
	if err != nil {
		t.Fatalf("SmoothingLandingItemsWithRates: %v", err)
	}
	return offset, items
}

func checkedApplySmoothingOffset(t *testing.T, status Status, offset int64, nearThreshold float64) Status {
	t.Helper()
	got, err := ApplySmoothingOffsetChecked(status, offset, nearThreshold)
	if err != nil {
		t.Fatalf("ApplySmoothingOffsetChecked: %v", err)
	}
	return got
}
