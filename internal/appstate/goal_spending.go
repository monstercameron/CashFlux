// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The writes of transactions that are not in the kernel yet let sinking funds follow them here. The
// kernel does it in the reaction goals.spend, by the same rule.

// spending works out what changed transactions do to the sinking funds.
func (a *App) spending(changes []goals.TransactionChange) ([]domain.Goal, error) {
	accounts := map[string]bool{}
	for _, account := range a.Accounts() {
		accounts[account.ID] = true
	}
	result, err := goals.ApplySpendingAsOf(a.Goals(), changes, func(id string) bool { return accounts[id] }, a.transactionPairRates(), dateutil.CalendarDayUTC(a.clock()))
	if err != nil {
		return nil, fmt.Errorf("sinking funds: %w", err)
	}
	for _, skipped := range result.Skipped {
		a.log.Warn("a sinking fund did not follow a purchase", "goal", skipped.GoalID, "txn", skipped.TransactionID, "reason", string(skipped.Reason))
	}
	return result.Goals, nil
}

// spendFunds lets the sinking funds follow transactions that are already saved.
func (a *App) spendFunds(changes ...goals.TransactionChange) {
	changed, err := a.spending(changes)
	if err != nil {
		a.log.Error("sinking funds were left as they are", "err", err)
		return
	}
	for _, goal := range changed {
		if err := a.store.PutGoal(goal); err != nil {
			a.log.Error("a sinking fund was not saved", "goal", goal.ID, "err", err)
		}
	}
}

// withFunds adds what the sinking funds do to a set of changes, so that both commit together.
func (a *App) withFunds(changes []store.RecordChange) ([]store.RecordChange, error) {
	return a.withFundsOf(changes, func(string) bool { return true })
}

// withFundsOf is withFunds for the transactions that count.
func (a *App) withFundsOf(changes []store.RecordChange, counts func(id string) bool) ([]store.RecordChange, error) {
	var moved []goals.TransactionChange
	for _, c := range changes {
		if c.Table != "transactions" || !counts(c.ID) {
			continue
		}
		var change goals.TransactionChange
		var err error
		if change.Before, err = decodeTransaction(c.Before); err != nil {
			return nil, err
		}
		if change.After, err = decodeTransaction(c.After); err != nil {
			return nil, err
		}
		moved = append(moved, change)
	}
	if len(moved) == 0 {
		return changes, nil
	}
	after, err := a.spending(moved)
	if err != nil {
		return nil, err
	}
	before := map[string]domain.Goal{}
	for _, goal := range a.Goals() {
		before[goal.ID] = goal
	}
	for _, goal := range after {
		change, err := importChange("goals", goal.ID, before[goal.ID], goal)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, nil
}

func decodeTransaction(raw json.RawMessage) (*domain.Transaction, error) {
	if raw == nil {
		return nil, nil
	}
	var txn domain.Transaction
	if err := json.Unmarshal(raw, &txn); err != nil {
		return nil, fmt.Errorf("sinking funds: %w", err)
	}
	return &txn, nil
}

// rememberPurchases remembers which deleted transactions had taken from a sinking fund, so that
// restoring them takes it again. One from before funds kept that gave nothing back, and takes
// nothing.
func (a *App) rememberPurchases(changes []store.RecordChange, deleted []string) {
	gone := map[string]bool{}
	for _, id := range deleted {
		gone[id] = true
	}
	for _, c := range changes {
		if c.Table != "goals" {
			continue
		}
		var goal domain.Goal
		if err := json.Unmarshal(c.Before, &goal); err != nil {
			a.log.Error("a changed sinking fund could not be read", "goal", c.ID, "err", err)
			continue
		}
		for _, entry := range goal.Spent {
			if !gone[entry.TransactionID] {
				continue
			}
			if a.fundPurchases == nil {
				a.fundPurchases = map[string]bool{}
			}
			a.fundPurchases[entry.TransactionID] = true
		}
	}
}
