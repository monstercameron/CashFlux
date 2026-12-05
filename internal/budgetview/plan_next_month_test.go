// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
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

func TestNextMonthPlanMixedCadencesPreserveSourceMonthAndReconcileCeiling168_170(t *testing.T) {
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}

	existing := []domain.Budget{
		{ID: "b-din", Name: "Dining", Period: domain.PeriodMonthly, Limit: money.New(30000, "USD")},       // $300/mo
		{ID: "b-groc", Name: "Groceries", Period: domain.PeriodMonthly, Limit: money.New(245000, "USD")},  // $2450/mo
		{ID: "b-trav", Name: "Travel", Period: domain.PeriodQuarterly, Limit: money.New(60000, "USD")},    // $200/mo ($600/qtr)
		{ID: "b-ann", Name: "Splurges", Period: domain.PeriodYearly, Limit: money.New(600000, "USD")},     // $500/mo ($6000/yr)
		{ID: "b-wk", Name: "Coffee", Period: domain.PeriodWeekly, Limit: money.New(2500, "USD")},          // $108.33/mo ($25/wk)
	}
	statuses := make([]budgeting.Status, len(existing))
	for i, b := range existing {
		statuses[i] = budgeting.Status{Budget: b, Base: b.Limit, Limit: b.Limit}
	}
	novPlansBefore := WindowMonthlyPlanByBudget(statuses, nov, dec, rates)
	var totalNovBefore int64
	rows := make([]NextMonthRow, 0, len(existing))
	for _, b := range existing {
		mPlan := novPlansBefore[b.ID]
		totalNovBefore += mPlan
		rows = append(rows, NextMonthRow{
			BudgetID:           b.ID,
			Name:               b.Name,
			Currency:           "USD",
			Period:             b.Period,
			NativeCurrentMinor: b.Limit.Amount,
			LastActualMinor:    mPlan,
			CurrentLimitMinor:  mPlan,
			ProposedMinor:      mPlan,
		})
	}
	if totalNovBefore != 355833 {
		t.Fatalf("Nov monthly plan before = %d, want 355833", totalNovBefore)
	}

	plan := NextMonthPlan{
		SourceMonth:           nov,
		DestMonth:             dec,
		Currency:              "USD",
		CeilingMinor:          350000, // $3,500 ceiling
		UnbudgetedActualMinor: 7197,
		Rows:                  rows,
	}
	// Set Dining to $320 and lock it, then fit unlocked to $3,500 ceiling.
	plan = plan.SetProposed("b-din", 32000).ToggleLock("b-din").FitUnlockedToCeiling()
	sum := plan.Summarize()
	if sum.ProposedTotal != 350000 || sum.LeftToAllocate != 0 || sum.LockedTotal != 32000 {
		t.Fatalf("fitted summary = %+v, want ProposedTotal=350000 Left=0 Locked=32000", sum)
	}
	if sum.LastActualTotal != totalNovBefore+7197 {
		t.Fatalf("LastActualTotal = %d, want %d (including unbudgeted)", sum.LastActualTotal, totalNovBefore+7197)
	}

	// Apply to Dec 2026.
	changed := plan.ApplyToBudgets(existing)
	byID := make(map[string]domain.Budget, len(existing))
	for _, b := range existing {
		byID[b.ID] = b
	}
	for _, b := range changed {
		byID[b.ID] = b
	}
	afterStatuses := make([]budgeting.Status, 0, len(existing))
	for _, b := range existing {
		nb := byID[b.ID]
		afterStatuses = append(afterStatuses, budgeting.Status{Budget: nb})
	}

	// 1. November historical plan must remain IDENTICAL ($3,558.33) (#170).
	novPlansAfter := WindowMonthlyPlanByBudget(afterStatuses, nov, dec, rates)
	var totalNovAfter int64
	for _, v := range novPlansAfter {
		totalNovAfter += v
	}
	if totalNovAfter != totalNovBefore {
		t.Fatalf("Nov monthly plan after applying Dec = %d, want preserved %d", totalNovAfter, totalNovBefore)
	}
	if got, _ := budgeting.BudgetBaseAt(byID["b-trav"], nov); got.Amount != 60000 {
		t.Fatalf("Nov Travel quarterly base = %d, want 60000", got.Amount)
	}
	if got, _ := budgeting.BudgetBaseAt(byID["b-ann"], nov); got.Amount != 600000 {
		t.Fatalf("Nov Splurges annual base = %d, want 600000", got.Amount)
	}

	// 2. December monthly plan must reconcile to the approved $3,500 ceiling (within rounding of native cadence, <= $0.05) (#168).
	decPlansAfter := WindowMonthlyPlanByBudget(afterStatuses, dec, jan, rates)
	var totalDecAfter int64
	for _, v := range decPlansAfter {
		totalDecAfter += v
	}
	if totalDecAfter != sum.ProjectedMonthlyTotal {
		t.Fatalf("Dec monthly plan after = %d, want exact ProjectedMonthlyTotal %d", totalDecAfter, sum.ProjectedMonthlyTotal)
	}
	diff := totalDecAfter - 350000
	if diff < -5 || diff > 5 {
		t.Fatalf("Dec monthly plan = %d, expected within 5c of 350000 ceiling", totalDecAfter)
	}
	if decPlansAfter["b-din"] != 32000 {
		t.Fatalf("Dec Dining = %d, want locked 32000", decPlansAfter["b-din"])
	}
}
