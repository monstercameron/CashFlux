// SPDX-License-Identifier: MIT

package workflows_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// A record that cannot be read stops what needs it. It is never treated as missing, and nothing is
// saved.
func TestUnreadableRecordsStopACommand(t *testing.T) {
	drop := func(_ kernel.Receipt, err error) error { return err }
	add := func(t *testing.T, api workflows.OldAPI) error { return drop(api.Add(t.Context(), draft())) }
	save := func(t *testing.T, api workflows.OldAPI) error { return drop(api.AddSaving(t.Context(), saving())) }
	forGoal := func(t *testing.T, api workflows.OldAPI) error {
		return drop(api.AddSaving(t.Context(), workflows.SavingDraft{ID: "g", Name: "g", GoalID: "roof", Amount: usd(5)}))
	}
	sweep := func(t *testing.T, api workflows.OldAPI) error {
		return drop(api.SetSweep(t.Context(), workflows.Sweep{Keep: usd(1)}))
	}
	turnOn := func(t *testing.T, api workflows.OldAPI) error { return drop(api.SetEnabled(t.Context(), "off", true)) }
	runDue := func(t *testing.T, api workflows.OldAPI) error { _, err := api.RunDue(t.Context()); return err }
	run := func(t *testing.T, api workflows.OldAPI) error { _, err := api.Run(t.Context(), "r", "all"); return err }
	follow := func(t *testing.T, api workflows.OldAPI) error {
		_, err := api.Follow(t.Context(), workflows.Change{Event: workflow.TriggerTxnAdded, TransactionIDs: []string{"1"}})
		return err
	}
	preview := func(t *testing.T, api workflows.OldAPI) error {
		_, err := api.Preview(t.Context(), "added")
		return err
	}
	page := func(t *testing.T, api workflows.OldAPI) error { _, err := api.Page(t.Context()); return err }
	check := func(t *testing.T, api workflows.OldAPI) error { _, err := api.Check(t.Context(), draft()); return err }
	errands := func(t *testing.T, api workflows.OldAPI) error { _, err := api.Errands(t.Context()); return err }
	begin := func(t *testing.T, api workflows.OldAPI) error {
		return drop(api.Begin(t.Context(), workflows.Errand{RunID: "broken"}))
	}
	for _, test := range []struct {
		table, id string
		actions   []func(*testing.T, workflows.OldAPI) error
	}{
		{"workflows", "broken", []func(*testing.T, workflows.OldAPI) error{page, runDue, follow, save}},
		{"workflowruns", "broken", []func(*testing.T, workflows.OldAPI) error{page, errands, begin, runDue, run}},
		{"accounts", "broken", []func(*testing.T, workflows.OldAPI) error{page, check, add, save, forGoal, sweep, turnOn, runDue, run, follow, preview}},
		{"categories", "broken", []func(*testing.T, workflows.OldAPI) error{page, check, add, sweep, run, follow, preview}},
		{"customfielddefs", "broken", []func(*testing.T, workflows.OldAPI) error{page, check, add, follow, preview}},
		{"transactions", "broken", []func(*testing.T, workflows.OldAPI) error{page, check, add, run, preview}},
		{"budgets", "broken", []func(*testing.T, workflows.OldAPI) error{page, check, add, run}},
		{"tasks", "broken", []func(*testing.T, workflows.OldAPI) error{run}},
		{"goals", "roof", []func(*testing.T, workflows.OldAPI) error{forGoal}},
		{"recurring", "broken", []func(*testing.T, workflows.OldAPI) error{runDue}},
		{"settings", "app", []func(*testing.T, workflows.OldAPI) error{page, check, add, save, sweep, runDue, run}},
		{"settingskv", "cashflux:prefs", []func(*testing.T, workflows.OldAPI) error{add, sweep, run}},
	} {
		t.Run(test.table, func(t *testing.T) {
			f, api := household(t,
				flow("all", workflow.TriggerManual, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver}), todo("x"), move("checking", "savings", 5, "k:{period}")),
				flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("checking", "savings", 5, "k:{period}")),
				flow("bill", workflow.TriggerBillDue, notify("x")),
				flow("off", workflow.TriggerManual, off, notify("x")),
				flow("added", workflow.TriggerTxnAdded, todo("x")))
			f.Store.Write(t, "transactions", "1", purchase("1", "Shop", -5))
			unreadable(f)
			f.Store.Write(t, test.table, test.id, "{")
			before := f.Store.Dump()
			for i, act := range test.actions {
				if err := act(t, api); err == nil {
					t.Errorf("action %d ignored a record it could not read", i)
				}
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("something was saved")
			}
		})
	}
}

// A saved value that nobody can read stops only the workflow that needs it. What somebody enters is saved, and the page
// says why the workflow does nothing.
func TestAnUnreadableValueStopsOnlyTheWorkflow(t *testing.T) {
	f, api := members(t, flow("rich", workflow.TriggerTxnAdded, when("net_worth > -1000000"), todo("Celebrate")), flow("plain", workflow.TriggerTxnAdded, todo("Look at {payee}")))
	unreadable(f)
	f.Store.Write(t, "settingskv", "cashflux:prefs", "{")
	change(t, f, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, purchase("1", "Shop", -500))
	})
	if got := kerneltest.All(t, f, kernel.Tasks); len(got) != 1 || got[0].Title == "Celebrate" {
		t.Errorf("only the plain workflow can work, got %+v", got)
	}
	if _, err := api.Page(t.Context()); err != nil {
		t.Errorf("the page does not open: %v", err)
	}
	run, err := api.Try(t.Context(), formOf(t, api, workflows.Seed{WorkflowID: "rich"}).Draft)
	if err != nil || run.Reason != kernel.ProblemUnreadable || !run.Failed {
		t.Errorf("a rehearsal says %+v, %v", run, err)
	}
}

// The pages stop at it as well instead of showing half of the truth.
func TestUnreadableRecordsStopThePages(t *testing.T) {
	reads := map[string]func(*testing.T, workflows.API, workflows.Form) error{
		"page": func(t *testing.T, api workflows.API, _ workflows.Form) error { return second(api.Page(t.Context())) },
		"workflow": func(t *testing.T, api workflows.API, _ workflows.Form) error {
			return second(api.Workflow(t.Context(), "all"))
		},
		"runs": func(t *testing.T, api workflows.API, _ workflows.Form) error { return second(api.Runs(t.Context(), 5)) },
		"form": func(t *testing.T, api workflows.API, _ workflows.Form) error {
			return second(api.Form(t.Context(), workflows.Seed{}))
		},
		"try": func(t *testing.T, api workflows.API, form workflows.Form) error {
			return second(api.Try(t.Context(), form.Draft))
		},
		"add": func(t *testing.T, api workflows.API, form workflows.Form) error {
			return second(api.Add(t.Context(), form.Draft))
		},
		"edit": func(t *testing.T, api workflows.API, form workflows.Form) error {
			return second(api.Edit(t.Context(), workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}))
		},
		"turn on": func(t *testing.T, api workflows.API, _ workflows.Form) error {
			return second(api.SetOn(t.Context(), "off", true))
		},
		"round-up": func(t *testing.T, api workflows.API, _ workflows.Form) error {
			return second(api.SetOn(t.Context(), workflows.RoundUpID, false))
		},
		"forget": func(t *testing.T, api workflows.API, _ workflows.Form) error {
			return second(api.Remove(t.Context(), workflows.RoundUpID))
		},
		"run": func(t *testing.T, api workflows.API, _ workflows.Form) error {
			return second(api.Run(t.Context(), "all", "press"))
		},
	}
	everything := []string{"page", "workflow", "form", "try", "add", "edit", "turn on"}
	for _, test := range []struct {
		table, id string
		stops     []string
	}{
		{"workflows", "broken", []string{"page", "workflow", "runs", "form", "try", "run"}},
		{"workflowruns", "broken", []string{"page", "workflow", "runs", "form", "try", "run"}},
		{"accounts", "broken", append([]string{"runs", "round-up", "run"}, everything...)},
		{"categories", "broken", append([]string{"runs", "round-up", "run"}, everything...)},
		{"settings", "app", append([]string{"runs", "round-up", "run"}, everything...)},
		{"settingskv", "cashflux:prefs", []string{"add", "edit", "turn on", "round-up", "forget", "run"}}, // looking goes on, with the usual preferences
		{"customfielddefs", "broken", everything},
		{"transactions", "broken", everything},
		{"goals", "broken", everything},
		{"molecules", "broken", everything},
	} {
		t.Run(test.table, func(t *testing.T) {
			f, api := members(t, flow("all", workflow.TriggerManual, todo("x"), move("checking", "savings", 5, "")), flow("off", workflow.TriggerManual, off, notify("x")))
			preferences(t, f, `{"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"savings"}`)
			form := formOf(t, api, workflows.Seed{WorkflowID: "all"})
			unreadable(f)
			f.Store.Write(t, test.table, test.id, "{")
			before := f.Store.Dump()
			for _, name := range test.stops {
				if err := reads[name](t, api, form); err == nil {
					t.Errorf("%s ignored a record it could not read", name)
				}
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("something was saved")
			}
		})
	}
}

// The same holds for what another area's command starts: the command is refused as a whole.
func TestUnreadableRecordsStopTheChangeThatStartsAWorkflow(t *testing.T) {
	for _, table := range []string{"workflows", "workflowruns", "budgets", "txnlinks", "tasks", "settings"} {
		t.Run(table, func(t *testing.T) {
			f, _ := household(t, flow("over", workflow.TriggerBudgetExceeded, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver}, workflow.Action{Kind: workflow.ActionTransfer, DedupeKey: "k"})),
				flow("goal", workflow.TriggerGoalReached, notify("x")))
			unreadable(f)
			id := "broken"
			if table == "settings" {
				id = "app"
			}
			f.Store.Write(t, table, id, "{")
			if table == "workflowruns" {
				w := flow("over", workflow.TriggerBudgetExceeded, move("checking", "savings", 5, "k:{period}"))
				f.Store.Write(t, "workflows", w.ID, w)
			}
			before := f.Store.Dump()
			_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				goal := domain.Goal{ID: "g", Name: "g", TargetAmount: usd(5), CurrentAmount: usd(5)}
				if err := kernel.Put(tx, kernel.Goals, goal); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.Transactions, purchase("2", "Shop", -20000))
			}})
			if err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("the change was saved: %v", err)
			}
		})
	}
}

// unreadable says that the books of this household cannot be checked, once kerneltest checks them.
func unreadable(f *kerneltest.Fixture) {
	if checked, ok := any(f).(interface{ Unreadable(why string) }); ok {
		checked.Unreadable("a command stops at a record it cannot read")
	}
}
