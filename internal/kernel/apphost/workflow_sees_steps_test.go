// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// filing are books with $10.00 spent of a budget of $500.00 for food, and one of $500.00 for what has the tag "trip".
func filing(t *testing.T) *books {
	t.Helper()
	e := newBooks(t)
	e.account("a", "Checking", domain.TypeChecking, "USD", 5000_00)
	e.category("c-other", "Other", categories.Spending)
	for _, d := range []budgets.Draft{{ID: "b", Name: "Food", CategoryIDs: []string{"c-food"}}, {ID: "tagged", Name: "Trip", Tags: []string{"trip"}}} {
		d.OwnerID, d.Period, d.Amount, d.Day = domain.GroupOwnerID, budgets.Monthly, dollars(500_00), e.day(15)
		_, err := e.h.Budgets.Add(e.ctx, d)
		e.ok(err)
	}
	_, err := e.add("before", "a", "c-food", dollars(10_00), false, e.day(10))
	e.ok(err)
	return e
}

// whenAdded returns a workflow for new transactions.
func whenAdded(id, formula string, actions ...workflows.Action) workflows.Draft {
	return workflows.Draft{ID: id, Name: id, On: true, Start: workflows.Start{Kind: workflows.StartTxnAdded}, Formula: formula, Actions: actions}
}

func (e *books) flow(d workflows.Draft) {
	e.t.Helper()
	_, err := e.h.Workflows.Add(e.ctx, d)
	e.ok(err)
}

func (e *books) todos() []string {
	var out []string
	for _, task := range e.app.Tasks() {
		out = append(out, task.Title)
	}
	slices.Sort(out)
	return out
}

func write(title string) workflows.Action {
	return workflows.Action{Kind: workflows.ActionCreateTask, Title: title}
}

// A purchase of $40.00 that a step files under Food, or gives the tag of a budget, counts in the texts of the steps after
// it: $10.00 + $40.00 = $50.00 is spent on food and $450.00 is left. Trying the workflow says the same.
func TestATextHasWhatTheStepBeforeFiled(t *testing.T) {
	e := filing(t)
	draft := whenAdded("w", "",
		write("A {{ budget_food_spent }}"),
		workflows.Action{Kind: workflows.ActionSetCategory, CategoryID: "c-food"},
		write("B {{ budget_food_spent }}"),
		write("C {{ budget_food_remaining }}"),
		write("D {{ budget_trip_spent }}"),
		workflows.Action{Kind: workflows.ActionAddTag, Tag: "trip"},
		write("E {{ budget_trip_spent }}"))
	want := []string{"A $10", "B $50", "C $450", "D $0", "E $40"}
	bought, err := e.add("shop", "a", "c-other", dollars(40_00), false, e.day(14))
	e.ok(err)
	tried, err := e.h.Workflows.Try(e.ctx, draft)
	e.ok(err)
	var says []string
	for _, effect := range tried.Effects {
		if effect.Action.Kind == workflows.ActionCreateTask {
			says = append(says, effect.Action.Title)
		}
	}
	if !slices.Equal(says, want) {
		t.Errorf("trying it says %q, want %q", says, want)
	}
	_, err = e.h.Kernel.Undo(e.ctx, bought)
	e.ok(err)
	e.flow(draft)
	_, err = e.add("shop", "a", "c-other", dollars(40_00), false, e.day(14))
	e.ok(err)
	if got := e.todos(); !slices.Equal(got, want) {
		t.Errorf("the to-dos say %q, want %q", got, want)
	}
}

// The second of two workflows for one purchase judges it as the first one filed it, and with that what is spent of its
// budget.
func TestAWorkflowJudgesAPurchaseAsTheOneBeforeFiledIt(t *testing.T) {
	e := filing(t)
	e.flow(whenAdded("w1", "", workflows.Action{Kind: workflows.ActionSetCategory, CategoryID: "c-food"}))
	e.flow(whenAdded("w2", "budget_food_spent > 45", write("Over 45")))
	e.flow(whenAdded("w3", `txn_category == "Food"`, write("Food")))
	e.flow(whenAdded("w4", `txn_category == "Other"`, write("Other")))
	_, err := e.add("shop", "a", "c-other", dollars(40_00), false, e.day(14))
	e.ok(err)
	if got := e.todos(); !slices.Equal(got, []string{"Food", "Over 45"}) {
		t.Errorf("the to-dos are %q", got)
	}
}

// A run says that a purchase in yen could not be compared with a limit in dollars. Trying the same workflow says so too,
// and not that nothing would have started it.
func TestTryingAWorkflowNamesTheMissingRate(t *testing.T) {
	e := newBooks(t)
	e.account("y", "Yen", domain.TypeChecking, "JPY", 50_000)
	draft := whenAdded("w", "txn_abs > 100", write("Large"))
	_, err := e.add("shop", "y", "c-food", money.New(9_000, "JPY"), false, e.day(14))
	e.ok(err)
	tried, err := e.h.Workflows.Try(e.ctx, draft)
	e.ok(err)
	if tried.Reason != workflows.ProblemNotCompared || fmt.Sprint(tried.Args) != "[JPY]" {
		t.Errorf("trying it says %q %v, want %q for JPY", tried.Reason, tried.Args, workflows.ProblemNotCompared)
	}
	e.flow(draft)
	_, err = e.add("again", "y", "c-food", money.New(9_000, "JPY"), false, e.day(14))
	e.ok(err)
	runs, err := e.h.Workflows.Runs(e.ctx, 5)
	e.ok(err)
	if len(runs.Runs) != 1 || runs.Runs[0].Reason != tried.Reason || runs.Runs[0].Failed != tried.Failed {
		t.Errorf("the run says %+v, and trying it %+v", runs.Runs, tried)
	}
}
