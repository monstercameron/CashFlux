// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Way is something on its way to a day, such as a goal.
type Way struct {
	ID, Name string
	// Note stands under the name: "$6,300 of $18,000 by Dec 31, 2027". Says stands at the end of the
	// row: "$490 short".
	Note, Says string
	Tone       Tone
	// PhotoID is a file with a photo of it, for WaysOpts.Photo. Empty is a way without one.
	PhotoID string
	// From is where it began. When that is not known, zero, the way starts at the line of today.
	From time.Time
	// Day is the day it is meant for, drawn as a flag. Without one the way leads to End.
	Day time.Time
	// End is where it comes to an end as things go, drawn as a knob; zero is never. EndText stands
	// beside the knob: "Mar 2028". Ends says the same for those who do not see it.
	End           time.Time
	EndText, Ends string
	// Tried says that End is only being tried. Was is where the way ends without that, drawn as a pale
	// knob.
	Tried bool
	Was   time.Time
	// Percent is how far it is.
	Percent int
	// Done is a way walked to its end: Says comes down on it as a Stamp. Waits is one that stands
	// still for a while.
	Done, Waits bool
	// Chosen is the one that WaysOpts.Under belongs to.
	Chosen bool
}

// WaysOpts parameterises WaysPicture.
type WaysOpts struct {
	Today rx.Getter[time.Time]
	Ways  rx.Getter[[]Way]
	// Under stands below the chosen way, such as a WhatIf that moves its end. Nil: nothing does.
	Under func(ctx context.Context, id string) h.Node
	// Photo reads the photo of a way. Nil: no way shows one.
	Photo func(ctx context.Context, fileID string) (PickedFile, error)
}

// WaysPicture draws everything on its way to a day on one line of time. A way goes from its beginning
// to its day and is inked as far as it is. In equal steps the ink would reach the line of today, so
// ink that does not get there is behind and ink past it is ahead. A way whose beginning is not known
// starts at that line, so it says neither. Where a way ends after its day,
// the stretch between them is red.
func WaysPicture(o WaysOpts) Picture {
	return Picture{parts: o.parts, bare: true, draw: o.draw}
}

func (o WaysOpts) parts(t *rx.Track) []PicturePart {
	var out []PicturePart
	for _, w := range o.Ways(t) {
		part := PicturePart{ID: w.ID, Name: w.Name, Value: w.Says, Note: w.Note, Tone: w.Tone}
		if w.Ends != "" {
			part.Note += ". " + w.Ends
		}
		out = append(out, part)
	}
	return out
}

// calendarLine is the time a drawing shows. What lies outside runs off the paper.
type calendarLine struct{ first, last time.Time }

func (c calendarLine) place(day time.Time) float64 {
	return day.Sub(c.first).Seconds() / max(c.last.Sub(c.first).Seconds(), 1)
}

// line reaches back to the first beginning and forward to the last day or end. One that lies much
// further ahead than the others does not squeeze them together, and what is only being tried moves
// nothing but its own knob.
func (o WaysOpts) line(t *rx.Track) calendarLine {
	const day = 24 * time.Hour
	today := o.Today(t)
	first := today
	var ahead []time.Duration
	for _, w := range o.Ways(t) {
		if !w.From.IsZero() && w.From.Before(first) {
			first = w.From
		}
		end := w.End
		if w.Tried {
			end = w.Was
		}
		for _, to := range []time.Time{w.Day, end} {
			if to.After(today) {
				ahead = append(ahead, to.Sub(today))
			}
		}
	}
	slices.Sort(ahead)
	span := 90 * day
	if len(ahead) > 0 {
		most := max(3*ahead[len(ahead)/2], 365*day)
		for _, by := range ahead {
			if by <= most {
				span = max(span, by)
			}
		}
	}
	if earliest := today.Add(-span / 2); first.Before(earliest) {
		first = earliest
	}
	return calendarLine{first.Add(-span / 40), today.Add(span + span/8)}
}

// drawnWay is a way with its places from left to right, from 0 to 1.
type drawnWay struct {
	Way
	today          float64
	from, to, ink  float64
	flag, end, was float64
	// late is where the red stretch begins, and equal to lateTo without one.
	late, lateTo float64
	flagged      bool
	knob         bool // the end lies on the paper
}

// laid finds the places of all ways.
func (o WaysOpts) laid(t *rx.Track) []drawnWay {
	line, today := o.line(t), o.Today(t)
	ways := o.Ways(t)
	out := make([]drawnWay, len(ways))
	for i, w := range ways {
		d := drawnWay{Way: w, today: line.place(today), flagged: !w.Day.IsZero(), from: line.place(today), end: 1, was: -1}
		if !w.From.IsZero() {
			d.from = line.place(w.From)
		}
		if !w.End.IsZero() {
			d.end = line.place(w.End)
		}
		if !w.Was.IsZero() {
			d.was = line.place(w.Was)
		}
		d.knob = !w.Done && !w.End.IsZero() && d.end < 1
		switch {
		case d.flagged:
			d.flag = line.place(w.Day)
			d.to, d.ink = d.flag, d.from+(d.flag-d.from)*float64(w.Percent)/100
		case w.Done:
			d.to, d.ink = d.today, d.today
		default:
			until := d.end
			if w.Tried && !w.Was.IsZero() { // trying an amount saves nothing
				until = d.was
			}
			d.to, d.ink = d.end, d.from+(until-d.from)*float64(w.Percent)/100
		}
		if w.Done {
			d.ink = d.to
		} else if d.flagged && d.end > d.flag {
			d.late, d.lateTo = d.flag, d.end
		}
		out[i] = d
	}
	return out
}

const wideWays = "(min-width: 44rem)"

// Where the month of an end stands when it is not after its knob.
const (
	endBefore = "inset-inline: auto calc(100% - 0.4375rem)"
	endInside = "inset-inline: auto 100%"
)

// The room the month of an end takes on a phone, as a share of the lane. Letters twice as large take
// twice as much.
const (
	endRoom     = 0.2
	endRoomSlim = 0.4
)

// side is where the month of the end stands: on the side away from the flag, as long as there is paper.
func (d drawnWay) side(room float64) string {
	switch {
	case d.end >= 1:
		return "inside"
	case d.end > 1-room || d.flagged && d.end <= d.flag && d.end > room:
		return "before"
	}
	return "after"
}

// wayColumns gives every row the same columns, or the marks of today would not make one line.
const wayColumns = "display: grid; grid-template-columns: minmax(9rem, 14rem) minmax(0, 1fr) 8.5rem; column-gap: var(--fw-space-md)"

var (
	waysStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; margin: 0 calc(-1 * var(--fw-space-xs)); padding: 0; list-style: none"))
	}}
	wayList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; margin: 0; padding: 0; list-style: none"))
	}}
	wayRow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) fit-content(9rem); column-gap: var(--fw-space-md); align-items: baseline; box-sizing: border-box; width: 100%; margin: 0; padding: var(--fw-space-xs) var(--fw-space-xs) 0; border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; line-height: var(--fw-leading-tight); text-align: start; color: inherit"),
			css.AttrSel(`[type="button"]`, css.Decls("cursor: pointer"), css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-surface-hover); --way-end-bg: var(--fw-surface-hover); --way-track-ring: inset 0 0 0 1px var(--fw-border-strong)")))),
			css.AttrSel(`[aria-current="true"]`, css.Decls("background: var(--fw-surface-hover); --way-end-bg: var(--fw-surface-hover); --way-track-ring: inset 0 0 0 1px var(--fw-border-strong); border-end-start-radius: 0; border-end-end-radius: 0; box-shadow: inset 0.1875rem 0 0 var(--fw-chart-1)")),
			css.Container(wideWays, css.Decls(wayColumns+"; align-items: center; padding-block: 0")),
			css.Container(slimList, css.Decls("grid-template-columns: minmax(0, 1fr)")), ds.FocusRing)
	}}
	wayUnder = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; margin-block-end: var(--fw-space-sm); padding: var(--fw-space-sm) var(--fw-space-xs); border-radius: 0 0 var(--fw-radius-sm) var(--fw-radius-sm); background: var(--fw-surface-hover); box-shadow: inset 0.1875rem 0 0 var(--fw-chart-1)"))
	}}
	wayWho = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; gap: var(--fw-space-sm); align-items: center; justify-content: space-between; min-width: 0"), css.Container(wideWays, css.Decls("padding-block: var(--fw-space-xs)")))
	}}
	wayText = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: grid; min-width: 0")) }}
	wayName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("overflow-wrap: anywhere; font-weight: var(--fw-weight-medium)"))
	}}
	wayNote = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-size: var(--fw-text-sm); font-variant-numeric: tabular-nums lining-nums; color: var(--fw-muted)"))
	}}
	waySays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("font-variant-numeric: tabular-nums lining-nums; text-align: end; text-wrap: balance; color: var(--fw-fg-soft)"),
			css.Container(wideWays, css.Decls("order: 3")), css.Container(slimList, css.Decls("text-align: start")))...)
	}}
	// The rows touch each other, so that the marks of today make one line down the picture.
	wayLane = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; position: relative; display: block; height: 2.75rem; overflow: clip"),
			css.Container(wideWays, css.Decls("grid-column: auto; order: 2; align-self: stretch; height: auto; min-height: 3.25rem")))
	}}
	// A stretch is a whole lane that is cut to its part, so that its pattern is never bent.
	wayStretch = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline: 0; inset-block-start: 1.375rem; height: 0.75rem; clip-path: inset(0 calc(100% - var(--stop)) 0 var(--start)); background: var(--way-track, var(--fw-border))"),
			css.AttrSel(`[data-part="road"]`, css.Decls("box-shadow: var(--way-track-ring, none)")),
			css.AttrSel(`[data-part="ink"]`, css.Decls("background: var(--fw-chart-1)"),
				css.AttrSel(`[data-tone="watch"]`, css.Decls("background: var(--fw-chart-3)")), css.AttrSel(`[data-tone="bad"]`, css.Decls("background: var(--fw-chart-3)")),
				css.AttrSel(`[data-tone="good"]`, css.Decls("background: var(--fw-emerald)"))),
			css.AttrSel(`[data-part="late"]`, css.Decls("background: repeating-linear-gradient(115deg, var(--fw-signal) 0 0.1875rem, transparent 0.1875rem 0.4375rem)")),
			css.AttrSel(`[data-waits="true"]`, css.Decls("background: repeating-linear-gradient(90deg, var(--fw-border) 0 0.375rem, transparent 0.375rem 0.75rem)")),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("clip-path var(--fw-duration-long) var(--fw-ease-out)")))
	}}
	wayToday = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: var(--today); border-inline-start: var(--fw-border-width-strong) dashed var(--fw-fg)"))
	}}
	wayPole = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 1rem; inset-inline-start: 0; width: var(--fw-border-width-strong); height: 1.375rem; margin-inline-start: calc(-1 * var(--fw-border-width-strong)); background: var(--fw-fg)"))
	}}
	wayFlag = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 1rem; inset-inline-start: 0; width: 0.5rem; height: 0.5rem; clip-path: polygon(0 0, 100% 50%, 0 100%); background: var(--fw-fg)"))
	}}
	// The middle of the bar, whatever the height of the lane.
	wayBar = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--ink: var(--fw-chart-1); position: absolute; inset-block-start: 1.75rem; inset-inline-start: 0"))
	}}
	wayPale = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("opacity: 0.4")) }}
	wayEnd  = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: -0.4375rem; padding-inline: 0.2em; border-radius: var(--fw-radius-sm); background: color-mix(in srgb, var(--way-end-bg, var(--fw-surface-elev)) 82%, transparent); font-size: var(--fw-text-xs); font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums lining-nums; line-height: 1.25; white-space: nowrap"),
			css.AttrSel(`[data-side="before"]`, css.Decls(endBefore)), css.AttrSel(`[data-side="inside"]`, css.Decls(endInside)),
			css.Container(slimList, css.AttrSel(`[data-slim-side="after"]`, css.Decls("inset-inline: -0.4375rem auto")),
				css.AttrSel(`[data-slim-side="before"]`, css.Decls(endBefore)), css.AttrSel(`[data-slim-side="inside"]`, css.Decls(endInside))))...)
	}}
	wayHead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("height: 1.25rem; padding-inline: var(--fw-space-xs); font-size: var(--fw-text-sm); line-height: 1; color: var(--fw-muted)"),
			css.Container(wideWays, css.Decls(wayColumns)))
	}}
	// On a phone the text of a row stands between its lane and what is above it, so today is named
	// below the last lane.
	wayTodayRow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("order: 1"), css.Container(wideWays, css.Decls("order: -1")))
	}}
	wayYearRow = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("order: 2")) }}
	wayYears   = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; height: 1.5rem; border-block-start: var(--fw-border-width) solid var(--fw-border-strong); padding-block-start: var(--fw-space-2xs); font-size: var(--fw-text-xs); font-variant-numeric: lining-nums; overflow: clip"),
			css.Container(wideWays, css.Decls("grid-column: 2")))
	}}
	wayYear = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline-start: var(--at); translate: -50% 0; white-space: nowrap"),
			css.AttrSel(`[data-slim="false"]`, css.Container(slimList, css.Decls("display: none"))))
	}}
)

func (o WaysOpts) draw(ctx context.Context, s *stage) h.Node {
	laid := rx.NewEqual([]drawnWay(nil), slices.Equal[[]drawnWay])
	rx.WatchSync(ctx, func(t *rx.Track) { laid.Set(o.laid(t)) })
	return h.Div(waysStyle.Sheet(), o.head(ctx),
		h.Ol(wayList.Sheet(), h.Role("list"), h.ForSlice(laid.Get, func(d drawnWay) string { return d.ID }, func(a, b drawnWay) bool { return a == b },
			func(ctx context.Context, item rx.Read[drawnWay], _ rx.Read[int]) h.Node {
				id := item.Peek().ID
				under := func(t *rx.Track) bool { return o.Under != nil && item.Get(t).Chosen }
				return h.Li(reasonItem.Sheet(), h.Data("way", id), o.wayOf(ctx, s, item),
					h.If(under, func(ctx context.Context) h.Node { return h.Div(wayUnder.Sheet(), o.Under(ctx, id)) }))
			})),
		o.years(ctx))
}

// head names the line of today.
func (o WaysOpts) head(ctx context.Context) h.Node {
	return h.Div(wayHead.Sheet(), wayTodayRow.Sheet(), h.Aria("hidden", "true"), h.Div(paceHeadLane.Sheet(),
		h.Span(paceTodayText.Sheet(), css.BindProp("--today", func(t *rx.Track) string { return percent(o.line(t).place(o.Today(t))) }), kit.Msg("web.picture.today").Node(ctx))))
}

// slimYears are the labels with room for letters twice as large. Each stands in the middle of its place,
// so one at the edge has to go as well, and one that comes too close to the one before.
func slimYears(all []dayLabel) []dayLabel {
	const (
		letter = 0.035 // half of a large one, as a share of the drawing on a phone of 360 pixels
		gap    = 0.05
	)
	var out []dayLabel
	free := 0.0
	for _, d := range all {
		half := letter * float64(len(d.text))
		if d.at-half < free || d.at+half > 1 {
			continue
		}
		out, free = append(out, d), d.at+half+gap
	}
	return out
}

// years writes the time under the ways. Over more than a year the same month stands there twice.
func (o WaysOpts) years(ctx context.Context) h.Node {
	language := i18n.Locale(ctx)
	labels := func(t *rx.Track) []dayLabel {
		language(t)
		line := o.line(t)
		return slices.DeleteFunc(thinned(calendar(line.first, line.last, line.place)), func(d dayLabel) bool { return d.at < 0.06 || d.at > 0.94 })
	}
	return h.Div(wayHead.Sheet(), wayYearRow.Sheet(), h.Aria("hidden", "true"), h.Div(wayYears.Sheet(), h.ForSlice(labels, func(d dayLabel) string { return d.text + percent(d.at) }, func(a, b dayLabel) bool { return a == b },
		func(_ context.Context, item rx.Read[dayLabel], _ rx.Read[int]) h.Node {
			stays := h.BindAttr("data-slim", func(t *rx.Track) string { return boolText(slices.Contains(slimYears(labels(t)), item.Get(t))) })
			return h.Span(wayYear.Sheet(), stays, css.BindProp("--at", func(t *rx.Track) string { return percent(item.Get(t).at) }), h.Text(func(t *rx.Track) string { return item.Get(t).text }))
		})))
}

// wayOf is one row. It is a button when it leads somewhere.
func (o WaysOpts) wayOf(ctx context.Context, s *stage, item rx.Read[drawnWay]) h.Node {
	text := func(pick func(drawnWay) string) h.Item {
		return h.Text(func(t *rx.Track) string { return pick(item.Get(t)) })
	}
	tone := toneAttr(func(t *rx.Track) Tone { return item.Get(t).Tone })
	items := []h.Item{wayRow.Sheet(),
		h.Span(wayWho.Sheet(), h.Span(wayText.Sheet(), h.Span(wayName.Sheet(), text(func(d drawnWay) string { return d.Name })), h.T(" "), h.Span(wayNote.Sheet(), text(func(d drawnWay) string { return d.Note }))),
			h.Key(func(t *rx.Track) string { return item.Get(t).PhotoID }, o.photo)), h.T(" "),
		h.Span(waySays.Sheet(), tone, h.IfElse(func(t *rx.Track) bool { return item.Get(t).Done },
			func(ctx context.Context) h.Node {
				return Stamp(ctx, s.name+"-"+item.Peek().ID, kit.Lit(item.Peek().Says))
			},
			func(context.Context) h.Node { return h.Fragment(text(func(d drawnWay) string { return d.Says })) })), h.T(" "),
		wayLaneOf(ctx, s, item),
		h.Span(ds.SrOnly, text(func(d drawnWay) string { return d.Ends }))}
	if s.choose == nil {
		return h.Div(items...)
	}
	id := item.Peek().ID
	return h.Button(append(items, h.Type("button"), h.BindAttr("aria-current", func(t *rx.Track) string { return boolText(item.Get(t).Chosen) }),
		h.OnClick(func(h.Event) { s.choose(id) }))...)
}

// photo stands behind the text, so that all names begin at one edge whether they have a photo or not.
// It says nothing by itself, because the name is right beside it.
func (o WaysOpts) photo(ctx context.Context, fileID string) h.Node {
	if fileID == "" || o.Photo == nil {
		return h.Fragment()
	}
	return Photo(ctx, PhotoOpts{ID: fileID, Load: o.Photo})
}

// wayLaneOf is the drawing of one way.
func wayLaneOf(ctx context.Context, s *stage, item rx.Read[drawnWay]) h.Node {
	v := visitOf(ctx)
	first := v.first(s.name + " way " + item.Peek().ID)
	stretch := func(part string, start, stop func(drawnWay) float64, more ...h.Item) h.Node {
		at := func(pick func(drawnWay) float64) rx.Getter[string] {
			return func(t *rx.Track) string { return percent(min(max(pick(item.Get(t)), 0), 1)) }
		}
		return h.Span(append(more, wayStretch.Sheet(), h.Data("part", part), css.BindProp("--start", at(start)), css.BindProp("--stop", at(stop)))...)
	}
	from := func(d drawnWay) float64 { return d.from }
	writes := h.OnMount(func(ctx context.Context, el *h.ElRef) {
		if d := item.Peek(); first && v.moves(el) {
			start := percent(max(d.from, 0))
			newMover(ctx, el).play(movement{wait: drawWait, time: drawTime, ease: easeOut, frames: []graphics.Keyframe{
				{"clipPath": "inset(0 calc(100% - " + start + ") 0 " + start + ")"}, {"clipPath": "inset(0 " + percent(1-min(max(d.ink, 0), 1)) + " 0 " + start + ")"},
			}}, nil)
		}
	})
	return h.Span(wayLane.Sheet(), h.Aria("hidden", "true"), h.Data("lane", ""), css.BindProp("--today", func(t *rx.Track) string { return percent(item.Get(t).today) }),
		stretch("road", from, func(d drawnWay) float64 { return d.to }, h.BindAttr("data-waits", func(t *rx.Track) string { return boolText(item.Get(t).Waits) })),
		stretch("late", func(d drawnWay) float64 { return d.late }, func(d drawnWay) float64 { return d.lateTo }),
		stretch("ink", from, func(d drawnWay) float64 { return d.ink }, toneAttr(func(t *rx.Track) Tone { return item.Get(t).Tone }), writes),
		h.Span(wayToday.Sheet()), wayMarks(item))
}

// wayMarks are the flag on the day, the knob at the end with its month, and the pale knob where the
// end was before something was tried.
func wayMarks(item rx.Read[drawnWay]) h.Node {
	when := func(show func(drawnWay) bool, at func(drawnWay) float64, items ...h.Item) h.Node {
		return h.If(func(t *rx.Track) bool { return show(item.Get(t)) }, func(context.Context) h.Node {
			return h.Span(append(items, layerPlace.Sheet(), placed(func(t *rx.Track) float64 { return min(at(item.Get(t)), 1) }, rx.Const(0.0)))...)
		})
	}
	// late is the tone of the end: red after the day.
	late := toneAttr(func(t *rx.Track) Tone {
		if d := item.Get(t); d.lateTo > d.late {
			return Bad
		}
		return Plain
	})
	side := h.BindAttr("data-side", func(t *rx.Track) string { return item.Get(t).side(endRoom) })
	slimSide := h.BindAttr("data-slim-side", func(t *rx.Track) string { return item.Get(t).side(endRoomSlim) })
	end := func(d drawnWay) float64 { return d.end }
	return h.Fragment(
		when(func(d drawnWay) bool { return d.flagged }, func(d drawnWay) float64 { return d.flag }, h.Span(wayPole.Sheet()), h.Span(wayFlag.Sheet())),
		when(func(d drawnWay) bool { return !d.Was.IsZero() && d.Tried && d.was != d.end }, func(d drawnWay) float64 { return d.was }, h.Span(wayBar.Sheet(), wayPale.Sheet(), h.Span(dotStyle.Sheet()))),
		when(func(d drawnWay) bool { return d.knob }, end, h.Span(wayBar.Sheet(), h.Span(dotStyle.Sheet(), late))),
		when(func(d drawnWay) bool { return !d.Done && d.EndText != "" }, end, h.Span(wayEnd.Sheet(), late, side, slimSide, h.Text(func(t *rx.Track) string {
			if d := item.Get(t); d.knob || d.End.IsZero() {
				return d.EndText
			}
			return item.Get(t).EndText + " \u2192"
		}))))
}
