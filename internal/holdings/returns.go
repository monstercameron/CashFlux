// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"math"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// hundred is 100% in tenths of a percent, in which returns are.
const hundred = 100_0

// ErrGap means that there is no worth for a day on which money was paid in or taken out.
var ErrGap = errors.New("holdings: no worth for the day of a payment")

// Worth is what something was worth at the end of a day.
type Worth struct {
	Day    time.Time
	Amount int64
}

// Flow is money that was paid in on a day, or taken out when it is negative.
type Flow struct {
	Day    time.Time
	Amount int64
}

// TimeWeighted returns by how many tenths of a percent what was invested grew between the first
// and the last day, whatever was paid in and when. It is false when that cannot be said.
//
// Worths and flows are by day, oldest first, and there has to be a worth for each day with a flow,
// or it is ErrGap. The worth at the end of a day contains the payments of that day, so taking them
// off again leaves what the market did. Money that is only paid in gives exactly zero.
func TimeWeighted(worths []Worth, flows []Flow) (int64, bool, error) {
	if len(worths) < 2 {
		return 0, false, nil
	}
	one, err := money.NewRate(1, 1)
	if err != nil {
		return 0, false, err
	}
	growth, measured, next := one, false, 0
	for next < len(flows) && !flows[next].Day.After(worths[0].Day) {
		next++ // the first worth contains it
	}
	for i := 1; i < len(worths); i++ {
		before, now := worths[i-1].Amount, worths[i].Amount
		for ; next < len(flows) && !flows[next].Day.After(worths[i].Day); next++ {
			if !flows[next].Day.Equal(worths[i].Day) {
				return 0, false, ErrGap
			}
			if now, err = money.Sub(now, flows[next].Amount); err != nil {
				return 0, false, err
			}
		}
		if before == 0 {
			continue // nothing was invested, so nothing could grow
		}
		if before < 0 || now < 0 {
			return 0, false, nil
		}
		part, err := money.NewRate(now, before)
		if err != nil {
			return 0, false, err
		}
		growth, measured = growth.Mul(part), true
	}
	if !measured {
		return 0, false, nil
	}
	result, err := growth.Of(hundred, money.RoundHalfAwayFromZero)
	return result - hundred, err == nil, err
}

// MoneyWeighted returns by how many tenths of a percent money invested on the first day would
// have grown until the last, had it earned the same all the time as the payments really made. It is
// false when no such rate exists.
func MoneyWeighted(start, end Worth, flows []Flow) (int64, bool) {
	span := end.Day.Sub(start.Day).Hours()
	if span <= 0 {
		return 0, false
	}
	short := func(growth float64) float64 { // float: a rate in percent, never an amount
		sum := float64(start.Amount)*growth - float64(end.Amount) // float: as above
		for _, flow := range flows {
			if flow.Day.After(start.Day) && !flow.Day.After(end.Day) {
				sum += float64(flow.Amount) * math.Pow(growth, end.Day.Sub(flow.Day).Hours()/span) // float: as above
			}
		}
		return sum
	}
	low, high, ok := around(short)
	if !ok {
		return 0, false
	}
	for range 100 {
		middle := (low + high) / 2
		if (short(low) <= 0) == (short(middle) <= 0) {
			low = middle
		} else {
			high = middle
		}
	}
	return int64(math.Round(((low+high)/2 - 1) * hundred)), true
}

// around looks for the change of sign that is nearest to no growth at all, because payments in both
// directions can have more than one.
func around(short func(float64) float64) (low, high float64, ok bool) { // float: a rate in percent
	const step, steps = 1.02, 700 // from a millionth to a million times
	if short(1) == 0 && short(step) != 0 {
		return 1, 1, true
	}
	up, down := 1.0, 1.0
	for range steps {
		if next := up * step; (short(up) <= 0) != (short(next) <= 0) {
			return up, next, true
		} else if lower := down / step; (short(down) <= 0) != (short(lower) <= 0) {
			return lower, down, true
		} else {
			up, down = next, lower
		}
	}
	return 0, 0, false
}

// Yearly turns the growth of a period into that of a year. It is false for less than 365 days, because
// a few good weeks say nothing about a year.
func Yearly(growth int64, from, until time.Time) (int64, bool) {
	from, until = dayOf(from), dayOf(until)
	if until.Before(from.AddDate(0, 0, 365)) || growth < -hundred {
		return 0, false
	}
	if !until.After(from.AddDate(1, 0, 0)) {
		return growth, true
	}
	full := 1
	for !until.Before(from.AddDate(full+1, 0, 0)) {
		full++
	}
	last, next := from.AddDate(full, 0, 0), from.AddDate(full+1, 0, 0)
	years := float64(full) + until.Sub(last).Hours()/next.Sub(last).Hours() // float: a length of time
	yearly := math.Pow(1+float64(growth)/hundred, 1/years) - 1              // float: a rate in percent, never an amount
	return int64(math.Round(yearly * hundred)), true
}

// Share returns part of a whole that counts as so many units: 100 for percent, 1000 for tenths of one.
// It is false when there is no whole.
func Share(part, whole, units int64) (int64, bool, error) {
	if whole <= 0 {
		return 0, false, nil
	}
	share, err := money.MulDiv(part, units, whole, money.RoundHalfAwayFromZero)
	return share, err == nil, err
}
