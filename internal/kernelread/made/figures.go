// SPDX-License-Identifier: MIT

package made

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// SettleFigures stores the household's own figures of earlier versions the way figures are stored
// today, under the names they are listed with. Whatever is about to name one calls it first, because
// a name that was only made up while reading could change with the next figure.
//
// Workflows and to-dos that close by themselves named a household's own version of a built-in figure
// by the built-in name. They get its new name, so that they mean what they meant. Copies of all of it
// are kept.
func SettleFigures(tx *kernel.Tx, builtIn map[string]figures.About) error {
	own, err := kernelread.OwnFigures(tx, builtIn)
	if err != nil {
		return err
	}
	own = slices.DeleteFunc(own, func(f kernelread.OwnFigure) bool { return !f.Old })
	if len(own) == 0 {
		return nil
	}
	stored, err := kernel.List(tx, kernel.Molecules)
	if err != nil {
		return err
	}
	for _, figure := range own {
		if err := takeOld(tx, figure); err != nil {
			return err
		}
	}
	for _, figure := range own {
		if err := kernel.Put(tx, kernel.Molecules, figure.Molecule); err != nil {
			return err
		}
	}
	return rename(tx, kernelread.Replacing(stored))
}

// takeOld deletes what an earlier version stored of a figure and keeps a copy.
func takeOld(tx *kernel.Tx, figure kernelread.OwnFigure) error {
	if figure.FormulaID != "" {
		before, _, err := kernel.Get(tx, kernel.Formulas, figure.FormulaID)
		if err == nil {
			err = KeepBefore(tx, "formula/"+figure.FormulaID, before)
		}
		if err == nil {
			_, err = kernel.Delete(tx, kernel.Formulas, figure.FormulaID)
		}
		return err
	}
	before, _, err := kernel.Get(tx, kernel.Molecules, figure.Stored)
	if err == nil {
		err = KeepBefore(tx, "figure/"+figure.Stored, before)
	}
	if err == nil {
		_, err = kernel.Delete(tx, kernel.Molecules, figure.Stored)
	}
	return err
}

// rename puts new names in the conditions and texts of workflows and in the conditions of to-dos.
func rename(tx *kernel.Tx, names map[string]string) error {
	if len(names) == 0 {
		return nil
	}
	flows, err := kernel.List(tx, kernel.Workflows)
	if err != nil {
		return err
	}
	for _, flow := range flows {
		if now, changed := renamedIn(flow, names); changed {
			if err := KeepBefore(tx, "workflow/"+flow.ID, flow); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Workflows, now); err != nil {
				return err
			}
		}
	}
	todos, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, todo := range todos {
		if todo.Resolve == nil || kernelread.Follow(names, todo.Resolve.Condition) == todo.Resolve.Condition {
			continue
		}
		if err := KeepBefore(tx, "task/"+todo.ID, todo.Resolve); err != nil {
			return err
		}
		resolve := *todo.Resolve
		resolve.Condition = kernelread.Follow(names, resolve.Condition)
		todo.Resolve = &resolve
		if err := kernel.Put[domain.Task](tx, kernel.Tasks, todo); err != nil {
			return err
		}
	}
	return nil
}

func renamedIn(flow workflow.Workflow, names map[string]string) (workflow.Workflow, bool) {
	changed := false
	follow := func(formula *string) bool {
		now := kernelread.Follow(names, *formula)
		if now == *formula {
			return false
		}
		*formula, changed = now, true
		return true
	}
	follow(&flow.Condition)
	flow.Actions = slices.Clone(flow.Actions)
	for i := range flow.Actions {
		action := &flow.Actions[i]
		follow(&action.ResolveCondition)
		for _, text := range []*string{&action.Title, &action.Notes, &action.Message, &action.Prompt} {
			pieces, here := tiles.Pieces(*text), false
			for n := range pieces {
				here = pieces[n].Formula && follow(&pieces[n].Text) || here
			}
			if here {
				*text = tiles.JoinPieces(pieces)
			}
		}
	}
	return flow, changed
}
