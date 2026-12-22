// SPDX-License-Identifier: MIT

package appstate

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AmountToKeep returns the cash that the household wants to have at all times, zero when nobody set it.
func (a *App) AmountToKeep() money.Money {
	var raw [3]string
	for i, key := range []string{bills.KeepKey, bills.PlanKey, bills.PlanningKey} {
		raw[i], _ = a.GetKV(key)
	}
	base := a.Settings().BaseCurrency
	keep, err := bills.Keep(raw[0], raw[1], raw[2], base)
	if err != nil {
		a.logErr("the amount to keep", err)
		return money.Zero(base)
	}
	return keep
}
