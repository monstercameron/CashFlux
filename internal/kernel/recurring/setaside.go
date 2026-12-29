// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/pricecreep"
	"github.com/monstercameron/CashFlux/internal/repay"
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

// pausedForever marks a set-aside goal whose bill is paused or cancelled while saved money
// remains, so it stops demanding monthly contributions without losing what was saved.
var pausedForever = time.Date(dateutil.LastYear, 12, 31, 0, 0, 0, 0, time.UTC)

// setAside keeps the goal that saves for a quarterly or yearly bill in step with it. The goal
// starts when saving is switched on and goes away with the bill or the switch. Pausing stops it
// without dropping saved money; cancelling removes an empty one or stops one that holds money.
// One that somebody has deleted stays deleted until saving is switched on again.
func markItem(item *domain.Recurring, cancelled []domain.SubscriptionCancellation) *domain.Recurring {
	if item == nil {
		return nil
	}
	out := marked(*item, cancelled)
	return &out
}

func setAside(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	cancelDeltas, err := kernel.Deltas(tx, kernel.Cancellations)
	if err != nil {
		return err
	}
	linkIDs, err := billMatchIDs(tx)
	if err != nil {
		return err
	}
	paidChanged, err := paidMarksChanged(tx)
	if err != nil {
		return err
	}
	txnChanged, err := transferChanged(tx)
	if err != nil || (len(deltas) == 0 && len(cancelDeltas) == 0 && len(linkIDs) == 0 && !paidChanged && !txnChanged) {
		return err
	}
	goals, err := goalbook.All(tx, tx.Today())
	if err != nil || (len(deltas) == 0 && len(cancelDeltas) == 0 && !hasSmoothingGoal(goals)) {
		return err
	}
	known, err := readDates(tx)
	if err != nil {
		return err
	}
	var payable *repay.Household
	nowCancel, beforeCancel, err := cancellations(tx)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(deltas))
	for _, d := range deltas {
		seen[d.ID] = true
		if err := syncSetAsideGoal(tx, known, &payable, goals, d.ID, markItem(d.Before, beforeCancel), markItem(d.After, nowCancel)); err != nil {
			return err
		}
	}
	if len(cancelDeltas) > 0 {
		if err := syncCancelledSetAside(tx, known, &payable, goals, seen, beforeCancel, nowCancel); err != nil {
			return err
		}
	}
	if !paidChanged && !txnChanged && len(linkIDs) == 0 {
		return nil
	}
	for _, g := range goals {
		id := smoothing.SmoothingRecurringID(g)
		if id == "" || seen[id] || (!paidChanged && !txnChanged && !slices.Contains(linkIDs, id)) {
			continue
		}
		seen[id] = true
		item, exists, err := kernel.Get(tx, kernel.Recurring, id)
		if err != nil {
			return err
		}
		if exists {
			if err := syncSetAsideGoal(tx, known, &payable, goals, id, markItem(&item, beforeCancel), markItem(&item, nowCancel)); err != nil {
				return err
			}
		}
	}
	return nil
}

func syncCancelledSetAside(tx *kernel.Tx, known dates, payable **repay.Household, goals []domain.Goal, seen map[string]bool, beforeCancel, nowCancel []domain.SubscriptionCancellation) error {
	items, err := kernel.List(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	for _, item := range items {
		if seen[item.ID] {
			continue
		}
		then, now := marked(item, beforeCancel), marked(item, nowCancel)
		if then.CancelledOn.Equal(now.CancelledOn) {
			continue
		}
		seen[item.ID] = true
		if err := syncSetAsideGoal(tx, known, payable, goals, item.ID, &then, &now); err != nil {
			return err
		}
	}
	return nil
}

func transferChanged(tx *kernel.Tx) (bool, error) {
	txDeltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return false, err
	}
	for _, d := range txDeltas {
		if (d.Before != nil && d.Before.IsTransfer()) || (d.After != nil && d.After.IsTransfer()) {
			return true, nil
		}
	}
	return false, nil
}

func billMatchIDs(tx *kernel.Tx) ([]string, error) {
	linkDeltas, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, d := range linkDeltas {
		for _, link := range []*domain.TxnLink{d.Before, d.After} {
			if link != nil && link.Kind == domain.TxnLinkBillMatch && link.RecurringID != "" {
				ids = append(ids, link.RecurringID)
			}
		}
	}
	return ids, nil
}

func paidMarksChanged(tx *kernel.Tx) (bool, error) {
	beforePaid, _, err := kernel.Value(tx.Before(), kernel.Values, bills.PaidKey)
	if err != nil {
		return false, err
	}
	afterPaid, _, err := kernel.Value(tx, kernel.Values, bills.PaidKey)
	if err != nil {
		return false, err
	}
	return beforePaid != afterPaid, nil
}

func hasSmoothingGoal(goals []domain.Goal) bool {
	return slices.ContainsFunc(goals, smoothing.IsSmoothingGoal)
}

func syncSetAsideGoal(tx *kernel.Tx, known dates, payable **repay.Household, goals []domain.Goal, id string, before, after *domain.Recurring) error {
	goal, exists := smoothing.SmoothingGoalFor(goals, id)
	if after == nil || !after.RemovedOn.IsZero() || !after.Smooths() {
		if exists {
			_, err := goalbook.Delete(tx, goal.ID)
			return err
		}
		return nil
	}
	cancelled := !after.CancelledOn.IsZero()
	stopped := after.Paused || cancelled
	if cancelled && exists && goal.CurrentAmount.IsZero() {
		_, err := goalbook.Delete(tx, goal.ID)
		return err
	}
	if !exists {
		wasUncancelled := before != nil && !before.CancelledOn.IsZero() && after.CancelledOn.IsZero()
		if stopped || (before != nil && before.Smooths() && !wasUncancelled) {
			return nil
		}
		goal = domain.Goal{ID: "set-aside-" + id, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			CreatedAt: tx.Now(), Custom: map[string]any{smoothing.GoalCustomKey: id}}
	}
	updated, err := saving(tx, known, payable, goal, *after)
	if err != nil {
		return err
	}
	if stopped {
		updated.PausedUntil = pausedForever
	} else if updated.PausedUntil.Equal(pausedForever) {
		updated.PausedUntil = time.Time{}
	}
	if exists && reflect.DeepEqual(goal, updated) {
		return nil
	}
	return goalbook.Put(tx, updated)
}

// saving makes a goal save for a bill. What is saved so far is kept.
func saving(tx *kernel.Tx, known dates, payable **repay.Household, goal domain.Goal, item domain.Recurring) (domain.Goal, error) {
	target, err := item.Amount.AbsChecked()
	if err != nil {
		return goal, problem("amount", ProblemAmount)
	}
	next := kernelread.ByDay(item)
	if !next.NextDue.IsZero() {
		settled := known.Settled
		if item.PaysAccountID != "" {
			if *payable == nil {
				p, err := kernelread.Payable(tx, tx.Now())
				if err != nil {
					return goal, err
				}
				*payable = &p
			}
			debt := *payable
			over := false
			settled = func(billID string, due time.Time) (bool, error) {
				if over, err = debt.NothingLeft(billID, due); err != nil || over {
					return false, err
				}
				return debt.Settled(billID, due)
			}
		}
		if advanced, err := kernelread.Next(next, settled); err != nil {
			return goal, err
		} else if !advanced.NextDue.IsZero() {
			next = advanced
		}
	}
	goal.Name, goal.IsSinkingFund, goal.CategoryID = "Set aside for "+item.Label, true, item.CategoryID
	goal.TargetAmount, goal.TargetDate = target, next.DayOf(next.NextDue)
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
