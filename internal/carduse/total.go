// SPDX-License-Identifier: MIT

package carduse

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Total adds up what is owed on several cards and what their limits come to. Credit, Health and Studio
// ask it for the part of all limits that is used, so that they say the same. It keeps every amount in its
// own currency and rounds once, at the end: in a weak currency the amounts of a card may round to nothing
// in the one of the household.
type Total struct {
	// Rates are the exchange rates of the household.
	Rates currency.Rates

	sums  []sums
	above bool
}

// sums are the amounts in one currency.
type sums struct {
	currency    string
	owed, limit int64
}

// Add counts a card and says whether it could: one without a limit, or in a currency without an exchange
// rate, does not count. An owed amount below zero was paid too much and uses nothing.
func (t *Total) Add(owed, limit money.Money) (bool, error) {
	if !limit.IsPositive() || !t.Rates.Has(owed.Currency) || !t.Rates.Has(limit.Currency) {
		return false, nil
	}
	own, err := LimitIn(t.Rates, limit, owed.Currency)
	if err != nil {
		return false, err
	}
	debt, line := t.in(owed.Currency), t.in(limit.Currency)
	if t.sums[debt].owed, err = money.Add(t.sums[debt].owed, max(0, owed.Amount)); err != nil {
		return false, err
	}
	if t.sums[line].limit, err = money.Add(t.sums[line].limit, limit.Amount); err != nil {
		return false, err
	}
	t.above = t.above || Pay(owed.Amount, own.Amount) > 0
	return true, nil
}

// in returns the index of the sums in a currency.
func (t *Total) in(code string) int {
	at := slices.IndexFunc(t.sums, func(s sums) bool { return s.currency == code })
	if at < 0 {
		at = len(t.sums)
		t.sums = append(t.sums, sums{currency: code})
	}
	return at
}

// LimitIn returns a limit in the currency of its card. Converted, a small one may round to nothing, and a
// card with a limit is not one without.
func LimitIn(rates currency.Rates, limit money.Money, code string) (money.Money, error) {
	own, err := rates.Convert(limit, code)
	if err == nil && limit.IsPositive() {
		own.Amount = max(1, own.Amount)
	}
	return own, err
}

// Percent returns how much of all limits together is used, by the rules of the function Percent, and false
// when no card counts. When every card is within Target, so is the total: a card is judged in whole minor
// units, and the exact part may be a hair more.
func (t *Total) Percent() (int, bool, error) {
	percent, known, err := t.percent()
	if !t.above {
		percent = min(percent, Target)
	}
	return percent, known, err
}

func (t *Total) percent() (int, bool, error) {
	switch len(t.sums) {
	case 0:
		return 0, false, nil
	case 1: // The rate does not matter.
		return Percent(t.sums[0].owed, t.sums[0].limit)
	}
	owed, limit, err := t.exact()
	if err != nil {
		return 0, false, err
	}
	used, err := owed.Div(limit)
	if err != nil {
		return 0, false, err
	}
	percent, err := used.Of(100, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, false, err
	}
	return honest(percent, used.Sign() > 0, used.Cmp(part(Target)) > 0, used.Cmp(part(100)) > 0), true, nil
}

// Stay returns the least payment, in the main currency, after which at most a percentage of all limits
// is used.
func (t *Total) Stay(percent int) (money.Money, error) {
	owed, limit, err := t.exact()
	if err != nil {
		return money.Money{}, err
	}
	less, err := owed.Add(limit.Mul(part(-percent))).Of(1, money.RoundCeiling)
	return money.New(max(0, less), t.Rates.Base), err
}

// exact returns both sums in minor units of the main currency, without rounding.
func (t *Total) exact() (owed, limit money.Rate, err error) {
	for _, s := range t.sums {
		unit, err := t.Rates.Worth(s.currency, t.Rates.Base)
		if err != nil {
			return owed, limit, err
		}
		owed, limit = owed.Add(unit.Mul(whole(s.owed))), limit.Add(unit.Mul(whole(s.limit)))
	}
	return owed, limit, nil
}

// whole is a whole number as an exact factor.
func whole(n int64) money.Rate {
	rate, _ := money.NewRate(n, 1) // Only a zero below the line is an error.
	return rate
}

// part is a percentage as an exact factor.
func part(percent int) money.Rate {
	rate, _ := money.NewRate(int64(percent), 100)
	return rate
}
