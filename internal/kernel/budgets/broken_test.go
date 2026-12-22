// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A record that cannot be read stops what needs it. It is never treated as missing or as zero, and
// nothing is saved.
func TestUnreadableRecordsStopACommand(t *testing.T) {
	ctx := t.Context()
	type action = func(budgets.API, budgets.Form) error
	drop := func(_ kernel.Receipt, err error) error { return err }
	add := func(api budgets.API, _ budgets.Form) error { _, err := api.Add(ctx, draft("travel", 100)); return err }
	adjust := func(api budgets.API, seen budgets.Form) error {
		_, err := api.AdjustAll(ctx, budgets.Adjustment{Hundredths: 100})
		return err
	}
	cover := func(api budgets.API, seen budgets.Form) error {
		return drop(api.Cover(ctx, budgets.Cover{Moves: []budgets.Move{{ToID: seen.ID, Stamp: seen.Stamp, From: map[string]money.Money{"fun-budget": usd(5)}}}}))
	}
	release := func(api budgets.API, seen budgets.Form) error {
		return drop(api.Release(ctx, seen.ID, seen.Stamp, time.Time{}))
	}
	plan := func(api budgets.API, _ budgets.Form) error {
		return drop(api.SavePlan(ctx, budgets.Plan{New: []budgets.Draft{draft("travel", 100)}}))
	}
	edit := func(api budgets.API, seen budgets.Form) error {
		return drop(api.Edit(ctx, budgets.Edit{Draft: seen.Draft, Stamp: seen.Stamp}))
	}
	remove := func(api budgets.API, seen budgets.Form) error { return drop(api.Remove(ctx, seen.ID, seen.Stamp)) }
	copies := func(api budgets.API, _ budgets.Form) error {
		return drop(api.CopyRaises(ctx, time.Time{}, []string{"fun-budget"}))
	}
	carry := func(api budgets.API, seen budgets.Form) error {
		return drop(api.StartCarryOver(ctx, seen.ID, time.Time{}))
	}
	raise := func(api budgets.API, seen budgets.Form) error {
		return drop(api.Raise(ctx, budgets.Raise{ID: seen.ID, Stamp: seen.Stamp, Amount: usd(5)}))
	}
	forms := func(api budgets.API, _ budgets.Form) error { _, err := api.Forms(ctx, time.Time{}); return err }
	one := func(api budgets.API, seen budgets.Form) error {
		_, err := api.Form(ctx, seen.ID, time.Time{})
		return err
	}
	spread := func(api budgets.API, _ budgets.Form) error {
		return drop(api.SpreadSavings(ctx, budgets.Spread{Amount: usd(5)}))
	}
	for _, test := range []struct {
		table   string
		actions []action
	}{
		{"transactions", []action{adjust, cover, release}},
		{"txnlinks", []action{adjust, cover, release}},
		{"recurring", []action{adjust, cover, release}},
		{"categories", []action{add, plan, edit, adjust, cover, release}},
		{"customfielddefs", []action{add, plan, edit}},
		{"budgets", []action{add, plan, adjust, cover, copies, forms, remove}},
		{"goals", []action{remove}},
		{"tasks", []action{remove}},
		{"settingskv", []action{add, plan, edit, adjust, cover, release, copies, carry, raise, forms, one, spread}},
	} {
		t.Run(test.table, func(t *testing.T) {
			f, api := household(t)
			seen := form(t, api, "dining-budget", time.Time{})
			id := "broken"
			if test.table == "settingskv" {
				id = "cashflux:prefs"
			}
			f.Unreadable("a command stops at a record it cannot read")
			f.Store.Write(t, test.table, id, "{")
			before := f.Store.Dump()
			for i, act := range test.actions {
				if err := act(api, seen); err == nil {
					t.Errorf("action %d ignored a record it could not read", i)
				}
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("something was saved")
			}
		})
	}
}

// A standing cover that fails does not stop the others and leaves its budget as it was.
func TestStandingCoverReportsWhatItCannotDo(t *testing.T) {
	for name, cover := range map[string]domain.RecurringCover{
		"formula that does not work": {AmountFormula: "1 +", Sources: []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}},
		"more than there is":         {AmountMinor: 9900000, Sources: []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			b := stored(t, f, "dining-budget")
			b.RecurringCover = &cover
			kerneltest.Seed(t, f, kernel.Budgets, b)
			before := f.Store.Dump()
			receipt, err := api.ApplyStandingCovers(t.Context())
			if err != nil || len(receipt.Notices) != 1 || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("got %+v, %v", receipt, err)
			}
		})
	}
}

func TestOutdatedAndMissingBudgets(t *testing.T) {
	_, api := household(t)
	ctx := t.Context()
	_, release := api.Release(ctx, "dining-budget", "old", time.Time{})
	_, cover := api.Cover(ctx, budgets.Cover{Moves: []budgets.Move{{ToID: "dining-budget", Stamp: "old", FromNext: usd(5)}}})
	_, raise := api.Raise(ctx, budgets.Raise{ID: "dining-budget", Stamp: "old", Amount: usd(5)})
	for name, err := range map[string]error{"release": release, "cover": cover, "raise": raise} {
		if !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("%s: got %v, want ErrConflict", name, err)
		}
	}
	_, form := api.Form(ctx, "gone", time.Time{})
	_, savings := api.SetMonthlySavings(ctx, "gone", usd(5))
	_, goal := api.MatchGoal(ctx, "gone", usd(5))
	for name, err := range map[string]error{"form": form, "savings": savings, "goal": goal} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: got %v, want ErrNotFound", name, err)
		}
	}
}
