// SPDX-License-Identifier: MIT

package holdings

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// Index is a series of values to compare with, such as those of a stock index. Its values are not
// money. The names in JSON are those of the series older versions saved.
type Index struct {
	Name   string       `json:"name"`
	Points []IndexPoint `json:"points"`
}

// IndexPoint is the value of an index on one day.
type IndexPoint struct {
	Day   time.Time        `json:"d"`
	Value quantity.Decimal `json:"v"`
}

// Span returns the first and the last day an index is known for.
func (x Index) Span() (first, last time.Time, ok bool) {
	if len(x.Points) == 0 {
		return first, last, false
	}
	return dayOf(x.Points[0].Day), dayOf(x.Points[len(x.Points)-1].Day), true
}

// lasts is how many days after its last one the value of an index still counts: over a weekend and
// holidays, and no longer, because nobody knows how it went on.
const lasts = 7

// At returns the value of an index on a day, which is the last one known then. There is none before
// its first day, and none more than a week after its last.
func (x Index) At(day time.Time) (quantity.Decimal, bool) {
	day = dayOf(day)
	first, last, ok := x.Span()
	if !ok || day.Before(first) || day.After(last.AddDate(0, 0, lasts)) {
		return 0, false
	}
	i, found := slices.BinarySearchFunc(x.Points, day, func(p IndexPoint, day time.Time) int { return dayOf(p.Day).Compare(day) })
	if !found {
		i--
	}
	return x.Points[i].Value, x.Points[i].Value > 0
}

// SameMoney returns what the money would be worth on a day if it had been in the index: what there
// was at the start, and each later payment from the day it was made. It is exact and rounded once,
// and false when the index is not known for one of the days.
func (x Index) SameMoney(start Worth, flows []Flow, day time.Time) (int64, bool, error) {
	now, ok := x.At(day)
	if !ok {
		return 0, false, nil
	}
	var parts money.Rate
	put := func(day time.Time, amount int64) (bool, error) {
		then, ok := x.At(day)
		if !ok {
			return false, nil
		}
		part, err := money.NewRate(amount, int64(then))
		parts = parts.Add(part)
		return err == nil, err
	}
	if ok, err := put(start.Day, start.Amount); !ok {
		return 0, false, err
	}
	for _, flow := range flows {
		if !flow.Day.After(start.Day) || flow.Day.After(day) {
			continue
		}
		if ok, err := put(flow.Day, flow.Amount); !ok {
			return 0, false, err
		}
	}
	worth, err := parts.Of(int64(now), money.RoundHalfAwayFromZero)
	return worth, err == nil, err
}
