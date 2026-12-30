// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"testing"
	"time"
)

// Debt and its tabs always open with their answer. The first drawing is often taken back for a second one, and
// the one that went used to take the answer of the other along.
func TestDebtAlwaysHasItsAnswer(t *testing.T) {
	c := newLived(t, livedBooks(), dayOf(2026, 3, 18).Add(12*time.Hour))
	for address, says := range map[string]string{"/debt": "Your 3 debts are paid off in", "/debt?view=loans": "Car Loan is paid off in", "/debt?view=credit": "of their limits"} {
		for range 12 {
			if mustSay(t, address, c.says(t, address), says); t.Failed() {
				return
			}
		}
	}
}
