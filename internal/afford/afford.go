// SPDX-License-Identifier: MIT

// Package afford answers whether a purchase fits by a month, and if not, from which month it does.
//
// What there is to spend after some months is what there is now, plus the usual months until then, less
// what goals ask for until then and less an amount to keep. Every part is in the answer, so that a
// reader can follow it. Amounts are whole minor units of one currency.
//
// formal/lean/CashFlux/Planning.lean proves that the month named is the first in which the price fits,
// and that a larger price never fits earlier.
package afford

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/money"
)

// MaxMonths is how far ahead a purchase is looked for: a hundred years.
const MaxMonths = 1200

// Never is the month of a purchase that does not fit within MaxMonths.
const Never = -1

// ErrInvalid means that a question has a negative price, reserve, goal or month, or looks too far ahead.
var ErrInvalid = errors.New("afford: invalid question")

// Goal is money set aside each month until there is nothing left to save. Wait is how many months pass
// before that starts: 0 is the coming month.
type Goal struct {
	Each, Left int64
	Wait       int
}

// Question is a purchase somebody thinks about.
type Question struct {
	Price int64
	// Now is what there is to spend today, and Usual what a usual month adds. Usual can be negative.
	Now, Usual int64
	Goals      []Goal
	// Keep is the amount that stays untouched.
	Keep int64
	// Months is when the purchase would be: 0 is now.
	Months int
}

// Answer is what comes out, with its parts: Now + Usual − Goals − Keep = Have.
type Answer struct {
	Now, Usual, Goals, Keep, Have int64
	// Left is what remains after the purchase, or what is missing when it is negative.
	Left int64
	Fits bool
	// First is the first month in which the price fits, or Never.
	First int
	// Next is the first month in which it fits from the month asked for on, or Never. It differs from
	// First when goals ask for more than a month adds, so that a price fits now and not later.
	Next int
}

// Ask answers a question. An error means that there is no answer, not that the purchase does not fit.
func Ask(q Question) (Answer, error) {
	if q.Price < 0 || q.Keep < 0 || q.Months < 0 || q.Months > MaxMonths {
		return Answer{}, ErrInvalid
	}
	for _, g := range q.Goals {
		if g.Each < 0 || g.Left < 0 || g.Wait < 0 {
			return Answer{}, fmt.Errorf("%w: a goal cannot ask for less than nothing", ErrInvalid)
		}
	}
	a, err := q.after(q.Months)
	if err != nil {
		return Answer{}, err
	}
	if a.First, err = q.first(0); err == nil {
		a.Next, err = q.first(q.Months)
	}
	return a, err
}

// after works out what there is to spend after some months.
func (q Question) after(months int) (Answer, error) {
	a := Answer{Now: q.Now, Keep: q.Keep}
	var err error
	if a.Usual, err = money.Mul(q.Usual, int64(months)); err != nil {
		return Answer{}, fmt.Errorf("afford: usual months: %w", err)
	}
	for _, g := range q.Goals {
		asked, times := g.Left, int64(max(months-g.Wait, 0))
		// Compared by division, because the product may not fit.
		if times == 0 || g.Each <= g.Left/times {
			asked = g.Each * times
		}
		if a.Goals, err = money.Add(a.Goals, asked); err != nil {
			return Answer{}, fmt.Errorf("afford: goals: %w", err)
		}
	}
	have, err := money.Add(q.Now, a.Usual)
	for _, less := range []int64{a.Goals, q.Keep} {
		if err == nil {
			have, err = money.Sub(have, less)
		}
	}
	if err != nil {
		return Answer{}, fmt.Errorf("afford: to spend after %d months: %w", months, err)
	}
	a.Have = have
	if a.Left, err = money.Sub(have, q.Price); err != nil {
		return Answer{}, fmt.Errorf("afford: left after the purchase: %w", err)
	}
	a.Fits = a.Left >= 0
	return a, nil
}

// first returns the first month from one on in which the price fits. Goals can ask for more than a
// month adds until they are reached, so every month is looked at.
func (q Question) first(from int) (int, error) {
	for m := from; m <= MaxMonths; m++ {
		a, err := q.after(m)
		switch {
		case err != nil:
			return 0, err
		case a.Fits:
			return m, nil
		case q.Usual <= 0:
			return Never, nil // waiting does not help
		}
	}
	return Never, nil
}
