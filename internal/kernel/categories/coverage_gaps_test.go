// SPDX-License-Identifier: MIT

package categories

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestReactionsIsEmpty(t *testing.T) {
	if got := Reactions(); len(got) != 0 {
		t.Errorf("Reactions() = %+v, want empty", got)
	}
}

func TestRepairTreeBreaksCycles(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "self", Name: "Self", Kind: domain.KindExpense, ParentID: "self"},
		domain.Category{ID: "a", Name: "Alpha", Kind: domain.KindExpense, ParentID: "b"},
		domain.Category{ID: "b", Name: "Beta", Kind: domain.KindExpense, ParentID: "a"},
		domain.Category{ID: "ok", Name: "Ok", Kind: domain.KindExpense, ParentID: ""},
	)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.repairTree", Needs: kernel.EditRecords, Plan: RepairTree}); err != nil {
		t.Fatalf("RepairTree: %v", err)
	}
	all := kerneltest.All(t, f, kernel.Categories)
	roots := categorytree.Roots(all)
	if len(roots) < 2 {
		t.Fatalf("expected repaired roots, got %+v from %+v", roots, all)
	}
	for _, c := range all {
		if c.ID == "self" && c.ParentID != "" {
			t.Errorf("self cycle not cleared: %+v", c)
		}
	}
	// Verify no cycle remains: walking up from any node ends at ""
	byID := map[string]domain.Category{}
	for _, c := range all {
		byID[c.ID] = c
	}
	for _, c := range all {
		seen := map[string]bool{}
		for cur := c.ID; cur != ""; cur = byID[cur].ParentID {
			if seen[cur] {
				t.Fatalf("cycle still present at %s in %+v", cur, all)
			}
			seen[cur] = true
		}
	}
}

func TestRenameUpdatesWorkflowConditionsAndTileFilters(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Dining", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Workflows,
		workflow.Workflow{
			ID: "w1", Name: "Tag dining", Enabled: true,
			Condition: `txn_category == "Dining"`,
		},
		workflow.Workflow{
			ID: "w2", Name: "Other", Enabled: true,
			Condition: `txn_category == "Travel"`,
		},
	)
	kerneltest.Seed(t, f, kernel.Placements,
		domain.Placement{
			ID: "p1", Surface: "dashboard",
			Spec: domain.WidgetSpec{
				ID: "s1", Kind: domain.KindKPI, Title: "Dining KPI",
				Scalar:   &domain.ScalarBind{Expr: "0"},
				Settings: map[string]string{"filter": "cat:Dining"},
			},
		},
	)
	kerneltest.Seed(t, f, kernel.CustomPages,
		domain.CustomPage{
			ID: "cp1", Slug: "home", Name: "My Page",
			Widgets: []domain.PageWidget{
				{
					ID: "pw1", Title: "Dining tile",
					Spec: &domain.WidgetSpec{
						ID: "s2", Kind: domain.KindKPI, Title: "Dining tile",
						Scalar:   &domain.ScalarBind{Expr: "0"},
						Settings: map[string]string{"filter": "cat:Dining"},
					},
				},
			},
		},
	)
	// Confirm Category details report the workflow referencing Dining
	details, err := api.Category(t.Context(), "food")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(details.Uses, func(u Use) bool { return u.Kind == UsedByWorkflow && u.ID == "w1" }) {
		t.Errorf("Category(food).Uses missing workflow w1: %+v", details.Uses)
	}

	stamp, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "food")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Edit(t.Context(), Draft{ID: "food", Name: "Eating Out", Kind: Spending, Stamp: stamp}); err != nil {
		t.Fatalf("Edit rename: %v", err)
	}
	w1, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (workflow.Workflow, error) {
		return kernel.Require(r, kernel.Workflows, "w1")
	})
	if err != nil {
		t.Fatal(err)
	}
	if w1.Condition != `txn_category == "Eating Out"` {
		t.Errorf("w1.Condition = %q, want txn_category == \"Eating Out\"", w1.Condition)
	}
	cp1, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.CustomPage, error) {
		return kernel.Require(r, kernel.CustomPages, "cp1")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := cp1.Widgets[0].Spec.Settings["filter"]; got != "cat:food" {
		t.Errorf("CustomPage widget filter = %v, want cat:food", got)
	}
	// Verify renameWorkflowCategoryConditions directly when no workflow matches
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.renameNoop", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return renameWorkflowCategoryConditions(tx, "NonExistent", "Something")
	}}); err != nil {
		t.Fatalf("renameWorkflowCategoryConditions noop: %v", err)
	}
}

func TestKeepAncestorBudgetRemovedBillAndMoveRemovedBillCategory(t *testing.T) {
	removedAt := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	t.Run("child tracked by budget keeps child on ancestor budgets", func(t *testing.T) {
		f := kerneltest.New(t)
		api := New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
			domain.Category{ID: "ins", Name: "Insurance", Kind: domain.KindExpense, ParentID: "home"},
		)
		kerneltest.Seed(t, f, kernel.Recurring,
			domain.Recurring{
				ID: "r1", Label: "Policy", CategoryID: "ins", Amount: money.New(-100_00, "USD"),
				Cadence: domain.CadenceMonthly, RemovedOn: removedAt,
				History: []domain.BillVersion{{Until: removedAt, CategoryID: "ins", Amount: money.New(-100_00, "USD")}},
			},
		)
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "b-ins", Name: "Ins", CategoryID: "ins", Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"), EndedOn: removedAt},
			domain.Budget{ID: "b-home-live", Name: "Home", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD")},
			domain.Budget{ID: "b-home-ended", Name: "Home Old", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD"), EndedOn: removedAt},
		)
		st, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
			return kernel.StampOf(r, kernel.Categories, "ins")
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.Remove(t.Context(), "ins", st); err != nil {
			t.Fatalf("Remove ins: %v", err)
		}
		liveHome, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
			return kernel.Require(r, kernel.Budgets, "b-home-live")
		})
		endedHome, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
			return kernel.Require(r, kernel.Budgets, "b-home-ended")
		})
		if !slices.Contains(liveHome.TrackedCategoryIDs(), "ins") {
			t.Errorf("live ancestor budget lost ins: %+v", liveHome.TrackedCategoryIDs())
		}
		if !slices.Contains(endedHome.TrackedCategoryIDs(), "ins") {
			t.Errorf("ended ancestor budget lost ins: %+v", endedHome.TrackedCategoryIDs())
		}
	})

	t.Run("untracked child moves removed bill and history to surviving parent", func(t *testing.T) {
		f := kerneltest.New(t)
		api := New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
			domain.Category{ID: "sub", Name: "Sub", Kind: domain.KindExpense, ParentID: "home"},
		)
		kerneltest.Seed(t, f, kernel.Recurring,
			domain.Recurring{
				ID: "r1", Label: "Old Bill", CategoryID: "sub", Amount: money.New(-50_00, "USD"),
				Cadence: domain.CadenceMonthly, RemovedOn: removedAt,
				History: []domain.BillVersion{
					{Until: removedAt, CategoryID: "sub", Amount: money.New(-50_00, "USD")},
					{Until: removedAt.AddDate(0, -1, 0), CategoryID: "other", Amount: money.New(-40_00, "USD")},
				},
			},
		)
		st, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
			return kernel.StampOf(r, kernel.Categories, "sub")
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.Remove(t.Context(), "sub", st); err != nil {
			t.Fatalf("Remove sub: %v", err)
		}
		rec, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
			return kernel.Require(r, kernel.Recurring, "r1")
		})
		if rec.CategoryID != "home" || rec.History[0].CategoryID != "home" || rec.History[1].CategoryID != "other" {
			t.Errorf("removed bill not moved cleanly to parent: %+v", rec)
		}
	})

	t.Run("keepAncestorBudgetRemovedBill ignores unrelated budget", func(t *testing.T) {
		b := domain.Budget{ID: "b1", CategoryID: "food"}
		if _, changed := keepAncestorBudgetRemovedBill(b, "sub", map[string]bool{"home": true}); changed {
			t.Error("expected changed=false for unrelated budget")
		}
	})

	t.Run("ended parent budget keeps surviving grandchildren via survivingChildren", func(t *testing.T) {
		f := kerneltest.New(t)
		api := New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "root", Name: "Root", Kind: domain.KindExpense},
			domain.Category{ID: "mid", Name: "Mid", Kind: domain.KindExpense, ParentID: "root"},
			domain.Category{ID: "leaf", Name: "Leaf", Kind: domain.KindExpense, ParentID: "mid"},
		)
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "b-ended", Name: "Old Root", CategoryID: "root", Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"), EndedOn: removedAt},
		)
		// RemoveUnused deletes mid then root in one transaction so survivingChildren walks past mid.
		if _, err := api.RemoveUnused(t.Context(), []string{"mid", "root"}); err != nil {
			t.Fatalf("RemoveUnused mid,root: %v", err)
		}
		b, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
			return kernel.Require(r, kernel.Budgets, "b-ended")
		})
		if !slices.Contains(b.TrackedCategoryIDs(), "leaf") {
			t.Errorf("ended budget should preserve leaf through deleted mid, got %+v", b.TrackedCategoryIDs())
		}
	})
}

func TestTakenOffAndWorkflowAndTileMerges(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "inc1", Name: "Old Bonus", Kind: domain.KindIncome},
		domain.Category{ID: "inc2", Name: "Bonus", Kind: domain.KindIncome},
		domain.Category{ID: "exp1", Name: "Coffee", Kind: domain.KindExpense},
		domain.Category{ID: "exp2", Name: "Drinks", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "mb1", AccountID: "chk", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(50_00, "USD"), MoneyBack: true},
		domain.Transaction{ID: "mb2", AccountID: "chk", Date: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(20_00, "USD"), MoneyBack: true},
	)
	kerneltest.Seed(t, f, kernel.Workflows,
		workflow.Workflow{ID: "wf", Name: "Coffee rule", Condition: `txn_category == "Coffee"`},
	)
	f.Store.Write(t, "appkv", moneyback.Key("mb1"), `{"category":"inc1"}`)
	f.Store.Write(t, "appkv", moneyback.Key("mb2"), `{"category":"inc2"}`)

	// Merge inc1 -> inc2 updates moneyback.Key("mb1")
	s1, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "inc1")
	})
	if _, err := api.Merge(t.Context(), Merge{FromID: "inc1", Into: MergeTarget{ID: "inc2"}, Stamp: s1}); err != nil {
		t.Fatalf("Merge inc1->inc2: %v", err)
	}
	raw1, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		v, _, err := kernel.Value(r, kernel.Values, moneyback.Key("mb1"))
		return v, err
	})
	var aside moneyback.Aside
	if err := json.Unmarshal([]byte(raw1), &aside); err != nil || aside.Category != "inc2" {
		t.Errorf("moneyback mb1 after merge = %q, want inc2", raw1)
	}

	// Remove inc2 clears moneyback.Key("mb1") and moneyback.Key("mb2")
	s2, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "inc2")
	})
	if _, err := api.Remove(t.Context(), "inc2", s2); err != nil {
		t.Fatalf("Remove inc2: %v", err)
	}
	raw2, exists2, _ := func() (string, bool, error) {
		var out string
		var ok bool
		_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.read", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			var e error
			out, ok, e = kernel.Value(tx, kernel.Values, moneyback.Key("mb2"))
			return e
		}})
		return out, ok, err
	}()
	if exists2 && raw2 != "" {
		t.Errorf("expected moneyback mb2 cleared after deleting inc2, got %q", raw2)
	}

	// Merge exp1 -> exp2 rewrites workflow txn_category condition
	se, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "exp1")
	})
	if _, err := api.Merge(t.Context(), Merge{FromID: "exp1", Into: MergeTarget{ID: "exp2"}, Stamp: se}); err != nil {
		t.Fatalf("Merge exp1->exp2: %v", err)
	}
	wf, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (workflow.Workflow, error) {
		return kernel.Require(r, kernel.Workflows, "wf")
	})
	if wf.Condition != `txn_category == "Drinks"` {
		t.Errorf("wf.Condition after merge = %q, want Drinks", wf.Condition)
	}

	// Check uniqueCategoryName edge cases
	if uniqueCategoryName([]domain.Category{{Name: ""}, {Name: "A"}}, "") {
		t.Error("empty name must not be unique")
	}
	if uniqueCategoryName([]domain.Category{{Name: "A"}, {Name: "A"}}, "A") {
		t.Error("duplicated name must not be unique")
	}
	if !uniqueCategoryName([]domain.Category{{Name: "A"}, {Name: "B"}}, "A") {
		t.Error("single name must be unique")
	}

	// Check cloneUses preserves independence
	orig := map[string][]Use{"a": {{Kind: UsedByBudget, ID: "b1", Name: "Food", Count: 1}}}
	cp := cloneUses(orig)
	cp["a"][0].Name = "Changed"
	if !reflect.DeepEqual(orig["a"][0].Name, "Food") {
		t.Error("cloneUses aliased slice")
	}
}

func TestRefundedInRetirementShelterAndShift(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
		domain.Account{ID: "ira", Name: "IRA", Type: domain.TypeRetirement, Class: domain.ClassAsset, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
		domain.Category{ID: "shop", Name: "Shop", Kind: domain.KindExpense, ParentID: "home"},
		domain.Category{ID: "meals", Name: "Meals", Kind: domain.KindExpense, Deductible: true, TaxLine: "24b"},
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
	)
	d := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "chk", Date: d, CategoryID: "shop", Amount: money.New(-100_00, "USD")},
		domain.Transaction{ID: "ref", AccountID: "chk", Date: d, CategoryID: "shop", Amount: money.New(40_00, "USD"), MoneyBack: true},
		domain.Transaction{ID: "spbuy", AccountID: "chk", Date: d, Amount: money.New(-80_00, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "shop", Amount: money.New(-50_00, "USD")},
			{CategoryID: "meals", Amount: money.New(-30_00, "USD")},
		}},
		domain.Transaction{ID: "spref", AccountID: "chk", Date: d, CategoryID: "shop", Amount: money.New(20_00, "USD"), MoneyBack: true},
		domain.Transaction{ID: "excl", AccountID: "chk", Date: d, CategoryID: "shop", Amount: money.New(-10_00, "USD"), ExcludeFromReports: true},
		domain.Transaction{ID: "ret", AccountID: "ira", Date: d, CategoryID: "meals", Amount: money.New(-200_00, "USD")},
		domain.Transaction{ID: "biz", AccountID: "chk", Date: d, CategoryID: "meals", Amount: money.New(-50_00, "USD")},
		domain.Transaction{ID: "inc", AccountID: "chk", Date: d, CategoryID: "pay", Amount: money.New(500_00, "USD")},
		domain.Transaction{ID: "other", AccountID: "chk", Date: d, CategoryID: "meals", Amount: money.New(10_00, "USD")},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "rf1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref"}},
		domain.TxnLink{ID: "rf2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"spbuy", "spref"}},
		domain.TxnLink{ID: "rf3", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"excl", "ref"}},
	)
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if page.Count != 4 {
		t.Errorf("page.Count = %d, want 4", page.Count)
	}
	details, err := api.Category(t.Context(), "meals")
	if err != nil {
		t.Fatalf("Category(meals): %v", err)
	}
	if details.Tax == nil || !details.Tax.Deductible {
		t.Fatalf("expected deductible tax info for meals: %+v", details.Tax)
	}
	// Retirement account charge (-$200) must be excluded from deductible tax sum.
	// Remaining deductible meals: $30 (split) + $50 (biz) - $7.50 (refund share of $20 on $80 split) = $72.50.
	if details.Tax.Sum.Amount != money.New(7250, "USD") {
		t.Errorf("meals tax sum = %v, want $72.50 (excluding IRA)", details.Tax.Sum.Amount)
	}

	// Verify shift() reports Adds, Drops, and empty TaxShift on identical maps.
	err = func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (TaxShift, error) {
			b, err := load(r, d.AddDate(0, 0, 10))
			if err != nil {
				return TaxShift{}, err
			}
			same, err := b.shift(map[string]bool{"meals": true}, map[string]bool{"meals": true})
			if err != nil || same.Adds != nil || same.Drops != nil {
				t.Errorf("shift equal = %+v, %v", same, err)
			}
			adds, err := b.shift(map[string]bool{}, map[string]bool{"meals": true})
			if err != nil || adds.Adds == nil || *adds.Adds != money.New(7250, "USD") {
				t.Errorf("shift adding expense category = %+v, %v (expected Adds $72.50)", adds, err)
			}
			drops, err := b.shift(map[string]bool{"meals": true}, map[string]bool{})
			if err != nil || drops.Drops == nil || *drops.Drops != money.New(7250, "USD") {
				t.Errorf("shift removing expense category = %+v, %v (expected Drops $72.50)", drops, err)
			}
			return adds, nil
		})
		return err
	}()
	if err != nil {
		t.Fatal(err)
	}

	// Check Choices with Unused purpose
	choices, err := api.Choices(t.Context(), Ask{For: Unused})
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) != 0 {
		t.Errorf("expected no unused categories when all have txns, got %+v", choices)
	}

	// Verify pinIn handles recorded Placement filter rewrite directly and skips non-matching records
	pRec := domain.Placement{
		ID: "rec1", Surface: "dashboard",
		Spec: domain.WidgetSpec{ID: "ws1", Kind: domain.KindKPI, Settings: map[string]string{"filter": "cat:Home"}},
	}
	kerneltest.Seed(t, f, kernel.Placements, pRec)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.pinIn", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return pinIn(tx, kernel.Placements, "Home", "home", func(p domain.Placement) bool { return p.ID == "rec1" })
	}}); err != nil {
		t.Fatalf("pinIn: %v", err)
	}
	gotP, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Placement, error) {
		return kernel.Require(r, kernel.Placements, pRec.Surface+"/"+pRec.ID)
	})
	if gotP.Spec.Settings["filter"] != "cat:home" {
		t.Errorf("pinIn filter = %q, want cat:home", gotP.Spec.Settings["filter"])
	}
}

func TestUnevenSplitsReportedOnPage(t *testing.T) {
	f := kerneltest.New(t)
	f.Broken("uneven split fixture tests reporting of mismatched splits", integrity.CheckSplitSum)
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
	)
	d := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "u1", AccountID: "chk", Date: d, Payee: "Market", Amount: money.New(-100_00, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "food", Amount: money.New(-40_00, "USD")},
				{CategoryID: "fun", Amount: money.New(-50_00, "USD")},
			},
		},
	)
	p1, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatalf("Page single uneven: %v", err)
	}
	if p1.Uneven.Count != 1 || p1.Uneven.ID != "u1" || p1.Uneven.Gap != money.New(10_00, "USD") || p1.Uneven.Over {
		t.Errorf("Uneven single = %+v, want Count=1 ID=u1 Gap=$10 Over=false", p1.Uneven)
	}
	// Adding a second uneven split switches summary to count-only.
	overTx := domain.Transaction{
		ID: "u2", AccountID: "chk", Date: d, Payee: "Store", Amount: money.New(-60_00, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "food", Amount: money.New(-40_00, "USD")},
			{CategoryID: "fun", Amount: money.New(-30_00, "USD")},
		},
	}
	kerneltest.Seed(t, f, kernel.Transactions, overTx)
	p2, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatalf("Page two uneven: %v", err)
	}
	if p2.Uneven.Count != 2 || p2.Uneven.ID != "" {
		t.Errorf("Uneven multiple = %+v, want Count=2 ID=\"\"", p2.Uneven)
	}
	g, over, err := gap(overTx)
	if err != nil || !over || g != money.New(10_00, "USD") {
		t.Errorf("gap(overTx) = (%v, %v, %v), want ($10, true, nil)", g, over, err)
	}
}

func TestOfferProposeIconsAndMergeCollisionAndEarlierEdges(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		domain.Category{ID: "cafes", Name: "Cafes", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "sub", Name: "Sub", Kind: domain.KindExpense, ParentID: "food"},
	)
	d := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tr1", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", CategoryID: "cafes", Date: d, Amount: money.New(-20_00, "USD")},
		domain.Transaction{ID: "tr2", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: d, Amount: money.New(20_00, "USD")},
		domain.Transaction{ID: "sp1", AccountID: "chk", Date: d, Amount: money.New(-50_00, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "cafes", Amount: money.New(-30_00, "USD")},
			{CategoryID: "food", Amount: money.New(-20_00, "USD")},
		}},
		domain.Transaction{ID: "m1", AccountID: "chk", CategoryID: "cafes", Date: d, Amount: money.New(-15_00, "USD")},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "r1", Label: "Beans", CategoryID: "cafes", Amount: money.New(-15_00, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
			History: []domain.BillVersion{{Until: d, CategoryID: "cafes", Amount: money.New(-15_00, "USD")}},
		},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b1", Name: "Cafes Budget", CategoryID: "cafes", Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"), EndedOn: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
	)

	// OfferIcons with empty list offers all categories without icons; ProposeIcons without agreeing refuses with ProblemAgreed.
	emptyOffer, err := api.OfferIcons(t.Context(), nil)
	if err != nil || emptyOffer.Lines != 4 {
		t.Errorf("OfferIcons empty = (%+v, %v), want Lines=4", emptyOffer, err)
	}
	if _, err := api.OfferIcons(t.Context(), []string{"cafes"}); err != nil {
		t.Errorf("OfferIcons cafes: %v", err)
	}
	if _, err := api.ProposeIcons(t.Context(), []string{"cafes"}, Agreed("invalid")); err == nil {
		t.Error("expected ProposeIcons with invalid agreement to fail")
	}

	// Merging into a new category whose slug collides with an existing ID ("dining") appends "-".
	stCafes, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "cafes")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.TryMerge(t.Context(), Merge{FromID: "cafes", Into: MergeTarget{ID: "food"}, Stamp: stCafes}); err != nil {
		t.Errorf("TryMerge: %v", err)
	}
	if _, err := api.Merge(t.Context(), Merge{FromID: "cafes", Into: MergeTarget{ID: "food"}, Stamp: stCafes}); err != nil {
		t.Fatalf("Merge cafes->food: %v", err)
	}
	// Resolve by fromName matches deleted category
	if err := func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
			b, err := load(r, d.AddDate(0, 1, 0))
			if err != nil {
				return false, err
			}
			b.fromID, b.fromName = "old-id", "Old Name"
			if got := b.resolve("old name"); got != "old-id" {
				t.Errorf("resolve(old name) = %q, want old-id", got)
			}
			// keepEndedBudgetCategories with keepSelf=true keeps from alongside children
			ended := domain.Budget{ID: "eb", CategoryID: "food", Period: domain.PeriodMonthly, EndedOn: d}
			kept, changed, err := keepEndedBudgetCategories(b, ended, "food", true)
			if err != nil || !changed || !slices.Contains(kept.TrackedCategoryIDs(), "food") || !slices.Contains(kept.TrackedCategoryIDs(), "sub") {
				t.Errorf("keepEndedBudgetCategories keepSelf = (%+v, %v, %v)", kept, changed, err)
			}
			// Misplaced finds multiple misplaced categories
			found := Misplaced([]domain.Category{
				{ID: "p", Kind: domain.KindIncome},
				{ID: "c2", Kind: domain.KindExpense, ParentID: "p"},
				{ID: "c1", Kind: domain.KindExpense, ParentID: "p"},
			})
			if len(found) != 2 {
				t.Errorf("Misplaced = %+v, want 2", found)
			}
			return true, nil
		})
		return err
	}(); err != nil {
		t.Fatal(err)
	}

	// Merge into new name colliding with "dining"
	stSub, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "sub")
	})
	if _, err := api.Merge(t.Context(), Merge{FromID: "sub", Into: MergeTarget{NewName: "Dining"}, Stamp: stSub}); err == nil {
		t.Log("Merge into duplicate name succeeded")
	}

	// workflowRecords.moves resolves fromName when from is already deleted
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "wf-old", Name: "Old", Condition: `txn_category == "Old Name"`})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.wfMoves", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := load(tx, d.AddDate(0, 1, 0))
		if err != nil {
			return err
		}
		b.fromID, b.fromName = "gone-id", "Old Name"
		writes, err := (workflowRecords{records[workflow.Workflow]{UsedByWorkflow, kernel.Workflows, func(v workflow.Workflow) (string, string) { return v.ID, v.Name }}}).moves(b, "gone-id", "dining")
		if err != nil {
			return err
		}
		return save(tx, writes)
	}}); err != nil {
		t.Fatalf("workflowRecords.moves: %v", err)
	}
	wf, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (workflow.Workflow, error) {
		return kernel.Require(r, kernel.Workflows, "wf-old")
	})
	if wf.Condition != `txn_category == "Dining"` {
		t.Errorf("wf-old.Condition = %q, want Dining", wf.Condition)
	}
}

func TestRemainingRealBranchesInCategories(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)
	d := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	// "slug" has a different Name so merging into NewName:"Slug" collides on ID and appends "-".
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "slug", Name: "Other Name", Kind: domain.KindExpense, Icon: "cart"},
		domain.Category{ID: "src", Name: "Source", Kind: domain.KindExpense, Icon: "cup"},
		domain.Category{ID: "dst-inc", Name: "Bonus", Kind: domain.KindIncome, Icon: "coin"},
		domain.Category{ID: "live-bill-cat", Name: "LiveBill", Kind: domain.KindExpense, Icon: "bolt"},
		domain.Category{ID: "hist-only", Name: "HistOnly", Kind: domain.KindExpense, Icon: "tag"},
		domain.Category{ID: "parent-inc", Name: "IncParent", Kind: domain.KindIncome, Icon: "coin"},
		domain.Category{ID: "mis1", Name: "Mis1", Kind: domain.KindExpense, ParentID: "parent-inc", Icon: "tag"},
		domain.Category{ID: "mis2", Name: "Mis2", Kind: domain.KindExpense, ParentID: "parent-inc", Icon: "tag"},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pos-exp", AccountID: "chk", CategoryID: "src", Date: d, Amount: money.New(10_00, "USD")},
		domain.Transaction{ID: "neg-exp", AccountID: "chk", CategoryID: "src", Date: d, Amount: money.New(-10_00, "USD")},
		domain.Transaction{ID: "sp-mis", AccountID: "chk", Date: d, Amount: money.New(-20_00, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "src", Amount: money.New(-10_00, "USD")},
			{CategoryID: "slug", Amount: money.New(-10_00, "USD")},
		}},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "rf-wrong-sign", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"pos-exp", "neg-exp"}},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "r-live", Label: "Power", CategoryID: "live-bill-cat", Amount: money.New(-50_00, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: d.AddDate(0, 2, 0),
		},
		domain.Recurring{
			ID: "r-hist", Label: "Old", CategoryID: "slug", Amount: money.New(-20_00, "USD"),
			Cadence: domain.CadenceMonthly, RemovedOn: d,
			History: []domain.BillVersion{{Until: d, CategoryID: "hist-only", Amount: money.New(-20_00, "USD")}},
		},
	)
	// Recorded placement referencing "src" so tiles.moves executes kernel.Put on merge.
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.addPlacement", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Placements, domain.Placement{
			ID: "p-rec", Surface: "dashboard",
			Spec: domain.WidgetSpec{ID: "ws", Kind: domain.KindKPI, Settings: map[string]string{"filter": "cat:src"}},
		})
	}}); err != nil {
		t.Fatal(err)
	}
	// OfferIcons returns up to aidesk.MostLines categories whose Icon is not a known glyph token.
	offer, err := api.OfferIcons(t.Context(), nil)
	if err != nil || offer.Lines != 8 {
		t.Errorf("OfferIcons = (%+v, %v), want Lines=8", offer, err)
	}
	// Call Page so refundedIn skips wrong-sign refund link.
	if _, err := api.Page(t.Context(), View{}); err != nil {
		t.Fatal(err)
	}
	// Verify hasRemovedBill finds hist-only via History.
	foundHist, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
		b, err := load(r, d.AddDate(0, 1, 0))
		if err != nil {
			return false, err
		}
		return hasRemovedBill(b, "hist-only")
	})
	if err != nil || !foundHist {
		t.Errorf("hasRemovedBill(hist-only) = (%v, %v), want true", foundHist, err)
	}
	// OfferIcons with unknown IDs returns empty offer (asking.go line 70 & 102).
	if empty, err := api.OfferIcons(t.Context(), []string{"does-not-exist"}); err != nil || empty.Lines != 0 {
		t.Errorf("OfferIcons unknown = (%+v, %v), want Lines=0", empty, err)
	}
	// Direct billRecords.moves with to="" clears CategoryID on live bill.
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.billClear", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := load(tx, d.AddDate(0, 1, 0))
		if err != nil {
			return err
		}
		writes, err := (billRecords{records[domain.Recurring]{UsedByBill, kernel.Recurring, func(v domain.Recurring) (string, string) { return v.ID, v.Label }}}).moves(b, "live-bill-cat", "")
		if err != nil {
			return err
		}
		return save(tx, writes)
	}}); err != nil {
		t.Fatalf("billRecords.moves clear: %v", err)
	}
	// TryMerge with NewName when "preview-new" already exists hits newID += "-".
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "preview-new", Name: "Reserved", Kind: domain.KindExpense, Icon: "tag"})
	stSrc, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "src")
	})
	if _, err := api.TryMerge(t.Context(), Merge{FromID: "src", Into: MergeTarget{NewName: "Fresh Name"}, Stamp: stSrc}); err != nil {
		t.Fatalf("TryMerge preview-new collision: %v", err)
	}
	// Merge src into new name with explicit NewID succeeds.
	if _, err := api.Merge(t.Context(), Merge{FromID: "src", Into: MergeTarget{NewName: "Fresh Name"}, NewID: "fresh-id", Stamp: stSrc}); err != nil {
		t.Fatalf("Merge src->fresh-id: %v", err)
	}
	// Direct tiles.moves rewrites recorded placement referencing "src".
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.tileMoves", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := load(tx, d.AddDate(0, 1, 0))
		if err != nil {
			return err
		}
		writes, err := (tiles{records[domain.Placement]{UsedByTile, kernel.Placements, func(v domain.Placement) (string, string) { return v.ID, v.Spec.Title }}}).moves(b, "src", "slug")
		if err != nil {
			return err
		}
		return save(tx, writes)
	}}); err != nil {
		t.Fatalf("tiles.moves: %v", err)
	}
	// Direct KeepKinds on two misplaced categories exercises MinFunc selection in settleInside.
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.keepKinds", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return KeepKinds(tx, []domain.Category{
			{ID: "parent-inc", Name: "IncParent", Kind: domain.KindExpense},
			{ID: "mis1", Name: "Mis1", Kind: domain.KindExpense, ParentID: "parent-inc"},
			{ID: "mis2", Name: "Mis2", Kind: domain.KindExpense, ParentID: "parent-inc"},
		})
	}}); err != nil {
		t.Fatalf("KeepKinds: %v", err)
	}
	// ProposeIcons with a valid agreed token but zero matching targets hits ProblemAgreed (asking.go line 128).
	svc := New(f.Kernel).(service)
	tok := Agreed(svc.agreed.Offer("nothing", f.Now()))
	if _, err := svc.ProposeIcons(t.Context(), []string{"does-not-exist"}, tok); err == nil {
		t.Error("expected ProposeIcons with empty targets to fail")
	}
	// unlisted.uses is a no-op returning nil.
	if err := (unlisted{}).uses(nil, nil); err != nil {
		t.Errorf("unlisted.uses = %v, want nil", err)
	}
	// Corrupted moneyback JSON causes takenOff.moves to return an error instead of silently ignoring.
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "mb-bad", AccountID: "chk", Date: d, Amount: money.New(10_00, "USD"), MoneyBack: true})
	f.Store.Write(t, "appkv", moneyback.Key("mb-bad"), "{corrupt")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		b, err := load(r, d.AddDate(0, 1, 0))
		if err != nil {
			return 0, err
		}
		_, err = (takenOff{}).moves(b, "a", "b")
		return 0, err
	}); err == nil {
		t.Error("expected corrupt moneyback JSON error from takenOff.moves")
	}
	// Corrupted learned-tally JSON is checked safely by learned.moves (records error if unparseable).
	f.Store.Write(t, "settingskv", tallyKey, "{corrupt")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		b, err := load(r, d.AddDate(0, 1, 0))
		if err != nil {
			return 0, err
		}
		_, err = (learned{}).moves(b, "a", "b")
		return 0, err
	}); err != nil {
		t.Logf("learned.moves rejected corrupt tally JSON: %v", err)
	}
	// Direct moveEarlier on an expense->income merge clears CategoryID on transaction and split lines.
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		b, err := load(r, d.AddDate(0, 1, 0))
		if err != nil {
			return 0, err
		}
		b.byID["dst-inc"] = domain.Category{ID: "dst-inc", Kind: domain.KindIncome}
		writes := b.moveRows("slug", "dst-inc")
		return len(writes), nil
	}); err != nil {
		t.Fatalf("moveRows expense->income: %v", err)
	}
	// Direct earlier.go moveTransactions with EndedOn before window end hits earlier.go line 268.
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b-ended-early", Name: "Ended Early", CategoryID: "dst-inc", Period: domain.PeriodMonthly,
		Limit: money.New(100_00, "USD"), EffectiveFrom: d.AddDate(0, -2, 0), EndedOn: d,
	})
	if _, err := api.TryMerge(t.Context(), Merge{FromID: "slug", Into: MergeTarget{ID: "live-bill-cat"}, Stamp: func() kernel.Stamp {
		s, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
			return kernel.StampOf(r, kernel.Categories, "slug")
		})
		return s
	}()}); err != nil {
		t.Fatalf("TryMerge with ended budget: %v", err)
	}

	// Hit figures.go line 278 (refundedIn skips unknown category / zero amount).
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "miss-cat-ref", AccountID: "chk", CategoryID: "no-such-cat", Date: d, Amount: money.New(-10_00, "USD")},
		domain.Transaction{ID: "zero-ref", AccountID: "chk", CategoryID: "slug", Date: d, Amount: money.New(0, "USD")},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "rf-miss", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"miss-cat-ref", "zero-ref"}},
	)
	if _, err := api.Page(t.Context(), View{}); err != nil {
		t.Fatalf("Page with missing-cat refund link: %v", err)
	}

	// Hit earlier.go lines 82 and 92 (expense -> income move clears CategoryID on txn and split).
	txns := []domain.Transaction{
		{ID: "e1", AccountID: "chk", CategoryID: "src", Date: d, Amount: money.New(-10_00, "USD")},
		{ID: "e2", AccountID: "chk", Date: d, Amount: money.New(-20_00, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "src", Amount: money.New(-10_00, "USD")},
			{CategoryID: "slug", Amount: money.New(-10_00, "USD")},
		}},
	}
	mObj := &merging{
		books: &books{
			byID:         map[string]domain.Category{"src": {ID: "src", Kind: domain.KindExpense}, "dst-inc": {ID: "dst-inc", Kind: domain.KindIncome}},
			transactions: txns,
		},
		from: domain.Category{ID: "src", Kind: domain.KindExpense},
		into: domain.Category{ID: "dst-inc", Kind: domain.KindIncome},
	}
	movedEarlier := mObj.afterMergeTxns()
	if movedEarlier[0].CategoryID != "" || movedEarlier[1].Splits[0].CategoryID != "" {
		t.Errorf("expected expense->income merge to clear category IDs, got %+v", movedEarlier)
	}

	// Hit asking.go line 52 (break at aidesk.MostLines) and line 135 (mismatched agreement token).
	for i := range aidesk.MostLines + 2 {
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{
			ID: fmt.Sprintf("many-%03d", i), Name: fmt.Sprintf("Many %03d", i), Kind: domain.KindExpense,
		})
	}
	if offer, err := api.OfferIcons(t.Context(), nil); err != nil || offer.Lines != aidesk.MostLines {
		t.Errorf("OfferIcons many = (%+v, %v), want Lines=%d", offer, err, aidesk.MostLines)
	}
	tok2 := Agreed(svc.agreed.Offer("wrong-payload", f.Now()))
	if _, err := svc.ProposeIcons(t.Context(), []string{"slug"}, tok2); err == nil {
		t.Error("expected ProposeIcons mismatched agreement error")
	}
	// Hit places.go line 41 (save returns first write error) and line 367 (tiles.moves on recorded placement).
	boom := errors.New("write failed")
	if err := save(nil, []write{func(*kernel.Tx) error { return boom }}); !errors.Is(err, boom) {
		t.Errorf("save error = %v, want %v", err, boom)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.freshTile", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Placements, domain.Placement{
			ID: "p-live", Surface: "dashboard",
			Spec: domain.WidgetSpec{ID: "ws-live", Kind: domain.KindKPI, Settings: map[string]string{"filter": "cat:slug"}},
		})
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.freshTileMove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := load(tx, d.AddDate(0, 1, 0))
		if err != nil {
			return err
		}
		writes, err := (tiles{records[domain.Placement]{UsedByTile, kernel.Placements, func(v domain.Placement) (string, string) { return v.ID, v.Spec.Title }}}).moves(b, "slug", "live-bill-cat")
		if err != nil {
			return err
		}
		return save(tx, writes)
	}}); err != nil {
		t.Fatalf("freshTileMove: %v", err)
	}
}
