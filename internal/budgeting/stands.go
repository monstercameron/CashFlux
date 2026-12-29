// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Stands returns the status as every page judges a budget: Spent is all that is gone of it, and Remaining, Percent
// and State follow from that. Besides what its categories count, the bills that were paid by transfer are gone, and
// what a period that is over put aside for bills of later periods. Both are in Committed until then and no longer
// after, so that asking twice changes nothing. A saving budget and one that only tracks have neither, and a status
// whose sums are unknown or cannot be held stays as it is. See CashFlux.Gone in formal/lean.
func (s Status) Stands() Status {
	if s.Budget.IsSaving() || s.Budget.TrackingOnly {
		return s
	}
	left, err := StatusLeft(s)
	if err != nil {
		return s
	}
	gone, err := s.Remaining.Sub(left)
	if err != nil || !gone.IsPositive() {
		return s
	}
	spent, err := s.Spent.Add(gone)
	if err != nil {
		return s
	}
	none := money.Zero(gone.Currency)
	s.Committed.PaidByTransfer, s.Committed.SetAside = none, none
	s.Spent, s.Remaining = spent, left
	s.Percent, s.State = PercentSpent(spent, s.Limit), classify(spent, s.Limit, DefaultNearThreshold)
	return s
}

// AlsoGone returns what is gone of a spending budget from start to before end besides what its categories count, as
// Stands does for a period of the budget: more by the bills that were paid by transfer, more by what these days put
// aside for bills that are spread over months when they are over, and less by such a bill that was paid in them,
// because it is paid from what was put aside. The CategoryIDs of the budget are all it tracks. posted are the
// transactions of these days up to today.
func AlsoGone(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end, now time.Time, code string, rates currency.Rates) (money.Money, error) {
	if budget.IsSaving() || budget.TrackingOnly {
		return money.Zero(code), nil
	}
	gone, err := PaidByTransferWithAccounts(budget, recurrings, posted, known, start, end, code, rates)
	if err != nil {
		return money.Money{}, err
	}
	return counterOf(budget, known.Accounts).throughSpread(gone, recurrings, posted, known, start, end, now, rates)
}

// AlsoGoneTogether is AlsoGone for several spending budgets looked at as one, as in CommittedTogether. counted are
// those of posted that one of the budgets counts.
func AlsoGoneTogether(budgets []domain.Budget, recurrings []domain.Recurring, posted, counted []domain.Transaction, known Known, start, end, now time.Time, code string, rates currency.Rates) (money.Money, error) {
	bills, err := CommittedTogether(budgets, recurrings, posted, known, money.Zero(code), start, end, rates, nil)
	if err != nil {
		return money.Money{}, err
	}
	gone := bills.PaidByTransfer
	for _, part := range asOneFrom(budgets, recurrings, known.Accounts, start, end) {
		if gone, err = part.throughSpread(gone, recurrings, counted, known, part.first, end, now, rates); err != nil {
			return money.Money{}, err
		}
	}
	return gone, nil
}

// throughSpread adds to an amount what days that are over put aside for bills that are spread over months, and
// takes off what the budget counted of such bills in them.
func (one billCounter) throughSpread(gone money.Money, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end, now time.Time, rates currency.Rates) (money.Money, error) {
	if now.IsZero() || !now.Before(end) {
		later, err := one.setAsideForLater(recurrings, known, start, end, gone.Currency, rates)
		if err == nil {
			gone, err = gone.Add(later)
		}
		if err != nil {
			return money.Money{}, fmt.Errorf("budget %q set-aside: %w", one.budget.ID, err)
		}
	}
	one.budget.Limit = money.Zero(gone.Currency) // the bills are added up in the currency of the limit
	landed, _, err := one.landing(recurrings, posted, known, start, end, rates)
	if err != nil {
		return money.Money{}, err
	}
	return gone.Sub(money.New(landed, gone.Currency))
}
