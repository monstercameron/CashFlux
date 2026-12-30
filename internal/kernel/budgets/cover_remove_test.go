// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRemovingBudgetReversesCurrentMonthCovers(t *testing.T) {
	dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	jan10 := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		carry     bool
		forGood   bool
		direction string // "give" or "take"
		wantDec   money.Money
		wantJan   money.Money
	}{
		{name: "gave 50 non-carrying", carry: false, direction: "give", wantDec: usd(2600_00), wantJan: usd(600_00)},
		{name: "got 50 non-carrying", carry: false, direction: "take", wantDec: usd(2600_00), wantJan: usd(600_00)},
		{name: "gave 50 carrying", carry: true, direction: "give", wantDec: usd(2600_00), wantJan: usd(600_00)},
		{name: "got 50 carrying", carry: true, direction: "take", wantDec: usd(2600_00), wantJan: usd(600_00)},
		{name: "gave 50 for good stays permanent", carry: false, forGood: true, direction: "give", wantDec: usd(2600_00), wantJan: usd(650_00)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, api, rates := seedCarryHouse(t, dec10, budgets.ZeroBased, true, tc.carry, 100_00, "USD", budgets.Monthly)
			ctx := t.Context()
			fm := func(id string) budgets.Form {
				out, err := api.Form(ctx, id, dec10)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			var move budgets.Move
			if tc.direction == "give" {
				move = budgets.Move{ToID: "food", Stamp: fm("food").Stamp, From: map[string]money.Money{"fun": usd(50_00)}}
			} else {
				move = budgets.Move{ToID: "fun", Stamp: fm("fun").Stamp, From: map[string]money.Money{"food": usd(50_00)}}
			}
			if _, err := api.Cover(ctx, budgets.Cover{Day: dec10, ForGood: tc.forGood, Moves: []budgets.Move{move}}); err != nil {
				t.Fatal(err)
			}
			novBefore, err := api.Closing(ctx, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), "")
			if err != nil {
				t.Fatal(err)
			}
			beforeDump := f.Store.Dump()

			rec, err := api.Remove(ctx, "fun", fm("fun").Stamp)
			if err != nil {
				t.Fatal(err)
			}
			decAfter := page(t, api, carryMonthView(2026, 12, ""))
			if got := allJobsBase(t, decAfter, rates); got != tc.wantDec {
				t.Errorf("Dec ALL = %v, want %v (unassigned=%v carriedIn=%v)", got, tc.wantDec, *decAfter.Unassigned, decAfter.CarriedIn.Amount)
			}
			novAfter, err := api.Closing(ctx, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), "")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(novBefore, novAfter) {
				t.Errorf("November Closing changed")
			}
			if !tc.carry {
				f.Clock.Set(jan10)
				janAfter := page(t, api, carryMonthView(2027, 1, ""))
				if janAfter.CarriedIn.Amount != tc.wantJan {
					t.Errorf("Jan CarriedIn = %v, want %v", janAfter.CarriedIn.Amount, tc.wantJan)
				}
				f.Clock.Set(dec10)
			}
			if _, err := f.Undo(ctx, rec); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
				t.Errorf("Undo did not restore exact bytes")
			}
			_ = domain.Budget{}
			_ = kernel.Receipt{}
		})
	}
}
