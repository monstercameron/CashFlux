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
func CommittedTogether(budgets []domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, remaining money.Money, start, end time.Time, rates currency.Rates, ask StillDue) (CommittedResult, error) {
	none := money.Zero(remaining.Currency)
	out := CommittedResult{Required: none, PaidByTransfer: none}
	for _, one := range asOneFrom(budgets, recurrings, known.Accounts, start, end) {
		// It gets all bills, also those that no budget tracks: one of them can be what a transfer to a debt paid.
		part, err := one.committed(recurrings, posted, known, remaining, one.first, end, rates, ask)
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

// asOne is a budget that stands for all that count some bills, from the day on which the first of them begins. When
// only budgets of one person count them, it is one of that person.
type asOne struct {
	billCounter
	first time.Time
}

// asOneFrom returns the budgets as one for every day on which they begin to count a bill, the earliest first.
func asOneFrom(budgets []domain.Budget, recurrings []domain.Recurring, accounts []domain.Account, start, end time.Time) []asOne {
	var out []asOne
	var billsOf []map[string]bool
	spends, names := spendsAny(budgets), fmt.Sprintf("%+v", budgets)
	for _, r := range recurrings {
		for _, then := range billTimes(r, start, end) {
			first, whose, counted := firstActiveDay(budgets, then.bill, accounts, start, end)
			if !counted {
				continue
			}
			at := slices.IndexFunc(out, func(one asOne) bool { return one.first.Equal(first) && one.budget.OwnerID == whose.OwnerID })
			if at < 0 {
				ids := map[string]bool{}
				at, billsOf = len(out), append(billsOf, ids)
				out = append(out, asOne{billCounter{whose, func(bill domain.Recurring) bool { return ids[billKey(bill)] }, spends, names}, first})
			}
			if whose.EffectiveFrom.Before(out[at].budget.EffectiveFrom) {
				out[at].budget.EffectiveFrom = whose.EffectiveFrom
			}
			billsOf[at][billKey(then.bill)] = true
			out[at].budget.CategoryIDs = append(out[at].budget.CategoryIDs, then.bill.CategoryID)
		}
	}
	slices.SortStableFunc(out, func(a, b asOne) int { return a.first.Compare(b.first) })
	return out
}

// billKey names a bill in one category and from one account.
func billKey(bill domain.Recurring) string {
	return bill.ID + "\n" + bill.CategoryID + "\n" + bill.AccountID
}

// firstActiveDay returns the first day in [start, end) on which a budget that counts the bill is active, and whose
// payments count for it: those of one person when only their own budgets do.
func firstActiveDay(budgets []domain.Budget, bill domain.Recurring, accounts []domain.Account, start, end time.Time) (first time.Time, whose domain.Budget, counted bool) {
	for _, b := range budgets {
		if !CountsBill(b, bill, accounts, nil) {
			continue
		}
		day, active := ActiveRange(b, start, end)
		if !active {
			continue
		}
		if !counted || day.Before(first) {
			first = day
		}
		if !counted {
			// Interest waits from period to period, so it has the periods of that budget: see interestTrail.
			whose = domain.Budget{Scope: b.Scope, OwnerID: b.OwnerID, EffectiveFrom: b.EffectiveFrom, Period: b.Period, PeriodHistory: b.PeriodHistory, GridHistory: b.GridHistory}
		}
		if counted = true; b.Scope != domain.ScopeIndividual {
			whose.Scope, whose.OwnerID = domain.ScopeShared, domain.GroupOwnerID
		}
		if b.EffectiveFrom.Before(whose.EffectiveFrom) { // without a day it counts from ever
			whose.EffectiveFrom = b.EffectiveFrom
		}
	}
	return first, whose, counted
}
