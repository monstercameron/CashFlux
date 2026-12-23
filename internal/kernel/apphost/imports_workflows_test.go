// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// importsWithWorkflows is a household with a workflow that files every purchase under Fun and asks
// for a look at it.
func importsWithWorkflows(t *testing.T) imports {
	t.Helper()
	f, _ := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "sort", Name: "Sort", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions: []workflow.Action{
			{Kind: workflow.ActionSetCategory, CategoryID: "fun"},
			{Kind: workflow.ActionCreateTask, Title: "Look at {{txn_payee}}"},
		}})
	return imports{t, f, documents.New(f.Kernel)}
}

func TestAnImportThatIsTakenBackTakesBackWhatItStarted(t *testing.T) {
	i := importsWithWorkflows(t)
	i.add("first", shopInMarch)
	// The text of a line stands for the payee it does not have, or both to-dos would have one title.
	if runs, todos := kerneltest.All(t, i.Fixture, kernel.WorkflowRuns), kerneltest.All(t, i.Fixture, kernel.Tasks); len(runs) != 2 || len(todos) != 2 {
		t.Fatalf("the import started %+v and left %+v", runs, todos)
	}
	if _, err := i.api.TakeBack(t.Context(), "first", documents.ChangedRemove); err != nil {
		t.Fatal(err)
	}
	if runs, todos := kerneltest.All(t, i.Fixture, kernel.WorkflowRuns), kerneltest.All(t, i.Fixture, kernel.Tasks); len(runs) != 0 || len(todos) != 0 {
		t.Errorf("left are %+v and %+v", runs, todos)
	}
}

func TestAnImportThatIsAddedAgainStartsItsWorkflowsAgain(t *testing.T) {
	i := importsWithWorkflows(t)
	i.add("first", shopInMarch)
	if _, err := i.api.TakeBack(t.Context(), "first", documents.ChangedRemove); err != nil {
		t.Fatal(err)
	}
	i.add("second", shopInMarch)
	rows := kerneltest.All(t, i.Fixture, kernel.Transactions)
	if len(rows) != 2 || slices.ContainsFunc(rows, func(row domain.Transaction) bool { return row.CategoryID != "fun" }) {
		t.Errorf("the entries are %+v", rows)
	}
}
