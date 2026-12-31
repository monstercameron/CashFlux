// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"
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
// transactions of the chosen days.
func (p *ledger) calendar(ctx context.Context, s rx.Getter[sheet]) h.Node {
	sel := &daySelection{}
	return design.Beside(ctx, func(ctx context.Context) h.Node { return p.month(ctx, s, sel) }, func(ctx context.Context) h.Node { return p.dayList(ctx, s, sel) })
}

// follow returns the month and the day that the calendar stands on. The address says both, and follows the
// buttons for another month.
func (p *ledger) follow(ctx context.Context, s rx.Getter[sheet], sel *daySelection) (shown, chosen *rx.Signal[string]) {
	shown, chosen = rx.New(""), rx.New("")
	lastMonth := s(rx.Untracked()).calendar.Month.Format(monthLayout)
	rx.WatchSync(ctx, func(t *rx.Track) {
		month := s(t).calendar.Month.Format(time.DateOnly)
		shown.Set(month)
		if key := month[:len(monthLayout)]; key != lastMonth {
			lastMonth = key
			days := p.look(rx.Untracked()).days()
			if len(days) > 0 && !anyDayInMonth(days, key) {
				sel.clear()
				rx.AfterCommit(ctx, func() { p.put(dayKey, "") })
			}
		}
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		days := p.look(t).days()
		if len(days) == 0 {
			chosen.Set("")
			return
		}
		// Keep the widget's active Value if it is still chosen so focus does not jump when adding days.
		cur := chosen.Peek()
		if slices.ContainsFunc(days, func(d time.Time) bool { return d.Format(time.DateOnly) == cur }) {
			return
		}
		chosen.Set(days[0].Format(time.DateOnly))
	})
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if month := shown.Get(t)[:len(monthLayout)]; month != s(rx.Untracked()).calendar.Month.Format(monthLayout) {
			sel.clear()
			p.turnTo(month)
		}
	})
	return shown, chosen
}

// month is the calendar.
func (p *ledger) month(ctx context.Context, s rx.Getter[sheet], sel *daySelection) h.Node {
	shown, chosen := p.follow(ctx, s, sel)
	count := func(t *rx.Track, date a11y.CalendarDate) int { return sumOn(s(t).calendar.Days, date.ISO()).Count }
	isChosen := func(t *rx.Track, date a11y.CalendarDate) bool { return daySet(p.look(t).days())[date.ISO()] }
	// Capture runs before the gridcell's own Enter/Space handler calls OnChange.
	note := func(e h.Event) {
		sel.setModifiers(pressModifiers{ctrl: e.CtrlKey() || e.MetaKey(), shift: e.ShiftKey()})
	}
	o := widgets.CalendarOpts{
		Common: kit.Common{ID: "month", AriaLabel: kit.Msg("web.transactions.cal.label")}, Value: chosen, Month: shown,
		WeekStart: new(s(rx.Untracked()).calendar.WeekStart),
		OnChange: func(iso string) {
			day, err := time.Parse(time.DateOnly, iso)
			if err != nil {
				return
			}
			next, anchor := pressDays(p.look(rx.Untracked()).days(), sel.getAnchor(), day, sel.takeModifiers())
			sel.setAnchor(anchor)
			p.put(dayKey, formatDays(next))
		},
		FormatDate: func(ctx context.Context, date a11y.CalendarDate) kit.Text {
			day, _ := time.Parse(time.DateOnly, date.ISO())
			return kit.Lit(design.DateText(day, design.DayAndWeek))
		},
		// A cell has no room for an amount of any size: it shows how many there are, its name says what
		// they came to, and so does the list of the day.
		DayMetaFn: func(t *rx.Track, date a11y.CalendarDate) widgets.CalendarDayMeta {
			day := sumOn(s(t).calendar.Days, date.ISO())
			label := i18n.T(ctx, "web.transactions.cal.quiet")
			if day.Count > 0 {
				label = design.Plural(ctx, "web.transactions.cal.sum", day.Count, i18n.Str("amount", design.FullAmount(day.Total.Amount)))
				if len(day.Total.Missing) > 0 {
					label += ", " + i18n.T(ctx, "web.total.missing", i18n.Str("currencies", design.Listed(ctx, day.Total.Missing)))
				}
			}
			if isChosen(t, date) {
				label = i18n.T(ctx, "web.transactions.cal.chosen", i18n.Str("label", label))
			}
			return widgets.CalendarDayMeta{Label: kit.Lit(label)}
		},
		DayContent: func(_ context.Context, date a11y.CalendarDate) h.Node {
			return h.Fragment(
				h.If(func(t *rx.Track) bool { return isChosen(t, date) }, func(context.Context) h.Node {
					return h.Span(h.Data(design.ChosenDayAttr, "true"), h.Aria("hidden", "true"))
				}),
				h.If(func(t *rx.Track) bool { return count(t, date) > 0 }, func(ctx context.Context) h.Node {
					// It has a line of its own: beside the number of the day, 1 and 4 would read as 14.
					return h.Div(widgets.Badge(ctx, widgets.BadgeOpts{Count: func(t *rx.Track) int { return count(t, date) }}))
				}),
			)
		},
		WeekContent: func(ctx context.Context, first a11y.CalendarDate) h.Node {
			return p.weekCell(ctx, s, first.ISO())
		},
	}
	cal := design.ByDay(func(t *rx.Track) time.Time { return s(t).Today }, func(ctx context.Context, today time.Time) h.Node {
		o := o
		date, _ := a11y.ParseISO(today.Format(time.DateOnly))
		o.Today = &date
		return widgets.Calendar(ctx, o)
	})
	return h.Div(
		h.Data(design.CalendarDaysAttr, "true"),
		h.BindAttr("data-"+design.CalendarNoHeadAttr, func(t *rx.Track) string {
			cur := s(t)
			kind := cur.look.view().Time.Kind
			if !cur.Empty && (kind == transactions.ThisMonth || kind == transactions.Month) {
				return "true"
			}
			return ""
		}),
		h.On("pointerdown", note, h.Capture()),
		h.On("keydown", note, h.Capture()),
		cal,
		h.P(h.Data(design.CalendarHelpAttr, "true"), kit.Msg("web.transactions.cal.hint").Node(ctx)),
	)
}

// weekCell renders a week's net total with income/spending tone and explicit +/− sign so positive
// and negative weeks stand apart at a glance.
func (p *ledger) weekCell(ctx context.Context, s rx.Getter[sheet], iso string) h.Node {
	type weekView struct {
		sum   transactions.DaySum
		phone bool
	}
	state := func(t *rx.Track) weekView {
		return weekView{sum: sumOn(s(t).calendar.Weeks, iso), phone: p.phone(t)}
	}
	return h.Key(func(t *rx.Track) string {
		v := state(t)
		return weekText(ctx, v.sum, v.phone)
	}, func(ctx context.Context, text string) h.Node {
		v := state(rx.Untracked())
		if v.sum.Count == 0 {
			return h.T(text)
		}
		tone := design.Plain
		switch {
		case v.sum.Total.Amount.IsPositive():
			tone = design.Good
		case v.sum.Total.Amount.IsNegative():
			tone = design.Bad
		}
		fig := design.Amount(ctx, design.AmountOpts{Value: v.sum.Total.Amount, Signed: true, Whole: true, Tone: tone})
		if before, after, ok := strings.Cut(text, weekAmountText(v.sum)); ok {
			return h.Span(h.T(before), fig, h.T(after))
		}
		return fig
	})
}

func weekAmountText(week transactions.DaySum) string {
	amount := design.Whole(week.Total.Amount)
	if week.Total.Amount.IsPositive() {
		amount = "+" + amount
	}
	return amount
}

// weekText says what a week came to. Its column is called Week, so only a phone names it again.
func weekText(ctx context.Context, week transactions.DaySum, phone bool) string {
	if week.Count == 0 {
		return i18n.T(ctx, "web.transactions.cal.quiet")
	}
	amount := weekAmountText(week)
	if len(week.Total.Missing) > 0 {
		amount += " " + i18n.T(ctx, "web.transactions.strip.without", i18n.Str("currencies", design.Listed(ctx, week.Total.Missing)))
	}
	if !phone {
		return amount
	}
	return i18n.T(ctx, "web.transactions.cal.week", i18n.Str("amount", amount))
}

// sumOn is what the day came to, or the week that begins with it; empty without a transaction.
func sumOn(days []transactions.DaySum, date string) transactions.DaySum {
	i := slices.IndexFunc(days, func(d transactions.DaySum) bool { return d.Day.Format(time.DateOnly) == date })
	if i < 0 {
		return transactions.DaySum{}
	}
	return days[i]
}

// anyDayInMonth reports whether at least one day falls in the given YYYY-MM month.
func anyDayInMonth(days []time.Time, month string) bool {
	return slices.ContainsFunc(days, func(d time.Time) bool { return d.Format(monthLayout) == month })
}

// turnTo shows another month, written as the address writes it.
func (p *ledger) turnTo(month string) {
	keepDay := anyDayInMonth(p.look(rx.Untracked()).days(), month)
	if month == p.today(rx.Untracked()).Format(monthLayout) {
		month = ""
	}
	drop := slices.Clone(timeKeys)
	if !keepDay {
		drop = append(drop, dayKey)
	}
	words := without(drop...)
	words[monthKey] = month
	p.show(words)
}

// dayList is what happened on the chosen day or days.
func (p *ledger) dayList(ctx context.Context, s rx.Getter[sheet], sel *daySelection) h.Node {
	type shape struct {
		key  string
		many bool
		none bool
	}
	now := func(t *rx.Track) shape {
		s := s(t)
		days := s.look.days()
		return shape{key: formatDays(days), many: len(days) > 1, none: len(s.calendar.Chosen) == 0}
	}
	return h.Key(now, func(ctx context.Context, now shape) h.Node {
		days := parseDays([]string{now.key})
		clear := widgets.Action{
			ID: "clear-days", Label: kit.Msg("web.transactions.cal.clear"), Variant: kit.Outline,
			OnClick: func() { sel.clear(); p.put(dayKey, "") },
		}
		switch {
		case len(days) == 0:
			return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.transactions.cal.pick"), Compact: true, HeadingLevel: 2})
		case now.none && !now.many:
			return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.transactions.cal.none"), Compact: true, HeadingLevel: 2})
		case now.none:
			return design.EmptyState(ctx, widgets.EmptyOpts{
				Title:   kit.Lit(chosenDayTitle(ctx, days, s(rx.Untracked()).Today)),
				Text:    kit.Msg("web.transactions.cal.noneMany"),
				Actions: []widgets.Action{clear},
				Compact: true, HeadingLevel: 2,
			})
		case !now.many:
			day := days[0]
			title := i18n.T(ctx, "web.transactions.cal.day", i18n.Str("day", design.DayStarts(ctx, day, s(rx.Untracked()).Today)))
			return design.Rows(ctx, design.RowsOpts{
				Title: kit.Lit(title),
				Total: func(t *rx.Track) *kernel.Total {
					total := s(t).calendar.ChosenTotal
					return &total
				},
				Rows: func(t *rx.Track) []design.Row { return p.rows(ctx, s(t), s(t).calendar.Chosen) },
			})
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			// Above the list, which may be long.
			func(ctx context.Context) h.Node {
				return h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: clear.ID}, Label: clear.Label, Variant: clear.Variant, OnClick: clear.OnClick,
				}))
			},
			func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{
					Title: kit.Lit(chosenDayTitle(ctx, days, s(rx.Untracked()).Today)),
					Total: func(t *rx.Track) *kernel.Total {
						total := s(t).calendar.ChosenTotal
						return &total
					},
					Groups: func(t *rx.Track) []design.Group { return p.dayGroups(ctx, s(t)) },
				})
			},
		}})
	})
}

// dayGroups arranges the chosen transactions by day, newest first, omitting days without any.
func (p *ledger) dayGroups(ctx context.Context, s sheet) []design.Group {
	sums := s.calendar.ChosenDays
	byDay := make(map[string][]transactions.Row, len(sums))
	for _, row := range s.calendar.Chosen {
		iso := row.Day.Format(time.DateOnly)
		byDay[iso] = append(byDay[iso], row)
	}
	out := make([]design.Group, 0, len(sums))
	for i := range sums {
		iso := sums[i].Day.Format(time.DateOnly)
		rows := byDay[iso]
		if len(rows) == 0 {
			continue
		}
		out = append(out, design.Group{
			ID:    iso,
			Title: design.DayStarts(ctx, sums[i].Day, s.Today),
			Total: &sums[i].Total,
			Rows:  p.rows(ctx, s, rows),
		})
	}
	return out
}
