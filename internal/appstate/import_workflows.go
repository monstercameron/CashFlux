// SPDX-License-Identifier: MIT

package appstate

import (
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
	tasks   []domain.Task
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
		for i := range effects {
			if task, ok := w.apply(&effects[i], txn); ok {
				added = append(added, task)
				if err := w.save("tasks", task.ID, task); err != nil {
					return nil, err
				}
			}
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

// apply does one effect and notes on it how it went.
func (w *importWorkflows) apply(effect *workflow.Effect, txn *domain.Transaction) (domain.Task, bool) {
	end := func(state workflow.EffectState, problem string) {
		effect.State, effect.Problem = state, "workflows.problem."+problem
	}
	switch kind := effect.Kind; {
	case workflow.NotOnAdditions(kind):
		end(workflow.EffectFailed, "notOnAdditions")
	case workflow.OncePerChange(kind) && w.asked[kind]:
		end(workflow.EffectSkipped, "oncePerChange")
	case workflow.OncePerChange(kind):
		w.asked[kind], effect.State = true, workflow.EffectWaiting
	case kind == workflow.ActionSetCategory && !w.categories[effect.CategoryID]:
		end(workflow.EffectFailed, "categoryGone")
	case kind == workflow.ActionSetCategory && len(txn.Splits) > 0:
		end(workflow.EffectSkipped, "split")
	case workflow.NeedsAddition(kind):
		changed, ok := workflow.ChangeTransaction(*txn, *effect)
		if !ok {
			end(workflow.EffectSkipped, "alreadySo")
		}
		*txn = changed
	case kind == workflow.ActionNotify && strings.TrimSpace(effect.Message) == "":
		end(workflow.EffectFailed, "message")
	case kind == workflow.ActionNotify:
		w.notices = append(w.notices, effect.Message)
	case kind == workflow.ActionCreateTask && strings.TrimSpace(effect.Title) == "":
		end(workflow.EffectFailed, "taskTitle")
	case kind == workflow.ActionCreateTask && w.openTitles[effect.Title]:
		end(workflow.EffectSkipped, "taskOpen")
	case kind == workflow.ActionCreateTask:
		w.openTitles[effect.Title] = true
		task := domain.Task{ID: id.New(), Title: effect.Title, Notes: effect.Notes, Status: domain.StatusOpen,
			Priority: domain.PriorityMedium, Source: domain.SourceManual}
		if effect.ResolveCondition != "" {
			task.Resolve = &domain.TaskResolve{Condition: effect.ResolveCondition}
		}
		return task, true
	default:
		end(workflow.EffectFailed, "unknownAction")
	}
	return domain.Task{}, false
}
