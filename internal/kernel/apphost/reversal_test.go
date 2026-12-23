// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// A transaction that comes back through an undo was not added just now, so the workflows that start
// when one is added stay out of it, both when the undo comes from the message and from the history.
func TestUndoStartsNoWorkflow(t *testing.T) {
	app, h := newHost(t, Options{})
	account := app.Accounts()[0]
	if err := app.Store().PutWorkflow(workflow.Workflow{ID: "note", Name: "Note it", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "Check it"}}}); err != nil {
		t.Fatal(err)
	}
	do := func(name string, plan func(*kernel.Tx) error) kernel.Receipt {
		t.Helper()
		receipt, err := h.Kernel.Do(t.Context(), kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	before := len(app.WorkflowRuns())
	added := do("test.add", func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "t", AccountID: account.ID, Date: tx.Today(), Amount: money.New(-100, account.Currency)})
	})
	if added.Reverses {
		t.Error("adding counts as an undo")
	}
	runs := len(app.WorkflowRuns())
	if runs == before {
		t.Fatal("the workflow does not start when a transaction is added, so this test shows nothing")
	}
	removed := do("test.remove", func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "t")
		return err
	})
	back, err := h.Kernel.Undo(t.Context(), removed)
	if err != nil || !back.Reverses {
		t.Fatalf("got %+v, %v", back, err)
	}
	if _, ok := app.TransactionByID("t"); !ok || len(app.WorkflowRuns()) != runs {
		t.Fatalf("back: %v; %d workflow runs, want %d", ok, len(app.WorkflowRuns()), runs)
	}
	agree := func(*kernel.Tx, kernel.Reversal) error { return nil }
	for range 2 { // remove it again, and bring it back once more
		if _, err := h.Kernel.Reverse(t.Context(), removed.EntryID, agree); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := app.TransactionByID("t"); !ok || len(app.WorkflowRuns()) != runs {
		t.Fatalf("back: %v; %d workflow runs, want %d", ok, len(app.WorkflowRuns()), runs)
	}
}
