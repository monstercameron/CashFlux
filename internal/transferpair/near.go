// SPDX-License-Identifier: MIT

package transferpair

import (
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// closeRate is how many hundredths two amounts in different currencies may be apart to be offered as
// one transfer: banks have rates and fees of their own.
const closeRate = 3

// Near reports whether two amounts are the same size, or nearly so at the saved rate when they are in
// two currencies. That is only good for an offer, and a person decides.
func Near(x, y money.Money, rates currency.Rates) (same, near bool, err error) {
	if x, err = x.AbsChecked(); err != nil {
		return false, false, err
	}
	if y, err = y.AbsChecked(); err != nil {
		return false, false, err
	}
	if x.Currency == y.Currency {
		same = x.Amount == y.Amount
		return same, same, nil
	}
	converted, err := rates.Convert(x, y.Currency)
	if currency.NoRate(err) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	off, err := converted.Sub(y)
	if err != nil {
		return false, false, err
	}
	allowed, err := y.MulDiv(closeRate, 100, money.RoundFloor)
	return false, err == nil && off.Abs().Amount <= allowed.Amount, err
}
