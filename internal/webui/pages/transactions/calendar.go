// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// calendar shows how much went on on each day and what each week came to, and beside it the
// transactions of the chosen day.
func (p *ledger) calendar(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return design.Beside(ctx, func(ctx context.Context) h.Node { return p.month(ctx, s) }, func(ctx context.Context) h.Node { return p.dayList(ctx, s) })
}

// month is the calendar. The address says which month and day it shows, and follows its buttons.
func (p *ledger) month(ctx context.Context, s rx.Getter[sheet]) h.Node {
	shown, chosen := rx.New(""), rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := s(t)
		shown.Set(now.calendar.Month.Format(time.DateOnly))
		chosen.Set(now.look.values().Get(dayKey))
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if month := shown.Get(t)[:len(monthLayout)]; month != s(rx.Untracked()).calendar.Month.Format(monthLayout) {
			p.turnTo(month)
		}
	})
	now := s(rx.Untracked())
	today, _ := a11y.ParseISO(now.Today.Format(time.DateOnly))
	count := func(t *rx.Track, date a11y.CalendarDate) int { return sumOn(s(t).calendar.Days, date.ISO()).Count }
	return widgets.Calendar(ctx, widgets.CalendarOpts{
		Common: kit.Common{ID: "month", AriaLabel: kit.Msg("web.transactions.cal.label")}, Value: chosen, Month: shown, Today: &today,
		Monday: now.calendar.Monday, OnChange: func(day string) { p.put(dayKey, day) },
		FormatDate: func(ctx context.Context, date a11y.CalendarDate) kit.Text {
			day, _ := time.Parse(time.DateOnly, date.ISO())
			return kit.Lit(design.DateText(day, design.DayAndWeek))
		},
		// A cell has no room for an amount of any size: it shows how many there are, its name says what
		// they came to, and so does the list of the day.
		DayMetaFn: func(t *rx.Track, date a11y.CalendarDate) widgets.CalendarDayMeta {
			day := sumOn(s(t).calendar.Days, date.ISO())
			if day.Count == 0 {
				return widgets.CalendarDayMeta{Label: kit.Msg("web.transactions.cal.quiet")}
			}
			return widgets.CalendarDayMeta{Label: kit.Lit(plural(ctx, "web.transactions.cal.sum", day.Count, i18n.Str("amount", design.FullAmount(day.Total.Amount))))}
		},
		DayContent: func(_ context.Context, date a11y.CalendarDate) h.Node {
			return h.If(func(t *rx.Track) bool { return count(t, date) > 0 }, func(ctx context.Context) h.Node {
				// It has a line of its own: beside the number of the day, 1 and 4 would read as 14.
				return h.Div(widgets.Badge(ctx, widgets.BadgeOpts{Count: func(t *rx.Track) int { return count(t, date) }}))
			})
		},
		WeekContent: func(ctx context.Context, first a11y.CalendarDate) h.Node {
			return h.Text(func(t *rx.Track) string {
				week, key := sumOn(s(t).calendar.Weeks, first.ISO()), "web.transactions.cal.week"
				if week.Count == 0 {
					key = "web.transactions.cal.quiet"
				} else if !p.phone(t) {
					return design.Whole(week.Total.Amount) // the column is called Week
				}
				return i18n.T(ctx, key, i18n.Str("amount", design.Whole(week.Total.Amount)))
			})
		},
	})
}

// sumOn is what the day came to, or the week that begins with it; empty without a transaction.
func sumOn(days []transactions.DaySum, date string) transactions.DaySum {
	i := slices.IndexFunc(days, func(d transactions.DaySum) bool { return d.Day.Format(time.DateOnly) == date })
	if i < 0 {
		return transactions.DaySum{}
	}
	return days[i]
}

// turnTo shows another month, written as the address writes it.
func (p *ledger) turnTo(month string) {
	if month == p.today(rx.Untracked()).Format(monthLayout) {
		month = ""
	}
	words := without(append(slices.Clone(timeKeys), dayKey)...)
	words[monthKey] = month
	p.show(words)
}

// dayList is what happened on the chosen day.
func (p *ledger) dayList(ctx context.Context, s rx.Getter[sheet]) h.Node {
	type shape struct {
		day  time.Time
		none bool
	}
	now := func(t *rx.Track) shape { s := s(t); return shape{s.look.view().Day, len(s.calendar.Chosen) == 0} }
	return h.Key(now, func(ctx context.Context, now shape) h.Node {
		switch {
		case now.day.IsZero():
			return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.transactions.cal.pick"), Compact: true, HeadingLevel: 2})
		case now.none:
			return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.transactions.cal.none"), Compact: true, HeadingLevel: 2})
		}
		title := i18n.T(ctx, "web.transactions.cal.day", i18n.Str("day", design.Day(ctx, now.day, s(rx.Untracked()).Today)))
		return design.Rows(ctx, design.RowsOpts{
			Title: kit.Lit(capital(title)),
			Total: func(t *rx.Track) *kernel.Total {
				day := sumOn(s(t).calendar.Days, now.day.Format(time.DateOnly))
				return &day.Total
			},
			Rows: func(t *rx.Track) []design.Row { return p.rows(ctx, s(t), s(t).calendar.Chosen) },
		})
	})
}
