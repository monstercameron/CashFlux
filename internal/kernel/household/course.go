// SPDX-License-Identifier: MIT

package household

import (
	"errors"
	"fmt"
	"maps"
	"slices"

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
	for i, day := range out.Days {
		for _, side := range []struct {
			lookback.Side
			amounts map[string][]money.Money
		}{{lookback.In, in}, {lookback.Out, spent}} {
			rows, err := book.Rows(lookback.Period{From: day, To: day}, side.Side, by)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				if row.NoRate != "" {
					missing[row.NoRate] = true
					continue
				}
				if in[row.Key] == nil {
					in[row.Key], spent[row.Key] = nothing(), nothing()
				}
				side.amounts[row.Key][i] = row.Amount
			}
		}
	}
	if len(in) == 0 {
		return nil, nil
	}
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
