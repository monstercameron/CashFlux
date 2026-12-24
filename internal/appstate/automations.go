// SPDX-License-Identifier: MIT

package appstate

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Automations carries out workflows, which internal/kernel/workflows does. The parts of the App
// that still save by themselves ask for it here. A change that the kernel saves starts its
// workflows by itself.
type Automations interface {
	// Follow carries out the workflows that wait for something that is saved already. The ids are
	// those of the added transactions.
	Follow(ctx context.Context, event workflow.TriggerKind, transactionIDs ...string) error
	// DoErrands does the work that workflows have left for other parts of the app.
	DoErrands(ctx context.Context) error
}

// NewAutomations returns the Automations of an App. internal/kernel/apphost sets it, because this
// package cannot import the kernel. Without it, no workflow runs.
var NewAutomations func(*App) (Automations, error)

// AutomationsPaused reports whether nothing may start a workflow, as in a copy that is only there
// to answer a question.
func (a *App) AutomationsPaused() bool { return a.triggersSuspended }

func (a *App) automate(what string, do func(Automations) error) {
	if a.triggersSuspended || NewAutomations == nil {
		return
	}
	work, err := NewAutomations(a)
	if err == nil {
		err = do(work)
	}
	a.logErr(what, err)
}

// followWorkflows carries out the workflows that wait for something that is saved already.
func (a *App) followWorkflows(event workflow.TriggerKind, transactionIDs ...string) {
	a.automate("follow workflows", func(work Automations) error {
		return work.Follow(context.Background(), event, transactionIDs...)
	})
}

// doErrands does the work that the workflows of an import have left.
func (a *App) doErrands() {
	a.automate("workflow errands", func(work Automations) error { return work.DoErrands(context.Background()) })
}
