// SPDX-License-Identifier: MIT

package workflows

import (
	"reflect"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// goWithPurchases takes back what workflows did for transactions that the command deletes, as an
// undo of the purchase does: the record of the run, and its to-dos that nobody has touched. A line of
// a file always gets the same transaction id, so the run would otherwise keep the workflow from
// starting when the same file is added again.
//
// Runs about budgets and goals stay. They are not about one purchase and can have moved money.
func goWithPurchases(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, delta := range deltas {
		if delta.Before != nil && delta.After == nil {
			gone[delta.ID] = true
		}
	}
	if len(gone) == 0 {
		return nil
	}
	runs, err := kernel.List(tx, kernel.WorkflowRuns)
	if err != nil {
		return err
	}
	var leaving, staying []workflow.Run
	for _, run := range runs {
		if run.Event == workflow.TriggerTxnAdded && len(run.CauseIDs) == 1 && gone[run.CauseIDs[0]] {
			leaving = append(leaving, run)
		} else {
			staying = append(staying, run)
		}
	}
	if len(leaving) == 0 {
		return nil
	}
	todos, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, run := range leaving {
		if err := takeBack(tx, run, staying, todos); err != nil {
			return err
		}
	}
	return nil
}

// takeBack removes a run, its to-dos and how far its errands got.
func takeBack(tx *kernel.Tx, run workflow.Run, staying []workflow.Run, todos []domain.Task) error {
	for place, effect := range run.Effects {
		if isErrand(effect) {
			if err := kernel.ClearValue(tx, kernel.Values, errandKey(run.ID, place)); err != nil {
				return err
			}
		}
		if effect.Kind != workflow.ActionCreateTask || effect.State != workflow.EffectDone || wanted(staying, effect.Title) {
			continue
		}
		id := taskID(run.ID, place)
		at := slices.IndexFunc(todos, func(todo domain.Task) bool { return todo.ID == id })
		if at < 0 || !reflect.DeepEqual(todos[at], newTask(id, effect)) ||
			slices.ContainsFunc(todos, func(todo domain.Task) bool { return todo.ParentID == id }) {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.Tasks, id); err != nil {
			return err
		}
	}
	_, err := kernel.Delete(tx, kernel.WorkflowRuns, run.ID)
	return err
}

// wanted reports whether a run that stays has made no to-do of its own because this one was open.
func wanted(staying []workflow.Run, title string) bool {
	return slices.ContainsFunc(staying, func(run workflow.Run) bool {
		return slices.ContainsFunc(run.Effects, func(effect workflow.Effect) bool {
			return effect.Kind == workflow.ActionCreateTask && effect.Problem == ProblemTaskOpen && effect.Title == title
		})
	})
}
