// SPDX-License-Identifier: MIT

package kernelread

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// DebtPlanKey is the name the household's choices about paying off debts are stored under in Values.
const DebtPlanKey = "cashflux:debt:config"

// DebtOrder returns the order in which the household wants to pay off its debts, and whether anybody
// picked one. Every page that names a first debt asks here and lets payoff.Focus sort.
func DebtOrder(r kernel.Reader) (order payoff.Strategy, picked bool, err error) {
	raw, ok, err := kernel.Value(r, kernel.Values, DebtPlanKey)
	if err != nil || !ok || raw == "" {
		return payoff.Avalanche, false, err
	}
	var saved struct {
		Order string `json:"defaultStrategy"`
	}
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return payoff.Avalanche, false, fmt.Errorf("read the plan for debts: %w", err)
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
