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
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func TestRemoveEndsBudgetWithLastMonthAndKeepsHistory(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(10000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)},
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(30000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "may-f", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-2000)},
		domain.Transaction{ID: "jun-fun", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, time.June, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-5000)},
		domain.Transaction{ID: "jun-food", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.June, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-9000)},
	)
	savePrefs(t, f, `{"budgetRolloverLeftover":true}`)

	juneView := budgets.View{From: time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.June, 30, 0, 0, 0, 0, time.UTC)}
	julyView := budgets.View{From: time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.July, 31, 0, 0, 0, 0, time.UTC)}
	augView := budgets.View{From: time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.August, 31, 0, 0, 0, 0, time.UTC)}

	juneBefore := page(t, api, juneView)
	julyBefore := page(t, api, julyView)
	// June left: ($100-$50) + ($300-$90) = $50 + $210 = $260 carried into July.
	if julyBefore.CarriedIn.Amount != usd(26000) {
		t.Fatalf("July CarriedIn before = %v, want $260.00", julyBefore.CarriedIn.Amount)
	}
	beforeDump := f.Store.Dump()

	why, err := api.Why(t.Context(), "fun", time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !why.HasPastMonth {
		t.Errorf("HasPastMonth = false, want true")
	}
	rec, err := api.Remove(t.Context(), "fun", why.Line.Stamp)
	if err != nil {
		t.Fatal(err)
	}

	// June is unchanged; July hides Fun while keeping CarriedIn = $260.00.
	juneAfter := page(t, api, juneView)
	if len(juneAfter.Budgets) != len(juneBefore.Budgets) || juneAfter.Planned.Amount != juneBefore.Planned.Amount || juneAfter.Spent.Amount != juneBefore.Spent.Amount {
		t.Errorf("June changed after deleting Fun: before=%+v after=%+v", juneBefore.Opening, juneAfter.Opening)
	}
	funJune := line(t, juneAfter, "fun")
	if !funJune.Ended || funJune.Spent != usd(5000) || funJune.Left != usd(5000) {
		t.Errorf("June Fun = %+v, want Ended=true Spent=$50 Left=$50", funJune)
	}
	julyAfter := page(t, api, julyView)
	if len(julyAfter.Budgets) != 1 || julyAfter.Budgets[0].ID != "food" {
		t.Errorf("July budgets = %+v, want only food", julyAfter.Budgets)
	}
	if julyAfter.CarriedIn.Amount != usd(26000) {
		t.Errorf("July CarriedIn after = %v, want $260.00 unchanged", julyAfter.CarriedIn.Amount)
	}
	augAfter := page(t, api, augView)
	if augAfter.CarriedIn.Amount != usd(30000) {
		t.Errorf("August CarriedIn = %v, want $300.00 (only Food active in July)", augAfter.CarriedIn.Amount)
	}
	if _, err := api.Form(t.Context(), "fun", time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Form(ended) err = %v, want ErrNotFound", err)
	}
	if _, err := api.Why(t.Context(), "fun", time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Why(ended, july) err = %v, want ErrNotFound", err)
	}
	// A new budget for the same category is allowed and gets a new record.
	added, err := api.Add(t.Context(), budgets.Draft{
		ID: "fun-new", CategoryIDs: []string{"fun"}, OwnerID: budgets.Shared,
		Period: budgets.Monthly, Amount: usd(8000), Day: time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Add replacement budget for fun failed: %v", err)
	}
	if _, err := f.Undo(t.Context(), added.Receipt); err != nil {
		t.Fatal(err)
	}

	// LiveBudgets hides it; Undo restores exact store state; Redo ends it again.
	live, err := kernel.Query(t.Context(), f.Kernel, kernelread.LiveBudgets)
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 1 || live[0].ID != "food" {
		t.Errorf("LiveBudgets = %+v, want only food", live)
	}
	afterDump := f.Store.Dump()
	undoRec, err := f.Undo(t.Context(), rec)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
		t.Errorf("Undo of Remove did not restore exact store dump")
	}
	if _, err := f.Undo(t.Context(), undoRec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterDump, f.Store.Dump()) {
		t.Errorf("Redo of Remove did not restore exact store dump")
	}
}

func TestRemoveHardDeletesWhenNoPastMonthAndRemoveWithHistory(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "newcat", Name: "New", Kind: domain.KindExpense},
		domain.Category{ID: "oldcat", Name: "Old", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "newb", Name: "New", CategoryID: "newcat", Period: domain.PeriodMonthly, Limit: usd(5000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)},
		domain.Budget{ID: "oldb", Name: "Old", CategoryID: "oldcat", Period: domain.PeriodMonthly, Limit: usd(5000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)},
	)
	beforeNew := f.Store.Dump()
	newForm := form(t, api, "newb", time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC))
	recNew, err := api.Remove(t.Context(), "newb", newForm.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if all := kerneltest.All(t, f, kernel.Budgets); len(all) != 1 || all[0].ID != "oldb" {
		t.Errorf("new budget without past month should be hard-deleted, got %+v", all)
	}
	if _, err := f.Undo(t.Context(), recNew); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeNew, f.Store.Dump()) {
		t.Errorf("Undo of hard Remove did not restore exact store dump")
	}

	// RemoveWithHistory hard-deletes a budget that has past months.
	beforeOld := f.Store.Dump()
	oldForm := form(t, api, "oldb", time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC))
	recHist, err := api.RemoveWithHistory(t.Context(), "oldb", oldForm.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if all := kerneltest.All(t, f, kernel.Budgets); len(all) != 1 || all[0].ID != "newb" {
		t.Errorf("RemoveWithHistory should hard-delete oldb, got %+v", all)
	}
	if _, err := f.Undo(t.Context(), recHist); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeOld, f.Store.Dump()) {
		t.Errorf("Undo of RemoveWithHistory did not restore exact store dump")
	}
}
