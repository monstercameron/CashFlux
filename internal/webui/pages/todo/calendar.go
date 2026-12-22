// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// calendar shows how many to-dos each day has, and the ones of the chosen day beside it.
func (p *todo) calendar(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Grid(ctx, widgets.GridOpts{Columns: 3, Gap: widgets.GapLG, Items: []widgets.GridItem{
		{Body: func(ctx context.Context) h.Node { return p.month(ctx, s) }},
		{Span: 2, Body: func(ctx context.Context) h.Node { return p.agenda(ctx, s) }},
	}})
}

// chosenDay is the day in the address, or today.
func (p *todo) chosenDay(t *rx.Track, s sheet) time.Time {
	if day, err := time.Parse(time.DateOnly, p.rc.Query(t, dayKey)); err == nil {
		return day
	}
	return s.Today
}

// month is the calendar. The address says which month and day it shows, and follows its buttons.
func (p *todo) month(ctx context.Context, s rx.Getter[sheet]) h.Node {
	shown, chosen := rx.New(""), rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		month, err := time.Parse(monthLayout, p.rc.Query(t, monthKey))
		if err != nil {
			month = s(t).Today.AddDate(0, 0, 1-s(t).Today.Day())
		}
		shown.Set(month.Format(time.DateOnly))
		chosen.Set(p.chosenDay(t, s(t)).Format(time.DateOnly))
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		month := shown.Get(t)[:len(monthLayout)]
		if month == s(rx.Untracked()).Today.Format(monthLayout) {
			month = ""
		}
		if month != p.rc.PeekQuery(monthKey) {
			p.put(monthKey, month)
		}
	})
	now := s(rx.Untracked())
	today, _ := a11y.ParseISO(now.Today.Format(time.DateOnly))
	return widgets.Calendar(ctx, widgets.CalendarOpts{
		Common: kit.Common{ID: "month", AriaLabel: kit.Msg("web.todo.calendar.label")}, Value: chosen, Month: shown, Today: &today,
		Monday: now.WeekStart == time.Monday, OnChange: func(day string) { p.put(dayKey, day) },
		FormatDate: func(ctx context.Context, date a11y.CalendarDate) kit.Text {
			day, _ := time.Parse(time.DateOnly, date.ISO())
			return kit.Lit(design.Day(ctx, day, now.Today))
		},
		// DayMeta would put the number into the name of the day as well, but it is read only once:
		// monstercameron/GoWebFrameWidgets#214.
		DayContent: func(ctx context.Context, date a11y.CalendarDate) h.Node {
			count := func(t *rx.Track) int {
				for _, day := range s(t).Days {
					if day.Date.Format(time.DateOnly) == date.ISO() {
						return len(day.Rows)
					}
				}
				return 0
			}
			return h.If(func(t *rx.Track) bool { return count(t) > 0 }, func(ctx context.Context) h.Node {
				// On a line of its own: beside the day, 1 and 1 would read as 11.
				return h.Div(widgets.Badge(ctx, widgets.BadgeOpts{Count: count}))
			})
		},
	})
}

// agenda is the list of the chosen day. When the calendar shows another month than that day's, it
// is everything due in the month.
func (p *todo) agenda(ctx context.Context, s rx.Getter[sheet]) h.Node {
	groups := func(t *rx.Track) []design.Group {
		shown := s(t)
		chosen := p.chosenDay(t, shown)
		oneDay := chosen.Format(monthLayout) == shown.Month.Format(monthLayout)
		var out []design.Group
		for _, day := range shown.Days {
			if oneDay && !day.Date.Equal(chosen) {
				continue
			}
			out = append(out, design.Group{
				ID: day.Date.Format(time.DateOnly), Title: i18n.T(ctx, "web.todo.fact.due", i18n.Str("day", design.Day(ctx, day.Date, shown.Today))),
				Count: len(day.Rows), Rows: p.rows(ctx, spot{sheet: shown, dated: true, rows: day.Rows}),
			})
		}
		return out
	}
	list := h.IfElse(func(t *rx.Track) bool { return len(groups(t)) == 0 },
		func(ctx context.Context) h.Node {
			oneDay := func(t *rx.Track) string {
				if p.chosenDay(t, s(t)).Format(monthLayout) == s(t).Month.Format(monthLayout) {
					return i18n.T(ctx, "web.todo.calendar.empty")
				}
				return i18n.T(ctx, "web.todo.calendar.emptyMonth")
			}
			return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Fn(oneDay), HeadingLevel: 2, Compact: true})
		},
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.todo.title"), Groups: groups})
		})
	if !s(rx.Untracked()).CanEdit {
		return list
	}
	label := kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.todo.add.day", i18n.Str("day", design.Day(ctx, p.chosenDay(t, s(t)), s(t).Today)))
	})
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return p.adder(ctx, label, label, "") },
		func(context.Context) h.Node { return list },
	}})
}
