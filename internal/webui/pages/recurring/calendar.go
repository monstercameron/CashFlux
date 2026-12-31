// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// monthLayout is how the address writes a month.
const monthLayout = "2006-01"

// calendar shows how many bills each day has, and the ones of the chosen day beside it.
func (p *page) calendar(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return says(ctx, func(t *rx.Track) []design.Sentence { return stillAhead(ctx, s(t)) })
		},
		func(ctx context.Context) h.Node {
			return design.Beside(ctx, func(ctx context.Context) h.Node { return p.month(ctx, s) }, func(ctx context.Context) h.Node { return p.agenda(ctx, s) })
		},
	}})
}

// stillAhead is what is left to pay and to come in the month. A month that is over has neither.
func stillAhead(ctx context.Context, s sheet) []design.Sentence {
	a := s.Agenda
	missing := missingList(ctx, a.ToPay.Missing, a.ToCome.Missing)
	if a.ToPay.Amount.IsZero() && a.ToCome.Amount.IsZero() {
		if missing != "" {
			return []design.Sentence{design.Say("web.recurring.calendar.missing", design.Word("currencies", missing))}
		}
		if a.To.Before(s.Today) || len(a.Dues) == 0 {
			return nil
		}
		if a.OutsideCashCount > 0 {
			return []design.Sentence{design.SayCount("web.recurring.calendar.cardsOnly", a.OutsideCashCount, design.Word("month", design.Month(a.From)))}
		}
		return []design.Sentence{design.Say("web.recurring.calendar.paid", design.Word("month", design.Month(a.From)))}
	}
	key := "web.recurring.calendar.says"
	switch {
	case a.ToCome.Amount.IsZero():
		key = "web.recurring.calendar.pays"
	case a.ToPay.Amount.IsZero():
		key = "web.recurring.calendar.comes"
	}
	out := []design.Sentence{design.Say(key,
		design.Figure("pay", design.AmountText(a.ToPay.Amount), design.Plain), design.Figure("come", design.AmountText(a.ToCome.Amount), design.Plain),
		design.Word("month", design.Month(a.From)))}
	if missing != "" {
		out = append(out, design.Say("web.recurring.calendar.missing", design.Word("currencies", missing)))
	}
	return out
}

// chosenDay is the day in the address, or today.
func (p *page) chosenDay(t *rx.Track, s sheet) time.Time {
	if day, err := time.Parse(time.DateOnly, p.rc.Query(t, dayKey)); err == nil && kernel.CheckDay("", day) == nil {
		if s.Today.IsZero() || !day.After(s.Today.AddDate(0, 0, maxCalendarAheadDays)) {
			return day
		}
	}
	return s.Today
}

// month is the calendar. The address says which month and day it shows, and follows its buttons.
func (p *page) month(ctx context.Context, s rx.Getter[sheet]) h.Node {
	shown, chosen := rx.New(""), rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		shown.Set(p.look(t).days.From.Format(time.DateOnly))
		chosen.Set(p.chosenDay(t, s(t)).Format(time.DateOnly))
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		raw := shown.Get(t)
		if len(raw) < len(monthLayout) {
			return
		}
		month := raw[:len(monthLayout)]
		today := design.Use(ctx).Today(rx.Untracked())
		if !today.IsZero() {
			if maxMonth := latestCalendarMonth(today); month > maxMonth.Format(monthLayout) {
				shown.Set(maxMonth.Format(time.DateOnly))
				return
			}
		}
		day := p.rc.PeekQuery(dayKey)
		if month == today.Format(monthLayout) && (day == "" || strings.HasPrefix(day, month)) {
			month = ""
		}
		if month != p.rc.PeekQuery(monthKey) && p.rc.PeekQuery(viewKey) == calendarView {
			p.show(map[string]string{monthKey: month})
		}
	})
	now := s(rx.Untracked())
	ws := now.WeekStart
	grid := design.ReadBy(ctx, func(t *rx.Track) recurring.View {
		cur := s(t)
		v := cur.look.view()
		from := cur.Agenda.From
		if from.IsZero() {
			from = cur.look.days.From
		}
		if !from.IsZero() {
			offset := (int(from.Weekday()) - int(cur.WeekStart) + 7) % 7
			v.From = from.AddDate(0, 0, -offset)
			v.To = v.From.AddDate(0, 0, 41)
			if !cur.Today.IsZero() {
				if latest := cur.Today.AddDate(0, 0, maxCalendarAheadDays); v.To.After(latest) {
					v.To = latest
				}
			}
			if v.To.Before(v.From) {
				v.From, v.To = cur.Agenda.From, cur.Agenda.To
			}
		}
		v.SkipGroups = true
		v.SkipReview = true
		return v
	}, func(ctx context.Context, v recurring.View) (recurring.Agenda, error) {
		out, err := p.area.Page(ctx, v)
		return out.Agenda, err
	})
	return design.ByDay(func(t *rx.Track) time.Time { return s(t).Today }, func(ctx context.Context, today time.Time) h.Node {
		return p.monthOn(ctx, s, monthState{today: today, weekStart: ws, shown: shown, chosen: chosen, grid: grid})
	})
}

// monthState is what the calendar keeps when a new day begins and it is drawn anew.
type monthState struct {
	today         time.Time
	weekStart     time.Weekday
	shown, chosen *rx.Signal[string]
	grid          *design.Data[recurring.Agenda]
}

func (p *page) monthOn(ctx context.Context, s rx.Getter[sheet], m monthState) h.Node {
	today, _ := a11y.ParseISO(m.today.Format(time.DateOnly))
	return widgets.Calendar(ctx, widgets.CalendarOpts{
		Common: kit.Common{ID: "month", AriaLabel: kit.Msg("web.recurring.view.calendar")}, Value: m.chosen, Month: m.shown, Today: &today, WeekStart: &m.weekStart,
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
		// DayMeta would put the number into the name of the day as well, but it is read only once:
		// monstercameron/GoWebFrameWidgets#214.
		DayContent: func(ctx context.Context, date a11y.CalendarDate) h.Node {
			count := func(t *rx.Track) int {
				day, _ := time.Parse(time.DateOnly, date.ISO())
				if g, ok := m.grid.Get(t); ok && len(g.ByDay) > 0 {
					return len(agendaDuesOn(g, day))
				}
				return len(duesOn(s(t), day))
			}
			return h.If(func(t *rx.Track) bool { return count(t) > 0 }, func(ctx context.Context) h.Node {
				// Beside the number of the day, 1 with 4 bills would read as 14.
				return widgets.Stack(ctx, widgets.StackOpts{AlignItems: widgets.AlignItemsCenter, Items: []func(context.Context) h.Node{
					func(ctx context.Context) h.Node { return widgets.Badge(ctx, widgets.BadgeOpts{Count: count}) },
				}})
			})
		},
	})
}

// duesOn are the due dates of one day.
func duesOn(s sheet, day time.Time) []recurring.Due { return agendaDuesOn(s.Agenda, day) }

func agendaDuesOn(a recurring.Agenda, day time.Time) []recurring.Due {
	for _, d := range a.ByDay {
		if d.Day.Equal(day) {
			return d.Dues
		}
	}
	return nil
}

// agenda is the list of the chosen day. When the calendar shows another month than that day's, it
// is everything due in the month.
func (p *page) agenda(ctx context.Context, s rx.Getter[sheet]) h.Node {
	oneDay := func(t *rx.Track) bool {
		return p.chosenDay(t, s(t)).Format(monthLayout) == s(t).Agenda.From.Format(monthLayout)
	}
	groups := func(t *rx.Track) []design.Group {
		now := s(t)
		dues := now.Agenda.Dues
		if oneDay(t) {
			dues = duesOn(now, p.chosenDay(t, now))
		}
		return p.byDay(ctx, now, dues)
	}
	return h.IfElse(func(t *rx.Track) bool { return len(groups(t)) == 0 },
		func(ctx context.Context) h.Node {
			title := func(t *rx.Track) string {
				if oneDay(t) {
					day, today := p.chosenDay(t, s(t)), s(t).Today
					return i18n.T(ctx, design.Passed("web.recurring.calendar.none", day, today), i18n.Str("day", design.Day(ctx, day, today)))
				}
				return i18n.T(ctx, "web.recurring.calendar.empty", i18n.Str("month", design.Month(s(t).Agenda.From)))
			}
			return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Fn(title), HeadingLevel: 2, Compact: true})
		},
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.recurring.title"), Groups: groups})
		})
}

// byDay puts due dates, which come in the order of their days, under a heading for each day.
func (p *page) byDay(ctx context.Context, s sheet, dues []recurring.Due) []design.Group {
	var out []design.Group
	rows := p.dues(ctx, s, dues)
	for i, due := range dues {
		id := due.Day.Format(time.DateOnly)
		if len(out) == 0 || out[len(out)-1].ID != id {
			title := "web.recurring.fact.day"
			if due.Day.Before(s.Today) {
				title = "web.recurring.fact.late" // what is paid stands under it too, so nothing is "due since"
			}
			out = append(out, design.Group{ID: id, Title: i18n.T(ctx, title, i18n.Str("day", design.Day(ctx, due.Day, s.Today)))})
		}
		group := &out[len(out)-1]
		group.Rows = append(group.Rows, rows[i])
	}
	return out
}
