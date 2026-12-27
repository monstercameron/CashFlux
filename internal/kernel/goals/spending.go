// SPDX-License-Identifier: MIT

package goals

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// What the household is told when a purchase and a sinking fund could not be brought together.
const (
	// NoticeSpendingRate means that a fund was left as it is, because there is no exchange rate for
	// a currency. Its arguments are the name of the goal and the currency.
	NoticeSpendingRate = "goals.notice.spendingRate"
	// NoticeSpendingUnrecorded means that a fund was left as it is, because the purchase was booked
	// before funds remembered what each one took. Its argument is the name of the goal.
	NoticeSpendingUnrecorded = "goals.notice.spendingUnrecorded"
)

// spend pays purchases in the category of a sinking fund with the money of that fund, and gives back
// what a purchase took when it is deleted, merged or changed. It commits together with the
// transactions (#504, #582).
func spend(tx *kernel.Tx) error {
	all, err := kernel.List(tx, kernel.Goals)
	if err != nil || !slices.ContainsFunc(all, func(g domain.Goal) bool { return g.IsSinkingFund || len(g.Spent) > 0 }) {
		return err
	}
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	today := tx.Today()
	changedIDs := make(map[string]bool, len(deltas))
	changes := make([]goals.TransactionChange, len(deltas))
	for i, d := range deltas {
		changes[i] = goals.TransactionChange{Before: d.Before, After: d.After}
		if d.Before != nil {
			changedIDs[d.Before.ID] = true
		}
		if d.After != nil {
			changedIDs[d.After.ID] = true
		}
	}
	if goals.HasDuePending(all, today) {
		var due []goals.TransactionChange
		all, due, err = collectDuePending(tx, all, today, changedIDs)
		if err != nil {
			return err
		}
		changes = append(changes, due...)
	}
	household, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	accounts, err := kernel.ByID(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	exists := func(id string) bool { _, ok := accounts[id]; return ok }
	result, err := goals.ApplySpendingAsOf(all, changes, exists, kernelread.Rates(household), today)
	if err != nil {
		return err
	}
	for _, goal := range result.Goals {
		if err := kernel.Put(tx, kernel.Goals, goal); err != nil {
			return err
		}
	}
	tell(tx, result.Skipped)
	return nil
}

// settleDueSpending applies any future-dated sinking-fund purchases whose day has arrived on or
// before tx.Today() so commands that inspect or withdraw set-aside money see the current balance.
func settleDueSpending(tx *kernel.Tx) error {
	all, err := kernel.List(tx, kernel.Goals)
	if err != nil || !goals.HasDuePending(all, tx.Today()) {
		return err
	}
	today := tx.Today()
	cleaned, due, err := collectDuePending(tx, all, today, nil)
	if err != nil {
		return err
	}
	household, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	accounts, err := kernel.ByID(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	exists := func(id string) bool { _, ok := accounts[id]; return ok }
	result, err := goals.ApplySpendingAsOf(cleaned, due, exists, kernelread.Rates(household), today)
	if err != nil {
		return err
	}
	updated := make(map[string]domain.Goal, len(result.Goals))
	for _, g := range result.Goals {
		updated[g.ID] = g
	}
	for i, g := range cleaned {
		if next, ok := updated[g.ID]; ok {
			if err := kernel.Put(tx, kernel.Goals, next); err != nil {
				return err
			}
		} else if len(g.Spent) != len(all[i].Spent) {
			if err := kernel.Put(tx, kernel.Goals, g); err != nil {
				return err
			}
		}
	}
	tell(tx, result.Skipped)
	return nil
}

// collectDuePending strips due pending entries from all (skipping transactions in skip) and returns
// those transactions as additions to apply on today.
func collectDuePending(tx *kernel.Tx, all []domain.Goal, today time.Time, skip map[string]bool) ([]domain.Goal, []goals.TransactionChange, error) {
	dueIDs := map[string]bool{}
	cleaned := slices.Clone(all)
	for i := range cleaned {
		g := &cleaned[i]
		hasDue := false
		for _, entry := range g.Spent {
			if entry.Pending && !entry.Day.After(today) && !skip[entry.TransactionID] {
				dueIDs[entry.TransactionID] = true
				hasDue = true
			}
		}
		if !hasDue {
			continue
		}
		kept := make([]domain.GoalSpending, 0, len(g.Spent))
		for _, entry := range g.Spent {
			if entry.Pending && !entry.Day.After(today) && !skip[entry.TransactionID] {
				continue
			}
			kept = append(kept, entry)
		}
		if len(kept) == 0 {
			kept = nil
		}
		g.Spent = kept
	}
	if len(dueIDs) == 0 {
		return cleaned, nil, nil
	}
	var changes []goals.TransactionChange
	for id := range dueIDs {
		t, found, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return nil, nil, err
		}
		if !found || dateutil.CalendarDayUTC(t.Date).After(today) {
			continue
		}
		copyTxn := t
		changes = append(changes, goals.TransactionChange{After: &copyTxn})
	}
	return cleaned, changes, nil
}

// tell says once for each fund and currency what was left out.
func tell(tx *kernel.Tx, skipped []goals.SkippedFund) {
	said := map[goals.SkippedFund]bool{}
	for _, s := range skipped {
		s.TransactionID = ""
		if said[s] {
			continue
		}
		said[s] = true
		if s.Reason == goals.SkippedNoRate {
			tx.Notify(NoticeSpendingRate, s.GoalName, s.Currency)
		} else {
			tx.Notify(NoticeSpendingUnrecorded, s.GoalName)
		}
	}
}
