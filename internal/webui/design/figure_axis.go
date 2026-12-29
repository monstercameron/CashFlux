// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// figureAt is where the amount of a rule stands.
type figureAt string

const (
	underRule figureAt = ""
	aboveRule figureAt = "above"
	underEnd  figureAt = "under-end" // at the other edge of the drawing
	aboveEnd  figureAt = "above-end"
	leftOut   figureAt = "none" // something that says more stands on both sides of the rule
)

// axisInset is how far from the left edge of the drawing the amounts begin, in pixels.
const axisInset = 8

// paper is the ruled paper of a drawing.
func paper(scaleOf rx.Getter[scale]) h.Node {
	return atRules(scaleOf, func(value float64) h.Node { return h.Div(ruleStyle.Sheet(), h.Data("zero", boolText(value == 0))) })
}

// ruleAmounts are the amounts at the rules. They come after the ink, so that no line runs through them.
// places says where they stand.
func ruleAmounts(ctx context.Context, scaleOf rx.Getter[scale], words func(value float64, t *rx.Track) string, places rx.Getter[axisPlaces]) h.Node {
	found := rx.NewMemoEqual(ctx, axisPlaces.same, places)
	return atRules(scaleOf, func(value float64) h.Node {
		return h.Span(ruleText.Sheet(),
			h.BindAttr("data-wide", func(t *rx.Track) string { return sideOf(found.Get(t).wide, value) }),
			h.BindAttr("data-mid", func(t *rx.Track) string { return sideOf(found.Get(t).mid, value) }),
			h.BindAttr("data-small", func(t *rx.Track) string { return sideOf(found.Get(t).small, value) }),
			// An amount at the very foot would hang into the days.
			h.BindAttr("data-said", func(t *rx.Track) string { return boolText(!atFoot(scaleOf(t), value)) }),
			h.Text(func(t *rx.Track) string { return words(value, t) }))
	})
}

func atRules(scaleOf rx.Getter[scale], draw func(value float64) h.Node) h.Node {
	return h.ForSlice(func(t *rx.Track) []float64 { return rules(scaleOf(t)) },
		func(at float64) float64 { return at }, func(a, b float64) bool { return a == b },
		func(_ context.Context, at rx.Read[float64], _ rx.Read[int]) h.Node {
			value := at.Peek()
			return h.Div(layerStyle.Sheet(), across0(func(t *rx.Track) float64 { return scaleOf(t).down(value) }), h.Aria("hidden", "true"), draw(value))
		})
}

func atFoot(s scale, value float64) bool { return s.down(value) > 0.93 }

// rules are the amounts that get a rule. One at the very foot has no room for its amount.
func rules(s scale) []float64 {
	return slices.DeleteFunc(ruling(s.low, s.high), func(value float64) bool { return value != 0 && atFoot(s, value) })
}

// figure is the box of an amount beside its rule.
func (p print) figure(text string, inset, y float64, at figureAt) box {
	top, width := y*p.height+3, p.letter*float64(len([]rune(text))+1)
	if at == aboveRule || at == aboveEnd {
		top = y*p.height - 17
	}
	left := inset
	if at == underEnd || at == aboveEnd {
		left = p.width - inset - width
	}
	return box{left: left, right: left + width, top: top, bottom: top + 14}
}

// anySide are the sides of a rule in the order they are tried.
var anySide = []figureAt{aboveRule, underRule, aboveEnd, underEnd}

// free finds the side of a rule where its amount lies neither on something that is taken nor on one of
// the lines of the drawing, and returns its box there.
func (p print) free(text string, inset, y float64, taken []box, lines [][]float64, sides []figureAt) (figureAt, box) {
	for _, at := range sides {
		own := p.figure(text, inset, y, at)
		crossed := func(line []float64) bool { return p.crosses(line, own) }
		if own.top >= 0 && own.bottom <= p.height && !slices.ContainsFunc(taken, own.meets) && !slices.ContainsFunc(lines, crossed) {
			return at, own
		}
	}
	return leftOut, box{}
}

// amounts places the amounts of the axis. They stand under each other on one side where all of them are
// free there, because that reads as one axis. Otherwise each stands where it is free. The lowest and the
// highest one say how much the height means, so they stay even where a line runs behind them.
func (p print) amounts(s scale, words func(value float64) string, taken []box, lines [][]float64) map[float64]amountPlace {
	said := slices.DeleteFunc(rules(s), func(value float64) bool { return atFoot(s, value) })
	for _, sides := range [][]figureAt{{aboveRule, underRule}, {aboveEnd, underEnd}} {
		out := map[float64]amountPlace{}
		for _, value := range said {
			at, own := p.free(words(value), axisInset, s.down(value), taken, lines, sides)
			if at == leftOut {
				break
			}
			out[value] = amountPlace{at, own}
		}
		if len(out) == len(said) {
			return out
		}
	}
	out := map[float64]amountPlace{}
	for i, value := range said {
		at, own := p.free(words(value), axisInset, s.down(value), taken, lines, anySide)
		if at == leftOut && (i == 0 || i == len(said)-1) {
			at, own = p.free(words(value), axisInset, s.down(value), taken, nil, anySide)
		}
		out[value] = amountPlace{at, own}
	}
	return out
}

// amountPlace is where an amount of the axis stands, and its box there.
type amountPlace struct {
	at  figureAt
	own box
}

// axisPlaces are the places of the amounts of the axis in drawings of three widths.
type axisPlaces struct{ wide, mid, small map[float64]amountPlace }

func (a axisPlaces) same(b axisPlaces) bool {
	return maps.Equal(a.wide, b.wide) && maps.Equal(a.mid, b.mid) && maps.Equal(a.small, b.small)
}

// sideOf is where the amount of a rule stands. One without a place is not written.
func sideOf(places map[float64]amountPlace, value float64) string {
	if place, found := places[value]; found {
		return string(place.at)
	}
	return string(leftOut)
}

// stroke is the box of a line, given as x and y in turn, between two places from left to right.
func (p print) stroke(line []float64, from, to float64) (box, bool) {
	out, there := box{left: from * p.width, right: to * p.width}, false
	add := func(y float64) {
		y *= p.height
		if !there {
			out.top, out.bottom, there = y-1.5, y+1.5, true
		}
		out.top, out.bottom = min(out.top, y-1.5), max(out.bottom, y+1.5)
	}
	for i := 0; i+3 < len(line); i += 2 {
		x, y, nextX, nextY := line[i], line[i+1], line[i+2], line[i+3]
		if nextX < from || x > to {
			continue
		}
		if nextX == x {
			add(y)
			add(nextY)
			continue
		}
		for _, at := range []float64{max(x, from), min(nextX, to)} {
			add(y + (nextY-y)*(at-x)/(nextX-x))
		}
	}
	return out, there
}

// markPlace is where the marked point's words stand, and their box there.
type markPlace struct {
	at  side
	own box
}

// markPlaces holds the mark placement across the three drawing widths so figures() and mark()
// share one calculation per update.
type markPlaces struct {
	wide, mid, small markPlace
}

func (l *linePicture) computeMarkPlaces(t *rx.Track) markPlaces {
	place := func(p print) markPlace {
		at, own := l.beside(t, p)
		return markPlace{at: at, own: own}
	}
	return markPlaces{wide: place(widePrint), mid: place(midPrint), small: place(smallPrint)}
}

func (l *linePicture) markAt(t *rx.Track, p print) (side, box) {
	if l.marked == nil {
		return l.beside(t, p)
	}
	mp := l.marked(t)
	switch p {
	case widePrint:
		return mp.wide.at, mp.wide.own
	case midPrint:
		return mp.mid.at, mp.mid.own
	default:
		return mp.small.at, mp.small.own
	}
}

// figures keeps the amounts of the axis clear of the lines and of their names.
func (l *linePicture) figures(t *rx.Track) axisPlaces {
	lines, s, names := l.strokes(t), l.scale(t), l.named
	if names == nil {
		names = l.naming
	}
	places := names(t)
	in := func(p print) map[float64]amountPlace {
		taken := l.things(t, p)
		if _, words := l.markAt(t, p); words != (box{}) {
			taken = append(taken, words)
		}
		if l.Other != nil {
			line, other := l.called(t)
			taken = append(taken, p.named(line, places.line), p.named(other, places.other))
		}
		return p.amounts(s, func(value float64) string { return l.money(value, t) }, taken, lines)
	}
	return axisPlaces{in(widePrint), in(midPrint), in(smallPrint)}
}

// strokes are the lines that are drawn.
func (l *linePicture) strokes(t *rx.Track) [][]float64 {
	out := [][]float64{l.outline(t, l.Line(t), l.stepped()), l.wake(t)}
	if l.Other != nil {
		out = append(out, l.otherWay(t))
	}
	if l.Expected != nil {
		out = append(out, l.outline(t, goingOn(l.Line(t), l.Expected(t)), false))
	}
	return out
}

// side is where the words of a point stand, seen from the point.
type side string

const (
	under      side = "under"
	above      side = "above"
	underRight side = "under-right"
	underLeft  side = "under-left"
	nowhere    side = "none"
	aboveRight side = "above-right"
	aboveLeft  side = "above-left"
)

// sides are in the order they are tried. A line that falls to its lowest point is clear above it to
// the right, and one that climbs away from it to the left.
var sides = []side{under, above, aboveRight, aboveLeft, underRight, underLeft}

// sideRules place the words of a point. They stand under it when nothing else is said.
func sideRules(window string) []css.Rule {
	rule := func(at side, words string) css.Rule {
		return css.AttrSel(`[data-`+window+`="`+string(at)+`"]`, css.Decls(words))
	}
	const up, right, left = "inset-block: auto calc(100% + var(--fw-space-sm)); ", "translate: 0; margin-inline-start: 0.625rem", "translate: -100%; margin-inline-start: -0.625rem"
	return []css.Rule{rule(nowhere, "display: none"), rule(above, up), rule(aboveRight, up+right), rule(aboveLeft, up+left), rule(underRight, right), rule(underLeft, left)}
}

// beside is the box of some words on one side of a point.
func (p print) beside(text string, x, y float64, at side) box {
	width := p.letter * float64(len([]rune(text))+1)
	out := box{left: (p.width - width) * x, top: y*p.height + 11}
	switch at {
	case aboveRight, underRight:
		out.left = x*p.width + 10
	case aboveLeft, underLeft:
		out.left = x*p.width - 10 - width
	}
	if at == above || at == aboveRight || at == aboveLeft {
		out.top = y*p.height - 32
	}
	out.right, out.bottom = out.left+width, out.top+21
	return out
}

// beside finds the side of the marked point where its words lie neither on a line nor on anything
// else, and their box there. Where nothing is free they at least keep off the lines. They are left out
// rather than hide a part of one: the line above the drawing says the same while nobody points.
func (l *linePicture) beside(t *rx.Track, p print) (side, box) {
	if l.Mark == nil || l.Mark(t) == nil {
		return under, box{}
	}
	mark := l.Mark(t)
	x, y, found := l.spot(t, dayID(mark.Day))
	if !found {
		return under, box{}
	}
	lines, things := l.strokes(t), l.things(t, p)
	crossed := func(at side) bool {
		return slices.ContainsFunc([]print{p, p.tall(), p.slim()}, func(p print) bool {
			own := p.beside(mark.Text, x, y, at)
			own.top, own.bottom = own.top-hairBerth, own.bottom+hairBerth
			return slices.ContainsFunc(lines, func(line []float64) bool { return p.crosses(line, own) })
		})
	}
	for _, taken := range [][]box{things, nil} {
		for _, at := range sides {
			own := p.beside(mark.Text, x, y, at)
			if own.left >= -overEdge && own.right <= p.width+overEdge && own.top >= 0 && own.bottom <= p.height && !slices.ContainsFunc(taken, own.meets) && !crossed(at) {
				return at, own
			}
		}
	}
	return nowhere, box{}
}

// overEdge is how far words may reach past the drawing, in pixels: the paper around them does no harm there.
const overEdge = 8

// hairBerth is how far the words of a point stay above and below a line, in pixels: a drawing is a little higher
// in a window than its print.
const hairBerth = 2

// things are the boxes of the drops, and of the amount to keep with its rule.
func (l *linePicture) things(t *rx.Track, p print) []box {
	var out []box
	if l.Drops != nil {
		for _, f := range l.fallsOf(t) {
			drop := box{left: f.x*p.width - 6*f.big, right: f.x*p.width + 6*f.big, top: f.to * p.height, bottom: f.to*p.height + 16*f.big}
			if f.comes {
				drop.top, drop.bottom = drop.top-16*f.big, drop.top
			}
			out = append(out, drop)
		}
	}
	s, keep := l.scale(t), l.keeping(t)
	if l.Keep != nil && keep > s.low && keep < s.high {
		at := s.down(keep) * p.height
		width := p.letter * float64(len([]rune(l.keepWords(t)))+1)
		out = append(out, box{right: p.width, top: at - 1, bottom: at + 1}, box{left: p.width - axisInset - width, right: p.width, top: at, bottom: at + 17})
	}
	return out
}

func (l *linePicture) keepWords(t *rx.Track) string {
	return i18n.T(l.words, "web.picture.keep", i18n.Str("amount", AmountText(l.Keep(t))))
}

// freeAcross finds the first side clear across every size in prints, returning the box at prints[0].
func freeAcross(prints []print, text string, inset, y float64, taken [][]box, lines [][]float64, sides []figureAt) (figureAt, box) {
	for _, at := range sides {
		clear := true
		for i, p := range prints {
			own := p.figure(text, inset, y, at)
			crossed := func(line []float64) bool { return p.crosses(line, own) }
			if own.top < 0 || own.bottom > p.height || slices.ContainsFunc(taken[i], own.meets) || slices.ContainsFunc(lines, crossed) {
				clear = false
				break
			}
		}
		if clear {
			return at, prints[0].figure(text, inset, y, at)
		}
	}
	return leftOut, box{}
}

// amountsAcross is amounts checked against every size in prints so that an axis amount stays clear
// across the whole width range of a container query (for example 768 and 1024 px in midPlot).
func amountsAcross(prints []print, s scale, words func(value float64) string, taken [][]box, lines [][]float64) map[float64]amountPlace {
	said := slices.DeleteFunc(rules(s), func(value float64) bool { return atFoot(s, value) })
	for _, sides := range [][]figureAt{{aboveRule, underRule}, {aboveEnd, underEnd}} {
		out := map[float64]amountPlace{}
		for _, value := range said {
			at, own := freeAcross(prints, words(value), axisInset, s.down(value), taken, lines, sides)
			if at == leftOut {
				break
			}
			out[value] = amountPlace{at, own}
		}
		if len(out) == len(said) {
			return out
		}
	}
	out := map[float64]amountPlace{}
	for i, value := range said {
		at, own := freeAcross(prints, words(value), axisInset, s.down(value), taken, lines, anySide)
		if at == leftOut && (i == 0 || i == len(said)-1) {
			at, own = freeAcross(prints, words(value), axisInset, s.down(value), taken, nil, anySide)
		}
		out[value] = amountPlace{at, own}
	}
	return out
}

// midBandPrints spans the real plot sizes inside midPlot (30rem..50rem): side-by-side panels (520x192)
// and full-width 768/1024 px charts (675x240, 780x265).
var midBandPrints = []print{
	{width: 675, height: 240, letter: 7, line: 26, first: 34},
	{width: 520, height: 192, letter: 7, line: 26, first: 34},
	{width: 780, height: 265, letter: 7, line: 26, first: 34},
}

// figures keeps the amounts of the axis clear of the edges of the bands, and of the words on them.
func (b *bandsPicture) figures(t *rx.Track) axisPlaces {
	lines, flags, names, s := b.strokes(t), b.flags(t), b.tags(t), b.scaleOf(t)
	takenFor := func(p print, pick func(flag) berth, withTags bool) []box {
		taken := p.taken(flags, pick)
		if withTags {
			taken = append(taken, p.tagged(names)...)
		}
		return taken
	}
	in := func(p print, pick func(flag) berth, withTags bool) map[float64]amountPlace {
		return p.amounts(s, func(value float64) string { return b.money(value, t) }, takenFor(p, pick, withTags), lines)
	}
	midTaken := make([][]box, len(midBandPrints))
	for i, p := range midBandPrints {
		midTaken[i] = takenFor(p, midBerth, true)
	}
	mid := amountsAcross(midBandPrints, s, func(value float64) string { return b.money(value, t) }, midTaken, lines)
	return axisPlaces{in(widePrint, wideBerth, true), mid, in(smallPrint, smallBerth, false)}
}

// strokes are the lines that are drawn: the outer edges of the bands, and the sum.
func (b *bandsPicture) strokes(t *rx.Track) [][]float64 {
	line, place, s := b.days(t), b.line.across(t), b.scaleOf(t)
	out := [][]float64{b.outline(t)}
	for _, l := range b.layers(t) {
		edge := make([]float64, 0, 2*len(line))
		for i, p := range line {
			edge = append(edge, place(p.Day, i), s.down(l.uppr[i]))
		}
		out = append(out, edge)
	}
	return out
}

// tagged are the boxes of the names that stand on their bands.
func (p print) tagged(names []tag) []box {
	var out []box
	for _, g := range names {
		if g.room {
			half := p.letter * float64(len([]rune(g.text))+1) / 2
			out = append(out, box{left: g.x*p.width - half, right: g.x*p.width + half, top: g.y*p.height - 9, bottom: g.y*p.height + 9})
		}
	}
	return out
}

// withAmounts adds the boxes of the amounts of the axis to what is taken.
func (p print) withAmounts(taken []box, amounts map[float64]amountPlace) []box {
	for _, place := range amounts {
		if place.at != leftOut {
			taken = append(taken, place.own)
		}
	}
	return taken
}

// inUse are the boxes of all words of a drawing but the name of the line.
func (b *bandsPicture) inUse(t *rx.Track, p print, pick func(flag) berth, withTags bool) []box {
	out := p.taken(b.flags(t), pick)
	if withTags {
		out = append(out, p.tagged(b.tags(t))...)
	}
	return p.withAmounts(out, p.amounts(b.scaleOf(t), func(value float64) string { return b.money(value, t) }, out, b.strokes(t)))
}

// named returns the place for the name of the line, where it is clear of all other words in wide,
// mid and narrow windows. Where there is none the line has no name: the marks say enough.
func (b *bandsPicture) named(t *rx.Track) (x, y float64, found bool) {
	line, name := b.days(t), b.LineName.Resolve(b.words)
	if len(line) == 0 {
		return 0, 0, false
	}
	wide, mid, small := b.inUse(t, widePrint, wideBerth, true), b.inUse(t, midBandPrint, midBerth, true), b.inUse(t, smallPrint, smallBerth, false)
	for _, share := range []float64{0.33, 0.42, 0.6, 0.5, 0.2, 0.75} {
		x, y, _ = b.spot(t, dayID(line[int(share*float64(len(line)-1))].Day))
		free := func(p print, taken []box) bool {
			own := p.words(name, 0.5, y, 0)
			shift := (x - 0.5) * p.width
			own.left, own.right = own.left+shift, own.right+shift
			return own.top >= 0 && own.left >= 0 && own.right <= p.width && !slices.ContainsFunc(taken, own.meets)
		}
		if free(widePrint, wide) && free(midBandPrint, mid) && free(smallPrint, small) {
			return x, y, true
		}
	}
	return 0, 0, false
}
