// SPDX-License-Identifier: MIT

package safespend

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// GoalContributionsProratedChecked is GoalContributionsProrated with explicit
// conversion and aggregation errors. It uses the same MonthlyNeeded policy,
// including pause, target-date and coverage rules.
func GoalContributionsProratedChecked(gs []domain.Goal, now time.Time, rates currency.Rates) (int64, error) {
	amounts, err := SetAsides(gs, now)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, needed := range amounts {
		converted, err := rates.Convert(needed, rates.Base)
		if err != nil {
			return 0, fmt.Errorf("safespend: goal contribution FX: %w", err)
		}
		total, err = money.Add(total, converted.Amount)
		if err != nil {
			return 0, fmt.Errorf("safespend: goal contribution total: %w", err)
		}
	}
	return total, nil
}
