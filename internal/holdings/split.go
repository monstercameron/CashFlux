// SPDX-License-Identifier: MIT

package holdings

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// IsSplit reports whether another number of shares at the same cost can only mean that the shares were split,
// or put together, and not that some were bought or sold: those would have cost something. cost is what all of
// them cost now, nil when nobody says. A list that has only the cost of one share is a fraction of a cent off for
// each, so a whole multiple of the shares may differ by that much.
//
// It is false for a holding without dated purchases, where there is nothing to share out.
func (p Position) IsSplit(shares quantity.Decimal, cost *int64) bool {
	if cost == nil || p.Cost == nil || *p.Cost <= 0 || p.Differ || len(p.Purchases) == 0 || shares <= 0 || shares == p.Shares {
		return false
	}
	off, err := money.Sub(*cost, *p.Cost)
	if err != nil {
		return false
	}
	if off == 0 {
		return true
	}
	if shares%p.Shares != 0 && p.Shares%shares != 0 {
		return false
	}
	rounding := int64(shares/quantity.One)/2 + 1
	return *cost > 0 && off >= -rounding && off <= rounding
}

// Split gives a position another number of shares and leaves what it cost: every purchase keeps its day and its
// cost, and gets its part of the new shares, in proportion to those it had.
func (p Position) Split(shares quantity.Decimal) (Position, error) {
	if shares <= 0 || p.Shares <= 0 || p.Differ {
		return p, ErrNothing
	}
	p.Purchases = slices.Clone(p.Purchases)
	parts := make([]*quantity.Decimal, 0, len(p.Purchases)+1)
	for i := range p.Purchases {
		parts = append(parts, &p.Purchases[i].Shares)
	}
	if p.Undated.Shares > 0 {
		parts = append(parts, &p.Undated.Shares)
	}
	weights := make([]int64, len(parts))
	for i, part := range parts {
		weights[i] = int64(*part)
	}
	split, err := money.Allocate(int64(shares), weights)
	if err != nil {
		return p, err
	}
	p.Shares, p.Bought = shares, shares
	for i, part := range parts {
		if split[i] <= 0 {
			return p, ErrNothing // so few shares are left that a purchase would have none
		}
		*part = quantity.Decimal(split[i])
	}
	if p.Undated.Shares > 0 {
		p.Bought -= p.Undated.Shares
	}
	return p, nil
}
