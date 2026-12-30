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
	// to a line, one weekday below the other. WeekStart overrides Monday when non-nil.
	Monday bool
	// WeekStart is the first day of the week, such as time.Saturday. Nil follows Monday.
	WeekStart *time.Weekday
	// Chosen is the day the page shows by itself, or zero.
	Chosen rx.Getter[time.Time]
}

// StripPicture draws the days of a month or of some weeks side by side, each with as much ink as was
// spent on it or happened on it. A press on a day calls ShowpieceOpts.Choose with its id, which DayOfPart reads back.
func StripPicture(o StripOpts) Picture {
	s := &stripPicture{StripOpts: o}
	return Picture{parts: s.parts, rest: s.resting, draw: s.draw, begin: func(ctx context.Context) {
		s.allDays = rx.NewMemoEqual(ctx, slices.Equal[[]StripDay], s.days).Get
	}}
}

// PartOfDay is the id of a day in StripPicture and LinePicture, for Row.Part.
func PartOfDay(day time.Time) string { return dayID(day) }

// DayOfPart is the day of such an id, or zero.
func DayOfPart(id string) time.Time {
	day, _ := time.Parse(dayIDLayout, id)
	return day
}

type stripCellRef struct {
	cell *h.ElRef
	well *h.ElRef
	day  time.Time
}

type stripPicture struct {
	StripOpts
	allDays rx.Getter[[]StripDay]
	// cells are the days on the screen, a stripCellRef by its id. Where they lie depends on the width. A
	// native build draws and drops days in goroutines of their own.
	cells sync.Map
}

// stripRow is how many days a line has on a phone.
const stripRow = 14

var (
	stripPlaces = [stripRow]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14"}
	stripDayNum = [32]string{
		"", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10",
		"11", "12", "13", "14", "15", "16", "17", "18", "19", "20",
		"21", "22", "23", "24", "25", "26", "27", "28", "29", "30", "31",
	}
)

var (
	stripStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--ink: var(--fw-chart-1); position: relative"))
	}}
	stripGrid = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: repeat(var(--count), minmax(0, 1fr)); gap: var(--fw-space-sm) var(--fw-space-2xs)"),
			css.Container("(max-width: 39.99rem)", css.Decls("grid-template-columns: repeat(14, minmax(0, 1fr))")),
			css.Container("(max-width: 22rem)", css.Decls("grid-template-columns: repeat(7, minmax(0, 1fr))")))
	}}
	// The name of a month is wider than a day on a phone. It stands out on both sides and leaves the bar as it is.
	stripCell = ds.Lazy{Build: func() css.Sheet {
		rules := []css.Rule{
			css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); min-width: 0; text-align: center; font-size: var(--fw-text-xs); font-variant-numeric: tabular-nums lining-nums; line-height: 1.5; color: var(--fw-muted)"),
			css.AttrSel(`[data-on="true"]`, css.Decls("color: var(--fw-fg); font-weight: var(--fw-weight-semibold); background: var(--fw-surface-alt)")),
			css.AttrSel(`[data-chosen="true"]`, css.Decls("color: var(--fw-blue); font-weight: var(--fw-weight-semibold); box-shadow: inset 0 calc(-1 * var(--fw-border-width-strong)) 0 var(--fw-blue)")),
		}
		for _, p := range stripPlaces {
			rules = append(rules, css.Container("(max-width: 39.99rem)", css.AttrSel(`[data-place="`+p+`"]`, css.Decls("grid-column-start: "+p))))
		}
		for i, p := range stripPlaces {
			rules = append(rules, css.Container("(max-width: 22rem)", css.AttrSel(`[data-place="`+p+`"]`, css.Decls("grid-column-start: "+strconv.Itoa(i%7+1)))))
		}
		return css.Style(rules...)
	}}
	stripUnder = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("justify-self: center; white-space: nowrap")) }}
	stripWell  = ds.Lazy{Build: func() css.Sheet {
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

func (s *stripPicture) daysNow(t *rx.Track) []StripDay {
	if s.allDays != nil {
		return s.allDays(t)
	}
	return s.days(t)
}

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
	out := make([]StripDay, 0, stripMost)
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
	days := s.daysNow(t)
	out := make([]PicturePart, len(days))
	for i, d := range days {
		val, tone := "", Tone("")
		switch {
		case d.Open != "":
			val, tone = d.Open, Watch
		case d.Value != "":
			val = d.Value
		default:
			val = FullAmount(d.Amount)
		}
		out[i] = PicturePart{ID: dayID(d.Day), Name: DateText(d.Day, DayWeekday), Value: val, Tone: tone, Note: d.Note}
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

// before is the weekday offset of the first day of the strip (0..6).
func (s *stripPicture) before(t *rx.Track) int {
	first, _ := s.span(t)
	start := time.Sunday
	if s.WeekStart != nil {
		start = *s.WeekStart
	} else if s.Monday {
		start = time.Monday
	}
	return (int(first.Weekday()) - int(start) + 7) % 7
}

func (s *stripPicture) draw(ctx context.Context, on *stage) h.Node {
	allDays := s.allDays
	if allDays == nil {
		allDays = rx.NewMemoEqual(ctx, slices.Equal[[]StripDay], s.days).Get
	}
	most := rx.NewMemo(ctx, func(t *rx.Track) float64 {
		best := 0.0
		for _, d := range s.Days(t) {
			best = max(best, d.ink())
		}
		return best
	}).Get
	chosen := rx.NewMemo(ctx, s.chosen).Get
	before := rx.NewMemo(ctx, s.before).Get
	today := rx.NewMemoEqual(ctx, time.Time.Equal, s.Today).Get
	anyOpen := rx.NewMemo(ctx, func(t *rx.Track) bool {
		for _, d := range allDays(t) {
			if d.Open != "" {
				return true
			}
		}
		return false
	}).Get
	s.watchCellStates(ctx, on, chosen, today)
	days := h.Key(anyOpen, func(ctx context.Context, hasOpen bool) h.Node {
		return h.ForSlice(allDays, func(d StripDay) string { return dayID(d.Day) }, func(a, b StripDay) bool { return a == b },
			func(ctx context.Context, item rx.Read[StripDay], at rx.Read[int]) h.Node {
				return s.cell(ctx, on, item, at, most, chosen, before, today, hasOpen)
			})
	})
	grid := h.Div(stripGrid.Sheet(), css.BindProp("--count", func(t *rx.Track) string { return strconv.Itoa(len(allDays(t))) }), days)
	return h.Div(stripStyle.Sheet(), h.Div(h.Aria("hidden", "true"), opened(ctx, on.name+" ink", grid)), on.readerBy(s.find))
}

func (s *stripPicture) watchCellStates(ctx context.Context, on *stage, chosen rx.Getter[string], today rx.Getter[time.Time]) {
	prevOn := ""
	rx.WatchSync(ctx, func(t *rx.Track) {
		next := ""
		if now, there := on.active(t); there {
			next = now.ID
		}
		if prevOn != next {
			s.setCellData(prevOn, "on", "false")
			s.setCellData(next, "on", "true")
			prevOn = next
		}
	})
	prevChosen := ""
	rx.WatchSync(ctx, func(t *rx.Track) {
		next := chosen(t)
		if prevChosen != next {
			s.setCellData(prevChosen, "chosen", "false")
			s.setCellData(next, "chosen", "true")
			prevChosen = next
		}
	})
	var prevToday time.Time
	hasToday := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := today(t)
		if hasToday && !now.Equal(prevToday) {
			s.cells.Range(func(_, v any) bool {
				if ref, ok := v.(stripCellRef); ok {
					ref.well.SetData("later", boolText(ref.day.After(now)))
				}
				return true
			})
		}
		prevToday, hasToday = now, true
	})
}

func (s *stripPicture) setCellData(id, key, value string) {
	if id == "" {
		return
	}
	if held, ok := s.cells.Load(id); ok {
		if ref, ok := held.(stripCellRef); ok {
			ref.cell.SetData(key, value)
		}
	}
}

func (s *stripPicture) cell(ctx context.Context, on *stage, item rx.Read[StripDay], at rx.Read[int], most rx.Getter[float64], chosen rx.Getter[string], before rx.Getter[int], today rx.Getter[time.Time], hasOpen bool) h.Node {
	first := item.Peek()
	id := dayID(first.Day)
	ref := stripCellRef{cell: &h.ElRef{}, well: &h.ElRef{}, day: first.Day}
	s.cells.Store(id, ref)
	rx.OnCleanup(ctx, func() { s.cells.CompareAndDelete(id, ref) })
	initOn := false
	if now, there := on.active(rx.Untracked()); there && now.ID == id {
		initOn = true
	}
	var place h.Item
	if s.From != nil {
		place = h.BindAttr("data-place", func(t *rx.Track) string { return stripPlaces[(before(t)+at.Get(t))%stripRow] })
	} else {
		place = h.Data("place", stripPlaces[(before(rx.Untracked())+at.Peek())%stripRow])
	}
	var bar h.Node
	if hasOpen {
		bar = h.IfElse(func(t *rx.Track) bool { return item.Get(t).Open != "" }, func(context.Context) h.Node { return h.Div(stripOpen.Sheet(), h.Data("open", "")) }, func(context.Context) h.Node {
			return h.Div(stripInk.Sheet(), css.BindPercent("--share", func(t *rx.Track) float64 { return 100 * shareOf(item.Get(t), most(t)) }))
		})
	} else {
		bar = h.Div(stripInk.Sheet(), css.BindPercent("--share", func(t *rx.Track) float64 { return 100 * shareOf(item.Get(t), most(t)) }))
	}
	return h.Div(stripCell.Sheet(), h.Ref(ref.cell), h.Data("day", id),
		h.Data("on", boolText(initOn)),
		h.Data("chosen", boolText(chosen(rx.Untracked()) == id)),
		place,
		h.Div(stripWell.Sheet(), h.Ref(ref.well), h.Data("later", boolText(first.Day.After(today(rx.Untracked())))), bar),
		h.Span(stripUnder.Sheet(), s.under(ctx, first.Day)))
}

// under is what stands below a day: its number, or in a stretch the name of a month that begins.
func (s *stripPicture) under(ctx context.Context, day time.Time) h.Node {
	d := day.Day()
	if s.From != nil && d == 1 {
		return LiveText(ctx, func() string { return DateText(day, MonthShort) }).Node(ctx)
	}
	if d >= 1 && d < len(stripDayNum) {
		return h.T(stripDayNum[d])
	}
	return h.T(strconv.Itoa(d))
}

// find is the day under the pointer, or the nearest one.
func (s *stripPicture) find(e h.Event, surface h.Rect) string {
	x, y := surface.Left+e.OffsetX(), surface.Top+e.OffsetY()
	best, least := "", math.Inf(1)
	for _, d := range s.daysNow(rx.Untracked()) {
		id := dayID(d.Day)
		held, _ := s.cells.Load(id)
		ref, there := held.(stripCellRef)
		if !there {
			continue
		}
		r := ref.cell.BoundingRect()
		if far := math.Hypot(outside(x, r.Left, r.Width), outside(y, r.Top, r.Height)); far < least {
			best, least = id, far
		}
	}
	return best
}

// outside is how far a place lies outside a span, or 0 within it.
func outside(at, from, length float64) float64 { return max(from-at, at-from-length, 0) }
