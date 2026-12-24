// SPDX-License-Identifier: MIT

package household

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// course adds up what came in and went out day by day, by the rule of flows, so that its last day has
// the figures of the whole period. It is nil when nothing did either.
func (f *facts) course(period lookback.Period) (*Course, error) {
	book, by, err := f.countingIn(period.From, period.To)
	if err != nil {
		return nil, err
	}
	out := &Course{}
	for day := period.From; !day.After(period.To); day = day.AddDate(0, 0, 1) {
		out.Days = append(out.Days, day)
	}
	nothing := func() []money.Money { return slices.Repeat([]money.Money{f.zero}, len(out.Days)) }
	in, spent, missing := map[string][]money.Money{}, map[string][]money.Money{}, map[string]bool{}
	for _, side := range []struct {
		lookback.Side
		amounts map[string][]money.Money
	}{{lookback.In, in}, {lookback.Out, spent}} {
		if err := f.collectCourseSide(book, period, side.Side, by, len(out.Days), nothing, in, spent, side.amounts, missing); err != nil {
			return nil, err
		}
	}
	if len(in) == 0 {
		return nil, nil
	}
	return f.finishCourse(out, nothing, in, spent, missing)
}

func (f *facts) collectCourseSide(
	book *lookback.Book, period lookback.Period, side lookback.Side, by lookback.By,
	days int, nothing func() []money.Money, in, spent, amounts map[string][]money.Money, missing map[string]bool,
) error {
	return book.Visit(period, side, func(entry lookback.Entry) error {
		if entry.NoRate {
			amount, err := entry.OwnAmount()
			if err != nil {
				return err
			}
			missing[amount.Currency] = true
			return nil
		}
		idx := dateutil.DaysBetween(period.From, dateutil.CalendarDayUTC(entry.Transaction.Date))
		if idx < 0 || idx >= days {
			return nil
		}
		for _, line := range entry.Lines {
			amount := line.Value
			if entry.Kind == counted.Spent {
				var err error
				if amount, err = amount.NegChecked(); err != nil {
					return err
				}
			}
			parts := by(entry.Transaction, line)
			weights := make([]int64, len(parts))
			for i, part := range parts {
				weights[i] = part.Weight
			}
			shares, err := money.Allocate(amount.Amount, weights)
			if err != nil {
				return err
			}
			for i, share := range shares {
				key := parts[i].Key
				if !f.has(key) {
					key = ""
				}
				if in[key] == nil {
					in[key], spent[key] = nothing(), nothing()
				}
				sum, err := amounts[key][idx].Add(money.New(share, amount.Currency))
				if err != nil {
					return err
				}
				amounts[key][idx] = sum
			}
		}
		return nil
	})
}

func (f *facts) finishCourse(out *Course, nothing func() []money.Money, in, spent map[string][]money.Money, missing map[string]bool) (*Course, error) {
	var wrong error
	add := func(a, b money.Money) money.Money {
		sum, err := a.Add(b)
		wrong = errors.Join(wrong, err)
		return sum
	}
	less := func(a, b money.Money) money.Money {
		rest, err := a.Sub(b)
		wrong = errors.Join(wrong, err)
		return rest
	}
	out.Missing, out.Kept = slices.Sorted(maps.Keys(missing)), nothing()
	for _, id := range slices.SortedFunc(maps.Keys(in), f.byPlace) {
		part, came, went := CoursePart{In: nothing(), Out: nothing()}, f.zero, f.zero
		if id != "" {
			part.Who = f.who(id)
		}
		for i := range out.Days {
			came, went = add(came, in[id][i]), add(went, spent[id][i])
			left := less(came, went)
			switch {
			case !came.IsNegative() && !went.IsNegative():
				part.In[i], part.Out[i] = came, went
			case left.IsNegative():
				part.Out[i] = less(f.zero, left)
			default:
				part.In[i] = left
			}
			out.Kept[i] = add(out.Kept[i], left)
		}
		out.Parts = append(out.Parts, part)
	}
	if wrong != nil {
		return nil, fmt.Errorf("household: how the month went: %w", wrong)
	}
	return out, nil
}
