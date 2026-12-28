// SPDX-License-Identifier: MIT

package kernelread

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// DebtPlanKey is the name the household's choices about paying off debts are stored under in Values.
const DebtPlanKey = "cashflux:debt:config"

// DebtOrder returns the order in which the household wants to pay off its debts, and whether anybody
// picked one. Every page that names a first debt asks here and lets payoff.Focus sort.
func DebtOrder(r kernel.Reader) (order payoff.Strategy, picked bool, err error) {
	saved, ok, err := kernel.Saved[struct {
		Order string `json:"defaultStrategy"`
	}](r, kernel.Values, DebtPlanKey)
	if err != nil || !ok {
		return payoff.Avalanche, false, err
	}
	switch saved.Order {
	case "avalanche":
		return payoff.Avalanche, true, nil
	case "snowball":
		return payoff.Snowball, true, nil
	default:
		return payoff.Avalanche, false, nil
	}
}
