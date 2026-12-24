// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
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
