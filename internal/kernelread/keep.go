// SPDX-License-Identifier: MIT

package kernelread

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AmountToKeep reads the cash that the household wants to have at all times, as it was set. It is zero
// when nobody set one.
func AmountToKeep(r kernel.Reader, rates currency.Rates) (money.Money, error) {
	var raw [3]string
	for i, key := range []string{bills.KeepKey, bills.PlanKey, bills.PlanningKey} {
		var err error
		if raw[i], err = kernel.SavedBy(r, kernel.Values, key, func(text string) (string, error) {
			var alone [3]string
			alone[i] = text
			_, err := bills.Keep(alone[0], alone[1], alone[2], rates.Base)
			return text, err
		}); err != nil {
			return money.Money{}, err
		}
	}
	return bills.Keep(raw[0], raw[1], raw[2], rates.Base)
}
