// SPDX-License-Identifier: MIT

package budgeting

import "github.com/monstercameron/CashFlux/internal/money"

// WithPaid returns the status as it stands when paid counts as spent too. Bills of a budget that were
// paid by transfer are in no category, so Spent leaves them out, but their money is gone all the same.
// A saving budget and one that only tracks have no such bills and stay as they are, and so does a
// status whose sums cannot be held.
func (s Status) WithPaid(paid money.Money) Status {
	if s.Budget.IsSaving() || s.Budget.TrackingOnly || !paid.IsPositive() {
		return s
	}
	spent, err := s.Spent.Add(paid)
	if err != nil {
		return s
	}
	left, err := PeriodLeft(s.Remaining, paid)
	if err != nil {
		return s
	}
	s.Spent, s.Remaining = spent, left
	s.Percent = PercentSpent(spent, s.Limit)
	switch {
	case left.IsNegative():
		s.State = StateOver
	case s.State == StateOK && float64(s.Percent) >= DefaultNearThreshold*100:
		s.State = StateNear
	}
	return s
}
