// SPDX-License-Identifier: MIT

package healthscore

import "github.com/monstercameron/CashFlux/internal/money"

// GoodFrom returns the score, from 0 to 100, that a factor has where it begins to be good.
func GoodFrom(key string) int { return goodFrom[key] }

// toReach returns the least amount that has to be added to have to come to a percentage of whole. See
// CashFlux.Health in formal/lean.
func toReach(have int64, percent int64, whole int64) (int64, error) {
	goal, err := money.MulDiv(whole, percent, 100, money.RoundAwayFromZero)
	if err != nil {
		return 0, err
	}
	return money.Sub(goal, have)
}

// toStay returns the least amount that has to be taken off used to stay within a percentage of whole.
func toStay(used int64, percent int64, whole int64) (int64, error) {
	limit, err := money.MulDiv(whole, percent, 100, money.RoundTowardZero)
	if err != nil {
		return 0, err
	}
	return money.Sub(used, limit)
}

// short notes how much is missing, unless the figure is good.
func (m *Measure) short(currency string, amount int64, err error) {
	if m.fail(err); m.Err == nil && !m.Met {
		m.Short = money.New(amount, currency)
	}
}
