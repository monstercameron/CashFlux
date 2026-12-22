// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func (s service) Calendar(ctx context.Context, view View) (Calendar, error) {
	return query(ctx, s, func(b *books) (Calendar, error) { return b.calendar(view) })
}

func (b *books) calendar(view View) (Calendar, error) {
	last := daysOf(view.Time, b.today).to
	if last.IsZero() {
		last = b.today
	}
	month := monthOf(last)
	f, err := b.filterOf(view)
	if err != nil {
		return Calendar{}, err
	}
	hits, err := f.find(month.has)
	if err != nil {
		return Calendar{}, err
	}
	prefs, err := kernelread.Preferences(b.r)
	if err != nil {
		return Calendar{}, err
	}
	starts := prefs.WeekStartWeekday()
	out := Calendar{Month: month.from, Monday: starts == time.Monday}
	if out.Days, err = b.daySums(hits, func(t time.Time) time.Time { return t }); err != nil {
		return Calendar{}, err
	}
	if out.Weeks, err = b.daySums(hits, func(t time.Time) time.Time { return dateutil.WeekStart(t, starts) }); err != nil {
		return Calendar{}, err
	}
	if view.Day.IsZero() {
		return out, nil
	}
	chosen := dateutil.CalendarDayUTC(view.Day)
	if hits, err = f.find(func(t time.Time) bool { return dateutil.CalendarDayUTC(t).Equal(chosen) }); err != nil {
		return Calendar{}, err
	}
	for _, h := range hits {
		row, err := b.row(h, f)
		if err != nil {
			return Calendar{}, err
		}
		out.Chosen = append(out.Chosen, row)
	}
	return out, nil
}

// daySums adds hits up by the day that first gives for theirs, the first day first.
func (b *books) daySums(hits []hit, first func(time.Time) time.Time) ([]DaySum, error) {
	by := map[time.Time][]hit{}
	for _, h := range hits {
		on := first(dateutil.CalendarDayUTC(h.Date))
		by[on] = append(by[on], h)
	}
	var out []DaySum
	for on, of := range by {
		total, err := b.summed(of)
		if err != nil {
			return nil, err
		}
		out = append(out, DaySum{Day: on, Count: len(of), Total: total})
	}
	slices.SortFunc(out, func(x, y DaySum) int { return x.Day.Compare(y.Day) })
	return out, nil
}
