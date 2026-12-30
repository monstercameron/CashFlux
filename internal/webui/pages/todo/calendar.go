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

// calendar shows how many to-dos each day has, and beside it what is due in the month, or on the day
// a person chose.
func (p *todo) calendar(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return design.Beside(ctx, func(ctx context.Context) h.Node { return p.month(ctx, s) }, func(ctx context.Context) h.Node { return p.agenda(ctx, s) })
}

// chosenDay is the day in the address, or zero for the whole month.
func (p *todo) chosenDay(t *rx.Track) time.Time {
	day, _ := time.Parse(time.DateOnly, p.rc.Query(t, dayKey))
	return day
}

// addsFor is the day a new to-do in the calendar gets: the chosen one, or today.
func (p *todo) addsFor(t *rx.Track, s sheet) time.Time {
	if day := p.chosenDay(t); !day.IsZero() {
		return day
	}
	return s.Today
}

// oneDay says that the list is the one of the chosen day. When the calendar has moved on to another
// month, the list goes along and is that whole month.
func (p *todo) oneDay(t *rx.Track, s sheet) bool {
	return p.chosenDay(t).Format(monthLayout) == s.Month.Format(monthLayout)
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
		chosen.Set(p.rc.Query(t, dayKey))
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		month := shown.Get(t)[:len(monthLayout)]
		if month == s(rx.Untracked()).Today.Format(monthLayout) {
			month = ""
		}
		if month != p.rc.PeekQuery(monthKey) {
			design.SetWord(p.rc, monthKey, month)
		}
	})
	countsByDay := rx.NewMemo(ctx, func(t *rx.Track) *map[string]int {
		days := s(t).Days
		out := make(map[string]int, len(days))
		for _, day := range days {
			out[day.Date.Format(time.DateOnly)] = len(day.Rows)
		}
		return &out
	})
	count := func(t *rx.Track, date a11y.CalendarDate) int {
		return (*countsByDay.Get(t))[date.ISO()]
	}
	return design.ByDay(func(t *rx.Track) time.Time { return s(t).Today }, func(ctx context.Context, today time.Time) h.Node {
		return p.monthOn(ctx, monthState{today: today, weekStart: s(rx.Untracked()).WeekStart, shown: shown, chosen: chosen, count: count})
	})
}

// monthState is what the calendar keeps when a new day begins and it is drawn anew.
type monthState struct {
	today         time.Time
	weekStart     time.Weekday
	shown, chosen *rx.Signal[string]
	count         func(t *rx.Track, date a11y.CalendarDate) int
}

func (p *todo) monthOn(ctx context.Context, m monthState) h.Node {
	today, _ := a11y.ParseISO(m.today.Format(time.DateOnly))
	return widgets.Calendar(ctx, widgets.CalendarOpts{
		Common: kit.Common{ID: "month", AriaLabel: kit.Msg("web.todo.calendar.label")}, Value: m.chosen, Month: m.shown, Today: &today,
		WeekStart: &m.weekStart,
		OnChange: func(day string) {
			month := ""
			if len(day) >= len(monthLayout) {
				month = day[:len(monthLayout)]
				if month == m.today.Format(monthLayout) {
					month = ""
				}
			}
			p.show(map[string]string{dayKey: day, monthKey: month})
		},
		FormatDate: func(ctx context.Context, date a11y.CalendarDate) kit.Text {
			day, _ := time.Parse(time.DateOnly, date.ISO())
			if day.Equal(m.today) {
				return kit.Lit(design.DaySaid(day, design.DayFull))
			}
			return kit.Lit(design.DayAlone(ctx, day, m.today))
		},
		// Only the words: with a Count, the calendar would speak of events.
		DayMetaFn: func(t *rx.Track, date a11y.CalendarDate) widgets.CalendarDayMeta {
			if n := m.count(t, date); n > 0 {
				return widgets.CalendarDayMeta{Label: kit.Lit(design.Plural(ctx, "web.todo.calendar.count", n))}
			}
			return widgets.CalendarDayMeta{}
		},
		DayContent: func(ctx context.Context, date a11y.CalendarDate) h.Node {
			due := func(t *rx.Track) int { return m.count(t, date) }
			return h.If(func(t *rx.Track) bool { return due(t) > 0 }, func(ctx context.Context) h.Node {
				// On a line of its own: beside the day, 1 and 1 would read as 11.
				return h.Div(widgets.Badge(ctx, widgets.BadgeOpts{Count: due}))
			})
		},
	})
}

// agenda is what is due in the month, day by day, or on the chosen day with the way back to the month.
func (p *todo) agenda(ctx context.Context, s rx.Getter[sheet]) h.Node {
	month := widgets.Action{ID: "back-month", Label: kit.Msg("web.todo.calendar.month"), Variant: kit.Ghost, OnClick: func() { design.SetWord(p.rc, dayKey, "") }}
	groups := func(t *rx.Track) []design.Group {
		shown := s(t)
		oneDay := p.oneDay(t, shown)
		var out []design.Group
		for _, day := range shown.Days {
			if oneDay {
				if !day.Date.Equal(p.chosenDay(t)) {
					continue
				}
			} else if day.Date.Year() != shown.Month.Year() || day.Date.Month() != shown.Month.Month() {
				continue
			}
			group := design.Group{
				ID: day.Date.Format(time.DateOnly), Title: i18n.T(ctx, design.Passed("web.todo.fact.due", day.Date, shown.Today), i18n.Str("day", design.Day(ctx, day.Date, shown.Today))),
				Count: len(day.Rows), Rows: p.rows(ctx, spot{sheet: shown, dated: true, rows: day.Rows}),
			}
			if oneDay {
				group.Action = &month
			}
			out = append(out, group)
		}
		return out
	}
	list := h.IfElse(func(t *rx.Track) bool { return len(groups(t)) == 0 },
		func(ctx context.Context) h.Node {
			return h.Key(func(t *rx.Track) bool { return p.oneDay(t, s(t)) }, func(ctx context.Context, oneDay bool) h.Node {
				o := widgets.EmptyOpts{Title: kit.Msg("web.todo.calendar.emptyMonth"), HeadingLevel: 2, Compact: true}
				if oneDay {
					o.Title, o.Actions = kit.Msg("web.todo.calendar.empty"), []widgets.Action{month}
				}
				return design.EmptyState(ctx, o)
			})
		},
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.todo.title"), Limit: atFirst, Groups: groups})
		})
	if !s(rx.Untracked()).CanEdit {
		return list
	}
	label := kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.todo.add.day", i18n.Str("day", design.Day(ctx, p.addsFor(t, s(t)), s(t).Today)))
	})
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return p.adder(ctx, label, label, "") },
		func(context.Context) h.Node { return list },
	}})
}
