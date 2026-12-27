// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// CommittedTogether is CommittedWithAccounts for several spending budgets looked at as one. A bill counts
// once however many of them track it, and only from the day on which the first of those begins: what was
// due or paid before that day is in none of them. The CategoryIDs of a budget are all it tracks.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func CommittedTogether(budgets []domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, remaining money.Money, start, end time.Time, rates currency.Rates, ask StillDue) (CommittedResult, error) {
	none := money.Zero(remaining.Currency)
	out := CommittedResult{Required: none, PaidByTransfer: none}
	for _, one := range asOneFrom(budgets, recurrings, start, end) {
		// It gets all bills, also those that no budget tracks: one of them can be what a transfer to a debt paid.
		part, err := CommittedWithAccounts(one.budget, recurrings, posted, accounts, remaining, one.first, end, rates, ask)
		if err != nil {
			return CommittedResult{}, err
		}
		if out.Required, err = out.Required.Add(part.Required); err != nil {
			return CommittedResult{}, fmt.Errorf("sum bills of all budgets: %w", err)
		}
		if out.PaidByTransfer, err = out.PaidByTransfer.Add(part.PaidByTransfer); err != nil {
			return CommittedResult{}, fmt.Errorf("sum transfer-paid bills of all budgets: %w", err)
		}
		out.Items = append(out.Items, part.Items...)
		out.PaidByTransferItems = append(out.PaidByTransferItems, part.PaidByTransferItems...)
	}
	committed, free, _, err := PartitionCommitted(remaining.Amount, out.Required.Amount, out.PaidByTransfer.Amount)
	out.Committed, out.Free = money.New(committed, remaining.Currency), money.New(free, remaining.Currency)
	return out, err
}

// asOne is a budget that stands for all that track some bills, from the day on which the first of them begins.
type asOne struct {
	first  time.Time
	budget domain.Budget
}

// asOneFrom returns the budgets as one for every day on which they begin to count a bill, the earliest first.
func asOneFrom(budgets []domain.Budget, recurrings []domain.Recurring, start, end time.Time) []asOne {
	var out []asOne
	for _, r := range recurrings {
		first, tracked := firstActiveDay(budgets, r.CategoryID, start, end)
		if !tracked {
			continue
		}
		at := slices.IndexFunc(out, func(one asOne) bool { return one.first.Equal(first) })
		if at < 0 {
			at = len(out)
			out = append(out, asOne{first, domain.Budget{Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}})
		}
		out[at].budget.CategoryIDs = append(out[at].budget.CategoryIDs, r.CategoryID)
	}
	slices.SortFunc(out, func(a, b asOne) int { return a.first.Compare(b.first) })
	return out
}

// firstActiveDay returns the first day in [start, end) on which a budget that tracks the category is active.
func firstActiveDay(budgets []domain.Budget, categoryID string, start, end time.Time) (first time.Time, tracked bool) {
	for _, b := range budgets {
		if categoryID == "" || !b.TracksCategory(categoryID) {
			continue
		}
		if day, active := ActiveRange(b, start, end); active && (!tracked || day.Before(first)) {
			first, tracked = day, true
		}
	}
	return first, tracked
}
