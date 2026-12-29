// SPDX-License-Identifier: MIT

package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/money"
)

// RolloverBreakdown separates a rollover budget's standing base plan, carried
// surplus or shortfall from prior periods, and resulting available amount (or
// remaining deficit) so a positive plan never reads as a negative limit (#95).
type RolloverBreakdown struct {
	Active         bool
	Base           money.Money
	CarryIn        money.Money
	Available      money.Money
	CarryShortfall bool
	Deficit        bool
}
