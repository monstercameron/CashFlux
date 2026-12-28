// SPDX-License-Identifier: MIT

package household

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// course adds up what came in and went out day by day, by the rule of flows, so that its last day has
// the figures of the whole period. It is nil when nothing did either.
func (f *facts) course(period lookback.Period) (*Course, error) {
	book, by, err := f.counting(period)
	if err != nil {
		return nil, err
	}
	out := &Course{}
	for day := period.From; !day.After(period.To); day = day.AddDate(0, 0, 1) {
		out.Days = append(out.Days, day)
	}
	nothing := func() []money.Money { return slices.Repeat([]money.Money{f.zero}, len(out.Days)) }
	in, spent, missing := map[string][]money.Money{}, map[string][]money.Money{}, map[string]bool{}
	for side, amounts := range map[lookback.Side]map[string][]money.Money{lookback.In: in, lookback.Out: spent} {
		if err := book.Visit(period, side, func(entry lookback.Entry) error {
			if entry.NoRate {
				missing[entry.Own.Currency] = true
				return nil
			}
			day := dateutil.DaysBetween(period.From, dateutil.CalendarDayUTC(entry.Transaction.Date))
			for _, line := range entry.Lines {
				parts, err := f.divide(entry, line, by)
				if err != nil {
					return err
				}
				for _, part := range parts {
					if in[part.Person] == nil {
						in[part.Person], spent[part.Person] = nothing(), nothing()
					}
					at := &amounts[part.Person][day]
					if *at, err = at.Add(money.New(part.Amount, f.zero.Currency)); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if len(in) == 0 {
		return nil, nil
	}
	return f.finishCourse(out, nothing, in, spent, missing)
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
