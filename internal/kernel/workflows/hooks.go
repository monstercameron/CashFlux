// SPDX-License-Identifier: MIT

package workflows

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Reactions returns the consequences this area adds to other areas' commands. earlier are the reactions that have
// their turn before: they follow what a workflow does then, as they follow what one does that a person starts.
func Reactions(book BookDue, earlier []kernel.Hook) []kernel.Hook {
	return []kernel.Hook{{
		Name: "workflows.start",
		Tables: []string{
			kernel.Transactions.Table(), kernel.Budgets.Table(), kernel.Goals.Table(), kernel.TxnLinks.Table(),
		},
		Run: func(tx *kernel.Tx) error { return start(tx, book, earlier) },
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
func start(tx *kernel.Tx, book BookDue, earlier []kernel.Hook) error {
	if err := goWithPurchases(tx); err != nil {
		return err
	}
	if isQuiet(tx.Context()) {
		return nil
	}
	e := newEngine(tx, book)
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
		if err := tx.Follow(func() error { return step.run(e, flows) }, earlier); err != nil {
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
	return e.happen(flows, func(w workflow.Workflow) (occasion, error) {
		return occasion{event: workflow.TriggerTxnAdded, runID: idOf("run", w.ID, "added", txn.ID),
			causes: []string{txn.ID}, transaction: &txn}, nil
	})
}

// onBudgets carries out the workflows that wait for a budget over its limit, once for each day on which that happened.
func onBudgets(e *engine, flows []workflow.Workflow) error {
	crossed, err := newlyOver(e.tx)
	for _, c := range crossed {
		e.askAgain() // what is over its limit is another question on another day
		if err := e.happenAbout(flows, workflow.TriggerBudgetExceeded, c.budgets, c.day); err != nil {
			return err
		}
	}
	return err
}

// happenAbout carries out the workflows for budgets or goals. Such an occasion has no name of its
// own, because it can come back: a budget can go over its limit again after somebody raised it. Its
// runs are named after what the command changed and counted, so that two devices that add the same
// import have the same runs and not two to-dos for one budget. day is when it happened, zero for now.
func (e *engine) happenAbout(flows []workflow.Workflow, event workflow.TriggerKind, causes []string, day time.Time) error {
	changed, err := changedBy(e.tx)
	if err != nil {
		return err
	}
	return e.happen(flows, func(w workflow.Workflow) (occasion, error) {
		at := occasion{event: event, runID: kernel.NewID(), causes: causes, day: day}
		if len(changed) == 0 {
			return at, nil // the old app changed something, and nobody knows what
		}
		what := append([]string{w.ID, string(event), strings.Join(causes, "\x01")}, changed...)
		for n := 1; ; n++ {
			id := idOf("run", append(what, strconv.Itoa(n))...)
			if _, taken, err := kernel.Get(e.tx, kernel.WorkflowRuns, id); err != nil || !taken {
				at.runID = id
				return at, err
			}
		}
	})
}

// changedBy returns the records of a command that can push a budget over its limit or reach a goal.
func changedBy(tx *kernel.Tx) ([]string, error) {
	var out []string
	for _, ids := range []func(*kernel.Tx) ([]string, error){
		changedIn(kernel.Transactions), changedIn(kernel.Budgets), changedIn(kernel.Goals), changedIn(kernel.TxnLinks),
	} {
		found, err := ids(tx)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	slices.Sort(out)
	return out, nil
}

func changedIn[T any](c kernel.Collection[T]) func(*kernel.Tx) ([]string, error) {
	return func(tx *kernel.Tx) ([]string, error) {
		deltas, err := kernel.Deltas(tx, c)
		out := make([]string, len(deltas))
		for i, delta := range deltas {
			out[i] = c.Table() + " " + delta.ID
		}
		return out, err
	}
}

// crossing is a day on which budgets went over their limit, zero for now.
type crossing struct {
	day     time.Time
	budgets []string
}

// newlyOver returns the budgets the command pushed over their limit, by adding or changing a transaction, a refund or
// the budget itself. The days on which the app was closed are looked at one after the other, see bookedDays, so that
// a bill counts in its own month and nothing depends on when the app was opened.
func newlyOver(tx *kernel.Tx) ([]crossing, error) {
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
	rows, err := asBefore(tx, kernel.Transactions, now.Transactions)
	if err != nil {
		return nil, err
	}
	days, err := bookedDays(tx)
	if err != nil {
		return nil, err
	}
	var out []crossing
	for _, day := range days {
		on := timeOn(day.date, tx.Now())
		then := asOf(now, rows, links, on)
		rows = slices.Concat(rows, day.rows)
		if over := budgeting.NewlyOver(budgetsThen, then, budgetsThen, asOf(now, rows, links, on)); len(over) > 0 {
			out = append(out, crossing{day.date, over})
		}
	}
	if over := budgeting.NewlyOver(budgetsThen, asOf(now, rows, links, tx.Now()), budgetsNow, now); len(over) > 0 {
		out = append(out, crossing{budgets: over})
	}
	return out, nil
}

// asOf returns what budgets come to at a moment with other transactions.
func asOf(in budgeting.ViewInput, rows []domain.Transaction, links []domain.TxnLink, at time.Time) budgeting.ViewInput {
	wall := dateutil.WallClockUTC(at)
	in.Period.Anchor, in.Period.Now, in.Transactions = wall, wall, rows
	ledger := budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(rows, at, links), in.Accounts)
	in.Ledger = &ledger
	return in
}

// bookedDay is an earlier day and what the command added on it.
type bookedDay struct {
	date time.Time
	rows []domain.Transaction
}

// bookedDays returns the earlier days on which the app books something with this command that was due then, in their
// order. It would have booked it on that day, had it been open. There are none for a command that books nothing: what
// somebody enters or imports for an earlier day is news of today.
func bookedDays(tx *kernel.Tx) ([]bookedDay, error) {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	byDay, books := map[time.Time][]domain.Transaction{}, false
	for _, delta := range deltas {
		if delta.Before != nil || delta.After == nil || !delta.After.Date.Before(tx.Today()) {
			continue
		}
		day := dateutil.CalendarDayUTC(delta.After.Date)
		byDay[day] = append(byDay[day], *delta.After)
		books = books || delta.After.Source == domain.TxnSourceRecurring
	}
	if !books {
		return nil, nil
	}
	out := make([]bookedDay, 0, len(byDay))
	for _, day := range slices.SortedFunc(maps.Keys(byDay), time.Time.Compare) {
		out = append(out, bookedDay{day, byDay[day]})
	}
	return out, nil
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

// onGoals carries out the workflows that wait for a goal to be reached, once for each goal.
func onGoals(e *engine, flows []workflow.Workflow) error {
	deltas, err := kernel.Deltas(e.tx, kernel.Goals)
	if err != nil || len(deltas) == 0 {
		return err
	}
	settings, err := kernel.Settings(e.tx)
	if err != nil {
		return err
	}
	rates := settings.RatesIn(settings.BaseCurrency)
	todos, err := kernel.List(e.tx, kernel.Tasks)
	if err != nil {
		return err
	}
	before, err := goalbook.Before(e.tx) // as they stood today, not as they were last saved
	if err != nil {
		return err
	}
	// Each goal is a reason of its own. The app can book what reached several of them on different days at once.
	for _, delta := range deltas {
		var was *domain.Goal
		if goal, ok := before[delta.ID]; ok {
			was = &goal
		}
		if delta.After != nil && goals.JustReached(was, *delta.After, todos, rates, e.tx.Now()) {
			if err := e.happenAbout(flows, workflow.TriggerGoalReached, []string{delta.ID}, time.Time{}); err != nil {
				return err
			}
		}
	}
	return nil
}
