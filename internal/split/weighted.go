// SPDX-License-Identifier: MIT

package split

import (
	"math/big"
	"sort"

	"github.com/monstercameron/CashFlux/internal/money"
)

// WeightedMember is a member with a relative weight for a proportional split —
// for example a share count (2:1) or an income figure to split a cost in
// proportion to earnings. Non-positive weights receive nothing.
type WeightedMember struct {
	MemberID string
	Weight   int64
}

// ByWeights splits a non-negative total in proportion to each member's weight,
// distributing the rounding remainder by the largest-remainder (Hamilton) method
// — the leftover minor units go to the members whose exact shares had the biggest
// fractional parts — so the shares sum to total exactly. Members with a
// non-positive weight are kept in the result with a zero share. Order is
// preserved. Returns nil when there are no members or every weight is
// non-positive (no basis to divide on).
func ByWeights(total int64, members []WeightedMember) []Share {
	if total < 0 {
		total = 0
	}
	weights := make([]int64, len(members))
	var sumW int64
	hasPos := false
	overflow := false
	for i, m := range members {
		if m.Weight <= 0 {
			continue
		}
		hasPos = true
		weights[i] = m.Weight
		if !overflow {
			next, err := money.Add(sumW, m.Weight)
			if err != nil {
				overflow = true
			} else {
				sumW = next
			}
		}
	}
	if !hasPos {
		return nil
	}

	out := make([]Share, len(members))
	if !overflow {
		allocated, err := money.Allocate(total, weights)
		if err == nil {
			for i, m := range members {
				out[i] = Share{MemberID: m.MemberID, Amount: allocated[i]}
			}
			return out
		}
	}

	// Fallback when the sum of positive weights exceeds MaxInt64: exact big.Int
	// largest-remainder (Hamilton) apportionment preserves cent conservation.
	bigSumW := new(big.Int)
	for _, w := range weights {
		if w > 0 {
			bigSumW.Add(bigSumW, big.NewInt(w))
		}
	}
	bigTotal := big.NewInt(total)
	type frac struct {
		idx int
		rem *big.Int
	}
	var fracs []frac
	var assigned int64
	for i, m := range members {
		out[i] = Share{MemberID: m.MemberID}
		if weights[i] <= 0 {
			continue
		}
		product := new(big.Int).Mul(bigTotal, big.NewInt(weights[i]))
		q, r := new(big.Int).QuoRem(product, bigSumW, new(big.Int))
		out[i].Amount = q.Int64()
		assigned += out[i].Amount
		fracs = append(fracs, frac{idx: i, rem: r})
	}
	leftover := total - assigned
	sort.SliceStable(fracs, func(a, b int) bool {
		if cmp := fracs[a].rem.Cmp(fracs[b].rem); cmp != 0 {
			return cmp > 0
		}
		return fracs[a].idx < fracs[b].idx
	})
	for k := int64(0); k < leftover && int(k) < len(fracs); k++ {
		out[fracs[k].idx].Amount++
	}
	return out
}
