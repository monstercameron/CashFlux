// SPDX-License-Identifier: MIT

// Package resilience says what a household would come to if something went wrong: less income, a bill
// nobody expected, or dearer cards. Amounts are whole minor units of one currency, rates are exact, and
// every formula is a proved one (formal/lean/CashFlux/Resilience.lean).
package resilience

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/money"
)

// The sizes that are worked out for each case, and the index of the usual one.
var (
	Cuts   = []int{10, 20, 30, 50} // percent of income
	Points = []int{3, 5, 10}       // percentage points on top of the rates of cards
)

// StandardSize is the index of the usual size in Cuts, Points and BillSizes.
const StandardSize = 1

// ErrInvalid means that a case has a negative size, or a household negative cash, income or costs.
var ErrInvalid = errors.New("resilience: invalid amounts")

// Position is what a household can fall back on, in whole minor units of one currency.
type Position struct {
	Cash int64
	// Income and Cost are those of a usual month. Cost is everything that has to be paid when nothing
	// comes in.
	Income, Cost int64
	Cards        []Card
}

// Card is a card on which something is owed.
type Card struct {
	Owed int64
	// Yearly is its interest rate, and Known is false when nobody entered one.
	Yearly money.Rate
	Known  bool
}

// Cut is what less income does to a usual month.
type Cut struct {
	// Spare is what is still left over in a month, or what is missing when it is negative.
	Spare int64
	// Tenths is for how many tenths of a month cash makes up for what is missing, cut off, so that it
	// never promises more than there is. It says nothing when nothing is missing.
	Tenths int64
}

// Bill is what one unexpected bill does.
type Bill struct {
	// Left is what remains of the cash, and Debt what cash does not cover. One of them is 0.
	Left, Debt int64
	// Interest is what Debt costs in a month at the average rate of the cards. It is not Known when no
	// card has a rate.
	Interest int64
	Known    bool
}

// Dearer is how much more interest there is when the rates of cards go up.
type Dearer struct{ Monthly, Yearly int64 }

func (p Position) valid() bool { return p.Cash >= 0 && p.Income >= 0 && p.Cost >= 0 }

// CutIncome works out a usual month with so many percent less income.
func CutIncome(p Position, percent int) (Cut, error) {
	if !p.valid() || percent < 0 || percent > 100 {
		return Cut{}, ErrInvalid
	}
	less, err := money.MulDiv(p.Income, int64(percent), 100, money.RoundHalfAwayFromZero)
	if err != nil {
		return Cut{}, err
	}
	out := Cut{Spare: p.Income - less - p.Cost}
	if out.Spare < 0 {
		out.Tenths, err = money.MulDiv(p.Cash, 10, -out.Spare, money.RoundTowardZero)
	}
	return out, err
}

// PayBill works out what a bill leaves, and what it turns into debt.
func PayBill(p Position, amount int64) (Bill, error) {
	if !p.valid() || amount < 0 {
		return Bill{}, ErrInvalid
	}
	if amount <= p.Cash {
		return Bill{Left: p.Cash - amount}, nil
	}
	out := Bill{Debt: amount - p.Cash}
	average, known, err := averageRate(p.Cards)
	if err != nil || !known {
		return out, err
	}
	month, err := average.Div(monthsPerYear())
	if err != nil {
		return Bill{}, err
	}
	out.Known = true
	out.Interest, err = month.Of(out.Debt, money.RoundHalfAwayFromZero)
	return out, err
}

// RaiseRates works out the extra interest on what is owed on cards. The year is worked out on its own,
// because twelve times a rounded month is not a year.
func RaiseRates(p Position, points int) (Dearer, error) {
	if points < 0 {
		return Dearer{}, ErrInvalid
	}
	owed, err := owedOn(p.Cards)
	if err != nil {
		return Dearer{}, err
	}
	var out Dearer
	if out.Monthly, err = money.MulDiv(owed, int64(points), 1200, money.RoundHalfAwayFromZero); err != nil {
		return Dearer{}, err
	}
	out.Yearly, err = money.MulDiv(owed, int64(points), 100, money.RoundHalfAwayFromZero)
	return out, err
}

func owedOn(cards []Card) (int64, error) {
	var sum int64
	for _, card := range cards {
		if card.Owed < 0 {
			return 0, ErrInvalid
		}
		var err error
		if sum, err = money.Add(sum, card.Owed); err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// averageRate weighs the rate of each card by what is owed on it. Cards whose rate nobody entered are
// left out. When nothing is owed on the others, each of them counts alike.
func averageRate(cards []Card) (average money.Rate, known bool, err error) {
	if _, err := owedOn(cards); err != nil {
		return average, false, err
	}
	weighed := make([]Card, 0, len(cards))
	for _, card := range cards {
		if card.Known {
			weighed = append(weighed, card)
		}
	}
	owed, err := owedOn(weighed)
	if err != nil || len(weighed) == 0 {
		return average, false, err
	}
	var sum money.Rate
	for _, card := range weighed {
		part, whole := card.Owed, owed
		if owed == 0 {
			part, whole = 1, int64(len(weighed))
		}
		weight, err := money.NewRate(part, whole)
		if err != nil {
			return money.Rate{}, false, err
		}
		sum = sum.Add(card.Yearly.Mul(weight))
	}
	return sum, true, nil
}

func monthsPerYear() money.Rate {
	r, _ := money.NewRate(12, 1) // only a denominator of 0 fails
	return r
}

// roundFigures are the leading figures of an amount that reads as round.
var roundFigures = []int64{1, 2, 3, 4, 5, 7, 10}

// BillSizes returns round amounts near a quarter, a half, one and two times what is spent in a usual
// month, smallest first. There are none without spending.
func BillSizes(month int64) ([]int64, error) {
	if month <= 0 {
		return nil, nil
	}
	out := make([]int64, 0, 4)
	for _, quarters := range []int64{1, 2, 4, 8} {
		near, err := money.MulDiv(month, quarters, 4, money.RoundAwayFromZero)
		if err != nil {
			return nil, err
		}
		if size := roundNear(near); len(out) == 0 || size > out[len(out)-1] {
			out = append(out, size)
		}
	}
	return out, nil
}

// roundNear returns the round amount closest to an amount above zero, the larger one of two.
func roundNear(amount int64) int64 {
	unit := int64(1)
	for amount/unit >= 10 {
		unit *= 10
	}
	best, distance := amount, int64(-1)
	for _, figure := range roundFigures {
		candidate := figure * unit
		if candidate <= 0 {
			break // ten times the largest unit does not fit
		}
		gap := max(candidate-amount, amount-candidate)
		if distance < 0 || gap <= distance {
			best, distance = candidate, gap
		}
	}
	return best
}
