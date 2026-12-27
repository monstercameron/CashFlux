// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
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
	chosen := chosenDaySet(view.Days)
	if !f.filtered() && len(chosen) == 0 {
		key := month.from.Format(time.DateOnly) + "|" + b.today.Format(time.DateOnly)
		return kernel.Cached(b.r, "transactions.calendar", key, calendarDeps, cloneCalendar, func() (Calendar, error) {
			settings, err := kernel.Settings(b.r)
			if err != nil {
				return Calendar{}, err
			}
			accounts, err := kernel.List(b.r, kernel.Accounts)
			if err != nil {
				return Calendar{}, err
			}
			links, err := kernel.List(b.r, kernel.TxnLinks)
			if err != nil {
				return Calendar{}, err
			}
			own := &books{
				r: b.r, now: b.now, today: b.today, rates: kernelread.Rates(settings),
				accounts: accounts, account: index(accounts, func(a domain.Account) string { return a.ID }),
				links: links, entries: map[string]counted.Entry{},
			}
			cf, err := own.filterOf(view)
			if err != nil {
				return Calendar{}, err
			}
			return own.calendarMonth(cf, month)
		})
	}
	out, err := b.calendarMonth(f, month)
	if err != nil || len(chosen) == 0 {
		return out, err
	}
	hits, err := f.find(func(t time.Time) bool { return chosen[dateutil.CalendarDayUTC(t)] })
	if err != nil {
		return Calendar{}, err
	}
	if out.ChosenTotal, err = b.summed(hits); err != nil {
		return Calendar{}, err
	}
	if out.ChosenDays, err = b.daySums(hits, func(t time.Time) time.Time { return t }); err != nil {
		return Calendar{}, err
	}
	slices.Reverse(out.ChosenDays)
	chosenIDs := make([]string, len(hits))
	for i, h := range hits {
		chosenIDs[i] = h.ID
	}
	if err := b.prefetchRefs(chosenIDs); err != nil {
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

func (b *books) calendarMonth(f *filter, month days) (Calendar, error) {
	prefs, err := kernelread.Preferences(b.r)
	if err != nil {
		return Calendar{}, err
	}
	starts := prefs.WeekStartWeekday()
	gridStart := dateutil.WeekStart(month.from, starts)
	grid := days{from: gridStart, to: gridStart.AddDate(0, 0, 41)}
	hits, err := f.find(grid.has)
	if err != nil {
		return Calendar{}, err
	}
	out := Calendar{Month: month.from, WeekStart: starts}
	if out.Days, err = b.daySums(hits, func(t time.Time) time.Time { return t }); err != nil {
		return Calendar{}, err
	}
	out.Weeks, err = b.daySums(hits, func(t time.Time) time.Time { return dateutil.WeekStart(t, starts) })
	return out, err
}

// chosenDaySet normalizes requested calendar days, ignoring zero values and duplicates and keeping at most MaxCalendarDays.
func chosenDaySet(days []time.Time) map[time.Time]bool {
	out := make(map[time.Time]bool, min(len(days), MaxCalendarDays))
	for _, d := range days {
		if d.IsZero() {
			continue
		}
		day := dateutil.CalendarDayUTC(d)
		if out[day] {
			continue
		}
		out[day] = true
		if len(out) == MaxCalendarDays {
			break
		}
	}
	return out
}

// daySums adds hits up by the day that first gives for theirs, the first day first.
func (b *books) daySums(hits []hit, first func(time.Time) time.Time) ([]DaySum, error) {
	by := map[time.Time][]hit{}
	for _, h := range hits {
		on := first(dateutil.CalendarDayUTC(h.Date))
		by[on] = append(by[on], h)
	}
	var out []DaySum
	var err error
	for on, of := range by {
		sum := DaySum{Day: on, Count: len(of)}
		if sum.Total, err = b.summed(of); err != nil {
			return nil, err
		}
		if err := b.divide(&sum, of); err != nil {
			return nil, err
		}
		out = append(out, sum)
	}
	slices.SortFunc(out, func(x, y DaySum) int { return x.Day.Compare(y.Day) })
	return out, nil
}

// divide tells what was spent on a day from what came in in one pass without cloning hits.
func (b *books) divide(sum *DaySum, hits []hit) error {
	spent, came := b.summer(), b.summer()
	for _, h := range hits {
		switch h.entry.Kind {
		case counted.Spent:
			if err := b.addCounted(spent, h); err != nil {
				return err
			}
		case counted.Income:
			if err := b.addCounted(came, h); err != nil {
				return err
			}
		}
	}
	net := spent.total()
	sum.In = came.total()
	var err error
	if sum.Spent.Amount, err = net.Amount.NegChecked(); err != nil {
		return err
	}
	sum.Spent.Missing = net.Missing
	if net.Amount.IsPositive() {
		sum.Spent.Amount = money.Zero(net.Amount.Currency)
		sum.In.Amount, err = sum.In.Amount.Add(net.Amount)
	}
	return err
}
