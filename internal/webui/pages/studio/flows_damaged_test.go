// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// withDamage is a household with a workflow whose record is JSON, but no workflow.
func withDamage(t *testing.T) *webuitest.App {
	t.Helper()
	app := withFlows(t, plants(true))
	app.Store.Write(t, kernel.Workflows.Table(), "harmed", map[string]any{"id": "harmed", "name": "Old savings", "actions": "gone"})
	return app
}

func harmedIsKept(app *webuitest.App) bool {
	_, kept := app.Store.Dump()[kernel.Workflows.Table()]["harmed"]
	return kept
}

// A workflow that cannot be read says so and can be deleted, and the others go on.
func TestDamagedWorkflow(t *testing.T) {
	app := withDamage(t)
	app.Unreadable("the test ends with a damaged workflow, because its deletion is taken back")
	s := openKernel(t, app, "/studio?view=workflows")
	s.WaitFor("the damaged one", has(s, "The way it was saved is damaged, so it does nothing."))
	says(t, s, "Old savings", "Cannot be read", "Plants")
	if n := len(s.QueryAll(`[role="switch"]`)); n != 1 {
		t.Errorf("%d switches, want one for the workflow that can be read", n)
	}
	s.Press("button", "Delete: Old savings")
	s.WaitFor("it to be gone", func() bool { return !harmedIsKept(app) })
	s.Press("button", "Undo")
	s.WaitFor("it to be back", func() bool { return harmedIsKept(app) })

	s = openKernel(t, app, "/studio?view=workflows&open=harmed")
	s.WaitFor("its record", has(s, "Old savings cannot be read. The way it was saved is damaged, so it does nothing. You can only delete it."))

	app.Identity.Become(domain.RoleViewer)
	s = openKernel(t, app, "/studio?view=workflows&open=harmed")
	s.WaitFor("its record", has(s, "Old savings cannot be read."))
	for _, button := range s.QueryAll("button") {
		if name, _ := button.Attr("aria-label"); button.Text() == "Delete" || name == "Delete: Old savings" {
			t.Error("somebody who may only look is offered to delete it")
		}
	}
}

// Before a workflow is turned on it names the day on which it will start then, and that is the day.
func TestFirstDayBeforeTurningOn(t *testing.T) {
	app := webuitest.New(t)
	today := app.Kernel.Today()
	monthly := plants(false)
	monthly.Trigger = workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceMonthly, NextRun: today.AddDate(0, 0, -9)}
	app = withFlows(t, monthly)
	s := openKernel(t, app, "/studio?view=workflows&open=plants")
	want := today.AddDate(0, 0, -9).AddDate(0, 1, 0)
	s.WaitFor("the first day", has(s, "Its first day would be: "+want.Format("Jan 2")+"."))
	s.Press("button", "Turn on")
	s.WaitFor("the same day", has(s, "Next: "+want.Format("Jan 2")+"."))
	if next := kerneltest.All(t, app.Fixture, kernel.Workflows)[0].Trigger.NextRun; !next.Truncate(24 * time.Hour).Equal(want.Truncate(24 * time.Hour)) {
		t.Errorf("it starts on %v, and the page said %v", next, want)
	}
}
