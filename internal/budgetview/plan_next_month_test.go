// SPDX-License-Identifier: MIT

package budgetview

import (
	"reflect"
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

	// Only what changed is written, in each budget's own currency.
	existing := []domain.Budget{
		{ID: "b-rent", Name: "Rent", Limit: money.New(160000, "USD")},
		{ID: "b-food", Name: "Food", Limit: money.New(180000, "USD")},
		{ID: "b-fun", Name: "Fun", Limit: money.New(75000, "EUR")},
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	want := map[string]money.Money{"b-food": money.New(150000, "USD"), "b-fun": money.New(45000, "EUR")}
	if got, err := updated.Amounts(existing, rates); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
	if _, err := updated.Amounts(existing, currency.Rates{Base: "USD"}); err == nil {
		t.Fatal("a budget without an exchange rate got a base-currency amount")
	}
}

func TestNextMonthPlanMixedCadencesPreserveSourceMonthAndReconcileCeiling168_170(t *testing.T) {
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}

	existing := []domain.Budget{
		{ID: "b-din", Name: "Dining", Period: domain.PeriodMonthly, Limit: money.New(30000, "USD")},      // $300/mo
		{ID: "b-groc", Name: "Groceries", Period: domain.PeriodMonthly, Limit: money.New(245000, "USD")}, // $2450/mo
		{ID: "b-trav", Name: "Travel", Period: domain.PeriodQuarterly, Limit: money.New(60000, "USD")},   // $200/mo ($600/qtr)
		{ID: "b-ann", Name: "Splurges", Period: domain.PeriodYearly, Limit: money.New(600000, "USD")},    // $500/mo ($6000/yr)
		{ID: "b-wk", Name: "Coffee", Period: domain.PeriodWeekly, Limit: money.New(2500, "USD")},         // $108.33/mo ($25/wk)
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

	// What is written for December must reconcile to the approved ceiling (#168).
	amounts, err := plan.Amounts(existing, rates)
	if err != nil || amounts["b-din"].Amount != 32000 {
		t.Fatalf("amounts = %v, %v, want Dining locked at 32000", amounts, err)
	}
	var total int64
	for _, b := range existing {
		amount, changed := amounts[b.ID]
		if !changed {
			amount = b.Limit
		}
		monthly, err := budgeting.PeriodEquivalent(amount, b.Period, domain.PeriodMonthly)
		if err != nil {
			t.Fatal(err)
		}
		total += monthly.Amount
	}
	if total != sum.ProjectedMonthlyTotal || total < 350000-5 || total > 350000+5 {
		t.Fatalf("December plan = %d, want the projected %d, within 5c of the ceiling", total, sum.ProjectedMonthlyTotal)
	}
}

func TestParsePlannerAmountAndZeroDollarProposal176_177(t *testing.T) {
	// #176: reject blank, negative, and nonnumeric inputs; accept 0 and positive amounts.
	for _, tc := range []struct {
		raw     string
		want    int64
		wantErr bool
	}{
		{"", 0, true},
		{"   ", 0, true},
		{"-10", 0, true},
		{"−5.50", 0, true},
		{"abc", 0, true},
		{"0", 0, false},
		{"0.00", 0, false},
		{"320.50", 32050, false},
	} {
		got, errMsg := ParsePlannerAmount(tc.raw, 2)
		if tc.wantErr {
			if errMsg == "" {
				t.Errorf("ParsePlannerAmount(%q) = %d, want error", tc.raw, got)
			}
			continue
		}
		if errMsg != "" || got != tc.want {
			t.Errorf("ParsePlannerAmount(%q) = (%d, %q), want (%d, '')", tc.raw, got, errMsg, tc.want)
		}
	}

	// #177: a plan of zero is written, not left out.
	plan := NextMonthPlan{Currency: "USD", Rows: []NextMonthRow{{BudgetID: "b-din", Currency: "USD", CurrentLimitMinor: 32000, Locked: true}}}
	existing := []domain.Budget{{ID: "b-din", Name: "Dining", Period: domain.PeriodMonthly, Limit: money.New(32000, "USD")}}
	if got, err := plan.Amounts(existing, currency.Rates{Base: "USD"}); err != nil || len(got) != 1 || !got["b-din"].IsZero() {
		t.Fatalf("got %v, %v, want zero for Dining", got, err)
	}
}
