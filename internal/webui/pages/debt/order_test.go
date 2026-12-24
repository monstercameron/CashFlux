// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

// The kernel rounds to whole cents, so the smallest debt first can be a little cheaper. The page shows
// both figures, and must not say the opposite below them (#806).
func TestTheSmallestDebtFirstCanCostLess(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		for i := range p.Plan.Orders {
			if p.Plan.Orders[i].By == debt.ByBalance {
				p.Plan.Orders[i].Interest = usd(5_699_00)
			}
		}
	}
	s := b.open(t, "/debt")
	says(t, s, "$5,702 interest", "$5,699 interest", "unless the two are so close that rounding to whole cents decides")
}
