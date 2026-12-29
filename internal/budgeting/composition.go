// SPDX-License-Identifier: MIT

package budgeting

import (
	"github.com/monstercameron/CashFlux/internal/money"
)

// CompositionSlice is a signed category contribution in the budget currency.
// Discounts stay negative; callers must retain them when presenting composition.
type CompositionSlice struct {
	CategoryID string
	Amount     money.Money
}
