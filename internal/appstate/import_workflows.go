// SPDX-License-Identifier: MIT

package appstate

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// importWorkflows carries out the workflows that wait for a new transaction on the rows of an
// import, so that they are saved together. It follows the rules of internal/kernel/workflows,
// including the codes for what cannot be done, and goes away when imports move into the kernel.
type importWorkflows struct {
	app        *App
	flows      []workflow.Workflow
	categories map[string]bool
	openTitles map[string]bool
	// asked are the actions on the whole household that an earlier row already asked for.
	asked   map[workflow.ActionKind]bool
	notices []string
	changes []store.RecordChange
}

func (a *App) importWorkflows() *importWorkflows {
	w := &importWorkflows{app: a, categories: map[string]bool{}, openTitles: map[string]bool{}, asked: map[workflow.ActionKind]bool{}}
	for _, flow := range a.Workflows() {
		if flow.Enabled && flow.Trigger.Kind == workflow.TriggerTxnAdded {
			w.flows = append(w.flows, flow)
		}
	}
	for _, category := range a.Categories() {
		w.categories[category.ID] = true
	}
	for _, task := range a.Tasks() {
		if task.Status == domain.StatusOpen {
			w.openTitles[task.Title] = true
		}
	}
	return w
}

// follow carries out the workflows for one new row and returns the to-dos they added.
func (w *importWorkflows) follow(txn *domain.Transaction, ctx workflow.Context) ([]domain.Task, error) {
	if txn.IsTransfer() || txn.IsBalanceCheckpoint() {
		return nil, nil
	}
	var added []domain.Task
	for _, flow := range w.flows {
		effects, matched, err := workflow.Plan(flow, ctx)
		if err != nil {
			w.app.logErr("workflow condition", err)
			continue
		}
		if !matched {
			continue
		}
		try := attempt{txn: *txn, asked: map[workflow.ActionKind]bool{}, titles: map[string]bool{}}
		for i := range effects {
			w.apply(&effects[i], flow.Actions[i], ctx, &try)
		}
		if slices.ContainsFunc(effects, func(e workflow.Effect) bool { return e.State == workflow.EffectFailed }) {
			// A run is all or nothing.
			for i := range effects {
				if effects[i].State == workflow.EffectDone || effects[i].State == workflow.EffectWaiting {
					effects[i].State, effects[i].Problem = workflow.EffectSkipped, "workflows.problem.stopped"
				}
			}
		} else {
			if err := w.keep(try); err != nil {
				return nil, err
			}
			*txn, added = try.txn, append(added, try.tasks...)
		}
		run := workflow.Run{ID: id.New(), WorkflowID: flow.ID, At: w.app.clock().Format(time.RFC3339), Matched: true,
			Effects: effects, Event: workflow.TriggerTxnAdded, CauseIDs: []string{txn.ID}}
		if err := w.save("workflowruns", run.ID, run); err != nil {
			return nil, err
		}
	}
	return added, nil
}

func (w *importWorkflows) save(table, recordID string, record any) error {
	change, err := importChange(table, recordID, nil, record)
	w.changes = append(w.changes, change)
	return err
}

// attempt is what a run comes to, until it is known that nothing in it failed.
type attempt struct {
	txn     domain.Transaction
	asked   map[workflow.ActionKind]bool
	titles  map[string]bool
	tasks   []domain.Task
	notices []string
}

func (w *importWorkflows) keep(try attempt) error {
	maps.Copy(w.asked, try.asked)
	maps.Copy(w.openTitles, try.titles)
	w.notices = append(w.notices, try.notices...)
	for _, task := range try.tasks {
		if err := w.save("tasks", task.ID, task); err != nil {
			return err
		}
	}
	return nil
}

// apply works out one effect and notes on it how it went.
func (w *importWorkflows) apply(effect *workflow.Effect, action workflow.Action, ctx workflow.Context, try *attempt) {
	end := func(state workflow.EffectState, problem string, args ...string) {
		effect.State, effect.Problem, effect.ProblemArgs = state, "workflows.problem."+problem, args
	}
	missing := workflow.Missing(action, ctx)
	switch kind := effect.Kind; {
	case workflow.NotOnAdditions(kind):
		end(workflow.EffectFailed, "transferTrigger")
	case missing != "":
		end(workflow.EffectFailed, "noFigure", missing)
	case workflow.OncePerChange(kind) && (w.asked[kind] || try.asked[kind]):
		end(workflow.EffectSkipped, "oncePerChange")
	case workflow.OncePerChange(kind):
		try.asked[kind], effect.State = true, workflow.EffectWaiting
	case kind == workflow.ActionSetCategory && !w.categories[effect.CategoryID]:
		end(workflow.EffectFailed, "categoryGone")
	case kind == workflow.ActionSetCategory && len(try.txn.Splits) > 0:
		end(workflow.EffectSkipped, "split")
	case workflow.NeedsAddition(kind):
		changed, ok := workflow.ChangeTransaction(try.txn, *effect)
		if !ok {
			end(workflow.EffectSkipped, "alreadySo")
		}
		try.txn = changed
	case kind == workflow.ActionNotify && strings.TrimSpace(effect.Message) == "":
		end(workflow.EffectFailed, "message")
	case kind == workflow.ActionNotify:
		try.notices = append(try.notices, effect.Message)
	case kind == workflow.ActionCreateTask && strings.TrimSpace(effect.Title) == "":
		end(workflow.EffectFailed, "taskTitle")
	case kind == workflow.ActionCreateTask && (w.openTitles[effect.Title] || try.titles[effect.Title]):
		end(workflow.EffectSkipped, "taskOpen")
	case kind == workflow.ActionCreateTask:
		try.titles[effect.Title] = true
		task := domain.Task{ID: id.New(), Title: effect.Title, Notes: effect.Notes, Status: domain.StatusOpen,
			Priority: domain.PriorityMedium, Source: domain.SourceManual}
		if effect.ResolveCondition != "" {
			task.Resolve = &domain.TaskResolve{Condition: effect.ResolveCondition}
		}
		try.tasks = append(try.tasks, task)
	default:
		end(workflow.EffectFailed, "unknownAction")
	}
}
