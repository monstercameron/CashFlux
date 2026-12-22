// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// goalsNewlyReached reports whether changes that are already saved completed a goal.
func (a *App) goalsNewlyReached(changes []store.RecordChange) (bool, error) {
	if a.triggersSuspended {
		return false, nil
	}
	rates := a.goalEvaluationRates()
	for _, change := range changes {
		if change.Table != "goals" || change.After == nil {
			continue
		}
		var before, after domain.Goal
		if err := json.Unmarshal(change.After, &after); err != nil {
			return false, fmt.Errorf("read goal %q: %w", change.ID, err)
		}
		wasComplete, known := false, true
		if change.Before != nil {
			if err := json.Unmarshal(change.Before, &before); err != nil {
				return false, fmt.Errorf("read goal %q as it was: %w", change.ID, err)
			}
			wasComplete, known = goalCompletionForWrite(before, rates)
		}
		if isComplete, knownNow := goalCompletionForWrite(after, rates); known && knownNow && !wasComplete && isComplete {
			return true, nil
		}
	}
	return false, nil
}
