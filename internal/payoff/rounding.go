// SPDX-License-Identifier: MIT

package payoff

import (
	"errors"
	"fmt"
	"math"

	"github.com/monstercameron/CashFlux/internal/money"
)

// RoundingAtMost is how much the last payment of a term can differ from the level payment, in minor
// units, when only rounding is the reason. The payment is at most half a unit off, and so is each
// month's interest. Both go on to earn interest until the end, so it is the sum of (1+r)ᵏ for each
// month: the number of months without interest, and ten dollars or so on a mortgage of 30 years. It is
// the highest amount there is when the sum does not fit.
//
// formal/lean/CashFlux/Amortize.lean proves it, and that a level payment above this amount is paid
// in every month of the term.
func RoundingAtMost(aprPercent float64, months int) (int64, error) { // float: the rate as the account stores it, read as a decimal number
	if months <= 0 {
		return 0, nil
	}
	rate, err := monthlyRate(aprPercent)
	if err != nil {
		return 0, err
	}
	if rate.Sign() == 0 {
		return int64(months), nil
	}
	one, err := money.NewRate(1, 1)
	if err != nil {
		return 0, err
	}
	minusOne, err := money.NewRate(-1, 1)
	if err != nil {
		return 0, err
	}
	growth, err := rate.Add(one).Pow(months)
	if err != nil {
		return 0, err
	}
	sum, err := growth.Add(minusOne).Div(rate)
	if err != nil {
		return 0, err
	}
	most, err := sum.Of(1, money.RoundTowardZero)
	if errors.Is(err, money.ErrOverflow) {
		return math.MaxInt64, nil
	}
	if err != nil {
		return 0, fmt.Errorf("payoff: rounding of a term: %w", err)
	}
	return most, nil
}
