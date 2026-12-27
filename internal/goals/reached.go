// SPDX-License-Identifier: MIT

package goals

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// JustReached reports whether a change gave a goal all it needs. before is nil for a new one. It is
// false when the state before or after cannot be told, for example because an exchange rate is
// missing: a wrong celebration is worse than none.
func JustReached(before *domain.Goal, after domain.Goal, tasks []domain.Task, rates currency.Rates, now time.Time) bool {
	if before != nil {
		if was, known := reachedAt(*before, tasks, rates, now); was || !known {
			return false
		}
	}
	reached, known := reachedAt(after, tasks, rates, now)
	return reached && known
}

func reachedAt(goal domain.Goal, tasks []domain.Task, rates currency.Rates, now time.Time) (reached, known bool) {
	if goal.IsFinancial() && !goal.TargetAmount.IsPositive() {
		return false, true // Nothing was asked for, so there is nothing to celebrate.
	}
	var linked TaskSummary
	if goal.EffectiveKind() == domain.GoalKindChecklist {
		linked.Done, linked.Total = TaskCounts(tasks, goal.ID)
	}
	attained, err := Attain(goal, linked, rates, now)
	return attained.Reached, err == nil && attained.Known()
}
