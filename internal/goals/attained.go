// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Attained is how much of a goal there is. Goals, Home, the alerts, Studio and the assistant all say this.
type Attained struct {
	// Missing are the currencies without an exchange rate, sorted. When there are any, nobody knows how much
	// there is of a goal about money: it is not reached, and Have and Percent are zero.
	Missing []string
	// Have is what is set aside in all places together, in the currency of the target. It has no currency
	// for a goal that is not about money.
	Have    money.Money
	Percent int
	Reached bool
	// Done of Total steps or check-ins are done, for a goal that is not about money. Streak is how many
	// check-ins of a habit follow each other up to today.
	Done, Total, Streak int
}

// Known reports whether anybody can say how much there is.
func (a Attained) Known() bool { return len(a.Missing) == 0 }

// Attain works out how much of a goal there is today. tasks are the ones of the goal; see BuildTaskIndex.
func Attain(goal domain.Goal, tasks TaskSummary, rates currency.Rates, today time.Time) (Attained, error) {
	if !goal.IsFinancial() {
		return AttainedOf(goalplan.Goal{Goal: goal}, tasks, today)
	}
	plan, err := goalplan.Of(goal, rates, today)
	if err != nil {
		return Attained{}, fmt.Errorf("goals: how much there is of goal %s: %w", goal.ID, err)
	}
	return AttainedOf(plan, tasks, today)
}

// AttainedOf is Attain for a goal that was worked out already.
func AttainedOf(plan goalplan.Goal, tasks TaskSummary, today time.Time) (Attained, error) {
	if !plan.IsFinancial() {
		p := progressOf(plan.Goal, tasks, today)
		return Attained{Percent: p.Percent, Reached: p.Complete, Done: p.Done, Total: p.Total, Streak: p.Streak}, nil
	}
	if !plan.Known() {
		return Attained{Missing: plan.Missing, Have: money.Zero(plan.TargetAmount.Currency)}, nil
	}
	percent, err := PercentOf(plan.Have.Amount, plan.TargetAmount.Amount)
	return Attained{Have: plan.Have, Percent: percent, Reached: plan.Reached()}, err
}

// PercentOf returns how much of a target there is, cut off, from 0 to 100.
func PercentOf(have, target int64) (int, error) {
	if target <= 0 || have >= target {
		return 100, nil
	}
	p, err := money.MulDiv(max(have, 0), 100, target, money.RoundTowardZero)
	return int(p), err
}
