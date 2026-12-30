// SPDX-License-Identifier: MIT

package payoff

import (
	"math"
	"sort"
)

// first reports whether the strategy pays a before b. Avalanche takes the higher rate and snowball
// the smaller balance; between equals the other one decides.
func (s Strategy) first(a, b *owing) bool {
	higher, smaller := a.AprPercent > b.AprPercent, a.base < b.base
	if s == Avalanche {
		return higher || a.AprPercent == b.AprPercent && smaller
	}
	return smaller || a.base == b.base && higher
}

// FocusOrder returns the debt names in the order the strategy attacks them — the
// order that answers "which do I pay first?" and drives the payoff ladder. This is
// deliberately NOT the order debts happen to clear (a tiny low-rate debt can clear
// first on its minimum alone), which would make an avalanche ladder look unsorted.
//
// Debts with a non-positive balance are dropped, and one that is worth more than any amount comes last among equals.
// The input slice is not mutated.
func FocusOrder(debts []Debt, strategy Strategy) []string {
	ordered := Focus(debts, strategy)
	names := make([]string, len(ordered))
	for i, d := range ordered {
		names[i] = d.Name
	}
	return names
}

// Focus is FocusOrder with the debts themselves, for debts that share a name.
func Focus(debts []Debt, strategy Strategy) []Debt {
	all := make([]owing, 0, len(debts))
	for _, d := range debts {
		if d.Balance <= 0 {
			continue
		}
		o := owing{Debt: d}
		if o.weigh() != nil {
			o.base = math.MaxInt64
		}
		all = append(all, o)
	}
	sort.SliceStable(all, func(i, j int) bool { return strategy.first(&all[i], &all[j]) })
	ordered := make([]Debt, len(all))
	for i, o := range all {
		ordered[i] = o.Debt
	}
	return ordered
}
