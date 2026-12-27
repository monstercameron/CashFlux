// SPDX-License-Identifier: MIT

package pricecreep

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/money"
)

// BudgetFor returns the spending budget a recurring item counts towards: one with the owner of the
// item's account that tracks its category. A budget for exactly that category goes before one for a
// category above it.
func BudgetFor(item domain.Recurring, accounts []domain.Account, categories []domain.Category, budgets []domain.Budget) (domain.Budget, bool) {
	at := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.ID == item.AccountID })
	if item.CategoryID == "" || at < 0 {
		return domain.Budget{}, false
	}
	var exact, above []domain.Budget
	for _, b := range budgets {
		tracked := b.TrackedCategoryIDs()
		switch {
		case b.IsSaving() || b.TrackingOnly || b.Scope != accounts[at].Scope || b.OwnerID != accounts[at].OwnerID:
		case slices.Contains(tracked, item.CategoryID):
			exact = append(exact, b)
		case categorytree.DescendantsOfAll(categories, tracked)[item.CategoryID]:
			above = append(above, b)
		}
	}
	if len(exact) == 0 {
		exact = above
	}
	if len(exact) == 0 {
		return domain.Budget{}, false
	}
	return slices.MinFunc(exact, func(a, b domain.Budget) int { return cmp.Compare(a.ID, b.ID) }), true
}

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
		Title:  i18n.Source("pricecreep.taskTitle", item.Label),
		Notes:  i18n.Source("pricecreep.taskNotes", item.Label),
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
