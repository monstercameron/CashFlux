// SPDX-License-Identifier: MIT

package safespend

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Until returns the last day whose payments have to come out of the money there is today: the last
// day of the month.
func Until(today time.Time) time.Time {
	_, next := dateutil.MonthRange(today)
	return next.AddDate(0, 0, -1)
}

// Bills returns the payments due from today until before cutoff, soonest first, each repeating one
// once.
func Bills(accounts []domain.Account, recurring []domain.Recurring, now, cutoff time.Time) []bills.Bill {
	return slices.DeleteFunc(bills.UpcomingAll(accounts, recurring, now), func(bill bills.Bill) bool {
		return !bill.DueDate.Before(cutoff)
	})
}

// SetAsides returns what goals with a target day ask for this month, each in its own currency.
func SetAsides(all []domain.Goal, now time.Time) ([]money.Money, error) {
	var out []money.Money
	for _, goal := range all {
		if goal.Archived {
			continue
		}
		needed, ok, err := goals.MonthlyNeeded(goal, now)
		if err != nil {
			return nil, fmt.Errorf("safespend: goal %s monthly contribution: %w", goal.ID, err)
		}
		if ok {
			out = append(out, needed)
		}
	}
	return out, nil
}

// Verdict is what the money there is has to say about the bills and goals that want some of it.
type Verdict string

const (
	// Free means that something is left to spend.
	Free Verdict = "free"
	// Spent means that everything has a purpose and nothing is left.
	Spent Verdict = "spent"
	// GoalsShort means that the bills are covered and the goals are not.
	GoalsShort Verdict = "goals-short"
	// Short means that the bills come to more than there is.
	Short Verdict = "short"
)

// Judge returns what is left after bills and goals, and how much is missing: for the goals when the
// bills are covered, for the bills when they are not. bills and goals are not negative.
func Judge(cash, bills, goals int64) (verdict Verdict, left, lacking int64, err error) {
	afterBills, err := money.Sub(cash, bills)
	if err != nil {
		return "", 0, 0, err
	}
	if left, err = money.Sub(afterBills, goals); err != nil {
		return "", 0, 0, err
	}
	switch {
	case left > 0:
		return Free, left, 0, nil
	case left == 0:
		return Spent, left, 0, nil
	case afterBills >= 0:
		lacking, err = money.Neg(left)
		return GoalsShort, left, lacking, err
	}
	lacking, err = money.Neg(afterBills)
	return Short, left, lacking, err
}
