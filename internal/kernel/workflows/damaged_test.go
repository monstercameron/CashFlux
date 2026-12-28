// SPDX-License-Identifier: MIT

package workflows_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

const damaged = `{"id":"odd","name":"Old one","enabled":true,"trigger":{"kind":"txn-added"},"actions":"none"}`

// A workflow whose record cannot be read is shown by its name and can only be deleted. Everything
// else goes on.
func TestADamagedWorkflowCanOnlyBeDeleted(t *testing.T) {
	f, api := members(t, flow("sort", workflow.TriggerTxnAdded, todo("Look at {{txn_payee}}")),
		flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), todo("Check")))
	f.Store.Write(t, "workflows", "odd", json.RawMessage(damaged))
	f.Store.Write(t, "workflowruns", "earlier", workflow.Run{ID: "earlier", WorkflowID: "odd", At: "2026-03-10T10:00:00Z", Matched: true, Event: workflow.TriggerManual,
		Effects: []workflow.Effect{{Kind: workflow.ActionNotify, Message: "x"}}})

	p := lists(t, api)
	if want := (workflows.Row{ID: "odd", Name: "Old one", Damaged: true}); len(p.Damaged) != 1 || p.Damaged[0] != want || len(p.On) != 2 || len(p.Off) != 0 || len(p.Failed) != 0 {
		t.Errorf("got %+v", p)
	}
	if d := detailsOf(t, api, "odd"); !d.Damaged || d.Name != "Old one" || len(d.Draft.Actions) != 0 || len(d.Last) != 1 || d.Last[0].Name != "Old one" {
		t.Errorf("got %+v", d)
	}
	refusal := []string{"id " + workflows.ProblemDamaged}
	draft := formOf(t, api, workflows.Seed{WorkflowID: "sort"}).Draft
	draft.ID = "odd"
	old := workflows.NewOld(f.Kernel, alone)
	for name, err := range map[string]error{
		"form":     second(api.Form(t.Context(), workflows.Seed{WorkflowID: "odd"})),
		"edit":     second(api.Edit(t.Context(), workflows.Edit{Draft: draft})),
		"turn on":  second(api.SetOn(t.Context(), "odd", true)),
		"turn off": second(api.SetOn(t.Context(), "odd", false)),
		"run":      second(api.Run(t.Context(), "odd", "press")),
		"old edit": second(old.Edit(t.Context(), workflows.OldDraft{ID: "odd"})),
		"old on":   second(old.SetEnabled(t.Context(), "odd", true)),
		"old run":  second(old.Run(t.Context(), "press", "odd")),
		"old try":  second(old.Preview(t.Context(), "odd")),
	} {
		same(t, name, codes(t, err), refusal)
	}
	if err := second(api.Form(t.Context(), workflows.Seed{CopyID: "odd"})); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("copying it: %v", err)
	}
	if err := second(api.Add(t.Context(), draft)); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("a new one with its id: %v", err)
	}
	if tried := must[workflows.Run](t)(api.Try(t.Context(), draft)); !tried.Failed || tried.Reason != workflows.ProblemDamaged {
		t.Errorf("trying it: %+v", tried)
	}

	put(t, f, kernel.Transactions, purchase("1", "Shop", -100))
	if due := open(t, api); len(due.Runs) != 1 || len(kerneltest.All(t, f, kernel.Tasks)) != 2 {
		t.Errorf("the others did %+v", due.Runs)
	}
	if got := f.Store.Dump()["workflows"]["odd"]; got != damaged {
		t.Errorf("it changed to %s", got)
	}

	gone := must[kernel.Receipt](t)(api.Remove(t.Context(), "odd"))
	if p := lists(t, api); len(p.Damaged) != 0 || slices.Contains(ids(p.On), "odd") {
		t.Errorf("after deleting it: %+v", p)
	}
	undo(t, f, gone)
	if got := f.Store.Dump()["workflows"]["odd"]; got != damaged {
		t.Errorf("undoing brought back %s", got)
	}
}
