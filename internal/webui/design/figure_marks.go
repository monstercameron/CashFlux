// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The widths a drawing places its words for, see widePrint.
const (
	smallPlot = "(max-width: 29.99rem)"
	midPlot   = "(min-width: 30rem) and (max-width: 49.99rem)"
	widePlot  = "(min-width: 50rem)"
)

// plotHeight is how high a drawing is when nothing makes it grow.
const plotHeight = "var(--piece-height, clamp(12rem, 34cqi, 20rem))"

// Everything on a drawing lies on a layer as large as the drawing itself. A share of the layer is
// then a share of the picture, so that things take their place with a transform and glide there.
var (
	// The ink keeps the same distance from both edges of the sheet as the words above it.
	plotStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--ink: var(--fw-chart-1); position: relative; height: " + plotHeight + "; margin-inline: 0 var(--piece-end, 0px); overflow: clip; overflow-clip-margin: 0.75rem"))
	}}
	inkStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; display: grid; pointer-events: none"))
	}}
	inkSheet = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible"))
	}}
	strokeStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("fill: none; stroke: var(--ink); stroke-width: 2.75; stroke-linejoin: round; stroke-linecap: round; vector-effect: non-scaling-stroke"),
			css.AttrSel(`[data-other="true"]`, css.Decls("stroke: var(--fw-border-strong); stroke-width: 1.75; stroke-dasharray: 2 6")))
	}}
	gapStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.AttrSel(`[data-above="true"]`, css.Decls("fill: color-mix(in srgb, var(--fw-emerald) 30%, transparent)")),
			css.AttrSel(`[data-above="false"]`, css.Decls("fill: color-mix(in srgb, var(--fw-signal) 30%, transparent)")))
	}}
	rangeStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("fill: color-mix(in srgb, var(--ink) 16%, transparent)"))
	}}
	expectedStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("fill: none; stroke: var(--ink); stroke-width: 2.25; stroke-dasharray: 1 6; stroke-linejoin: round; stroke-linecap: round; vector-effect: non-scaling-stroke"))
	}}
	// What was is written in grey pencil, what comes in ink.
	wakeStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("fill: none; stroke: var(--fw-border-strong); stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; vector-effect: non-scaling-stroke"))
	}}
	washTop = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("stop-color: var(--ink); stop-opacity: 0.34")) }}
	washEnd = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("stop-color: var(--ink); stop-opacity: 0.03")) }}

	layerStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; pointer-events: none"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("translate var(--fw-duration-long) var(--fw-ease-out)")))
	}}
	quickStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media("(prefers-reduced-motion: no-preference)", css.Transition("translate var(--fw-duration-quick) var(--fw-ease-out), opacity var(--fw-duration-fast) var(--fw-ease)")),
			css.AttrSel(`[data-on="false"]`, css.Decls("opacity: 0")))
	}}

	ruleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("border-block-start: var(--fw-border-width) solid color-mix(in srgb, var(--fw-border) 75%, transparent)"),
			css.AttrSel(`[data-zero="true"]`, css.Decls("border-block-start-color: var(--fw-border-strong)")))
	}}
	// amountRules place the amount of a rule. It stands under it at the start when nothing else is said.
	amountRules = func(window string) []css.Rule {
		const up, end = "inset-block: auto calc(100% + var(--fw-space-2xs)); ", "inset-inline: auto var(--fw-space-2xs)"
		return []css.Rule{css.AttrSel(`[data-`+window+`="none"]`, css.Decls("display: none")), css.AttrSel(`[data-`+window+`="above"]`, css.Decls(up)),
			css.AttrSel(`[data-`+window+`="under-end"]`, css.Decls(end)), css.AttrSel(`[data-`+window+`="above-end"]`, css.Decls(up+end))}
	}
	ruleText = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline-start: var(--figure-inset, var(--fw-space-2xs)); inset-block-start: var(--fw-space-2xs); padding: 0.1em 0.3em; border-radius: var(--fw-radius-sm); background: color-mix(in srgb, var(--fw-surface-elev) 82%, transparent); font-size: var(--fw-text-xs); font-variant-numeric: tabular-nums lining-nums; line-height: 1; color: var(--fw-fg-soft)"), css.AttrSel(`[data-said="false"]`, css.Decls("display: none")),
			css.Container(smallPlot, amountRules("small")...), css.Container(midPlot, amountRules("mid")...), css.Container(widePlot, amountRules("wide")...))
	}}
	keepStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("height: 100%; border-block-start: var(--fw-border-width-strong) dashed var(--fw-amber); background: color-mix(in srgb, var(--fw-amber) 14%, transparent)"))
	}}
	keepText = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline-end: var(--fw-space-xs); inset-block-start: var(--fw-space-2xs); font-size: var(--fw-text-xs); font-weight: var(--fw-weight-medium); line-height: 1; color: var(--fw-amber)"))
	}}

	dropStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: 0; width: 0.75rem; height: 1rem; margin-inline-start: -0.375rem; fill: var(--ink); transform-origin: 50% 0; scale: var(--size)"),
			// What comes in stands on the line, upside down.
			css.AttrSel(`[data-comes="true"]`, css.Decls("fill: var(--fw-emerald); scale: var(--size) calc(-1 * var(--size))")))
	}}
	hairStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: 0; width: 0; border-inline-start: var(--fw-border-width) solid var(--fw-border-strong)"))
	}}
	dotStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: 0; box-sizing: border-box; width: 0.875rem; height: 0.875rem; margin: -0.4375rem; border: 0.1875rem solid var(--dot, var(--ink)); border-radius: var(--fw-radius-full); background: var(--fw-surface-elev)"),
			css.AttrSel(`[data-tone="watch"]`, css.Decls("--dot: var(--fw-amber)")), css.AttrSel(`[data-tone="bad"]`, css.Decls("--dot: var(--fw-signal)")),
			css.AttrSel(`[data-tone="chosen"]`, css.Decls("--dot: var(--fw-blue)")))
	}}
	markText = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("position: absolute; inset-block-start: var(--fw-space-sm); inset-inline-start: 0; translate: var(--back) 0; padding: 0.1em 0.35em; border-radius: var(--fw-radius-sm); background: color-mix(in srgb, var(--fw-surface-elev) 82%, transparent); font-size: var(--fw-text-sm); font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums lining-nums; line-height: 1.2; white-space: nowrap"),
			css.Container(smallPlot, sideRules("small")...), css.Container(midPlot, sideRules("mid")...), css.Container(widePlot, sideRules("wide")...),
			// With large text on a phone they are wider than the drawing. The line above it says the same.
			css.Container(slimList, css.Decls("display: none")))...)
	}}
	markPoint = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: 0; width: 0; height: 0"))
	}}
	endText = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-end: calc(100% + var(--fw-space-xs)); inset-inline-start: var(--fw-space-xs); font-size: var(--fw-text-sm); font-weight: var(--fw-weight-medium); line-height: 1.2; white-space: nowrap; color: var(--ink)"),
			css.AttrSel(`[data-other="true"]`, css.Decls("color: var(--fw-muted)")), css.AttrSel(`[data-side="above-left"]`, css.Decls("inset-inline: auto var(--fw-space-xs)")),
			css.AttrSel(`[data-side="under-right"]`, css.Decls("inset-block: var(--fw-space-xs) auto")), css.AttrSel(`[data-side="under-left"]`, css.Decls("inset-block: var(--fw-space-xs) auto; inset-inline: auto var(--fw-space-xs)")))
	}}
	daysStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; height: 1.5rem; margin-inline: 0 var(--piece-end, 0px); padding-block-start: var(--fw-space-2xs); border-block-start: var(--fw-border-width) solid var(--fw-border-strong); font-size: var(--fw-text-xs); font-variant-numeric: lining-nums; color: var(--fw-muted)"))
	}}
	dayStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline-start: var(--at); translate: var(--back) 0; padding-inline: var(--fw-space-xs); white-space: nowrap"),
			css.AttrSel(`[data-slim="false"]`, css.Container(slimList, css.Decls("display: none"))))
	}}
)

// dropShape is a drop of ink, 12 wide and 16 high, hanging from its tip.
const dropShape = "M6 0C6.6 3.6 11.6 6.4 11.6 10.4A5.6 5.6 0 0 1 .4 10.4C.4 6.4 5.4 3.6 6 0Z"

// placed puts a layer at a place of the drawing, both from 0 to 1.
func placed(x, y rx.Getter[float64]) h.Item {
	return css.BindProp("--to", func(t *rx.Track) string { return percent(x(t)) + " " + percent(y(t)) })
}

var placedStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("translate: var(--to)")) }}

// The layers of a drawing that are moved to their place. Each is one sheet, because the sheets of an
// element are put together again for every element that has several.
var (
	layerPlace = ds.Lazy{Build: func() css.Sheet { return css.Style(layerStyle.Sheet(), placedStyle.Sheet()) }}
	quickPlace = ds.Lazy{Build: func() css.Sheet { return css.Style(layerStyle.Sheet(), quickStyle.Sheet(), placedStyle.Sheet()) }}
	stillPlace = ds.Lazy{Build: func() css.Sheet { return css.Style(layerStill.Sheet(), placedStyle.Sheet()) }}
)

// across0 puts a layer at a height, over the whole width.
func across0(y rx.Getter[float64]) h.Item {
	return h.Group(placedStyle.Sheet(), placed(rx.Const(0.0), y))
}

func svgSheet(items ...h.Item) h.Node {
	return h.Svg(append(items, inkSheet.Sheet(), h.Attr("viewBox", "0 0 1000 1000"), h.Attr("preserveAspectRatio", "none"), h.Attr("focusable", "false"), h.Aria("hidden", "true"))...)
}

// washOf is the thinned ink under a line. It fades towards the axis.
func washOf(ctx context.Context, outline rx.Getter[[]float64]) h.Node {
	id := a11y.UseID(ctx, "wash")
	return svgSheet(
		h.LinearGradient(h.ID(id), h.Attr("x1", "0"), h.Attr("y1", "0"), h.Attr("x2", "0"), h.Attr("y2", "1"),
			h.SVGStop(washTop.Sheet(), h.Attr("offset", "0")), h.SVGStop(washEnd.Sheet(), h.Attr("offset", "1"))),
		h.Path(h.Attr("fill", "url(#"+id+")"), h.BindAttr("d", func(t *rx.Track) string { return path(outline(t), true) })))
}

func strokeOf(outline rx.Getter[[]float64], other bool) h.Node {
	return svgSheet(h.Path(strokeStyle.Sheet(), h.Data("other", boolText(other)), h.BindAttr("d", func(t *rx.Track) string { return path(outline(t), false) })))
}

// fall is where a drop starts and where it hangs.
type fall struct {
	id, day          string
	x, from, to, big float64
	comes            bool
}

// drops hang where the line lands on their day, each as large as its payment. When the page is
// opened they fall there as the line passes them, the last one as the line arrives.
func (l *linePicture) drops() h.Node {
	if l.Drops == nil {
		return h.Fragment()
	}
	return h.ForSlice(l.fallsOf, func(f fall) string { return f.id }, func(a, b fall) bool { return a == b }, func(ctx context.Context, item rx.Read[fall], _ rx.Read[int]) h.Node {
		v := visitOf(ctx)
		first := v.first("drop " + item.Peek().id)
		return h.Div(layerPlace.Sheet(), h.Aria("hidden", "true"), h.Data("drop", item.Peek().id),
			placed(func(t *rx.Track) float64 { return item.Get(t).x }, func(t *rx.Track) float64 { return item.Get(t).to }),
			h.OnMount(func(ctx context.Context, el *h.ElRef) {
				if !first || !v.moves(el) {
					return
				}
				f := item.Peek()
				x := percent(f.x)
				newMover(ctx, el).play(movement{wait: drawWait + time.Duration(float64(drawTime-dropTime)*f.x), time: dropTime, ease: easeIn, frames: []graphics.Keyframe{
					{"translate": x + " " + percent(f.from), "opacity": "0"}, {"translate": x + " " + percent(f.to), "opacity": "1"},
				}}, nil)
			}),
			h.Svg(dropStyle.Sheet(), h.Data("comes", boolText(item.Peek().comes)), h.Attr("viewBox", "0 0 12 16"), h.Attr("focusable", "false"), css.BindProp("--size", func(t *rx.Track) string { return percent(item.Get(t).big) }),
				h.Path(h.Attr("d", dropShape))))
	})
}

// falls puts the payments of a day into one drop, and what comes in into another.
func (l *linePicture) falls(t *rx.Track) []fall {
	line, s, place := l.Line(t), l.scale(t), l.across(t)
	var dropsByDay map[dayKey][]LineDrop
	if l.Drops != nil {
		all := l.Drops(t)
		dropsByDay = make(map[dayKey][]LineDrop, len(all))
		for _, d := range all {
			k := keyOfDay(d.Day)
			dropsByDay[k] = append(dropsByDay[k], d)
		}
	}
	var out []fall
	largest, before := 0.0, 0.0
	if l.stepped() {
		before = PlotValue(l.Start(t))
	}
	for i, p := range line {
		paid, came := 0.0, 0.0
		for _, drop := range dropsByDay[keyOfDay(p.Day)] {
			if amount := math.Abs(PlotValue(drop.Amount)); drop.Comes {
				came += amount
			} else {
				paid += amount
			}
		}
		now := PlotValue(p.Amount)
		id := dayID(p.Day)
		at := fall{id: id, day: id, x: place(p.Day, i), from: s.down(before), to: s.down(now), big: paid}
		if paid > 0 {
			out = append(out, at)
		}
		if came > 0 {
			at.id, at.big, at.comes = at.day+" in", came, true
			out = append(out, at)
		}
		largest = max(largest, paid, came)
		before = now
	}
	for i := range out {
		out[i].big = 0.75 + 0.85*math.Sqrt(out[i].big/largest)
	}
	return out
}

// spotter finds the part with this id on a drawing, both numbers from 0 to 1.
type spotter func(t *rx.Track, id string) (x, y float64, found bool)

// spot is where a day's amount lies on the drawing.
func (l *linePicture) spot(t *rx.Track, day string) (x, y float64, found bool) {
	past := l.before(t)
	line, s, place := append(slices.Clone(past), l.known(t)...), l.scale(t), l.across(t)
	i := slices.IndexFunc(line, func(p DayAmount) bool { return dayID(p.Day) == day })
	if i < 0 {
		return 0, 0, false
	}
	return place(line[i].Day, i-len(past)), s.down(PlotValue(line[i].Amount)), true
}

// todayRule parts what was from what comes.
func (l *linePicture) todayRule() h.Node {
	return h.If(func(t *rx.Track) bool { return len(l.before(t)) > 0 }, func(context.Context) h.Node {
		return h.Div(layerPlace.Sheet(), h.Aria("hidden", "true"), placed(l.turn, rx.Const(0.0)), h.Div(hairStyle.Sheet()))
	})
}

// mark is the point the picture is about, with its amount written beside it.
func (l *linePicture) mark(context.Context, *stage) h.Node {
	if l.Mark == nil {
		return h.Fragment()
	}
	at := func(t *rx.Track) (x, y float64) {
		if mark := l.Mark(t); mark != nil {
			x, y, _ = l.spot(t, dayID(mark.Day))
		}
		return x, y
	}
	x := func(t *rx.Track) float64 { x, _ := at(t); return x }
	y := func(t *rx.Track) float64 { _, y := at(t); return y }
	tone := toneAttr(func(t *rx.Track) Tone { return newest(l.Mark(t)).Tone })
	return h.If(func(t *rx.Track) bool { return l.Mark(t) != nil }, func(ctx context.Context) h.Node {
		return h.Div(layerPlace.Sheet(), h.Aria("hidden", "true"), placed(x, y), appears(ctx, "mark"),
			h.Div(markPoint.Sheet(), h.Div(dotStyle.Sheet(), tone),
				h.Span(markText.Sheet(), tone, h.BindAttr("data-wide", func(t *rx.Track) string { side, _ := l.markAt(t, widePrint); return string(side) }),
					h.BindAttr("data-mid", func(t *rx.Track) string { side, _ := l.markAt(t, midPrint); return string(side) }),
					h.BindAttr("data-small", func(t *rx.Track) string { side, _ := l.markAt(t, smallPrint); return string(side) }),
					css.BindProp("--back", func(t *rx.Track) string { return "-" + percent(x(t)) }),
					h.Text(func(t *rx.Track) string { return newest(l.Mark(t)).Text }))))
	})
}

// appears lets something come in at the end of the drawing.
func appears(ctx context.Context, name string) h.Item {
	v := visitOf(ctx)
	first := v.first(name)
	return h.OnMount(func(ctx context.Context, el *h.ElRef) {
		if first && v.moves(el) {
			newMover(ctx, el).play(movement{wait: drawWait + drawTime - dropTime, time: dropTime, ease: easeOut, frames: []graphics.Keyframe{{"opacity": "0"}, {"opacity": "1"}}}, nil)
		}
	})
}

// pointer is the hair and the dot at the day somebody points at.
func (s *stage) pointer(spot spotter) h.Node {
	// A chosen stretch has no place of its own. The dot fades where it was, and does not run into the
	// corner on its way out.
	var lastX, lastY float64
	at := func(t *rx.Track) (x, y float64) {
		part, _ := s.active(t)
		if x, y, found := spot(t, part.ID); found {
			lastX, lastY = x, y
		}
		return lastX, lastY
	}
	on := h.BindAttr("data-on", func(t *rx.Track) string { _, pointed := s.active(t); return boolText(pointed) })
	x := func(t *rx.Track) float64 { x, _ := at(t); return x }
	return h.Fragment(
		h.Div(layerQuick(), on, placed(x, rx.Const(0.0)), h.Div(hairStyle.Sheet())),
		h.Div(layerQuick(), on, h.Data("pointer", ""), placed(x, func(t *rx.Track) float64 { _, y := at(t); return y }), h.Div(dotStyle.Sheet())))
}

func layerQuick() h.Item {
	return h.Group(quickPlace.Sheet(), h.Aria("hidden", "true"))
}
