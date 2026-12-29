// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestWorkflowConditionFollowsCategoryRenameAndMerge(t *testing.T) {
	for _, how := range []string{"rename", "merge", "mergeNew"} {
		t.Run(how, func(t *testing.T) {
			w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
			seedInto(w, kernel.Categories, spendCat("shop", "Groceries", ""), spendCat("m", "Market", ""))
			seedInto(w, kernel.Workflows, workflow.Workflow{
				ID: "w", Name: "Tag food", Enabled: true,
				Condition: `txn_category == "Groceries"`,
				Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
				Actions:   []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "food"}},
			})
			d, err := w.h.Categories.Category(t.Context(), "shop")
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(d.Uses, func(u categories.Use) bool { return u.Kind == categories.UsedByWorkflow && u.ID == "w" }) {
				t.Fatalf("category drawer must list workflow w: %+v", d.Uses)
			}
			catID := "shop"
			var receipt kernel.Receipt
			switch how {
			case "rename":
				f, err := w.h.Categories.Form(t.Context(), "shop", "")
				if err != nil {
					t.Fatal(err)
				}
				f.Draft.Name = "Food shopping"
				if receipt, err = w.h.Categories.Edit(t.Context(), f.Draft); err != nil {
					t.Fatal(err)
				}
			case "merge":
				m := w.merge("shop", "m")
				receipt, catID = m.Receipt, m.ID
			case "mergeNew":
				m, err := w.h.Categories.Merge(t.Context(), categories.Merge{
					FromID: "shop", Stamp: d.Stamp, Into: categories.MergeTarget{NewName: "Fresh Food"}, NewID: "fresh",
				})
				if err != nil {
					t.Fatal(err)
				}
				receipt, catID = m.Receipt, m.ID
			}
			amount := catTestUSD(12_00)
			added, err := w.h.Transactions.Add(t.Context(), transactions.Draft{
				ID: "new", Amount: &amount, Payee: "Aldi", CategoryID: catID, AccountID: "chk", Day: catTestDay(2026, 12, 20),
			})
			if err != nil {
				t.Fatal(err)
			}
			txns := readAll(w, kernel.Transactions)
			if !slices.Contains(txns[0].Tags, "food") {
				t.Fatalf("%s: expected new transaction to get tag 'food', got %v (workflow: %+v)", how, txns[0].Tags, readAll(w, kernel.Workflows))
			}
			if _, err := w.h.Kernel.Undo(t.Context(), added); err != nil {
				t.Fatal(err)
			}
			if _, err := w.h.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if got := readAll(w, kernel.Workflows)[0].Condition; got != `txn_category == "Groceries"` {
				t.Fatalf("%s: undo did not restore workflow condition, got %q", how, got)
			}
		})
	}
}

func TestWorkflowConditionUntouchedWhenCategoryNameIsAmbiguous(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("a", "Groceries", ""), spendCat("b", "Groceries", ""), spendCat("m", "Market", ""))
	seedInto(w, kernel.Workflows, workflow.Workflow{
		ID: "w", Name: "Tag food", Enabled: true,
		Condition: `txn_category == "Groceries"`,
		Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions:   []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "food"}},
	})
	d, err := w.h.Categories.Category(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(d.Uses, func(u categories.Use) bool { return u.Kind == categories.UsedByWorkflow && u.ID == "w" }) {
		t.Fatalf("drawer must still name ambiguous workflow: %+v", d.Uses)
	}
	f, err := w.h.Categories.Form(t.Context(), "a", "")
	if err != nil {
		t.Fatal(err)
	}
	f.Draft.Name = "Food shopping"
	if _, err := w.h.Categories.Edit(t.Context(), f.Draft); err != nil {
		t.Fatal(err)
	}
	if got := readAll(w, kernel.Workflows)[0].Condition; got != `txn_category == "Groceries"` {
		t.Fatalf("ambiguous rename must leave condition unchanged, got %q", got)
	}
}
