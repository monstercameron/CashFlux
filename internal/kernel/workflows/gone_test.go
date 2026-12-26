// SPDX-License-Identifier: MIT

package workflows_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func remove(t *testing.T, f *kerneltest.Fixture, ids ...string) {
	t.Helper()
	change(t, f, func(tx *kernel.Tx) error {
		for _, id := range ids {
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// A line of a file gets the same transaction again, so what it starts must not count as done.
func TestAPurchaseThatComesBackStartsItsWorkflowsAgain(t *testing.T) {
	f, api := household(t, flow("sort", workflow.TriggerTxnAdded, todo("Look at {{txn_payee}}"),
		does(workflow.Action{Kind: workflow.ActionSetCategory, CategoryID: "fun"}, workflow.Action{Kind: workflow.ActionPostRecurring})))
	put(t, f, kernel.Transactions, purchase("1", "Shop", -100))
	errand := must[[]workflows.Errand](t)(api.Errands(t.Context()))[0]
	must[kernel.Receipt](t)(api.Begin(t.Context(), errand))
	must[kernel.Receipt](t)(api.Finish(t.Context(), errand, ""))
	remove(t, f, "1")
	if runs, todos := kerneltest.All(t, f, kernel.WorkflowRuns), kerneltest.All(t, f, kernel.Tasks); len(runs) != 0 || len(todos) != 0 {
		t.Errorf("left are %+v and %+v", runs, todos)
	}
	if _, err := api.Begin(t.Context(), errand); err == nil {
		t.Error("an errand for a purchase that is gone was taken on")
	}
	put(t, f, kernel.Transactions, purchase("1", "Shop", -100))
	if got := find(t, f, kernel.Transactions, "1"); got.CategoryID != "fun" {
		t.Errorf("it was not sorted: %+v", got)
	}
	if errands := must[[]workflows.Errand](t)(api.Errands(t.Context())); len(errands) != 1 || len(kerneltest.All(t, f, kernel.Tasks)) != 1 {
		t.Errorf("got the errands %+v", errands)
	}
}

func TestToDosThatSomebodyUsesStay(t *testing.T) {
	edited := func(change func(*domain.Task)) func(*testing.T, *kerneltest.Fixture) {
		return func(t *testing.T, f *kerneltest.Fixture) {
			task := kerneltest.All(t, f, kernel.Tasks)[0]
			change(&task)
			put(t, f, kernel.Tasks, task)
		}
	}
	for name, use := range map[string]func(*testing.T, *kerneltest.Fixture){
		"done":    edited(func(task *domain.Task) { task.Status = domain.StatusDone }),
		"planned": edited(func(task *domain.Task) { task.Due = day(time.March, 20) }),
		"with a step of its own": func(t *testing.T, f *kerneltest.Fixture) {
			put(t, f, kernel.Tasks, domain.Task{ID: "step", Title: "Call", Status: domain.StatusOpen, ParentID: kerneltest.All(t, f, kernel.Tasks)[0].ID})
		},
		// Two purchases asked for the same to-do, and only one of them goes.
		"wanted by another": func(t *testing.T, f *kerneltest.Fixture) { put(t, f, kernel.Transactions, purchase("2", "Shop", -200)) },
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := household(t, flow("ask", workflow.TriggerTxnAdded, todo("Look at {{txn_payee}}")))
			put(t, f, kernel.Transactions, purchase("1", "Shop", -100))
			use(t, f)
			want := len(kerneltest.All(t, f, kernel.Tasks))
			remove(t, f, "1")
			if got := kerneltest.All(t, f, kernel.Tasks); len(got) != want {
				t.Errorf("left are %+v", got)
			}
			if runs := kerneltest.All(t, f, kernel.WorkflowRuns); slices.ContainsFunc(runs, func(run workflow.Run) bool { return slices.Contains(run.CauseIDs, "1") }) {
				t.Errorf("the run stayed: %+v", runs)
			}
		})
	}
}

// Two devices that add the same purchases bring together one run and one to-do for each occasion.
func TestTwoDevicesHaveTheSameRuns(t *testing.T) {
	flows := []workflow.Workflow{
		flow("over", workflow.TriggerBudgetExceeded, todo("Slow down"), does(workflow.Action{Kind: workflow.ActionFlagBudgetOver})),
		flow("reached", workflow.TriggerGoalReached, todo("Celebrate")),
	}
	var ids [2][]string
	for device := range ids {
		f, _ := household(t, flows...)
		push := func() {
			put(t, f, kernel.Transactions, purchase("1", "Shop", -9000), purchase("2", "Shop", -2000))
			goal := find(t, f, kernel.Goals, "roof")
			goal.CurrentAmount = goal.TargetAmount
			put(t, f, kernel.Goals, goal)
		}
		push()
		if runs := kerneltest.All(t, f, kernel.WorkflowRuns); len(runs) != 2 {
			t.Fatalf("got %+v", runs)
		}
		// The same occasion a second time is another run.
		remove(t, f, "1", "2")
		push()
		for _, run := range kerneltest.All(t, f, kernel.WorkflowRuns) {
			ids[device] = append(ids[device], run.ID)
		}
		for _, task := range kerneltest.All(t, f, kernel.Tasks) {
			ids[device] = append(ids[device], task.ID)
		}
		if len(kerneltest.All(t, f, kernel.WorkflowRuns)) != 3 {
			t.Errorf("got %+v", kerneltest.All(t, f, kernel.WorkflowRuns))
		}
	}
	same(t, "ids on the second device", ids[1], ids[0])
}
