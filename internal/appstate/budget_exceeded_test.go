// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func recordOf(t *testing.T, record any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Records the kernel has saved start a "budget over its limit" automation exactly when they pushed
// a budget over.
func TestKernelCommitStartsBudgetExceeded(t *testing.T) {
	a := newApp(t, false)
	a.now = func() time.Time { return moneyDate("2026-10-19") }
	budget := sharedBudget("b", "Food", "food", 30000)
	purchase := domain.Transaction{ID: "t", CategoryID: "food", AccountID: "a", Date: a.clock(), Amount: money.New(-20000, "USD")}
	for _, err := range []error{a.store.PutBudget(budget), a.store.PutTransaction(purchase), a.PutWorkflow(workflow.Workflow{
		ID: "w", Name: "Over", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerBudgetExceeded},
		Actions: []workflow.Action{{Kind: workflow.ActionNotify, Message: "Over"}},
	})} {
		if err != nil {
			t.Fatal(err)
		}
	}
	commit := func(what string, wantRuns int, changes ...store.RecordChange) {
		t.Helper()
		if err := a.AfterKernelCommit(changes); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got := len(a.WorkflowRuns()); got != wantRuns {
			t.Fatalf("%s: %d runs, want %d", what, got, wantRuns)
		}
	}
	lowered := budget
	lowered.Limit.Amount = 10000
	if err := a.store.PutBudget(lowered); err != nil {
		t.Fatal(err)
	}
	commit("the limit fell below the spending", 1, store.RecordChange{Table: "budgets", ID: "b", Before: recordOf(t, budget), After: recordOf(t, lowered)})
	commit("saved again while over", 1, store.RecordChange{Table: "budgets", ID: "b", Before: recordOf(t, lowered), After: recordOf(t, lowered)})

	if err := a.store.PutBudget(budget); err != nil {
		t.Fatal(err)
	}
	second := purchase
	second.ID = "t2"
	if err := a.store.PutTransaction(second); err != nil {
		t.Fatal(err)
	}
	added := store.RecordChange{Table: "transactions", ID: "t2", After: recordOf(t, second)}
	commit("a purchase went over", 2, added)

	if err := a.AfterKernelCommit([]store.RecordChange{{Table: "budgets", ID: "b", Before: json.RawMessage("["), After: recordOf(t, budget)}}); err == nil {
		t.Error("a record that cannot be read was ignored")
	}
}
