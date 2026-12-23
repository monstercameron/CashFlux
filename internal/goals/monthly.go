// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MonthlyNeeded is what the Goals page asks for each month so that a goal has its target by its day,
// in the currency of the target: goalplan.Goal.ByDay. The amount holds for a whole month, whatever is
// set aside during it, and counts on the growth that the goal names. A goal whose day has passed asks for
// all that it lacks, and a paused one for what it takes from the month in which the pause ends.
//
// ok is false when the goal has no day, has all it needs, or is not about money. An exchange rate that
// is missing for a part of what it has is an error. The rate of its own currency is not needed.
func MonthlyNeeded(goal domain.Goal, rates currency.Rates, today time.Time) (amount money.Money, ok bool, err error) {
	if !goal.IsFinancial() || goal.TargetDate.IsZero() {
		return money.Money{}, false, nil
	}
	if code := goal.TargetAmount.Currency; !rates.Has(code) {
		rates = currency.Rates{Base: code}
	}
	goal.MonthlyContribution = money.Money{} // what a person set, in whatever currency, is no part of the question
	plan, err := goalplan.Of(goal, rates, today)
	if err != nil {
		return money.Money{}, false, fmt.Errorf("goals: what goal %s asks for: %w", goal.ID, err)
	}
	if !plan.Known() {
		return money.Money{}, false, fmt.Errorf("goals: what goal %s asks for: %w: %s", goal.ID, currency.ErrUnknownRate, strings.Join(plan.Missing, ", "))
	}
	if plan.Reached() || plan.ByDay == nil || !plan.ByDay.IsPositive() {
		return money.Money{}, false, nil
	}
	return *plan.ByDay, true, nil
}
