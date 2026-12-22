// SPDX-License-Identifier: MIT

package planning

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Daily returns the most that can be spent on each of the first days so that no balance falls below
// what has to stay. The balances are those at the end of today and of every day after it, without that
// spending; days is at least 1. It is rounded down, and zero when a balance is too low already.
// CashFlux.Planning.daily_keeps and daily_most prove both.
func Daily(balances []int64, stays int64, days int) (int64, error) {
	if len(balances) == 0 || days < 1 {
		return 0, fmt.Errorf("%w: spending on %d days of %d", ErrInvalidAssumption, days, len(balances))
	}
	var most int64
	for i, balance := range balances {
		free, err := money.Sub(balance, stays)
		if err != nil {
			return 0, fmt.Errorf("planning: day %d: %w", i+1, err)
		}
		if free <= 0 {
			return 0, nil
		}
		if each := free / int64(min(i+1, days)); i == 0 || each < most {
			most = each
		}
	}
	return most, nil
}
