// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// budgetsNewlyOver reports whether changes that are already saved pushed a budget over its limit.
// It compares the budgets now with the budgets as they were before the changes, so saving an
// overspent budget again reports nothing.
func (a *App) budgetsNewlyOver(changes []store.RecordChange) (bool, error) {
	if a.triggersSuspended || !a.watchesBudgetExceeded() {
		return false, nil
	}
	touched := false
	for _, change := range changes {
		touched = touched || change.After != nil && (change.Table == "budgets" || change.Table == "transactions" && change.Before == nil)
	}
	if !touched {
		return false, nil
	}
	now, err := a.BudgetViewInput(a.clock())
	if err != nil {
		return false, err
	}
	budgetsBefore, err := beforeChanges(a.Budgets(), changes, "budgets", func(b domain.Budget) string { return b.ID })
	if err != nil {
		return false, err
	}
	transactionsBefore, err := beforeChanges(now.Transactions, changes, "transactions", func(t domain.Transaction) string { return t.ID })
	if err != nil {
		return false, err
	}
	linksBefore, err := beforeChanges(a.TxnLinks(), changes, "txnlinks", func(l domain.TxnLink) string { return l.ID })
	if err != nil {
		return false, err
	}
	ledger := budgeting.NewNettedLedger(transactionsBefore, linksBefore)
	before := now
	before.Transactions, before.Ledger = transactionsBefore, &ledger
	wasOver := map[string]bool{}
	for _, budget := range budgetsBefore {
		wasOver[budget.ID] = budgetIsOver(budget, before)
	}
	for _, budget := range a.Budgets() {
		if !wasOver[budget.ID] && budgetIsOver(budget, now) {
			return true, nil
		}
	}
	return false, nil
}

// watchesBudgetExceeded reports whether any automation waits for a budget to go over its limit.
func (a *App) watchesBudgetExceeded() bool {
	for _, flow := range a.Workflows() {
		if flow.Enabled && flow.Trigger.Kind == workflow.TriggerBudgetExceeded {
			return true
		}
	}
	return false
}

func budgetIsOver(budget domain.Budget, in budgeting.ViewInput) bool {
	view := budgeting.EvaluateViewBudget(budget, in)
	return view.Valid && view.Status.State == budgeting.StateOver
}

// beforeChanges returns the records of one table as they were before changes to it.
func beforeChanges[T any](now []T, changes []store.RecordChange, table string, id func(T) string) ([]T, error) {
	changed := map[string]bool{}
	var before []T
	for _, change := range changes {
		if change.Table != table {
			continue
		}
		changed[change.ID] = true
		if change.Before == nil {
			continue
		}
		var record T
		if err := json.Unmarshal(change.Before, &record); err != nil {
			return nil, fmt.Errorf("read %s %q as it was: %w", table, change.ID, err)
		}
		before = append(before, record)
	}
	for _, record := range now {
		if !changed[id(record)] {
			before = append(before, record)
		}
	}
	return before, nil
}
