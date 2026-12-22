// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import "github.com/monstercameron/CashFlux/internal/amountmath"

// EvalAmountField is what an amount field does when it is left or Enter is pressed: a calculation
// such as "45.99*3" becomes its result, in the decimals of the field's currency. Anything else keeps
// what was typed.
func EvalAmountField(raw string, decimals int) (string, bool) {
	return amountmath.EvalAmount(raw, decimals)
}
