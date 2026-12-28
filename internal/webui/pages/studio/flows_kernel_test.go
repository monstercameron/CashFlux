// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// asMember is what was made in Studio, for whoever uses the app.
type asMember struct {
	studio.API
	k *kernel.Kernel
}

func (a asMember) Page(ctx context.Context) (studio.Page, error) {
	out, err := a.API.Page(ctx)
	out.CanEdit = a.k.Allows(kernel.EditRecords)
	return out, err
}

func plants(on bool) workflow.Workflow {
	return workflow.Workflow{
		ID: "plants", Name: "Plants", Enabled: on, Trigger: workflow.Trigger{Kind: workflow.TriggerManual},
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "Water the plants"}},
	}
}

// openKernel opens the workflows of a household in the kernel.
func openKernel(t *testing.T, app *webuitest.App, address string) *webuitest.Screen {
	t.Helper()
	areas := page.Areas{Made: asMember{page.Example(), app.Kernel}, Workflows: workflows.New(app.Kernel, nil)}
	return app.Open(t, "/studio", address, page.Page(areas), page.Copy)
}

func withFlows(t *testing.T, flows ...workflow.Workflow) *webuitest.App {
	t.Helper()
	app := webuitest.New(t)
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, app.Fixture, kernel.Workflows, flows...)
	return app
}

// flowIs waits until the only workflow is stored like this.
func flowIs(t *testing.T, app *webuitest.App, s *webuitest.Screen, what string, is func(workflow.Workflow) bool) {
	t.Helper()
	s.WaitFor(what, func() bool {
		all := kerneltest.All(t, app.Fixture, kernel.Workflows)
		return len(all) == 1 && is(all[0])
	})
}

func tasksAre(t *testing.T, app *webuitest.App, s *webuitest.Screen, want int) {
	t.Helper()
	s.WaitFor("the to-dos", func() bool { return len(kerneltest.All(t, app.Fixture, kernel.Tasks)) == want })
}

func isOn(w workflow.Workflow) bool  { return w.Enabled }
func isOff(w workflow.Workflow) bool { return !w.Enabled }

func TestMakeAndChangeAWorkflow(t *testing.T) {
	app := withFlows(t)
	s := openKernel(t, app, "/studio?view=workflows&open=new&from=empty")
	s.Fill("Name", "Plants")
	s.Fill("To-do", "Water the plants")
	s.WaitFor("what it would do", has(s, "it would do this now: Add the to-do “Water the plants”."))
	tasksAre(t, app, s, 0) // trying changes nothing
	s.Press("button", "Save workflow")
	flowIs(t, app, s, "the workflow", func(w workflow.Workflow) bool { return w.Name == "Plants" && w.Enabled })
	s.Press("button", "Undo")
	s.WaitFor("no workflow", func() bool { return len(kerneltest.All(t, app.Fixture, kernel.Workflows)) == 0 })

	app = withFlows(t, plants(true))
	s = openKernel(t, app, "/studio?view=workflows&edit=plants")
	s.Fill("Name", "Garden")
	s.Press("button", "Save workflow")
	flowIs(t, app, s, "the new name", func(w workflow.Workflow) bool { return w.Name == "Garden" })
	s.Press("button", "Undo")
	flowIs(t, app, s, "the old name", func(w workflow.Workflow) bool { return w.Name == "Plants" })
}

// A finished workflow says what it would do now, and trying it changes nothing.
func TestFinishedWorkflowOnTheKernel(t *testing.T) {
	app := withFlows(t)
	s := openKernel(t, app, "/studio?view=workflows")
	s.User.Click(s.Find("button", "Tidy up every month"))
	s.WaitFor("what it would do", has(s, "Would be done"))
	if strings.Contains(s.Text(), "Give the workflow a name") {
		t.Error("a finished workflow asks for its name")
	}
	tasksAre(t, app, s, 0)
}

// A workflow is turned off in the list, and turned on where it says what that will change.
func TestTurnAWorkflowOffAndOn(t *testing.T) {
	app := withFlows(t, plants(true))
	s := openKernel(t, app, "/studio?view=workflows")
	s.WaitFor("the switch", func() bool { return len(s.QueryAll(`[role="switch"]`)) == 1 })
	s.User.Click(s.QueryAll(`[role="switch"]`)[0])
	flowIs(t, app, s, "it to be off", isOff)
	s.WaitFor("the list", func() bool { return len(s.QueryAll(`[role="switch"]`)) == 0 })
	s.Press("button", "Undo")
	flowIs(t, app, s, "it to be on", isOn)

	app = withFlows(t, plants(false))
	s = openKernel(t, app, "/studio?view=workflows")
	s.WaitFor("the way to turn it on", has(s, "Look and turn on"))
	if n := len(s.QueryAll(`[role="switch"]`)); n > 0 {
		t.Errorf("%d switches turn a workflow on without saying what it does", n)
	}
	leadsTo(t, s, "/studio?open=plants&view=workflows")
	s = openKernel(t, app, "/studio?view=workflows&open=plants")
	s.WaitFor("what will change", has(s, "Plants is off. Once it is on, it does what stands below when you press Run now."))
	says(t, s, "Add the to-do “Water the plants”", "What it would do now")
	s.Press("button", "Turn on")
	flowIs(t, app, s, "it to be on", isOn)
	s.WaitFor("the answer", has(s, "Plants is on."))
	s.Press("button", "Undo")
	flowIs(t, app, s, "it to be off", isOff)
}

func TestRunAWorkflow(t *testing.T) {
	app := withFlows(t, plants(true))
	s := openKernel(t, app, "/studio?view=workflows&open=plants")
	s.Press("button", "Run now")
	tasksAre(t, app, s, 1)
	s.WaitFor("the history", func() bool {
		return strings.Contains(s.Text(), "What it did last") && strings.Contains(s.Text(), "What they did")
	})
	s.Press("button", "Undo")
	tasksAre(t, app, s, 0)
}

func TestDeleteAWorkflow(t *testing.T) {
	app := withFlows(t, plants(false))
	s := openKernel(t, app, "/studio?view=workflows&open=plants")
	s.WaitFor("the record", has(s, "Plants is off."))
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if strings.HasPrefix(strings.TrimSpace(button.Text()), "More") {
			s.User.Click(button)
		}
	}
	s.Press("menuitem", "Delete")
	s.WaitFor("no workflow", func() bool { return len(kerneltest.All(t, app.Fixture, kernel.Workflows)) == 0 })
	s.Press("button", "Undo")
	flowIs(t, app, s, "it to be back", isOff)
}

// Whoever may only look sees everything and is offered nothing to change.
func TestLookAtWorkflows(t *testing.T) {
	on, off := plants(true), plants(false)
	off.ID, off.Name = "garden", "Garden"
	app := withFlows(t, on, off)
	app.Identity.Become(domain.RoleViewer)
	s := openKernel(t, app, "/studio?view=workflows")
	s.WaitFor("the list", has(s, "Garden"))
	if n := len(s.QueryAll(`[role="switch"]`)); n > 0 {
		t.Errorf("%d switches", n)
	}
	s = openKernel(t, app, "/studio?view=workflows&open=garden")
	s.WaitFor("the record", has(s, "Garden is off."))
	says(t, s, "Water the plants")
	for _, never := range []string{"Turn on", "Turn off", "Run now ", "Add workflow", "Look and turn on"} {
		for _, control := range append(s.QueryAll("button"), s.QueryAll("a")...) {
			if strings.TrimSpace(control.Text()) == strings.TrimSpace(never) {
				t.Errorf("somebody who may only look is offered %q", never)
			}
		}
	}
	for _, form := range []string{"edit=garden", "open=new", "open=new&from=empty"} {
		s = openKernel(t, app, "/studio?view=workflows&"+form)
		s.WaitFor("why there is no form", func() bool {
			dialog := s.QueryAll(`[role="dialog"]`)
			return len(dialog) > 0 && strings.Contains(dialog[0].Text(), "You can look at this page, but not change it.")
		})
	}
}

// forgetful cannot read what the workflows did.
type forgetful struct{ someFlows }

func (*forgetful) Runs(context.Context, int) (workflows.Runs, error) {
	return workflows.Runs{}, errors.New("no history")
}

// When the history cannot be read, the page says so and shows the rest.
func TestHistoryThatCannotBeRead(t *testing.T) {
	s := webuitest.New(t).Open(t, "/studio", "/studio?view=workflows", page.Page(page.Areas{Made: page.Example(), Workflows: &forgetful{}}), page.Copy)
	s.WaitFor("the list", has(s, "Every month"))
	s.WaitFor("a way to try again", func() bool {
		for _, button := range s.QueryAll("button") {
			if strings.TrimSpace(button.Text()) == "Try again" {
				return true
			}
		}
		return false
	})
}

func TestWorkflowRefusalClearsWhenTriggerChanges(t *testing.T) {
	app := withFlows(t, workflow.Workflow{
		ID:      "bad",
		Name:    "Review",
		Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerManual},
		Actions: []workflow.Action{{Kind: workflow.ActionFlagReview}},
	})
	s := openKernel(t, app, "/studio?view=workflows&edit=bad")
	dialogText := func() string {
		dialogs := s.QueryAll(`[role="dialog"]`)
		if len(dialogs) == 0 {
			return ""
		}
		return dialogs[0].Text()
	}
	s.WaitFor("workflow form", func() bool { return strings.Contains(dialogText(), "When it starts") })
	s.Press("button", "Save workflow")
	s.WaitFor("refusal text in dialog", func() bool {
		return strings.Contains(dialogText(), "This is about a transaction")
	})
	s.Field("When it starts").DispatchEventData("change", testkit.EventData{Value: string(workflows.StartTxnAdded)})
	s.WaitFor("refusal cleared in dialog", func() bool {
		return !strings.Contains(dialogText(), "This is about a transaction")
	})
}

func TestSavedBigChargeWorkflowOffersSpendingOnlySwitch(t *testing.T) {
	app := withFlows(t, workflow.Workflow{
		ID: "old-big", Name: "Look at large payments", Enabled: true,
		Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Condition: "txn_abs > 500",
		Actions: []workflow.Action{
			{Kind: workflow.ActionFlagReview},
			{Kind: workflow.ActionNotify, Message: "Flagged a {{txn_abs}} charge from {{txn_payee}} for review."},
		},
	})
	s := openKernel(t, app, "/studio?view=workflows&open=old-big")
	s.WaitFor("spending-only offer", has(s, "This checks income as well as money going out.", "Count spending only"))
	s.Press("button", "Count spending only")
	flowIs(t, app, s, "updated to txn_amount < -500", func(w workflow.Workflow) bool {
		return w.Condition == "txn_amount < -500.00" || w.Condition == "txn_amount < -500"
	})
	s.WaitFor("offer cleared", func() bool {
		return !strings.Contains(s.Text(), "This checks income as well as money going out.")
	})
}
