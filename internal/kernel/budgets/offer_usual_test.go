// SPDX-License-Identifier: MIT

package budgets

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Report R7-specialist-10-6: the decision whether a budget's usual spending is worth
// offering belongs in internal/kernel/budgets rather than in internal/webui.
func TestUsualWorthOffering(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	ptr := func(m money.Money) *money.Money { return &m }
	over := PastPeriod{Left: usd(-100)}
	ok := PastPeriod{Left: usd(100)}

	cases := []struct {
		name string
		why  Why
		want bool
	}{
		{"nil usual", Why{Line: Line{Base: usd(50000), Standing: OverLimit}}, false},
		{"zero usual", Why{Line: Line{Base: usd(50000), Standing: OverLimit}, Usual: ptr(usd(0))}, false},
		{"currency mismatch", Why{Line: Line{Base: usd(50000), Standing: OverLimit}, Usual: ptr(money.New(60000, "EUR"))}, false},
		{"same as base", Why{Line: Line{Base: usd(50000), Standing: OverLimit}, Usual: ptr(usd(50000)), Earlier: []PastPeriod{over}}, false},
		{"saving budget", Why{Line: Line{Base: usd(50000), Saving: true, Standing: StillSaving}, Usual: ptr(usd(60000)), Earlier: []PastPeriod{over}}, false},
		{"unknown standing", Why{Line: Line{Base: usd(50000), Standing: Unknown}, Usual: ptr(usd(60000)), Earlier: []PastPeriod{over}}, false},
		{"majority earlier periods over", Why{Line: Line{Base: usd(50000), Standing: Fine}, Usual: ptr(usd(45000)), Earlier: []PastPeriod{over, over, ok}}, true},
		{"half earlier periods over and fine", Why{Line: Line{Base: usd(50000), Standing: Fine}, Usual: ptr(usd(60000)), Earlier: []PastPeriod{over, ok}}, false},
		{"over limit with higher usual", Why{Line: Line{Base: usd(50000), Standing: OverLimit}, Usual: ptr(usd(60000)), Earlier: []PastPeriod{ok}}, true},
		{"short for bills with higher usual", Why{Line: Line{Base: usd(50000), Standing: ShortForBills}, Usual: ptr(usd(60000))}, true},
		{"heading over with higher usual", Why{Line: Line{Base: usd(50000), Standing: HeadingOver}, Usual: ptr(usd(60000))}, true},
		{"nearly used with higher usual", Why{Line: Line{Base: usd(50000), Standing: NearlyUsed}, Usual: ptr(usd(60000))}, true},
		{"over limit with lower usual and no prior overs", Why{Line: Line{Base: usd(50000), Standing: OverLimit}, Usual: ptr(usd(40000)), Earlier: []PastPeriod{ok}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := usualWorthOffering(tc.why); got != tc.want {
				t.Errorf("usualWorthOffering = %v, want %v", got, tc.want)
			}
		})
	}
}
