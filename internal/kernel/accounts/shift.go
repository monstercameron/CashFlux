// SPDX-License-Identifier: MIT

package accounts

import (
	"math"

	"github.com/monstercameron/CashFlux/internal/money"
)

// absMoney returns the magnitude of m, clamping math.MinInt64 so damaged records never panic.
func absMoney(m money.Money) money.Money {
	out, err := m.AbsChecked()
	if err != nil {
		return money.New(math.MaxInt64, m.Currency)
	}
	return out
}

// Shift is how far one balance is from another in the words of a person. Kind says which way, so Amount has no sign.
type Shift struct {
	Kind   ShiftKind
	Amount money.Money
}

// ShiftKind is the way in which a balance differs. Of a debt it says who owes more, because "more" could mean either.
type ShiftKind string

// The ways in which a balance differs.
const (
	NoShift   ShiftKind = "same"
	More      ShiftKind = "more"
	Less      ShiftKind = "less"
	OwesMore  ShiftKind = "more.debt"
	OwesLess  ShiftKind = "less.debt"
	FavorMore ShiftKind = "more.favor"
	FavorLess ShiftKind = "less.favor"
)

// shiftOf reads a difference between two balances in which money owed is negative.
func shiftOf(by money.Money, debt bool) Shift {
	out := Shift{Kind: NoShift, Amount: absMoney(by)}
	switch {
	case by.IsZero():
	case debt && by.IsNegative():
		out.Kind = OwesMore
	case debt:
		out.Kind = OwesLess
	case by.IsNegative():
		out.Kind = Less
	default:
		out.Kind = More
	}
	return out
}

// shiftBetween reads a difference from one balance to another. When a debt stands in credit
// ("in your favor") so nobody owes anything on the new side, the wording speaks of what is in favor.
func shiftBetween(by, from, to money.Money, debt bool) Shift {
	out := shiftOf(by, debt)
	if !debt {
		return out
	}
	switch {
	case out.Kind == OwesLess && to.IsPositive():
		out.Kind = FavorMore
	case out.Kind == OwesMore && !to.IsNegative() && from.IsPositive():
		out.Kind = FavorLess
	}
	return out
}

// Shift is how far the balance that somebody read is from the one on record.
func (b Balance) Shift() Shift { return shiftBetween(b.Difference, b.Now, b.Target, b.Debt) }

// Shift is how far the statement is from the transactions that are ticked. It means something once Compared is set.
func (r Reconciliation) Shift() Shift {
	var target money.Money
	if r.Statement.Balance != nil {
		target = *r.Statement.Balance
	}
	return shiftBetween(r.Difference, r.Cleared, target, r.Debt)
}

// Correction is what corrections made of the balance this month.
func (d Details) Correction() Shift { return shiftOf(d.Corrected, d.Debt) }

// Gain is how the value of property or investments changed this month. It is no shift while Change is nil.
func (d Details) Gain() Shift {
	if d.Change == nil {
		return Shift{Kind: NoShift}
	}
	return shiftOf(*d.Change, false)
}
