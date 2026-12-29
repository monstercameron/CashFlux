// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

func TestMarkingBudgetAsSavingKeepsEndedMonths(t *testing.T) {
	dec10 := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	f, api, rates := seedCarryHouse(t, dec10, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Monthly)

	novBefore, err := api.Page(t.Context(), carryMonthView(2026, time.November, ""))
	if err != nil {
		t.Fatal(err)
	}
	novClosingBefore, err := api.Closing(t.Context(), time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), "")
	if err != nil {
		t.Fatal(err)
	}
	decBefore, err := api.Page(t.Context(), carryMonthView(2026, time.December, ""))
	if err != nil {
		t.Fatal(err)
	}
	allDecBefore := allJobsBase(t, decBefore, rates)
	beforeDump := f.Store.Dump()

	cur, err := api.Form(t.Context(), "fun", dec10)
	if err != nil {
		t.Fatal(err)
	}
	cur.Draft.Saving = true
	receipt, err := api.Edit(t.Context(), budgets.Edit{Draft: cur.Draft, Stamp: cur.Stamp})
	if err != nil {
		t.Fatal(err)
	}

	novAfter, err := api.Page(t.Context(), carryMonthView(2026, time.November, ""))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(novAfter.Planned, novBefore.Planned) {
		t.Errorf("November planned changed from %v to %v", novBefore.Planned, novAfter.Planned)
	}
	for i := range novAfter.Budgets {
		a, b := novAfter.Budgets[i], novBefore.Budgets[i]
		a.Stamp, b.Stamp = "", ""
		if !reflect.DeepEqual(a, b) {
			t.Errorf("November budget %s changed:\n before: %+v\n  after: %+v", a.ID, b, a)
		}
	}
	novClosingAfter, err := api.Closing(t.Context(), time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(novClosingAfter, novClosingBefore) {
		t.Errorf("November closing changed from %+v to %+v", novClosingBefore, novClosingAfter)
	}

	decAfter, err := api.Page(t.Context(), carryMonthView(2026, time.December, ""))
	if err != nil {
		t.Fatal(err)
	}
	if decAfter.Planned.Amount != usd(600_00) {
		t.Errorf("December planned = %v, want %v", decAfter.Planned.Amount, usd(600_00))
	}
	if decAfter.Saved.Amount != usd(300_00) {
		t.Errorf("December saved = %v, want %v", decAfter.Saved.Amount, usd(300_00))
	}
	allDecAfter, err := allJobsBase(t, decAfter, rates).Add(decAfter.Saved.Amount)
	if err != nil {
		t.Fatal(err)
	}
	if allDecAfter != allDecBefore {
		t.Errorf("December all jobs + saved changed from %v to %v (carriedIn %v -> %v, unassigned %v -> %v)",
			allDecBefore, allDecAfter, decBefore.CarriedIn, decAfter.CarriedIn, decBefore.Unassigned, decAfter.Unassigned)
		for i := range decAfter.Budgets {
			t.Logf("  dec %s: saving=%v base=%v carried=%v raised=%v spent=%v",
				decAfter.Budgets[i].ID, decAfter.Budgets[i].Saving, decAfter.Budgets[i].Base, decAfter.Budgets[i].CarriedIn, decAfter.Budgets[i].Raised, decAfter.Budgets[i].Spent)
		}
	}

	year, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	if year.Months[10].Planned != usd(900_00) {
		t.Errorf("Year November planned = %v, want %v", year.Months[10].Planned, usd(900_00))
	}
	if year.Months[11].Planned != usd(600_00) {
		t.Errorf("Year December planned = %v, want %v", year.Months[11].Planned, usd(600_00))
	}

	// Undo restores exact bytes.
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if afterUndo := f.Store.Dump(); !reflect.DeepEqual(afterUndo, beforeDump) {
		t.Errorf("Undo did not restore exact store bytes")
	}

	// Switching to saving on Dec 10 and back on Dec 12 clears DirectionHistory.
	cur, err = api.Form(t.Context(), "fun", dec10)
	if err != nil {
		t.Fatal(err)
	}
	cur.Draft.Saving = true
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: cur.Draft, Stamp: cur.Stamp}); err != nil {
		t.Fatal(err)
	}
	dec12 := time.Date(2026, time.December, 12, 12, 0, 0, 0, time.UTC)
	cur, err = api.Form(t.Context(), "fun", dec12)
	if err != nil {
		t.Fatal(err)
	}
	cur.Draft.Saving = false
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: cur.Draft, Stamp: cur.Stamp}); err != nil {
		t.Fatal(err)
	}
	stored, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]byte, error) {
		b, err := kernel.Require(r, kernel.Budgets, "fun")
		if err != nil {
			return nil, err
		}
		if len(b.DirectionHistory) != 0 {
			t.Errorf("DirectionHistory = %v after toggling back in same month, want empty", b.DirectionHistory)
		}
		return nil, nil
	})
	_ = stored
	if err != nil {
		t.Fatal(err)
	}
}
