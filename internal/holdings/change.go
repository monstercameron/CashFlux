// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

var (
	// ErrFewer means that a holding would have fewer shares than its purchases.
	ErrFewer = errors.New("holdings: fewer shares than the purchases have")
	// ErrLess means that a holding would have cost less than its purchases, or more when they explain
	// every share.
	ErrLess = errors.New("holdings: the cost does not fit the purchases")
)

// Replace puts one purchase in the place of another, and changes the number of shares and the cost of
// the position by the difference. Without a before it is a new purchase, without an after the one
// before is taken out. A position without any shares left is ErrNothing.
func (p Position) Replace(before, after *Purchase) (Position, error) {
	p.Purchases = slices.Clone(p.Purchases)
	var err error
	if after != nil {
		if p.Shares, err = p.Shares.Add(after.Shares); err != nil {
			return p, err
		}
		if p.Bought, err = p.Bought.Add(after.Shares); err != nil {
			return p, err
		}
	}
	if before != nil {
		p.Shares -= before.Shares // Bought has them, and it is no less than zero
		p.Bought -= before.Shares
		p.Purchases = slices.DeleteFunc(p.Purchases, func(have Purchase) bool { return have.ID == before.ID })
	}
	if after != nil {
		p.Purchases = append(p.Purchases, *after)
		slices.SortFunc(p.Purchases, oldest)
	}
	if p.Shares <= 0 {
		return p, ErrNothing
	}
	if !p.Differ {
		return p, p.addUp()
	}
	if p.Cost == nil {
		return p, nil
	}
	cost := *p.Cost
	if after != nil {
		if cost, err = money.Add(cost, after.Cost); err != nil {
			return p, err
		}
	}
	if before != nil {
		if cost, err = money.Sub(cost, before.Cost); err != nil {
			return p, err
		}
	}
	p.Cost = &cost
	return p, nil
}

// With changes the number of shares and what all of them cost, nil when that is not known. Purchases
// keep theirs, so the difference goes to the shares without a day. What purchases of an unknown cost
// must have cost follows from the total, in proportion to their shares.
func (p Position) With(shares quantity.Decimal, cost *int64) (Position, error) {
	switch {
	case shares <= 0:
		return p, ErrNothing
	case shares < p.Bought:
		return p, ErrFewer
	}
	p.Purchases = slices.Clone(p.Purchases)
	p.Shares, p.Differ = shares, false
	p.Undated = Purchase{Shares: shares - p.Bought}
	if cost == nil {
		return p, p.addUp()
	}
	rest := *cost
	var open []*Purchase
	var weights []int64
	for i := range p.Purchases {
		if purchase := &p.Purchases[i]; purchase.Known {
			var err error
			if rest, err = money.Sub(rest, purchase.Cost); err != nil {
				return p, err
			}
		} else {
			open, weights = append(open, purchase), append(weights, int64(purchase.Shares))
		}
	}
	if p.Undated.Shares > 0 {
		open, weights = append(open, &p.Undated), append(weights, int64(p.Undated.Shares))
	}
	if rest < 0 || rest > 0 && len(open) == 0 {
		return p, ErrLess
	}
	if len(open) > 0 {
		parts, err := money.Allocate(rest, weights)
		if err != nil {
			return p, err
		}
		for i, part := range open {
			part.Cost, part.Known = parts[i], true
		}
	}
	return p, p.addUp()
}

// addUp takes the cost of the position from its parts. It is unknown as soon as that of one is.
func (p *Position) addUp() error {
	p.Cost = nil
	parts := p.Purchases
	if p.Undated.Shares > 0 {
		parts = append(slices.Clone(parts), p.Undated)
	}
	var cost int64
	for _, part := range parts {
		if !part.Known {
			return nil
		}
		var err error
		if cost, err = money.Add(cost, part.Cost); err != nil {
			return err
		}
	}
	p.Cost = &cost
	return nil
}
