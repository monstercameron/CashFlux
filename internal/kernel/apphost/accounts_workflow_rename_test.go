// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestWorkflowConditionFollowsAccountRename(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("shop", "Groceries", ""))
	seedInto(w, kernel.Workflows, workflow.Workflow{
		ID: "w", Name: "Tag checking", Enabled: true,
		Condition: `txn_account == "Checking"`,
		Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions:   []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "main"}},
	})
	form, err := w.h.Accounts.Form(t.Context(), "chk")
	if err != nil {
		t.Fatal(err)
	}
	form.Draft.Name = "Main Checking"
	receipt, err := w.h.Accounts.Edit(t.Context(), accounts.Edit{Draft: form.Draft, Stamp: form.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	amount := catTestUSD(15_00)
	added, err := w.h.Transactions.Add(t.Context(), transactions.Draft{
		ID: "new", Amount: &amount, Payee: "Shop", CategoryID: "shop", AccountID: "chk", Day: catTestDay(2026, 12, 20),
	})
	if err != nil {
		t.Fatal(err)
	}
	txns := readAll(w, kernel.Transactions)
	if !slices.Contains(txns[0].Tags, "main") {
		t.Fatalf("expected new transaction to get tag 'main', got %v (workflow: %+v)", txns[0].Tags, readAll(w, kernel.Workflows))
	}
	if _, err := w.h.Kernel.Undo(t.Context(), added); err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := readAll(w, kernel.Workflows)[0].Condition; got != `txn_account == "Checking"` {
		t.Fatalf("undo did not restore workflow condition, got %q", got)
	}
}

func TestWorkflowConditionUntouchedWhenAccountNameIsAmbiguous(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Accounts, domain.Account{
		ID: "chk2", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	})
	seedInto(w, kernel.Workflows, workflow.Workflow{
		ID: "w", Name: "Tag checking", Enabled: true,
		Condition: `txn_account == "Checking"`,
		Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions:   []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "main"}},
	})
	form, err := w.h.Accounts.Form(t.Context(), "chk")
	if err != nil {
		t.Fatal(err)
	}
	form.Draft.Name = "Main Checking"
	if _, err := w.h.Accounts.Edit(t.Context(), accounts.Edit{Draft: form.Draft, Stamp: form.Stamp}); err != nil {
		t.Fatal(err)
	}
	if got := readAll(w, kernel.Workflows)[0].Condition; got != `txn_account == "Checking"` {
		t.Fatalf("ambiguous account rename changed condition to %q", got)
	}
}
