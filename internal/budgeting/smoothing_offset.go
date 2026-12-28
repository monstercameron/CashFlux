// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// SmoothingLandingItemsWithRates returns checked landing offsets in the
// budget's currency: what it counted of bills that are spread over months and that it puts money aside for. A
// payment of one that is somebody else's was not put aside here, so it counts as spent. Missing FX and overflow remain visible to the caller.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func SmoothingLandingItemsWithRates(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	return counterOf(budget, accounts).landing(recurrings, posted, start, end, rates)
}

// SmoothingLandingTogether is SmoothingLandingItemsWithRates for several budgets looked at as one, in one
// currency. The CategoryIDs of a budget are all it tracks, and posted is what at least one of them counts.
func SmoothingLandingTogether(budgets []domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	total, _, err := counterOfAny(budgets, accounts, code).landing(recurrings, posted, start, end, rates)
	return total, err
}

func (one billCounter) landing(recurrings []domain.Recurring, posted []domain.Transaction, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	budget := one.budget
	var total int64
	var items []CommittedItem
	for _, r := range recurrings {
		if !r.Smooths() || !one.counts(r) || !smoothing.LandsIn(r, start, end) {
			continue
		}
		contributions, err := postedContributions(budget, posted, r, start, end, rates)
		if err != nil {
			return 0, nil, err
		}
		if expected := len(smoothing.OccurrencesIn(r, start, end)); len(contributions) > expected {
			contributions = contributions[:expected]
		}
		if len(contributions) == 0 {
			continue
		}
		converted := money.Zero(normalizedLimit(budget, rates).Currency)
		for _, amount := range contributions {
			part, err := rates.Convert(amount, converted.Currency)
			if err != nil {
				return 0, nil, fmt.Errorf("convert smoothed recurring %q: %w", r.ID, err)
			}
			converted, err = converted.Add(part)
			if err != nil {
				return 0, nil, fmt.Errorf("sum smoothed recurring %q: %w", r.ID, err)
			}
		}
		total, err = money.Add(total, converted.Amount)
		if err != nil {
			return 0, nil, fmt.Errorf("sum smoothed recurring %q: %w", r.ID, err)
		}
		items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: converted, Smoothed: true})
	}
	return total, items, nil
}

// ApplySmoothingOffsetChecked takes a bill that was paid from what was set aside out of what a period spent, and
// preserves the evaluated cap. The bill has to be in Spent. What is left can be below zero, when more money came
// back in the period than was spent besides the bill. An error means that an amount cannot be held.
func ApplySmoothingOffsetChecked(st Status, offset int64, nearThreshold float64) (Status, error) {
	if offset <= 0 {
		return st, nil
	}
	adjustment := money.New(offset, st.Spent.Currency)
	spent, err := st.Spent.Sub(adjustment)
	if err != nil {
		return Status{}, fmt.Errorf("offset smoothed spend: %w", err)
	}
	remaining, err := st.Remaining.Add(adjustment)
	if err != nil {
		return Status{}, fmt.Errorf("offset smoothed remainder: %w", err)
	}
	st.Spent, st.Remaining = spent, remaining
	st.Percent = percent(spent, st.Limit)
	st.State = classifyDirected(st.Budget.Direction, spent, st.Limit, nearThreshold)
	return st, nil
}
