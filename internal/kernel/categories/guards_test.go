// SPDX-License-Identifier: MIT

package categories_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestEndedBudgetDedupsAndSingleChildKeepsCategoryIDsEmpty(t *testing.T) {
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)
	ended := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)

	t.Run("parent and child tracked deduplicated", func(t *testing.T) {
		f, api := empty(t)
		kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("groc", "Groceries", "food"))
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
			ID: "b", Name: "Food", CategoryID: "food", CategoryIDs: []string{"food", "groc"},
			Period: domain.PeriodMonthly, Limit: money.New(200_00, "USD"), EffectiveFrom: sep, EndedOn: ended,
		})
		food := find(t, page(t, api, ""), "food")
		if _, err := api.Remove(t.Context(), "food", food.Stamp); err != nil {
			t.Fatal(err)
		}
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
			b, _, err := kernel.Get(r, kernel.Budgets, "b")
			return b, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.CategoryIDs, []string{"groc"}) {
			t.Fatalf("CategoryIDs = %v, want [groc] without duplicates", got.CategoryIDs)
		}
	})

	t.Run("single child leaves CategoryIDs empty", func(t *testing.T) {
		f, api := empty(t)
		kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("groc", "Groceries", "food"))
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
			ID: "b", Name: "Food", CategoryID: "food",
			Period: domain.PeriodMonthly, Limit: money.New(200_00, "USD"), EffectiveFrom: sep, EndedOn: ended,
		})
		food := find(t, page(t, api, ""), "food")
		if _, err := api.Remove(t.Context(), "food", food.Stamp); err != nil {
			t.Fatal(err)
		}
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
			b, _, err := kernel.Get(r, kernel.Budgets, "b")
			return b, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.CategoryID != "groc" || len(got.CategoryIDs) != 0 {
			t.Fatalf("budget = {CategoryID:%q CategoryIDs:%v}, want CategoryID=groc and empty CategoryIDs", got.CategoryID, got.CategoryIDs)
		}
	})
}

func TestRemovedBillStaysWhenBudgetTracksChildAndWalksPastDeletedParent(t *testing.T) {
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)

	t.Run("kept directly tracked child keeps removed bill", func(t *testing.T) {
		f, api := empty(t)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
		kerneltest.Seed(t, f, kernel.Categories, spending("top", "Top", ""), spending("child", "Child", "top"))
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
			ID: "b", Name: "Child", CategoryID: "child", Period: domain.PeriodMonthly,
			Limit: money.New(200_00, "USD"), EffectiveFrom: sep, EndedOn: time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC),
		})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "bill", Label: "Old Bill", AccountID: "chk", CategoryID: "child",
			Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: sep, RemovedOn: sep,
		})
		child := find(t, page(t, api, ""), "top").In[0]
		if _, err := api.Remove(t.Context(), "child", child.Stamp); err != nil {
			t.Fatal(err)
		}
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
			v, _, err := kernel.Get(r, kernel.Recurring, "bill")
			return v, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.CategoryID != "child" {
			t.Fatalf("removed bill moved to %q, want child", got.CategoryID)
		}
	})

	t.Run("remove unused walks past deleted intermediate parent", func(t *testing.T) {
		f, api := empty(t)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
		kerneltest.Seed(t, f, kernel.Categories,
			spending("grand", "Grand", ""), spending("mid", "Mid", "grand"), spending("leaf", "Leaf", "mid"),
		)
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "bill", Label: "Old Bill", AccountID: "chk", CategoryID: "leaf",
			Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: sep, RemovedOn: sep,
		})
		if _, err := api.RemoveUnused(t.Context(), []string{"mid", "leaf"}); err != nil {
			t.Fatal(err)
		}
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
			v, _, err := kernel.Get(r, kernel.Recurring, "bill")
			return v, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.CategoryID != "grand" {
			t.Fatalf("removed bill category = %q, want grand", got.CategoryID)
		}
	})
}

func TestMergeLeavesAmbiguousWorkflowConditionUntouched(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories,
		spending("p1", "P1", ""), spending("p2", "P2", ""),
		spending("a", "Dup", "p1"), spending("b", "Dup", "p2"),
		spending("target", "Target", ""),
	)
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{
		ID: "wf", Name: "Dup rule", Enabled: true, Condition: `txn_category == "Dup"`,
	})
	if _, err := api.Merge(t.Context(), merge(t, api, "a", categories.MergeTarget{ID: "target"})); err != nil {
		t.Fatal(err)
	}
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (workflow.Workflow, error) {
		v, _, err := kernel.Get(r, kernel.Workflows, "wf")
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Condition != `txn_category == "Dup"` {
		t.Fatalf("ambiguous workflow condition rewritten to %q", got.Condition)
	}
}

func TestEarlierBudgetGuards(t *testing.T) {
	oct := time.Date(today.Year(), today.Month()-2, 5, 0, 0, 0, 0, time.UTC)
	nov := time.Date(today.Year(), today.Month()-1, 5, 0, 0, 0, 0, time.UTC)
	novStart := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	curDay := time.Date(today.Year(), today.Month(), 2, 0, 0, 0, 0, time.UTC)

	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "alice", Name: "Alice", Role: domain.RoleOwner},
		domain.Member{ID: "bob", Name: "Bob", Role: domain.RoleAdmin},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Currency: "USD"},
		domain.Account{ID: "jpy", Name: "Yen", Currency: "JPY"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		spending("food", "Food", ""),
		spending("shop", "Shop", "food"),
		spending("trip", "Trip", ""),
		spending("rail", "Rail", "trip"),
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "before", AccountID: "chk", Date: oct, CategoryID: "shop", Amount: money.New(-40_00, "USD")},
		domain.Transaction{ID: "cur", AccountID: "chk", Date: curDay, CategoryID: "shop", Amount: money.New(-60_00, "USD")},
		domain.Transaction{ID: "bobTx", AccountID: "chk", Date: nov, CategoryID: "shop", MemberID: "bob", Amount: money.New(-25_00, "USD")},
		domain.Transaction{ID: "incTx", AccountID: "chk", Date: nov, CategoryID: "shop", Amount: money.New(15_00, "USD")},
		domain.Transaction{ID: "jpyTx", AccountID: "jpy", Date: nov, CategoryID: "rail", Amount: money.New(-500, "JPY")},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID: "bSave", Name: "SaveGoal", CategoryID: "food", Direction: domain.DirectionSave,
			Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"), EffectiveFrom: novStart,
		},
		domain.Budget{
			ID: "bAlice", Name: "AliceFood", CategoryID: "food", Scope: domain.ScopeIndividual, OwnerID: "alice",
			Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"), EffectiveFrom: novStart,
		},
		domain.Budget{
			ID: "bShared", Name: "SharedFood", CategoryID: "food", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			Period: domain.PeriodMonthly, Limit: money.New(200_00, "USD"), EffectiveFrom: novStart,
		},
		domain.Budget{
			ID: "bTrip", Name: "TripBudget", CategoryID: "trip", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			Period: domain.PeriodMonthly, Limit: money.New(200_00, "USD"), EffectiveFrom: novStart,
		},
	)

	form := must[categories.Form](t)(api.Form(t.Context(), "shop", ""))
	form.Draft.PartOfID = ""
	eff := must[categories.EditEffects](t)(api.TryEdit(t.Context(), form.Draft))
	// Only SharedFood should warn (bSave is DirectionSave; bAlice ignores bob's txn and incTx is income;
	// before is prior to EffectiveFrom; cur is current month).
	if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "SharedFood" {
		t.Fatalf("Earlier = %+v, want only [SharedFood]", eff.Earlier)
	}
	if !eff.Earlier[0].Month.Equal(novStart) {
		t.Errorf("Month = %v, want %v", eff.Earlier[0].Month, novStart)
	}
	if eff.Earlier[0].Before != money.New(25_00, "USD") || eff.Earlier[0].After != money.New(0, "USD") {
		t.Errorf("Before/After = %v -> %v, want 25 USD -> 0 USD", eff.Earlier[0].Before, eff.Earlier[0].After)
	}

	// Unrated foreign currency reports Missing instead of silently treating it as $0.
	tripForm := must[categories.Form](t)(api.Form(t.Context(), "rail", ""))
	tripForm.Draft.PartOfID = ""
	tripEff := must[categories.EditEffects](t)(api.TryEdit(t.Context(), tripForm.Draft))
	if len(tripEff.Earlier) != 1 || tripEff.Earlier[0].Name != "TripBudget" || !slices.Equal(tripEff.Earlier[0].Missing, []string{"JPY"}) {
		t.Fatalf("TripBudget Earlier = %+v, want Missing=[JPY]", tripEff.Earlier)
	}
}
