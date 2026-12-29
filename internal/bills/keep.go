// SPDX-License-Identifier: MIT

package bills

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// KeepKey is where the cash that the household wants to have at all times is stored, as a
// money.Money. PlanningKey is where the planning page of older versions stored amounts of its own.
const (
	KeepKey     = "cashflux:keep"
	PlanningKey = "cashflux:planning:config"
)

// Keep returns the cash to have at all times. raw, plan and planning are what is stored under
// KeepKey, PlanKey and PlanningKey, empty when there is nothing. Until somebody sets the one amount,
// it is the largest of the three that older versions asked for, which were all in the household's
// currency, base.
func Keep(raw, plan, planning, base string) (money.Money, error) {
	if raw != "" {
		var keep money.Money
		if err := json.Unmarshal([]byte(raw), &keep); err != nil {
			return money.Money{}, fmt.Errorf("bills: read the amount to keep: %w", err)
		}
		if keep.IsNegative() || keep.ExceedsMax() || (keep.Amount != 0 && !currency.Valid(keep.Currency)) {
			return money.Money{}, fmt.Errorf("bills: read the amount to keep: invalid amount %s", keep)
		}
		return keep, nil
	}
	parsed, err := ParsePlan(plan)
	if err != nil {
		return money.Money{}, err
	}
	var older struct {
		Runway int64 `json:"runwayBufferMinor"`
		Afford int64 `json:"affordReserveMinor"`
	}
	if planning != "" {
		if err := json.Unmarshal([]byte(planning), &older); err != nil {
			return money.Money{}, fmt.Errorf("bills: read the amounts to keep of the planning page: %w", err)
		}
	}
	return money.New(max(0, parsed.MinKeepMinor, older.Runway, older.Afford), base), nil
}
