// SPDX-License-Identifier: MIT

package healthscore

import "github.com/monstercameron/CashFlux/internal/money"

// GoodFrom returns the score, from 0 to 100, that a factor has where it begins to be good.
func GoodFrom(key string) int { return goodFrom[key] }

// monthsOfReserve is how many tenths of a month of Reserve have all the points.
const monthsOfReserve = 60

// Level returns where a counted figure stands on a scale of its own from 0 to 100, and where on that
// scale it begins to be good. Kept, Payments and Cards are in percent as they are, Budgets the percentage
// of budgets kept, Reserve a part of six months, and Worth a part of a rise by a tenth. What lies outside
// stands at the end of the scale. For Payments and Cards less is better, so more than good is bad.
// Reserve and Budgets are rounded down, so that nothing seems full or good that is not.
func Level(key string, m Measures) (at, good int) {
	switch key {
	case "savings":
		at, good = m.Kept.Value, goodKept
	case "emergency":
		at, good = min(m.Reserve.Value, monthsOfReserve)*100/monthsOfReserve, goodReserve*100/monthsOfReserve
	case "debt":
		at, good = m.Payments.Value, goodPayments
		if m.Typical.Income.IsZero() && len(m.Debts) > 0 {
			at = 100 // There is nothing to pay from.
		}
	case "budget":
		at, good = m.Held*100/max(m.Limited, 1), 100
	case "utilization":
		at, good = m.Cards.Value, goodCards
	case "nw-trend":
		at, good = m.Worth.Value, goodWorth // Tenths of a percent, of which a hundred are a tenth.
	}
	return min(max(at, 0), 100), good
}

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
