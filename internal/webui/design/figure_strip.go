// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/money"
)

// StripDay is one day of a strip.
type StripDay struct {
	Day time.Time
	// Amount is how much ink the day gets. It is not below zero.
	Amount money.Money
	// Count is the ink of a day without an amount, such as how many changes it had, and Value is read
	// out instead of Amount: "6 changes".
	Count int
	Value string
	// Open says why the day has no ink although something happened on it, such as "No exchange rate
	// for CHF". It is read out instead of Amount.
	Open string
	// Note is what else to say about the day: "3 transactions".
	Note string
}

// StripOpts parameterises StripPicture.
type StripOpts struct {
	// Month is the first day of the month, and Days are those of its days on which something
	// happened, in order. The others stay without ink.
	Month rx.Getter[time.Time]
	Days  rx.Getter[[]StripDay]
	// From and To are used instead of Month for a stretch of up to five weeks.
	From, To rx.Getter[time.Time]
	// Today is the last day before those that are still to come.
	Today rx.Getter[time.Time]
	// Monday says that weeks begin on Monday and not on Sunday. On a phone the strip has two weeks
	// to a line, one weekday below the other.
	Monday bool
	// Chosen is the day the page shows by itself, or zero.
	Chosen rx.Getter[time.Time]
}

// StripPicture draws the days of a month or of some weeks side by side, each with as much ink as was
// spent on it or happened on it. A press on a day calls ShowpieceOpts.Choose with its id, which DayOfPart reads back.
func StripPicture(o StripOpts) Picture {
	s := &stripPicture{StripOpts: o}
	return Picture{parts: s.parts, rest: s.resting, draw: s.draw}
}

// PartOfDay is the id of a day in StripPicture and LinePicture, for Row.Part.
func PartOfDay(day time.Time) string { return dayID(day) }

// DayOfPart is the day of such an id, or zero.
func DayOfPart(id string) time.Time {
	day, _ := time.Parse(dayIDLayout, id)
	return day
}

type stripPicture struct {
	StripOpts
	// cells are the days on the screen, an *h.ElRef by its id. Where they lie depends on the width. A
	// native build draws and drops days in goroutines of their own.
	cells sync.Map
}

// stripRow is how many days a line has on a phone.
const stripRow = 14

var (
	stripStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--ink: var(--fw-chart-1); position: relative"))
	}}
	stripGrid = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: repeat(var(--count), minmax(0, 1fr)); gap: var(--fw-space-sm) var(--fw-space-2xs)"),
			css.Container("(max-width: 39.99rem)", css.Decls("grid-template-columns: repeat(14, minmax(0, 1fr))")))
	}}
	stripCell = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; min-width: 0; text-align: center; font-size: var(--fw-text-xs); font-variant-numeric: tabular-nums lining-nums; line-height: 1.5; color: var(--fw-muted)"),
			css.Container("(max-width: 39.99rem)", css.Decls("grid-column-start: var(--place)")),
			css.AttrSel(`[data-on="true"]`, css.Decls("color: var(--fw-fg); font-weight: var(--fw-weight-semibold); background: var(--fw-surface-alt)")),
			css.AttrSel(`[data-chosen="true"]`, css.Decls("color: var(--fw-blue); font-weight: var(--fw-weight-semibold); box-shadow: inset 0 calc(-1 * var(--fw-border-width-strong)) 0 var(--fw-blue)")))
	}}
	stripWell = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; height: var(--strip-height, clamp(6rem, 16cqi, 9rem)); border-block-end: var(--fw-border-width) solid var(--fw-border-strong); overflow: clip"),
			css.Container("(max-width: 39.99rem)", css.Decls("height: var(--strip-low, 3.5rem)")),
			css.AttrSel(`[data-later="true"]`, css.Decls("border-block-end-style: dotted")))
	}}
	stripInk = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; transform-origin: 50% 100%; scale: 1 var(--share); background: var(--ink)"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("scale var(--fw-duration-long) var(--fw-ease-out)")))
	}}
	// A day whose amount is not known has a frame without ink.
	stripOpen = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline: 0; inset-block-end: 0; height: 30%; box-sizing: border-box; border: var(--fw-border-width) dashed var(--fw-amber); border-block-end: 0"))
	}}
)

// span is the first and the last day of the strip.
func (s *stripPicture) span(t *rx.Track) (first, last time.Time) {
	if s.From != nil && s.To != nil {
		return s.From(t), s.To(t)
	}
	first = s.Month(t)
	return first, first.AddDate(0, 1, -1)
}

// stripMost is the largest number of days a strip has.
const stripMost = 35

// days are all days of the strip.
func (s *stripPicture) days(t *rx.Track) []StripDay {
	some := s.Days(t)
	byDay := make(map[dayKey]StripDay, len(some))
	for _, d := range some {
		k := keyOfDay(d.Day)
		if _, exists := byDay[k]; !exists {
			byDay[k] = d
		}
	}
	first, last := s.span(t)
	var out []StripDay
	for day := first; !day.After(last) && len(out) < stripMost; day = day.AddDate(0, 0, 1) {
		if found, ok := byDay[keyOfDay(day)]; ok {
			out = append(out, found)
			continue
		}
		empty := StripDay{Day: day}
		if len(some) > 0 {
			empty.Amount = money.Zero(some[0].Amount.Currency)
		}
		out = append(out, empty)
	}
	return out
}

func (s *stripPicture) parts(t *rx.Track) []PicturePart {
	days := s.days(t)
	out := make([]PicturePart, len(days))
	for i, d := range days {
		out[i] = PicturePart{ID: dayID(d.Day), Name: DateText(d.Day, DayWeekday), Value: FullAmount(d.Amount), Note: d.Note}
		if d.Open != "" {
			out[i].Value, out[i].Tone = d.Open, Watch
		} else if d.Value != "" {
			out[i].Value = d.Value
		}
	}
	return out
}

// resting is the chosen day, or else the one with the most ink.
func (s *stripPicture) resting(t *rx.Track) string {
	if day := s.chosen(t); day != "" {
		return day
	}
	days := s.Days(t)
	if len(days) == 0 {
		first, _ := s.span(t)
		return dayID(first)
	}
	return dayID(slices.MaxFunc(days, func(a, b StripDay) int { return cmp.Compare(a.ink(), b.ink()) }).Day)
}

func (s *stripPicture) chosen(t *rx.Track) string {
	if s.Chosen == nil {
		return ""
	}
	if day := s.Chosen(t); !day.IsZero() {
		return dayID(day)
	}
	return ""
}

// ink is how much the day has, in its own measure.
func (d StripDay) ink() float64 {
	if d.Count > 0 {
		return float64(d.Count)
	}
	return PlotValue(d.Amount)
}

// shareOf is the ink of a day against the precomputed maximum. A little is still to be seen.
func shareOf(day StripDay, most float64) float64 {
	now := day.ink()
	if now <= 0 || most <= 0 {
		return 0
	}
	return max(now/most, 0.03)
}

// place is the column of a day on a phone, from 1 to 14.
func (s *stripPicture) place(t *rx.Track, i int) int {
	first, _ := s.span(t)
	before := int(first.Weekday())
	if s.Monday {
		before = (before + 6) % 7
	}
	return (before+i)%stripRow + 1
}

func (s *stripPicture) draw(ctx context.Context, on *stage) h.Node {
	allDays := rx.NewMemoEqual(ctx, slices.Equal[[]StripDay], s.days).Get
	most := rx.NewMemo(ctx, func(t *rx.Track) float64 {
		best := 0.0
		for _, d := range s.Days(t) {
			best = max(best, d.ink())
		}
		return best
	}).Get
	days := h.ForSlice(allDays, func(d StripDay) string { return dayID(d.Day) }, func(a, b StripDay) bool { return a == b },
		func(ctx context.Context, item rx.Read[StripDay], at rx.Read[int]) h.Node {
			return s.cell(ctx, on, item, at, most)
		})
	grid := h.Div(stripGrid.Sheet(), css.BindProp("--count", func(t *rx.Track) string { return writeWhole(int64(len(allDays(t)))) }), days)
	return h.Div(stripStyle.Sheet(), h.Div(h.Aria("hidden", "true"), opened(ctx, on.name+" ink", grid)), on.readerBy(s.find))
}

func (s *stripPicture) cell(ctx context.Context, on *stage, item rx.Read[StripDay], at rx.Read[int], most rx.Getter[float64]) h.Node {
	id, el := dayID(item.Peek().Day), &h.ElRef{}
	s.cells.Store(id, el)
	rx.OnCleanup(ctx, func() { s.cells.CompareAndDelete(id, el) })
	pointed := func(t *rx.Track) bool { now, there := on.active(t); return there && now.ID == id }
	return h.Div(stripCell.Sheet(), h.Ref(el), h.Data("day", id),
		h.BindAttr("data-on", func(t *rx.Track) string { return boolText(pointed(t)) }),
		h.BindAttr("data-chosen", func(t *rx.Track) string { return boolText(s.chosen(t) == id) }),
		css.BindProp("--place", func(t *rx.Track) string { return writeWhole(int64(s.place(t, at.Get(t)))) }),
		h.Div(stripWell.Sheet(), h.BindAttr("data-later", func(t *rx.Track) string { return boolText(item.Get(t).Day.After(s.Today(t))) }),
			h.IfElse(func(t *rx.Track) bool { return item.Get(t).Open != "" }, func(context.Context) h.Node { return h.Div(stripOpen.Sheet(), h.Data("open", "")) }, func(context.Context) h.Node {
				return h.Div(stripInk.Sheet(), css.BindPercent("--share", func(t *rx.Track) float64 { return 100 * shareOf(item.Get(t), most(t)) }))
			})),
		h.Span(h.Text(func(t *rx.Track) string { return s.under(item.Get(t).Day) })))
}

// under is what stands below a day: its number, or in a stretch the name of a month that begins.
func (s *stripPicture) under(day time.Time) string {
	if s.From != nil && day.Day() == 1 {
		return DateText(day, MonthShort)
	}
	return strconv.Itoa(day.Day())
}

// find is the day under the pointer, or the nearest one.
func (s *stripPicture) find(e h.Event, surface h.Rect) string {
	x, y := surface.Left+e.OffsetX(), surface.Top+e.OffsetY()
	best, least := "", math.Inf(1)
	for _, d := range s.days(rx.Untracked()) {
		id := dayID(d.Day)
		held, _ := s.cells.Load(id)
		cell, there := held.(*h.ElRef)
		if !there {
			continue
		}
		r := cell.BoundingRect()
		if far := math.Hypot(outside(x, r.Left, r.Width), outside(y, r.Top, r.Height)); far < least {
			best, least = id, far
		}
	}
	return best
}

// outside is how far a place lies outside a span, or 0 within it.
func outside(at, from, length float64) float64 { return max(from-at, at-from-length, 0) }
