// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// SmoothingLandingItemsWithRates is SmoothingLandingItemsWithKnown when nobody matched a payment. It is in the
// budget's currency: what it counted of bills that are spread over months and that it puts money aside for. A
// payment of one that is somebody else's was not put aside here, so it counts as spent. Missing FX and overflow remain visible to the caller.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func SmoothingLandingItemsWithRates(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	return counterOf(budget, accounts).landing(recurrings, posted, Known{Accounts: accounts}, start, end, rates)
}

// SmoothingLandingTogether is SmoothingLandingItemsWithRates for several budgets looked at as one, in one
// currency. The CategoryIDs of a budget are all it tracks, and posted is what at least one of them counts.
func SmoothingLandingTogether(budgets []domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	total, _, err := counterOfAny(budgets, accounts, code).landing(recurrings, posted, Known{Accounts: accounts}, start, end, rates)
	return total, err
}
