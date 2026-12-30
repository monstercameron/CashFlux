// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (w *catMergeWorld) budgetLine(id string, month time.Time) *budgets.Line {
	w.t.Helper()
	p, err := w.h.Budgets.Page(w.t.Context(), budgets.View{From: month, To: month.AddDate(0, 1, -1)})
	if err != nil {
		w.t.Fatal(err)
	}
	for i := range p.Budgets {
		if p.Budgets[i].ID == id {
			line := p.Budgets[i]
			return &line
		}
	}
	return nil
}

func (w *catMergeWorld) removeCategory(id string) (categories.Removed, error) {
	d, err := w.h.Categories.Category(w.t.Context(), id)
	if err != nil {
		return categories.Removed{}, err
	}
	return w.h.Categories.Remove(w.t.Context(), id, d.Stamp)
}

// Deleting a parent category whose budget ended must not rewrite ended months:
// Food -> Groceries ($300 in Nov) + Restaurants ($100 in Nov), budget Food $350, removed 20 Dec, delete Food -> Nov stays $400 over.
func TestDeleteParentOfEndedBudget(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories,
		spendCat("food", "Food", ""),
		spendCat("shop", "Groceries", "food"),
		spendCat("out", "Restaurants", "food"),
	)
	seedInto(w, kernel.Transactions,
		catTx("a", catTestDay(2026, 11, 3), "shop", -300_00),
		catTx("b", catTestDay(2026, 11, 9), "out", -100_00),
	)
	seedInto(w, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly,
		Limit: catTestUSD(350_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		EffectiveFrom: catTestDay(2026, 9, 1),
	})
	nov := catTestDay(2026, 11, 1)
	l := w.budgetLine("b", nov)
	if l == nil || l.Gone() != catTestUSD(400_00) || l.State != budgets.Over {
		t.Fatalf("start nov = %+v, want $400.00 over", l)
	}
	dec := catTestDay(2026, 12, 1)
	decLine := w.budgetLine("b", dec)
	if _, err := w.h.Budgets.Remove(t.Context(), decLine.ID, decLine.Stamp); err != nil {
		t.Fatal(err)
	}
	d, err := w.h.Categories.Category(t.Context(), "food")
	if err != nil {
		t.Fatal(err)
	}
	if d.Used {
		t.Fatalf("food should not require a replacement question (proposal b)")
	}
	rem, err := w.removeCategory("food")
	if err != nil {
		t.Fatal(err)
	}
	if l = w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(400_00) || l.State != budgets.Over {
		t.Fatalf("after delete nov = %+v, want $400.00 over", l)
	}
	undo, err := w.h.Kernel.Undo(t.Context(), rem.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(w, kernel.Budgets)[0]; len(got.CategoryIDs) != 0 || got.CategoryID != "food" {
		t.Fatalf("after undo budget = %+v, want CategoryID=food CategoryIDs=nil", got)
	}
	if l = w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(400_00) || l.State != budgets.Over {
		t.Fatalf("after undo nov = %+v, want $400.00 over", l)
	}
	if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
		t.Fatal(err)
	}
	if l = w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(400_00) || l.State != budgets.Over {
		t.Fatalf("after redo nov = %+v, want $400.00 over", l)
	}
}

// Deleting a chain of parent and child categories with RemoveUnused in either order keeps ended budget months intact.
func TestDeleteChainOfEndedBudget(t *testing.T) {
	for _, order := range [][]string{{"food", "shop"}, {"shop", "food"}} {
		t.Run(fmt.Sprintf("%v", order), func(t *testing.T) {
			w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
			seedInto(w, kernel.Categories,
				spendCat("food", "Food", ""),
				spendCat("shop", "Groceries", "food"),
				spendCat("bakery", "Bakery", "shop"),
			)
			seedInto(w, kernel.Transactions, catTx("a", catTestDay(2026, 11, 3), "bakery", -120_00))
			seedInto(w, kernel.Budgets, domain.Budget{
				ID: "b", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly,
				Limit: catTestUSD(100_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				EffectiveFrom: catTestDay(2026, 9, 1), EndedOn: catTestDay(2026, 12, 1),
			})
			if _, err := w.h.Categories.RemoveUnused(t.Context(), order); err != nil {
				t.Fatal(err)
			}
			nov := catTestDay(2026, 11, 1)
			if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(120_00) || l.State != budgets.Over {
				t.Fatalf("after RemoveUnused %v nov = %+v, want $120.00 over", order, l)
			}
		})
	}
}

// Law: deleting a category changes no month that is over, in any budget, running or ended.
func TestDeleteCategoryPreservesEndedMonthsRandom(t *testing.T) {
	pastMonths := []time.Time{catTestDay(2026, 10, 1), catTestDay(2026, 11, 1)}
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed)+1, 42))
		w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
		nCats := 3 + r.IntN(5)
		cats := make([]domain.Category, nCats)
		for i := range nCats {
			parent := ""
			if i > 0 && r.IntN(2) == 0 {
				parent = cats[r.IntN(i)].ID
			}
			cats[i] = spendCat(fmt.Sprintf("c%d", i), fmt.Sprintf("Cat %d", i), parent)
		}
		seedInto(w, kernel.Categories, cats...)
		// Only put transactions on some categories so others remain deletable.
		for i := range 2 + r.IntN(5) {
			m := pastMonths[r.IntN(len(pastMonths))]
			day := m.AddDate(0, 0, r.IntN(27))
			catID := cats[nCats/2+r.IntN(nCats-nCats/2)].ID
			seedInto(w, kernel.Transactions, catTx(fmt.Sprintf("t%d", i), day, catID, -int64(25_00+r.IntN(150_00))))
		}
		nBudgets := 1 + r.IntN(4)
		for i := range nBudgets {
			b := domain.Budget{
				ID: fmt.Sprintf("b%d", i), Name: fmt.Sprintf("B%d", i),
				CategoryID: cats[r.IntN(nCats)].ID, Period: domain.PeriodMonthly,
				Limit: catTestUSD(100_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				EffectiveFrom: catTestDay(2026, 9, 1),
			}
			if r.IntN(3) != 0 {
				b.EndedOn = catTestDay(2026, 12, 1)
			}
			if r.IntN(3) == 0 {
				b.CategoryIDs = []string{cats[r.IntN(nCats)].ID, cats[r.IntN(nCats)].ID}
			}
			seedInto(w, kernel.Budgets, b)
		}
		snapshot := func() map[string]money.Money {
			out := map[string]money.Money{}
			for _, m := range pastMonths {
				p, err := w.h.Budgets.Page(t.Context(), budgets.View{From: m, To: m.AddDate(0, 1, -1)})
				if err != nil {
					t.Fatal(err)
				}
				for _, l := range p.Budgets {
					out[l.ID+"@"+m.Format("2006-01")] = l.Gone()
				}
			}
			return out
		}
		before := snapshot()
		for _, c := range cats {
			d, err := w.h.Categories.Category(t.Context(), c.ID)
			if err != nil {
				continue
			}
			if d.Used {
				continue
			}
			if _, err := w.h.Categories.Remove(t.Context(), c.ID, d.Stamp); err != nil {
				continue
			}
			after := snapshot()
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("seed %d: deleting %s changed ended budget months: before=%v after=%v", seed, c.ID, before, after)
			}
		}
	}
}

// Guard tests for the six guards listed in categories-1/numbers.md section 3.
func TestCategoryDeleteAndMergeGuards(t *testing.T) {
	t.Run("ended budget is no use and keeps its category on delete", func(t *testing.T) {
		w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
		seedInto(w, kernel.Categories, spendCat("leaf", "Leaf", ""))
		seedInto(w, kernel.Budgets, domain.Budget{
			ID: "b", Name: "Old", CategoryID: "leaf", Period: domain.PeriodMonthly,
			Limit: catTestUSD(100_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			EffectiveFrom: catTestDay(2026, 9, 1), EndedOn: catTestDay(2026, 12, 1),
		})
		d, err := w.h.Categories.Category(t.Context(), "leaf")
		if err != nil {
			t.Fatal(err)
		}
		if d.Used {
			t.Fatalf("ended budget must not count as a use")
		}
		if _, err := w.removeCategory("leaf"); err != nil {
			t.Fatal(err)
		}
		got := readAll(w, kernel.Budgets)[0]
		if got.CategoryID != "leaf" {
			t.Fatalf("ended budget lost its category on delete: %+v", got)
		}
	})

	t.Run("removed bill is no use and keeps its category on delete", func(t *testing.T) {
		w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
		seedInto(w, kernel.Categories, spendCat("leaf", "Leaf", ""))
		seedInto(w, kernel.Recurring, domain.Recurring{
			ID: "r", Label: "Old bill", CategoryID: "leaf", Amount: catTestUSD(-50_00),
			Cadence: domain.CadenceMonthly, NextDue: catTestDay(2026, 11, 1), RemovedOn: catTestDay(2026, 12, 1),
		})
		d, err := w.h.Categories.Category(t.Context(), "leaf")
		if err != nil {
			t.Fatal(err)
		}
		if d.Used {
			t.Fatalf("removed bill must not count as a use")
		}
		if _, err := w.removeCategory("leaf"); err != nil {
			t.Fatal(err)
		}
		got := readAll(w, kernel.Recurring)[0]
		if got.CategoryID != "leaf" {
			t.Fatalf("removed bill lost its category on delete: %+v", got)
		}
	})

	t.Run("tile without history keeps its category id on merge", func(t *testing.T) {
		w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
		seedInto(w, kernel.Categories, spendCat("from", "From", ""), spendCat("into", "Into", ""))
		seedInto(w, kernel.Placements, domain.Placement{
			ID: "p1", Surface: "home",
			Spec: domain.WidgetSpec{ID: "w1", Title: "Chart", Pipeline: &domain.Pipeline{Source: domain.Source{Series: domain.SeriesSpec{Filter: "cat:from"}}}},
		})
		if kernel.InHistory(kernel.Placements.Table(), "home/p1") {
			t.Fatalf("expected home/p1 to be outside history")
		}
		w.merge("from", "into")
		got := readAll(w, kernel.Placements)[0]
		if got.Spec.Pipeline.Source.Series.Filter != "cat:from" {
			t.Fatalf("unrecorded tile was rewritten: %+v", got.Spec.Pipeline.Source.Series.Filter)
		}
	})

	t.Run("merge records who took over", func(t *testing.T) {
		w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
		seedInto(w, kernel.Categories, spendCat("from", "From", ""), spendCat("into", "Into", ""))
		w.merge("from", "into")
		raw, err := kernel.Query(t.Context(), w.h.Kernel, func(r kernel.Reader) (string, error) {
			v, _, err := kernel.Stored(r, kernel.Values, kernel.MergesKey)
			return v, err
		})
		if err != nil {
			t.Fatal(err)
		}
		var merges map[string]string
		if err := json.Unmarshal([]byte(raw), &merges); err != nil {
			t.Fatalf("decode MergesKey %q: %v", raw, err)
		}
		if merges["from"] != "into" {
			t.Fatalf("MergesKey = %v, want from->into", merges)
		}
	})
}

// Deleting a subcategory that held a removed spread bill must not rewrite past months of a parent budget.
func TestDeleteCategoryOfRemovedSpreadBill(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("ins", "Car insurance", "car"))
	seedInto(w, kernel.Transactions, catTx("fuel", catTestDay(2026, 11, 3), "car", -80_00))
	seedInto(w, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly,
		Limit: catTestUSD(200_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		EffectiveFrom: catTestDay(2026, 9, 1),
	})
	seedInto(w, kernel.Recurring, domain.Recurring{
		ID: "y", Label: "Insurance", Amount: catTestUSD(-1200_00), Cadence: domain.CadenceYearly,
		NextDue: catTestDay(2027, 5, 1), AccountID: "chk", CategoryID: "ins", SmoothIntoBudgets: true,
	})
	nov := catTestDay(2026, 11, 1)
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) || l.SetAside != catTestUSD(100_00) {
		t.Fatalf("start nov = %+v, want gone $180.00 set aside $100.00", l)
	}
	if _, err := w.h.Recurring.Remove(t.Context(), "y"); err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) || l.SetAside != catTestUSD(100_00) {
		t.Fatalf("after bill removed nov = %+v, want gone $180.00 set aside $100.00", l)
	}
	rem, err := w.removeCategory("ins")
	if err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) || l.SetAside != catTestUSD(100_00) {
		t.Fatalf("after category deleted nov = %+v, want gone $180.00 set aside $100.00", l)
	}
	undo, err := w.h.Kernel.Undo(t.Context(), rem.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) || l.SetAside != catTestUSD(100_00) {
		t.Fatalf("after undo nov = %+v, want gone $180.00 set aside $100.00", l)
	}
	if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) || l.SetAside != catTestUSD(100_00) {
		t.Fatalf("after redo nov = %+v, want gone $180.00 set aside $100.00", l)
	}
}

// Deleting a parent category with an ended budget and a removed spread bill on the parent keeps the
// bill counted in the ended budget alongside surviving subcategories.
func TestDeleteParentWithRemovedBillAndEndedBudget(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("fuel", "Fuel", "car"))
	seedInto(w, kernel.Transactions, catTx("fuel1", catTestDay(2026, 11, 3), "fuel", -80_00))
	seedInto(w, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly,
		Limit: catTestUSD(200_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		EffectiveFrom: catTestDay(2026, 9, 1),
	})
	seedInto(w, kernel.Recurring, domain.Recurring{
		ID: "y", Label: "Insurance", Amount: catTestUSD(-1200_00), Cadence: domain.CadenceYearly,
		NextDue: catTestDay(2027, 5, 1), AccountID: "chk", CategoryID: "car", SmoothIntoBudgets: true,
	})
	if _, err := w.h.Recurring.Remove(t.Context(), "y"); err != nil {
		t.Fatal(err)
	}
	dec := catTestDay(2026, 12, 1)
	decLine := w.budgetLine("b", dec)
	if _, err := w.h.Budgets.Remove(t.Context(), decLine.ID, decLine.Stamp); err != nil {
		t.Fatal(err)
	}
	nov := catTestDay(2026, 11, 1)
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) {
		t.Fatalf("before delete nov = %+v, want $180.00", l)
	}
	rem, err := w.removeCategory("car")
	if err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) {
		t.Fatalf("after delete nov = %+v, want $180.00", l)
	}
	undo, err := w.h.Kernel.Undo(t.Context(), rem.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) {
		t.Fatalf("after undo nov = %+v, want $180.00", l)
	}
	if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
		t.Fatalf("redo failed: %v", err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) {
		t.Fatalf("after redo nov = %+v, want $180.00", l)
	}
}

// Deleting a subcategory with a removed spread bill and an ended budget of its own keeps the bill
// counted in both its ended budget and the running parent budget above it.
func TestDeleteSubcategoryWithRemovedBillAndTwoBudgets(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("ins", "Insurance", "car"))
	seedInto(w, kernel.Transactions, catTx("fuel1", catTestDay(2026, 11, 3), "car", -80_00))
	seedInto(w, kernel.Budgets,
		domain.Budget{
			ID: "b", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly,
			Limit: catTestUSD(200_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			EffectiveFrom: catTestDay(2026, 9, 1),
		},
		domain.Budget{
			ID: "i", Name: "Ins", CategoryID: "ins", Period: domain.PeriodMonthly,
			Limit: catTestUSD(100_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			EffectiveFrom: catTestDay(2026, 9, 1),
		},
	)
	seedInto(w, kernel.Recurring, domain.Recurring{
		ID: "y", Label: "Insurance", Amount: catTestUSD(-1200_00), Cadence: domain.CadenceYearly,
		NextDue: catTestDay(2027, 5, 1), AccountID: "chk", CategoryID: "ins", SmoothIntoBudgets: true,
	})
	if _, err := w.h.Recurring.Remove(t.Context(), "y"); err != nil {
		t.Fatal(err)
	}
	dec := catTestDay(2026, 12, 1)
	decLine := w.budgetLine("i", dec)
	if _, err := w.h.Budgets.Remove(t.Context(), decLine.ID, decLine.Stamp); err != nil {
		t.Fatal(err)
	}
	nov := catTestDay(2026, 11, 1)
	rem, err := w.removeCategory("ins")
	if err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) {
		t.Fatalf("after delete parent nov = %+v, want $180.00", l)
	}
	if l := w.budgetLine("i", nov); l == nil || l.Gone() != catTestUSD(100_00) {
		t.Fatalf("after delete child nov = %+v, want $100.00", l)
	}
	undo, err := w.h.Kernel.Undo(t.Context(), rem.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) {
		t.Fatalf("after undo parent nov = %+v, want $180.00", l)
	}
	if l := w.budgetLine("i", nov); l == nil || l.Gone() != catTestUSD(100_00) {
		t.Fatalf("after undo child nov = %+v, want $100.00", l)
	}
	if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
		t.Fatalf("redo failed: %v", err)
	}
	if l := w.budgetLine("b", nov); l == nil || l.Gone() != catTestUSD(180_00) {
		t.Fatalf("after redo parent nov = %+v, want $180.00", l)
	}
	if l := w.budgetLine("i", nov); l == nil || l.Gone() != catTestUSD(100_00) {
		t.Fatalf("after redo child nov = %+v, want $100.00", l)
	}
}

// Redo of a leaf category deletion must succeed when an ended budget or removed bill still names it,
// restoring the exact state left by Delete.
func TestRedoDeleteLeafWithEndedBudgetOrRemovedBill(t *testing.T) {
	for _, how := range []string{"plain", "ended budget", "removed bill"} {
		t.Run(how, func(t *testing.T) {
			w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
			seedInto(w, kernel.Categories, spendCat("car", "Car", ""))
			if how == "ended budget" {
				seedInto(w, kernel.Budgets, domain.Budget{
					ID: "b", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly,
					Limit: catTestUSD(200_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
					EffectiveFrom: catTestDay(2026, 9, 1), EndedOn: catTestDay(2026, 12, 1),
				})
			}
			if how == "removed bill" {
				seedInto(w, kernel.Recurring, domain.Recurring{
					ID: "y", Label: "Insurance", Amount: catTestUSD(-1200_00), Cadence: domain.CadenceYearly,
					NextDue: catTestDay(2027, 5, 1), AccountID: "chk", CategoryID: "car", SmoothIntoBudgets: true,
				})
				if _, err := w.h.Recurring.Remove(t.Context(), "y"); err != nil {
					t.Fatal(err)
				}
			}
			rem, err := w.removeCategory("car")
			if err != nil {
				t.Fatal(err)
			}
			afterDelete := readAll(w, kernel.Categories)
			undo, err := w.h.Kernel.Undo(t.Context(), rem.Receipt)
			if err != nil {
				t.Fatalf("undo: %v", err)
			}
			if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
				t.Fatalf("redo: %v", err)
			}
			if got := readAll(w, kernel.Categories); !reflect.DeepEqual(got, afterDelete) {
				t.Fatalf("after redo categories = %+v, want %+v", got, afterDelete)
			}
		})
	}
}
