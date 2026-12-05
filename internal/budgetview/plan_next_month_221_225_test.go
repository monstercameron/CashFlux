// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestFitUnlockedToCeilingRespectsHardCeilingAcrossCadences221(t *testing.T) {
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	baseRows := []NextMonthRow{
		{BudgetID: "b1", Name: "Dining", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 30000, ProposedMinor: 30000},
		{BudgetID: "b2", Name: "Groceries", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 90000, ProposedMinor: 90000},
		{BudgetID: "b3", Name: "Baby", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 40000, ProposedMinor: 40000},
		{BudgetID: "b4", Name: "Shopping", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 45000, ProposedMinor: 45000},
		{BudgetID: "b5", Name: "Travel", Currency: "USD", Period: domain.PeriodYearly, CurrentLimitMinor: 25000, ProposedMinor: 25000},
		{BudgetID: "b6", Name: "Everyday", Currency: "USD", Period: domain.PeriodWeekly, CurrentLimitMinor: 26000, ProposedMinor: 26000},
		{BudgetID: "b7", Name: "Transport", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 35000, ProposedMinor: 35000},
		{BudgetID: "b8", Name: "Subscriptions", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 20000, ProposedMinor: 20000},
		{BudgetID: "b9", Name: "Entertainment", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 24833, ProposedMinor: 24833},
		{BudgetID: "b10", Name: "Splurges", Currency: "USD", Period: domain.PeriodQuarterly, CurrentLimitMinor: 20000, ProposedMinor: 20000},
	}

	for _, ceiling := range []int64{300000, 350000, 400000} {
		plan := NextMonthPlan{
			SourceMonth:  dec,
			DestMonth:    jan,
			Currency:     "USD",
			CeilingMinor: ceiling,
			Rows:         append([]NextMonthRow(nil), baseRows...),
		}
		fitted := plan.FitUnlockedToCeiling()
		sum := fitted.Summarize()
		if sum.ProjectedMonthlyTotal != ceiling {
			t.Errorf("ceiling=%d: ProjectedMonthlyTotal = %d, want exact %d", ceiling, sum.ProjectedMonthlyTotal, ceiling)
		}
		if sum.ProposedTotal != sum.ProjectedMonthlyTotal {
			t.Errorf("ceiling=%d: ProposedTotal (%d) != ProjectedMonthlyTotal (%d)", ceiling, sum.ProposedTotal, sum.ProjectedMonthlyTotal)
		}
		if sum.LeftToAllocate != 0 {
			t.Errorf("ceiling=%d: LeftToAllocate = %d, want 0", ceiling, sum.LeftToAllocate)
		}
	}

	// Locked allocation is preserved untouched while unlocked rows fit exact ceiling.
	lockedPlan := NextMonthPlan{
		SourceMonth:  dec,
		DestMonth:    jan,
		Currency:     "USD",
		CeilingMinor: 350000,
		Rows:         append([]NextMonthRow(nil), baseRows...),
	}.ToggleLock("b2")
	fittedLocked := lockedPlan.FitUnlockedToCeiling()
	sumLocked := fittedLocked.Summarize()
	if fittedLocked.Rows[1].ProposedMinor != 90000 {
		t.Fatalf("locked row mutated: got %d, want 90000", fittedLocked.Rows[1].ProposedMinor)
	}
	if sumLocked.ProjectedMonthlyTotal != 350000 {
		t.Fatalf("locked fit ProjectedMonthlyTotal = %d, want 350000", sumLocked.ProjectedMonthlyTotal)
	}
}
