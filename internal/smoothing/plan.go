// SPDX-License-Identifier: MIT

package smoothing

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/money"
)

// BillPlan describes one irregular bill to smooth into equal monthly set-asides
// over Months remaining months, crediting AlreadySaved already held in its
// sinking fund.
type BillPlan struct {
	Target       money.Money
	AlreadySaved money.Money
	Months       int64
}

// Shortfall returns the remaining minor units still needed to cover target
// given alreadySaved set aside so far. It is always non-negative, returns zero
// when target <= 0 or alreadySaved >= target, and returns money.ErrOverflow if
// target - alreadySaved exceeds int64. See CashFlux.Smoothing.shortfall.
func Shortfall(target, alreadySaved int64) (int64, error) {
	if target <= 0 || alreadySaved >= target {
		return 0, nil
	}
	return money.Sub(target, alreadySaved)
}

// CatchUp returns the minimum whole minor units to set aside each month over
// months remaining months so that alreadySaved + months*monthly >= target.
// When the bill is already covered (shortfall == 0) it returns 0. When
// months <= 0 and shortfall > 0, the entire remaining shortfall is due
// immediately. Uses money.CeilDiv to avoid intermediate addition overflow.
// See CashFlux.Smoothing.catchUp.
func CatchUp(target, alreadySaved, months int64) (int64, error) {
	need, err := Shortfall(target, alreadySaved)
	if err != nil || need <= 0 {
		return 0, err
	}
	if months <= 0 {
		return need, nil
	}
	return money.CeilDiv(need, months)
}

// MonthlyRequired returns the minimum whole minor units to set aside each month
// over months months to cover billAmount from scratch (alreadySaved == 0).
// See CashFlux.Smoothing.monthly.
func MonthlyRequired(billAmount, months int64) (int64, error) {
	return CatchUp(billAmount, 0, months)
}

// CatchUpMoney is the currency-checked Money wrapper around CatchUp.
func CatchUpMoney(target, alreadySaved money.Money, months int64) (money.Money, error) {
	if target.Currency != alreadySaved.Currency {
		return money.Money{}, fmt.Errorf("smoothing catch-up (%s vs %s): %w", target.Currency, alreadySaved.Currency, money.ErrCurrencyMismatch)
	}
	monthly, err := CatchUp(target.Amount, alreadySaved.Amount, months)
	if err != nil {
		return money.Money{}, err
	}
	return money.New(monthly, target.Currency), nil
}

// AggregateMonthly sums the monthly catch-up set-asides across multiple
// irregular bills in one currency, checking currency match and overflow at
// every step. See CashFlux.Smoothing.totalMonthly.
func AggregateMonthly(plans []BillPlan, currency string) (money.Money, error) {
	total := money.Zero(currency)
	for i, p := range plans {
		if p.Target.Currency != total.Currency {
			return money.Money{}, fmt.Errorf("smoothing plan %d target (%s vs %s): %w", i, p.Target.Currency, total.Currency, money.ErrCurrencyMismatch)
		}
		if p.AlreadySaved.Currency != total.Currency {
			return money.Money{}, fmt.Errorf("smoothing plan %d saved (%s vs %s): %w", i, p.AlreadySaved.Currency, total.Currency, money.ErrCurrencyMismatch)
		}
		each, err := CatchUp(p.Target.Amount, p.AlreadySaved.Amount, p.Months)
		if err != nil {
			return money.Money{}, fmt.Errorf("smoothing plan %d: %w", i, err)
		}
		total, err = total.Add(money.New(each, total.Currency))
		if err != nil {
			return money.Money{}, fmt.Errorf("smoothing plan %d sum: %w", i, err)
		}
	}
	return total, nil
}
