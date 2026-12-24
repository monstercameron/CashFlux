// SPDX-License-Identifier: MIT

package goals

import (
	"slices"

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
	changes := make([]goals.TransactionChange, len(deltas))
	for i, d := range deltas {
		changes[i] = goals.TransactionChange{Before: d.Before, After: d.After}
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
	result, err := goals.ApplySpending(all, changes, exists, kernelread.Rates(household))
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
