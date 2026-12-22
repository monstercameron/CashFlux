// SPDX-License-Identifier: MIT

package goals

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// FundSetAsideMinor returns the monthly amount (in minor units of the goal's
// currency) that must be set aside to reach the goal by its TargetDate.
//
// It uses the same months calculation as MonthlyNeeded so the two functions
// agree on the schedule: whole months from now to TargetDate, rounding a
// partial final month up, minimum one. The per-month figure is then computed
// by budgeting.SinkingFundContribution (ceiling division so the full remaining
// balance is covered on or before the deadline).
//
// Returns 0 when:
//   - the goal has no TargetDate, or
//   - the TargetDate is not after now (deadline passed or is today), or
//   - nothing remains (goal is already funded).
func FundSetAsideMinor(g domain.Goal, now time.Time) int64 {
	if g.TargetDate.IsZero() || !g.TargetDate.After(now) {
		return 0
	}

	rem, err := Remaining(g)
	if err != nil || rem.IsZero() {
		return 0
	}

	// Mirror the months formula used by MonthlyNeeded exactly.
	months := (g.TargetDate.Year()-now.Year())*12 + int(g.TargetDate.Month()) - int(now.Month())
	if g.TargetDate.Day() > now.Day() {
		months++ // partial final month still counts
	}
	if months < 1 {
		months = 1
	}

	contribution := budgeting.SinkingFundContribution(rem, months)
	return contribution.Amount
}
