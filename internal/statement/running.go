// SPDX-License-Identifier: MIT

package statement

import "github.com/monstercameron/CashFlux/internal/money"

// Step is a line with the balance written beside it, both in minor units.
type Step struct{ Amount, Balance int64 }

// Breaks returns the place of the first line whose balance is not the one before plus its amount, counted
// from 1, and how many such lines there are. 0 means that the balances add up: then no line is missing.
//
// It, Off and Flows are proved in formal/lean/CashFlux/Documents.lean.
func Breaks(steps []Step) (first, count int) {
	for i := 1; i < len(steps); i++ {
		if sum, err := money.Add(steps[i-1].Balance, steps[i].Amount); err != nil || sum != steps[i].Balance {
			if count++; count == 1 {
				first = i + 1
			}
		}
	}
	return first, count
}

// Off returns by how much lines miss the end of a statement: positive when they come to more.
func Off(start, end int64, amounts []int64) (int64, error) {
	sum, err := money.SumMinor(append([]int64{start}, amounts...)...)
	if err != nil {
		return 0, err
	}
	return money.Sub(sum, end)
}

// Flows returns what comes in and what goes out, neither below zero.
func Flows(amounts []int64) (in, out int64, err error) {
	for _, amount := range amounts {
		if amount > 0 {
			in, err = money.Add(in, amount)
		} else {
			out, err = money.Sub(out, amount)
		}
		if err != nil {
			return 0, 0, err
		}
	}
	return in, out, nil
}
