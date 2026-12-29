// SPDX-License-Identifier: MIT

package recurring

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/pricecreep"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// forget removes what only made sense with an item that is being deleted: its matches, and open
// tasks about its price, which count as done.
func forget(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	gone := map[string]string{}
	removed := map[string]string{}
	for _, d := range deltas {
		if d.After == nil && d.Before != nil {
			gone[d.ID] = d.Before.Label
			removed[d.ID] = d.Before.Label
		} else if d.After != nil && !d.After.RemovedOn.IsZero() && (d.Before == nil || d.Before.RemovedOn.IsZero()) {
			// Keep TxnLinkBillMatch links for soft-removed bills so past months stay exact.
			removed[d.ID] = d.After.Label
			if err := kernel.LetGo(tx, kernel.Recurring.Table(), d.ID, ""); err != nil {
				return err
			}
		}
	}
	if err := Forget(tx, gone); err != nil {
		return err
	}
	if len(removed) == 0 {
		return nil
	}
	tasks, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		label, ok := removed[pricecreep.Watches(task)]
		if !ok || task.Status != domain.StatusOpen {
			continue
		}
		task.Status = domain.StatusDone
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
		tx.Notify(NoticeQuestionDone, label)
	}
	return nil
}

// Forget takes items that are gone, by id with their names, out of the matches and the open tasks that
// name them.
func Forget(tx *kernel.Tx, gone map[string]string) error {
	if len(gone) == 0 {
		return nil
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, link := range links {
		if _, ok := gone[link.RecurringID]; !ok || link.Kind != domain.TxnLinkBillMatch {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
			return err
		}
	}
	return nil
}

// setAside keeps the goal that saves for a quarterly or yearly bill in step with it. The goal
// starts when saving is switched on and goes away with the bill or the switch. One that somebody
// has deleted stays deleted until saving is switched on again.
func setAside(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	goals, err := goalbook.All(tx, tx.Today())
	if err != nil {
		return err
	}
	for _, d := range deltas {
		goal, exists := smoothing.SmoothingGoalFor(goals, d.ID)
		if d.After == nil || !d.After.RemovedOn.IsZero() || !d.After.Smooths() {
			if exists {
				if _, err := goalbook.Delete(tx, goal.ID); err != nil {
					return err
				}
			}
			continue
		}
		if !exists {
			if d.Before != nil && d.Before.Smooths() {
				continue
			}
			goal = domain.Goal{ID: "set-aside-" + d.ID, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				CreatedAt: tx.Now(), Custom: map[string]any{smoothing.GoalCustomKey: d.ID}}
		}
		if goal, err = saving(tx, goal, *d.After); err != nil {
			return err
		}
		if err := goalbook.Put(tx, goal); err != nil {
			return err
		}
	}
	return nil
}

// saving makes a goal save for a bill. What is saved so far is kept.
func saving(tx *kernel.Tx, goal domain.Goal, item domain.Recurring) (domain.Goal, error) {
	target, err := item.Amount.AbsChecked()
	if err != nil {
		return goal, problem("amount", ProblemAmount)
	}
	goal.Name, goal.IsSinkingFund, goal.CategoryID = "Set aside for "+item.Label, true, item.CategoryID
	goal.TargetAmount, goal.TargetDate = target, item.DayOf(item.NextDue)
	switch {
	case goal.CurrentAmount.Currency == target.Currency:
	case goal.CurrentAmount.IsZero():
		goal.CurrentAmount = money.Zero(target.Currency)
	default:
		household, err := kernel.Settings(tx)
		if err != nil {
			return goal, err
		}
		if goal.CurrentAmount, err = kernelread.Rates(household).Convert(goal.CurrentAmount, target.Currency); err != nil {
			return goal, problem("amount", ProblemRate, target.Currency)
		}
	}
	return goal, nil
}
