// SPDX-License-Identifier: MIT

package workflows

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{{
		Name: "workflows.start",
		Tables: []string{
			kernel.Transactions.Table(), kernel.Budgets.Table(), kernel.Goals.Table(), kernel.TxnLinks.Table(),
		},
		Run: start,
	}}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }

type quietKey struct{}

// Quietly marks a context so that commands started with it start no workflows. Everything a
// workflow causes is done with it, which is why workflows can never keep each other going.
func Quietly(ctx context.Context) context.Context { return context.WithValue(ctx, quietKey{}, true) }

func isQuiet(ctx context.Context) bool { return ctx.Value(quietKey{}) != nil }

// start carries out the workflows that wait for what the command did. The three events are looked
// at once and in this order, so a purchase that a workflow puts in a category can push the budget
// of that category over its limit, but nothing comes round again.
func start(tx *kernel.Tx) error {
	if isQuiet(tx.Context()) {
		return nil
	}
	e := newEngine(tx)
	for _, step := range []struct {
		event workflow.TriggerKind
		run   func(*engine, []workflow.Workflow) error
	}{
		{workflow.TriggerTxnAdded, onAdded},
		{workflow.TriggerBudgetExceeded, onBudgets},
		{workflow.TriggerGoalReached, onGoals},
	} {
		flows, err := waiting(tx, step.event)
		if err != nil {
			return err
		}
		if len(flows) == 0 {
			continue
		}
		if err := step.run(e, flows); err != nil {
			return err
		}
	}
	return nil
}

func onAdded(e *engine, flows []workflow.Workflow) error {
	deltas, err := kernel.Deltas(e.tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, delta := range deltas {
		if delta.Before == nil && delta.After != nil {
			if err := e.added(flows, *delta.After); err != nil {
				return err
			}
		}
	}
	return nil
}

// added carries out the workflows that wait for a new transaction. Correcting a balance and moving
// money between one's own accounts are no such occasion.
func (e *engine) added(flows []workflow.Workflow, txn domain.Transaction) error {
	if txn.IsBalanceCheckpoint() || txn.IsTransfer() {
		return nil
	}
	return e.happen(flows, func(w workflow.Workflow) occasion {
		return occasion{event: workflow.TriggerTxnAdded, runID: idOf("run", w.ID, "added", txn.ID),
			causes: []string{txn.ID}, transaction: &txn}
	})
}

func onBudgets(e *engine, flows []workflow.Workflow) error {
	over, err := newlyOver(e.tx)
	if err != nil || len(over) == 0 {
		return err
	}
	return e.happen(flows, about(workflow.TriggerBudgetExceeded, over))
}

// about is an occasion that has no name of its own, because it can come back: a budget can go over
// its limit again after somebody raised it.
func about(event workflow.TriggerKind, causes []string) func(workflow.Workflow) occasion {
	return func(workflow.Workflow) occasion {
		return occasion{event: event, runID: kernel.NewID(), causes: causes}
	}
}

// newlyOver returns the budgets the command pushed over their limit, by adding or changing a
// transaction, a refund or the budget itself.
func newlyOver(tx *kernel.Tx) ([]string, error) {
	now, err := kernelread.Budgets(tx, tx.Now())
	if err != nil {
		return nil, err
	}
	budgetsNow, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return nil, err
	}
	budgetsThen, err := asBefore(tx, kernel.Budgets, budgetsNow)
	if err != nil {
		return nil, err
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	if links, err = asBefore(tx, kernel.TxnLinks, links); err != nil {
		return nil, err
	}
	then := now
	if then.Transactions, err = asBefore(tx, kernel.Transactions, now.Transactions); err != nil {
		return nil, err
	}
	ledger := budgeting.NewNettedLedger(then.Transactions, links)
	then.Ledger = &ledger
	return budgeting.NewlyOver(budgetsThen, then, budgetsNow, now), nil
}

// asBefore returns the records of a collection as they were before the command.
func asBefore[T any](tx *kernel.Tx, c kernel.Collection[T], now []T) ([]T, error) {
	deltas, err := kernel.Deltas(tx, c)
	if err != nil || len(deltas) == 0 {
		return now, err
	}
	changed := make(map[string]bool, len(deltas))
	before := make([]T, 0, len(now))
	for _, delta := range deltas {
		changed[delta.ID] = true
		if delta.Before != nil {
			before = append(before, *delta.Before)
		}
	}
	for _, record := range now {
		if !changed[c.ID(record)] {
			before = append(before, record)
		}
	}
	return before, nil
}

func onGoals(e *engine, flows []workflow.Workflow) error {
	deltas, err := kernel.Deltas(e.tx, kernel.Goals)
	if err != nil || len(deltas) == 0 {
		return err
	}
	settings, err := kernel.Settings(e.tx)
	if err != nil {
		return err
	}
	rates := currency.Rates{Base: settings.BaseCurrency, Rates: settings.FXRates}
	todos, err := kernel.List(e.tx, kernel.Tasks)
	if err != nil {
		return err
	}
	var reached []string
	for _, delta := range deltas {
		if delta.After != nil && goals.JustReached(delta.Before, *delta.After, todos, rates, e.tx.Now()) {
			reached = append(reached, delta.ID)
		}
	}
	if len(reached) == 0 {
		return nil
	}
	return e.happen(flows, about(workflow.TriggerGoalReached, reached))
}

// dueBills returns the due dates of bills that have come and are not dealt with.
func dueBills(r kernel.Reader, today time.Time) ([]string, error) {
	items, err := kernelread.Recurring(r)
	if err != nil {
		return nil, err
	}
	settled, err := kernelread.Settled(r)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, item := range items {
		if !item.Active() || item.NextDue.IsZero() || !item.Amount.IsNegative() || dateutil.CalendarDayUTC(item.NextDue).After(today) {
			continue
		}
		done, err := settled(bills.RecurringBill(item.ID), item.NextDue)
		if err != nil {
			return nil, err
		}
		if !done {
			out = append(out, workflow.DueCause(item.ID, item.NextDue))
		}
	}
	return out, nil
}
