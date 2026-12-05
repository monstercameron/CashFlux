// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNextMonthPlanCeilingAndLocks(t *testing.T) {
	// Synthetic example from #118:
	// Last month's actual = $4,900. Proposed = $4,300 ($600 less than actual),
	// which is still $300 above a $4,000 ceiling.
	// With $1,600 locked, unlocked categories share $2,400.
	dest := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	plan := NextMonthPlan{
		DestMonth:    dest,
		Currency:     "USD",
		CeilingMinor: 400000,
		Rows: []NextMonthRow{
			{BudgetID: "b-rent", Name: "Rent", Currency: "USD", LastActualMinor: 160000, CurrentLimitMinor: 160000, ProposedMinor: 160000, Locked: true},
			{BudgetID: "b-food", Name: "Food", Currency: "USD", LastActualMinor: 180000, CurrentLimitMinor: 180000, ProposedMinor: 150000},
			{BudgetID: "b-fun", Name: "Fun", Currency: "USD", LastActualMinor: 150000, CurrentLimitMinor: 150000, ProposedMinor: 120000},
		},
	}
	sum := plan.Summarize()
	if sum.LastActualTotal != 490000 || sum.ProposedTotal != 430000 {
		t.Fatalf("totals = actual:%d proposed:%d, want 490000/430000", sum.LastActualTotal, sum.ProposedTotal)
	}
	if sum.VsLastActual != -60000 {
		t.Fatalf("VsLastActual = %d, want -60000 ($600 less)", sum.VsLastActual)
	}
	if sum.LeftToAllocate != -30000 {
		t.Fatalf("LeftToAllocate = %d, want -30000 ($300 over ceiling)", sum.LeftToAllocate)
	}
	if sum.LockedTotal != 160000 || sum.UnlockedRoom != 240000 {
		t.Fatalf("Locked=%d UnlockedRoom=%d, want 160000/240000", sum.LockedTotal, sum.UnlockedRoom)
	}

	// Changing a locked row must be ignored; changing an unlocked row updates the gap immediately.
	unchanged := plan.SetProposed("b-rent", 100000)
	if unchanged.Rows[0].ProposedMinor != 160000 {
		t.Fatalf("locked row mutated: %+v", unchanged.Rows[0])
	}
	updated := plan.SetProposed("b-fun", 90000)
	if got := updated.Summarize().LeftToAllocate; got != 0 {
		t.Fatalf("after reducing unlocked row by $300, LeftToAllocate = %d, want 0", got)
	}

	// FitUnlockedToCeiling scales unlocked rows to $2,400 while preserving locked $1,600.
	fitted := plan.FitUnlockedToCeiling()
	fSum := fitted.Summarize()
	if fitted.Rows[0].ProposedMinor != 160000 || fSum.ProposedTotal != 400000 || fSum.LeftToAllocate != 0 {
		t.Fatalf("fitted = %+v sum=%+v, want locked 160000 and total 400000", fitted.Rows, fSum)
	}

	// ApplyToBudgets records LimitHistory for destination month only on changed budgets.
	existing := []domain.Budget{
		{ID: "b-rent", Name: "Rent", Limit: money.New(160000, "USD")},
		{ID: "b-food", Name: "Food", Limit: money.New(180000, "USD")},
		{ID: "b-fun", Name: "Fun", Limit: money.New(150000, "USD")},
	}
	applied := updated.ApplyToBudgets(existing)
	if len(applied) != 2 {
		t.Fatalf("expected 2 changed budgets (rent unchanged), got %d", len(applied))
	}
	if applied[0].LimitHistory["2026-07-01"] != 150000 || applied[1].LimitHistory["2026-07-01"] != 90000 {
		t.Fatalf("unexpected LimitHistory: %+v", applied)
	}
}
