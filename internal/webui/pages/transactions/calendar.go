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

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// calendar shows what each day came to, and below it the transactions of the chosen day.
func (p *ledger) calendar(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return p.month(ctx, s) },
		func(ctx context.Context) h.Node { return p.dayList(ctx, s) },
	}})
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
	on := func(days []transactions.DaySum, date a11y.CalendarDate) transactions.DaySum {
		i := slices.IndexFunc(days, func(d transactions.DaySum) bool { return d.Day.Format(time.DateOnly) == date.ISO() })
		if i < 0 {
			return transactions.DaySum{}
		}
		return days[i]
	}
	return widgets.Calendar(ctx, widgets.CalendarOpts{
		Common: kit.Common{ID: "month", AriaLabel: kit.Msg("web.transactions.cal.label")}, Value: chosen, Month: shown, Today: &today,
		Monday: now.calendar.Monday, OnChange: func(day string) { p.put(dayKey, day) },
		FormatDate: func(ctx context.Context, date a11y.CalendarDate) kit.Text {
			day, _ := time.Parse(time.DateOnly, date.ISO())
			return kit.Lit(design.Day(ctx, day, now.Today))
		},
		DayContent: func(_ context.Context, date a11y.CalendarDate) h.Node {
			day := func(t *rx.Track) transactions.DaySum { return on(s(t).calendar.Days, date) }
			return h.If(func(t *rx.Track) bool { return day(t).Count > 0 }, func(ctx context.Context) h.Node {
				// It has a line of its own: beside the number of the day, 1 and $450 would read as 1450.
				return h.Div(h.IfElse(p.phone, func(ctx context.Context) h.Node {
					return widgets.Badge(ctx, widgets.BadgeOpts{Count: func(t *rx.Track) int { return day(t).Count }})
				}, func(context.Context) h.Node {
					return h.Text(func(t *rx.Track) string { return design.Whole(day(t).Total.Amount) })
				}))
			})
		},
		WeekContent: func(ctx context.Context, first a11y.CalendarDate) h.Node {
			return h.Text(func(t *rx.Track) string {
				week := on(s(t).calendar.Weeks, first)
				if week.Count == 0 {
					return i18n.T(ctx, "web.transactions.cal.quiet")
				}
				return design.Whole(week.Total.Amount)
			})
		},
	})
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
			return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.transactions.cal.pick"), Compact: true, HeadingLevel: 2})
		case now.none:
			return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.transactions.cal.none"), Compact: true, HeadingLevel: 2})
		}
		title := i18n.T(ctx, "web.transactions.cal.day", i18n.Str("day", design.Day(ctx, now.day, s(rx.Untracked()).Today)))
		return design.Rows(ctx, design.RowsOpts{Title: kit.Lit(capital(title)), Rows: func(t *rx.Track) []design.Row {
			return p.rows(ctx, s(t), s(t).calendar.Chosen)
		}})
	})
}
