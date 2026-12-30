// SPDX-License-Identifier: MIT

package holdings

import "github.com/monstercameron/CashFlux/internal/money"

// Part is one kind of investment in the mix.
type Part struct {
	Value int64
	// Percent is its part of the whole. All of them add up to 100.
	Percent int64
	// Off is by how many percentage points it is above its target, and Move the amount that would have
	// to go out for it, both negative below the target. All Moves together are zero. Both are zero
	// without targets.
	Off, Move int64
}

// Mix divides a whole into its parts. Targets are in hundredths of a percent and either empty or one
// for each value, with a positive sum. It is false when there is nothing to divide or a value is
// negative.
func Mix(values, targets []int64) ([]Part, bool, error) {
	var whole int64
	for _, value := range values {
		if value < 0 {
			return nil, false, nil
		}
		var err error
		if whole, err = money.Add(whole, value); err != nil {
			return nil, false, err
		}
	}
	if whole == 0 {
		return nil, false, nil
	}
	percents, err := money.Allocate(100, values)
	if err != nil {
		return nil, false, err
	}
	parts := make([]Part, len(values))
	for i := range parts {
		parts[i] = Part{Value: values[i], Percent: percents[i]}
	}
	if len(targets) != len(values) {
		return parts, true, nil
	}
	wanted, err := money.Allocate(whole, targets)
	if err != nil {
		return nil, false, err
	}
	targetSum, err := money.SumMinor(targets...)
	if err != nil {
		return nil, false, err
	}
	for i := range parts {
		parts[i].Move = values[i] - wanted[i]
		have, err := money.NewRate(values[i], whole)
		if err != nil {
			return nil, false, err
		}
		want, err := money.NewRate(-targets[i], targetSum)
		if err != nil {
			return nil, false, err
		}
		if parts[i].Off, err = have.Add(want).Of(100, money.RoundHalfAwayFromZero); err != nil {
			return nil, false, err
		}
	}
	return parts, true, nil
}
