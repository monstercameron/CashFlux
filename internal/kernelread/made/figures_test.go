// SPDX-License-Identifier: MIT

package made_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// TestSettlingFigures checks that figures of earlier versions get the names they are listed with, that
// what named them follows, and that there is a copy of everything.
func TestSettlingFigures(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Molecules, domain.Molecule{Name: "net_worth", Formula: "assets"}, domain.Molecule{Name: "new", Title: "New", Formula: "1"})
	kerneltest.Seed(t, f, kernel.Formulas, domain.Formula{ID: "f", Name: "Spare money", Expr: "income - expense", Enabled: true})
	flow := workflow.Workflow{ID: "w", Name: "Warn", Condition: "net_worth < 0", Trigger: workflow.Trigger{Kind: workflow.TriggerManual},
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "At {{net_worth}} and {{income}}", ResolveCondition: "net_worth > 0"}}}
	other := workflow.Workflow{ID: "x", Name: "Other", Condition: "income < 0", Trigger: workflow.Trigger{Kind: workflow.TriggerManual}}
	kerneltest.Seed(t, f, kernel.Workflows, flow, other)
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "a", Title: "A", Status: domain.StatusOpen, Priority: domain.PriorityLow, Resolve: &domain.TaskResolve{Condition: "net_worth > 5"}},
		domain.Task{ID: "b", Title: "B", Status: domain.StatusOpen, Priority: domain.PriorityLow, Resolve: &domain.TaskResolve{Condition: "income > 5"}})
	builtIn := map[string]figures.About{"net_worth": {Name: "net_worth"}, "income": {Name: "income"}, "expense": {Name: "expense"}}
	settle := func() kernel.Receipt {
		return do(t, f, func(tx *kernel.Tx, _ *made.Household) error { return made.SettleFigures(tx, builtIn) })
	}
	settle()
	var names []string
	for _, m := range kerneltest.All(t, f, kernel.Molecules) {
		names = append(names, m.Name+"="+m.Formula)
	}
	slices.Sort(names)
	if len(names) != 3 || !slices.Contains(names, "net_worth_yours=assets") || !slices.Contains(names, "new=1") || !slices.Contains(names, "spare_money=income - expense") {
		t.Errorf("stored are %q", names)
	}
	if left := kerneltest.All(t, f, kernel.Formulas); len(left) != 0 {
		t.Errorf("the old formulas %+v stayed", left)
	}
	for _, w := range kerneltest.All(t, f, kernel.Workflows) {
		if w.ID == "w" && (w.Condition != "net_worth_yours < 0" || w.Actions[0].Title != "At {{net_worth_yours}} and {{income}}" || w.Actions[0].ResolveCondition != "net_worth_yours > 0") {
			t.Errorf("the workflow says %+v", w)
		}
		if w.ID == "x" && w.Condition != other.Condition {
			t.Errorf("another workflow changed: %+v", w)
		}
	}
	for _, task := range kerneltest.All(t, f, kernel.Tasks) {
		if want := map[string]string{"a": "net_worth_yours > 5", "b": "income > 5"}[task.ID]; task.Resolve.Condition != want {
			t.Errorf("%s waits for %q", task.Title, task.Resolve.Condition)
		}
	}
	copies := f.Store.Dump()["appkv"][beforeKey]
	for _, name := range []string{"figure/net_worth", "formula/f", "workflow/w", "task/a"} {
		if !strings.Contains(copies, name) {
			t.Errorf("there is no copy of %s", name)
		}
	}
	if strings.Contains(copies, "workflow/x") || strings.Contains(copies, "task/b") {
		t.Error("something that did not change was copied")
	}
	if again := settle(); len(again.Changes) != 0 {
		t.Errorf("settling again changed %+v", again.Changes)
	}
}
