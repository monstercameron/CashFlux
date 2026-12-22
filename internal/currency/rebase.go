// SPDX-License-Identifier: MIT

package currency

import (
	"maps"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Rebase says every exchange rate in another main currency. rates are what one unit of a currency is
// worth in base, and worth is what one unit of code is. All rates are divided by worth, and base is
// worth one unit divided by it; code itself needs none. The fractions are exact, so going back gives
// the rates there were. formal/lean/CashFlux/MainCurrency.lean proves it.
func Rebase(base string, rates map[string]money.Rate, code string, worth money.Rate) (map[string]money.Rate, error) {
	one, err := money.NewRate(1, 1)
	if err != nil {
		return nil, err
	}
	out := maps.Clone(rates)
	if out == nil {
		out = make(map[string]money.Rate)
	}
	delete(out, code)
	out[base] = one
	for each, rate := range out {
		if out[each], err = rate.Div(worth); err != nil {
			return nil, err
		}
	}
	return out, nil
}
