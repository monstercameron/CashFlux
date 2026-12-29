// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// The words of the address that say which month or year a page shows.
const (
	monthKey = "month"
	yearKey  = "year"
)

// PeriodOpts parameterises Period and PeriodDays.
type PeriodOpts struct {
	// Today is the household's day, usually Runtime.Today, so that the name follows when a new day begins.
	Today rx.Getter[time.Time]
	// Years steps through years instead of months.
	Years bool
	// AsWideAsMonths is for years that stand where the page has its months otherwise: what is beside them, such as
	// the switch between the two, then stays under the pointer.
	AsWideAsMonths bool
	// AlwaysWritten is for a page where an address without a month or year means another time: stepping to the
	// current one writes it like any other.
	AlwaysWritten bool
}

// Days is what Period shows, for a query. Both days are included, as everywhere in the kernel.
type Days struct{ From, To time.Time }

// PeriodDays returns the first and last day of what Period shows. An address nobody can read is
// the current month, so that an old or mistyped link still shows something.
func PeriodDays(rc *router.Context, o PeriodOpts) rx.Getter[Days] {
	return func(t *rx.Track) Days {
		first := o.first(o.Today(t))
		if asked, ok := readDay(o.layout(), rc.Query(t, o.key())); ok {
			first = asked
		}
		return Days{From: first, To: o.step(first, 1).AddDate(0, 0, -1)}
	}
}

// readDay reads a day, month or year of the address. One in a year that the kernel refuses as mistyped cannot
// be read either: the page would show only that refusal.
func readDay(layout, text string) (time.Time, bool) {
	day, err := time.Parse(layout, text)
	return day, err == nil && !day.IsZero() && kernel.CheckDay("", day) == nil
}

func (o PeriodOpts) key() string {
	if o.Years {
		return yearKey
	}
	return monthKey
}

func (o PeriodOpts) layout() string {
	if o.Years {
		return "2006"
	}
	return "2006-01"
}

func (o PeriodOpts) first(day time.Time) time.Time {
	month := day.Month()
	if o.Years {
		month = time.January
	}
	return time.Date(day.Year(), month, 1, 0, 0, 0, 0, time.UTC)
}

func (o PeriodOpts) step(first time.Time, by int) time.Time {
	if o.Years {
		return first.AddDate(by, 0, 0)
	}
	return first.AddDate(0, by, 0)
}

var (
	// periodStyle frames the name and its arrows like the choices beside them. The frame is an outline, so
	// that it adds nothing to the height of the arrows.
	periodStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("box-sizing: border-box; display: inline-flex; align-items: center; justify-content: space-between; min-block-size: var(--fw-control-icon); max-width: 100%; outline: var(--fw-line-default); outline-offset: calc(-1 * var(--fw-border-width)); border-radius: var(--fw-radius-sm)"))
	}}
	// periodNameStyle is as wide as the longest month, so that the buttons stay under the pointer. With
	// large text on a phone it gives way, and the year goes below the month. A long month then reaches
	// into the space around both arrows alike, which stay buttons there.
	periodNameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("width: 9.5em; min-width: 0; margin-inline: calc(-1 * var(--fw-space-xs)); pointer-events: none; text-align: center; font-weight: var(--fw-weight-semibold)"))
	}}
	yearNameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("width: 4em; min-width: 0; text-align: center; font-weight: var(--fw-weight-semibold)"))
	}}
)

// Period is ‹ March 2026 ›, for the scope of a page. The address holds ?month=2026-03, or
// ?year=2026 with Years, and neither for the current one unless AlwaysWritten says so. The keys [ and ] step as well.
//
// The PeriodPicker of Widgets has a layout like this one, but its buttons move with the length of the
// month and it cuts a long one off: monstercameron/GoWebFrameWidgets#315.
func Period(ctx context.Context, rc *router.Context, o PeriodOpts) h.Node {
	days := PeriodDays(rc, o)
	step := func(by int) {
		to := o.step(days(rx.Untracked()).From, by)
		text := to.Format(o.layout())
		if !o.AlwaysWritten && to.Equal(o.first(o.Today(rx.Untracked()))) {
			text = ""
		}
		SetWord(rc, o.key(), text)
	}
	locale := i18n.Locale(ctx)
	width, write := periodNameStyle.Sheet(), func(t *rx.Track, day time.Time) string {
		if l := tongues[locale(t)]; l != nil {
			return l.write(day, MonthFull)
		}
		return Month(day)
	}
	if o.Years {
		write = func(_ *rx.Track, day time.Time) string { return strconv.Itoa(day.Year()) }
		if !o.AsWideAsMonths {
			width = yearNameStyle.Sheet()
		}
	}
	label := "web.period." + o.key()
	key := func(combo string, by int) h.Item {
		return SingleKeyShortcut(ctx, combo, func(h.Event) {
			if rc.PeekQuery(OpenKey) != "" { // a drawer covers the page
				return
			}
			if rt, ok := rx.Use(ctx, runtimeKey); ok && rt.openDrawers.Load() > 0 {
				return
			}
			step(by)
		}, h.SkipEditable())
	}
	arrow := func(id string, icon Icon, label string, by int) h.Node {
		return Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: id}, Label: kit.Msg(label), IconOnly: true, Leading: icon.Draw,
			Variant: kit.Ghost, OnClick: func() { step(by) },
		})
	}
	return h.Div(periodStyle.Sheet(), h.Role("group"), kit.Msg(label).Attr(ctx, "aria-label"), key("[", -1), key("]", 1),
		arrow("period-before", iconBefore, label+".before", -1),
		h.Span(width, h.Aria("live", "polite"), h.Text(func(t *rx.Track) string { return write(t, days(t).From) })),
		arrow("period-after", iconClosed, label+".after", 1),
	)
}
