// SPDX-License-Identifier: MIT

package allocation

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Takers are the places that get something or whose amount somebody chose, in their order.
func (p Plan) Takers() []Place {
	return slices.DeleteFunc(slices.Clone(p.Places), func(place Place) bool {
		return place.Gets == nil || place.Gets.IsZero() && !place.Fixed
	})
}

// Has says whether a place gets something that is dealt with in this way.
func (p Plan) Has(does Does) bool {
	return slices.ContainsFunc(p.Places, func(place Place) bool {
		return place.Does == does && place.Gets != nil && place.Gets.IsPositive()
	})
}

// Covers says that what an overdrawn account gets brings it back to zero.
func (p Place) Covers() bool {
	return p.Overdrawn != nil && p.Arrives != nil && p.Arrives.Amount >= p.Overdrawn.Amount
}

// Misfit says that the amounts somebody chose do not fit into the whole, or into their places.
func (p Plan) Misfit() bool {
	return p.Over != nil || slices.ContainsFunc(p.Places, func(place Place) bool {
		return place.Fixed && place.Gets != nil && place.Most != nil && place.Gets.Amount > place.Most.Amount
	})
}

// Spent is the part of Amount that leaves the household for ConcernSpoken, which is all of it without Savings.
func (c Concern) Spent() (money.Money, error) {
	if c.Savings == nil {
		return c.Amount, nil
	}
	return c.Amount.Sub(*c.Savings)
}
