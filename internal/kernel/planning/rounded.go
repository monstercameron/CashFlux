// SPDX-License-Identifier: MIT

package planning

import (
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// stepFor returns the step that an estimate which leads to an amount is rounded to: hundreds of the
// currency's main unit, thousands from 100,000 on, and ten times as much from 10 million on and with
// every further zero. Below 1,000 it is a single unit, so that small savings do not become nothing.
func stepFor(amount money.Money, in currency.Units) money.Money {
	unit := in.Whole(amount.Currency)
	q := amount.Amount / unit
	var size uint64
	if q < 0 {
		size = uint64(-(q + 1)) + 1 // #nosec G115 -- handles math.MinInt64 when unit == 1
	} else {
		size = uint64(q) // #nosec G115 -- non-negative
	}
	step := uint64(1)
	switch {
	case size >= 100_000:
		step = 1000
	case size >= 1000:
		step = 100
	}
	for size/step >= 10_000 {
		step *= 10
	}
	return money.New(int64(step)*unit, amount.Currency)
}

// toStep rounds an amount to a whole number of steps.
func toStep(amount, step money.Money, rounding money.RoundingMode) (money.Money, error) {
	steps, err := money.MulDiv(amount.Amount, 1, step.Amount, rounding)
	if err != nil {
		return amount, err
	}
	return step.Mul(steps)
}

// round rounds everything that is estimated, once it is worked out. What the accounts hold today stays,
// and so does what was decided with the exact amounts, such as State and Reach.
func (o *Retirement) round() (err error) {
	near := func(amounts ...*money.Money) {
		for _, amount := range amounts {
			if err == nil && amount != nil {
				*amount, err = toStep(*amount, o.Step, money.RoundHalfAwayFromZero)
			}
		}
	}
	years := func(all []DayAmount) {
		for i := range all {
			if i > 0 {
				near(&all[i].Amount)
			}
		}
	}
	if o.KeptYear != nil {
		// Rounded down, for nobody can add more than there was.
		if *o.KeptYear, err = toStep(*o.KeptYear, o.Step, money.RoundTowardZero); o.KeptYear.IsZero() {
			o.KeptYear = nil
		}
	}
	if o.Then == nil {
		return err
	}
	near(&o.End, o.Needed)
	years(o.Years)
	for i := range o.Likely {
		if i > 0 {
			near(&o.Likely[i].From, &o.Likely[i].To)
		}
	}
	if o.Lower != nil {
		near(&o.Lower.End)
		years(o.Lower.Years)
	}
	if err != nil {
		return err
	}
	if parts := o.Then.round(near); err == nil {
		err = parts
	}
	return err
}

// round rounds the parts so that they still add up. Growth is what the others leave. When that would turn
// a gain into a loss, or make one up, Added is.
func (t *Then) round(near func(...*money.Money)) (err error) {
	exact := t.Growth.Amount
	near(&t.Total, &t.Now, &t.Added)
	rest, err := t.Total.Sub(t.Now)
	if err != nil {
		return err
	}
	if t.Growth, err = rest.Sub(t.Added); err != nil {
		return err
	}
	if exact == 0 || exact > 0 && t.Growth.IsNegative() || exact < 0 && t.Growth.IsPositive() {
		t.Added, t.Growth = rest, money.Zero(rest.Currency)
	}
	return nil
}
