// SPDX-License-Identifier: MIT

package recurringview

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Yearly returns what an amount that comes back with a cadence adds up to in a year. It is exact.
func Yearly(amount money.Money, c domain.RecurringCadence) (money.Money, error) {
	minor, err := money.Mul(amount.Amount, c.TimesAYear())
	return money.New(minor, amount.Currency), err
}

// Monthly returns a twelfth of a yearly amount, rounded to the nearest unit and away from zero when
// it is halfway. See CashFlux.Recurring.monthly in formal/lean.
func Monthly(yearly money.Money) (money.Money, error) {
	minor, err := money.MulDiv(yearly.Amount, 1, 12, money.RoundHalfAwayFromZero)
	return money.New(minor, yearly.Currency), err
}

// Percent returns the share of whole that part is, rounded to the nearest percent. Both are taken
// without their sign. It is 0 when there is no whole.
func Percent(part, whole int64) (int, error) {
	if whole == 0 {
		return 0, nil
	}
	share, err := money.MulDiv(part, 100, whole, money.RoundHalfAwayFromZero)
	return int(max(share, -share)), err
}
