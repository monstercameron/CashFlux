// SPDX-License-Identifier: MIT

package allocate

import (
	"math"
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
)

// NoLimit is the Most of a place that can take any amount.
const NoLimit = math.MaxInt64

// Part is a place in a split: how much it counts beside the others, and the most it can take. Neither
// is negative.
type Part struct{ Weight, Most int64 }

// Each splits an amount in proportion to the weights. A place that this would give more than it can
// take gets that, and the others share the rest in the same way. A place without weight gets something
// only when all others are full. rest is what is left when every place is.
//
// formal/lean/CashFlux/AllocationShare.lean proves that the shares and the rest add up to the amount,
// that nobody gets more than they can take, and that something is left only when everybody is full.
func Each(amount int64, parts []Part) (shares []int64, rest int64, err error) {
	parts, shares, rest = slices.Clone(parts), make([]int64, len(parts)), max(amount, 0)
	for {
		weights, some := weigh(parts)
		if !some {
			return shares, rest, nil
		}
		offers, err := money.Allocate(rest, weights)
		if err != nil {
			return nil, 0, err
		}
		filled := false
		for i, p := range parts {
			if p.Most > 0 && p.Most <= offers[i] {
				shares[i], parts[i].Most, filled = p.Most, 0, true
				rest -= p.Most
			}
		}
		if filled {
			continue
		}
		for i, offer := range offers {
			shares[i] += offer
		}
		return shares, 0, nil
	}
}

// weigh returns what the places that can still take something count. If none of them counts, all count
// the same.
func weigh(parts []Part) (weights []int64, some bool) {
	weights = make([]int64, len(parts))
	counted := false
	for i, p := range parts {
		if p.Most > 0 {
			weights[i], some = p.Weight, true
			counted = counted || p.Weight > 0
		}
	}
	for i, p := range parts {
		if !counted && p.Most > 0 {
			weights[i] = 1
		}
	}
	return weights, some
}

// InOrder gives the first place all it can take, then the next. rest is what is left.
func InOrder(amount int64, most []int64) (shares []int64, rest int64) {
	shares, rest = make([]int64, len(most)), max(amount, 0)
	for i, m := range most {
		shares[i] = min(rest, m)
		rest -= shares[i]
	}
	return shares, rest
}
