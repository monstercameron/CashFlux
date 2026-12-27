// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func init() {
	appstate.NewAutomations = func(app *appstate.App) (appstate.Automations, error) {
		host, err := New(app, Options{})
		if err != nil {
			return nil, err
		}
		return Automations(app, host), nil
	}
}

// Automations carries out workflows for the parts of app that still save by themselves.
func Automations(app *appstate.App, host *Host) appstate.Automations { return courier{app, host} }

// courier does the errands of workflows: the work that belongs to other parts of the app. It
// watches every commit, so an errand is done right after the run that asked for it is saved.
type courier struct {
	app  *appstate.App
	host *Host
}

func (c courier) Follow(ctx context.Context, event workflow.TriggerKind, transactionIDs ...string) error {
	_, err := c.host.OldWorkflows.Follow(ctx, workflows.Change{Event: event, TransactionIDs: transactionIDs})
	return err
}

func (c courier) Committed(ctx context.Context, receipt kernel.Receipt) {
	if c.app.AutomationsPaused() {
		return
	}
	runs := waitingRunIDs(receipt.Changes)
	if len(runs) == 0 {
		return
	}
	err := c.app.AsFollowUp(func() error { return c.doErrands(context.WithoutCancel(ctx), runs) })
	if err != nil {
		c.app.Log().ErrorContext(ctx, "work a workflow asked for failed", "command", receipt.Command, "err", err)
	}
}

// waitingRunIDs returns the IDs of workflow runs written by changes that actually have at least
// one waiting errand. Runs without waiting errands must not trigger unrelated pre-existing errands.
func waitingRunIDs(changes []kernel.Change) map[string]bool {
	var out map[string]bool
	table := kernel.WorkflowRuns.Table()
	for _, change := range changes {
		if change.Table != table || len(change.After) == 0 {
			continue
		}
		var run workflow.Run
		if err := json.Unmarshal(change.After, &run); err != nil {
			continue
		}
		if slices.ContainsFunc(run.Effects, func(e workflow.Effect) bool { return e.State == workflow.EffectWaiting }) {
			if out == nil {
				out = map[string]bool{}
			}
			out[change.ID] = true
		}
	}
	return out
}

// DoErrands takes on each errand before doing it. One that another device or an earlier start of
// the app took on is left alone.
func (c courier) DoErrands(ctx context.Context) error {
	return c.doErrands(ctx, nil)
}

func (c courier) doErrands(ctx context.Context, onlyRuns map[string]bool) error {
	errands, err := c.host.OldWorkflows.Errands(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, errand := range errands {
		if onlyRuns != nil && !onlyRuns[errand.RunID] {
			continue
		}
		_, err := c.host.OldWorkflows.Begin(ctx, errand)
		switch {
		case errors.Is(err, kernel.ErrForbidden):
			return nil // Somebody who may not change records leaves it to the next person.
		case errors.Is(err, kernel.ErrConflict), errors.Is(err, kernel.ErrNotFound):
			continue
		case err != nil:
			failures = append(failures, err)
			continue
		case errand.Kind == workflow.ActionFlagBudgetOver:
			continue // Begin did it.
		}
		problem, err := c.do(ctx, errand)
		_, finish := c.host.OldWorkflows.Finish(ctx, errand, problem)
		failures = append(failures, err, finish)
	}
	return errors.Join(failures...)
}

func (c courier) do(ctx context.Context, errand workflows.Errand) (problem string, err error) {
	switch errand.Kind {
	case workflow.ActionApplyRules:
		_, err = c.host.Rules.FilePast(workflows.Quietly(ctx), rules.Past{Since: rules.Always, How: rules.Fill})
	case workflow.ActionPostRecurring:
		// What cannot be booked is named in the notices of that command.
		_, err = c.host.Recurring.PostDue(workflows.Quietly(ctx))
	case workflow.ActionAgentRun:
		if c.host.Assistant == nil || c.host.Kernel == nil {
			return workflows.ProblemNoAssistant, nil
		}
		run, qerr := kernel.Query(ctx, c.host.Kernel, func(r kernel.Reader) (workflow.Run, error) {
			return kernel.Require(r, kernel.WorkflowRuns, errand.RunID)
		})
		if errors.Is(qerr, kernel.ErrNotFound) {
			return workflows.ProblemNoAssistant, nil
		}
		if qerr != nil {
			return workflows.ProblemErrandFailed, qerr
		}
		asked, aerr := c.host.Assistant.AskWorkflow(ctx, run.WorkflowID, errand.Question)
		if errors.Is(aerr, kernel.ErrNotFound) || aerr == nil && !asked {
			return workflows.ProblemNoAssistant, nil
		}
		if aerr != nil {
			return workflows.ProblemErrandFailed, aerr
		}
	default:
		return workflows.ProblemUnknownAction, nil
	}
	if err != nil {
		return workflows.ProblemErrandFailed, err
	}
	return "", nil
}
