// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/calendargrid"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// MonthGridOpts parameterises MonthGrid. Dates are written as YYYY-MM-DD.
type MonthGridOpts struct {
	kit.Common
	Label     kit.Text
	Month     rx.Getter[string] // any day of the month to show
	WeekStart time.Weekday
	Today     string // rings that day; empty for none
	Selected  *rx.Signal[string]
	// Weekday and DayName are the short column heading and the full spoken date.
	Weekday func(time.Weekday) string
	DayName func(time.Time) string
	// Day draws what goes under the day's number, and Week the summary of the
	// seven days given, which include days of the neighbouring months.
	Day       func(ctx context.Context, day time.Time) h.Node
	Week      func(ctx context.Context, days []time.Time) h.Node
	WeekLabel kit.Text // heading of the summary column
	OnPick    func(date string)
}

var (
	monthGrid = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; min-width: 0; font-family: var(--fw-font-body); border-top: var(--fw-line-subtle)"))
	}}
	// The summary is an eighth column. On phones there is no room for one, so it
	// becomes a line under its week.
	monthRow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)) minmax(0, 1.4fr); border-bottom: var(--fw-line-subtle)"),
			css.Media(ds.BelowMD, css.Decls("grid-template-columns: repeat(7, minmax(0, 1fr))")))
	}}
	monthHead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: var(--fw-space-2xs); text-align: center; color: var(--fw-muted); font-size: var(--fw-text-xs)"),
			css.AttrSel(`[data-week="true"]`, css.Media(ds.BelowMD, css.Decls("display: none"))))
	}}
	monthCell = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0"))
	}}
	monthDay = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; align-items: center; gap: var(--fw-space-2xs); box-sizing: border-box; width: 100%; height: 100%; min-height: var(--fw-touch-target); padding: var(--fw-space-2xs); border: var(--fw-line-clear); border-radius: var(--fw-radius-md); background: transparent; color: var(--fw-fg); font: inherit; font-size: var(--fw-text-md); cursor: pointer"),
			css.Hover(css.Decls("background: var(--fw-subtle-hover)")),
			css.AttrSel(`[aria-current="date"]`, css.Decls("border: var(--fw-line-default)")),
			css.AttrSel(`[aria-pressed="true"]`, css.Decls("background: var(--fw-accent-tint); border: var(--fw-line-focus)")),
			css.AttrSel(`[data-outside="true"]`, css.Decls("color: var(--fw-muted)")),
			ds.FocusRing)
	}}
	monthWeek = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; padding: var(--fw-space-xs); font-size: var(--fw-text-sm); color: var(--fw-fg-soft)"),
			css.Media(ds.BelowMD, css.Decls("grid-column: 1 / -1")))
	}}
)

// MonthGrid shows a month as weeks of days, with a summary beside each week, such
// as what came in and went out. On phones the summary moves under its week. One
// day takes Tab focus and the arrow keys, Home and End move between days.
//
// Stands in for monstercameron/GoWebFrameWidgets#189.
func MonthGrid(ctx context.Context, o MonthGridOpts) h.Node {
	selected := o.Selected
	if selected == nil {
		selected = rx.New("")
	}
	id := o.ElementID(ctx, "monthgrid")
	grid := &h.ElRef{}
	month := rx.NewMemo(ctx, func(t *rx.Track) string {
		if o.Month == nil {
			return ""
		}
		return o.Month(t)
	})
	items := []h.Item{monthGrid.Sheet(), h.ID(id), h.Role("table"), h.Ref(grid), o.Label.Attr(ctx, "aria-label"),
		h.Delegate("keydown", "[data-day]", func(e h.Event) {
			from, err := time.Parse(time.DateOnly, e.Data("day"))
			if err != nil {
				return
			}
			to, ok := moveDay(from, e.Key(), o.WeekStart)
			if !ok {
				return
			}
			e.PreventDefault()
			// A day outside the weeks on show is not there to move to.
			if el := grid.Find(`[data-day="` + to.Format(time.DateOnly) + `"]`); el != nil {
				el.Focus()
			}
		})}
	items = append(items, o.Attrs...)
	head := []h.Item{monthRow.Sheet(), h.Role("row")}
	for _, d := range calendargrid.WeekdayOrder(o.WeekStart) {
		name := d.String()[:3]
		if o.Weekday != nil {
			name = o.Weekday(d)
		}
		head = append(head, h.Span(monthHead.Sheet(), h.Role("columnheader"), h.T(name)))
	}
	if o.Week != nil {
		head = append(head, h.Span(monthHead.Sheet(), h.Role("columnheader"), h.Data("week", "true"), o.WeekLabel.Node(ctx)))
	}
	items = append(items, h.Div(head...), h.Key(month.Get, func(ctx context.Context, month string) h.Node {
		return monthWeeks(ctx, o, id, selected, month)
	}))
	return h.Div(items...)
}

func monthWeeks(ctx context.Context, o MonthGridOpts, id string, selected *rx.Signal[string], month string) h.Node {
	anchor, err := time.Parse(time.DateOnly, month)
	if err != nil {
		return h.None()
	}
	today, _ := time.Parse(time.DateOnly, o.Today) // the zero time rings no day
	tabStop := func(t *rx.Track) string {
		for _, s := range []string{selected.Get(t), o.Today} {
			if d, err := time.Parse(time.DateOnly, s); err == nil && d.Year() == anchor.Year() && d.Month() == anchor.Month() {
				return s
			}
		}
		return time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	var rows []h.Item
	for _, week := range calendargrid.Month(anchor, o.WeekStart, today) {
		row := []h.Item{monthRow.Sheet(), h.Role("row")}
		days := make([]time.Time, len(week))
		for i, d := range week {
			days[i] = d.Date
			row = append(row, h.Div(monthCell.Sheet(), h.Role("cell"), monthDayButton(ctx, o, id, selected, tabStop, d)))
		}
		if o.Week != nil {
			row = append(row, h.Div(monthWeek.Sheet(), h.Role("cell"), h.Data("week", "true"), o.Week(ctx, days)))
		}
		rows = append(rows, h.Div(row...))
	}
	return h.Fragment(rows...)
}

func monthDayButton(ctx context.Context, o MonthGridOpts, id string, selected *rx.Signal[string], tabStop rx.Getter[string], d calendargrid.Day) h.Node {
	date := d.Date.Format(time.DateOnly)
	name := d.Date.Format("Monday, 2 January 2006")
	if o.DayName != nil {
		name = o.DayName(d.Date)
	}
	items := []h.Item{monthDay.Sheet(), h.ID(id + "-" + date), h.Type("button"), h.Data("day", date),
		h.BindAttr("tabindex", func(t *rx.Track) string {
			if tabStop(t) == date {
				return "0"
			}
			return "-1"
		}),
		h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(selected.Get(t) == date) }),
		h.Click(func() {
			selected.Set(date)
			if o.OnPick != nil {
				o.OnPick(date)
			}
		}),
		// The full date is read in place of the bare number, before the content.
		h.Span(ds.SrOnly, h.T(name)), h.Span(h.Aria("hidden", "true"), h.T(strconv.Itoa(d.Date.Day())))}
	if d.IsToday {
		items = append(items, h.Aria("current", "date"))
	}
	if !d.InMonth {
		items = append(items, h.Data("outside", "true"))
	}
	if o.Day != nil {
		items = append(items, o.Day(ctx, d.Date))
	}
	return h.Button(items...)
}

// moveDay is the day a key moves to: arrows by a day or a week, Home and End to
// the ends of the week. It reports false for any other key.
func moveDay(from time.Time, key string, weekStart time.Weekday) (time.Time, bool) {
	inWeek := (int(from.Weekday()) - int(weekStart) + 7) % 7
	switch key {
	case "ArrowLeft":
		return from.AddDate(0, 0, -1), true
	case "ArrowRight":
		return from.AddDate(0, 0, 1), true
	case "ArrowUp":
		return from.AddDate(0, 0, -7), true
	case "ArrowDown":
		return from.AddDate(0, 0, 7), true
	case "Home":
		return from.AddDate(0, 0, -inWeek), true
	case "End":
		return from.AddDate(0, 0, 6-inWeek), true
	}
	return time.Time{}, false
}
