// SPDX-License-Identifier: MIT

package pricecreep

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Raise returns how much more a budget needs per period when an item's price goes from old to
// price. Both are above zero and in the same currency. The difference is spread over a year first,
// so it is only rounded once, and converted to the currency of the budget last.
func Raise(old, price money.Money, cadence domain.RecurringCadence, budget domain.Budget, rates currency.Rates) (money.Money, error) {
	more, err := price.Sub(old)
	if err != nil {
		return money.Money{}, fmt.Errorf("pricecreep: price difference: %w", err)
	}
	if more, err = budgeting.PeriodEquivalent(more, domain.Period(cadence), budget.Period); err != nil {
		return money.Money{}, fmt.Errorf("pricecreep: difference per period: %w", err)
	}
	return rates.Convert(more, budget.Limit.Currency)
}

// watchedKey is where a task about a price keeps the id of the recurring item it is about.
const watchedKey = "xc5_recurringId"

// Watches returns the id of the recurring item a price task is about, or "".
func Watches(task domain.Task) string {
	id, _ := task.Custom[watchedKey].(string)
	return id
}

// Task returns the task to cancel or downgrade an item that became more expensive. It is done by
// itself when the old price, give or take 2%, is charged again. Custom holds the copy keys for
// localized display while Title and Notes hold the English text for logs, search and summaries.
func Task(id string, item domain.Recurring, old money.Money) domain.Task {
	return domain.Task{
		ID:     id,
		Title:  kerneltext.Say("pricecreep.taskTitle", item.Label),
		Notes:  kerneltext.Say("pricecreep.taskNotes", item.Label),
		Status: domain.StatusOpen, Priority: domain.PriorityMedium, Source: domain.SourceNudge,
		Custom: map[string]any{
			watchedKey: item.ID,
			"titleKey": "pricecreep.taskTitle", "titleArgs": []any{item.Label},
			"notesKey": "pricecreep.taskNotes", "notesArgs": []any{item.Label},
		},
		Resolve: &domain.TaskResolve{
			MatchPayee: item.Label, MatchAmountMinor: old.Amount, MatchCurrency: old.Currency,
			MatchToleranceMinor: max(old.Amount/50, 1),
		},
	}
}
