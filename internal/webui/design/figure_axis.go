// SPDX-License-Identifier: MIT

package design

import (
	"context"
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
// figure says where an amount stands in a wide and in a narrow window.
func ruleAmounts(scaleOf rx.Getter[scale], words func(value float64, t *rx.Track) string, figure func(value float64, t *rx.Track) (wide, small figureAt)) h.Node {
	return atRules(scaleOf, func(value float64) h.Node {
		return h.Span(ruleText.Sheet(),
			h.BindAttr("data-wide", func(t *rx.Track) string { wide, _ := figure(value, t); return string(wide) }),
			h.BindAttr("data-small", func(t *rx.Track) string { _, small := figure(value, t); return string(small) }),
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

// free finds the side of a rule where its amount lies neither on something that is taken nor on one of
// the lines of the drawing, and returns its box there.
func (p print) free(text string, inset, y float64, taken []box, lines [][]float64) (figureAt, box) {
	for _, at := range []figureAt{aboveRule, underRule, aboveEnd, underEnd} {
		own := p.figure(text, inset, y, at)
		crossed := func(line []float64) bool { return p.crosses(line, own) }
		if own.top >= 0 && !slices.ContainsFunc(taken, own.meets) && !slices.ContainsFunc(lines, crossed) {
			return at, own
		}
	}
	return leftOut, box{}
}

// amount is free for one of the amounts of the axis. The lowest and the highest one say how much the
// height means, so they stay even where a line runs behind them.
func (p print) amount(s scale, value float64, text string, taken []box, lines [][]float64) (figureAt, box) {
	at, own := p.free(text, axisInset, s.down(value), taken, lines)
	if said := slices.DeleteFunc(rules(s), func(v float64) bool { return atFoot(s, v) }); at == leftOut && len(said) > 0 && (value == said[0] || value == said[len(said)-1]) {
		return p.free(text, axisInset, s.down(value), taken, nil)
	}
	return at, own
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

// figure keeps the amounts of the axis clear of the lines.
func (l *linePicture) figure(value float64, t *rx.Track) (wide, small figureAt) {
	lines, text, s := l.strokes(t), l.money(value, t), l.scaleOf(t)
	in := func(p print) figureAt {
		taken := l.things(t, p)
		if _, words := l.beside(t, p); words != (box{}) {
			taken = append(taken, words)
		}
		at, _ := p.amount(s, value, text, taken, lines)
		return at
	}
	return in(widePrint), in(smallPrint)
}

// strokes are the lines that are drawn.
func (l *linePicture) strokes(t *rx.Track) [][]float64 {
	out := [][]float64{l.outline(t, l.Line(t), l.stepped()), l.wake(t)}
	if l.Other != nil {
		out = append(out, l.outline(t, l.Other(t), l.stepped()))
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
	return []css.Rule{rule(above, up), rule(aboveRight, up+right), rule(aboveLeft, up+left), rule(underRight, right), rule(underLeft, left)}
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
// else, and their box there. Where nothing is free they at least keep off the lines.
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
	for _, taken := range [][]box{things, nil} {
		for _, at := range sides {
			own := p.beside(mark.Text, x, y, at)
			crossed := func(line []float64) bool { return p.crosses(line, own) }
			if own.left >= 0 && own.right <= p.width && own.top >= 0 && own.bottom <= p.height && !slices.ContainsFunc(taken, own.meets) && !slices.ContainsFunc(lines, crossed) {
				return at, own
			}
		}
	}
	if y > 0.8 {
		return above, p.beside(mark.Text, x, y, above)
	}
	return under, p.beside(mark.Text, x, y, under)
}

// things are the boxes of the drops, and of the amount to keep with its rule.
func (l *linePicture) things(t *rx.Track, p print) []box {
	var out []box
	if l.Drops != nil {
		for _, f := range l.falls(t) {
			drop := box{left: f.x*p.width - 6*f.big, right: f.x*p.width + 6*f.big, top: f.to * p.height, bottom: f.to*p.height + 16*f.big}
			if f.comes {
				drop.top, drop.bottom = drop.top-16*f.big, drop.top
			}
			out = append(out, drop)
		}
	}
	s, keep := l.scaleOf(t), l.keeping(t)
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

// figure keeps the amounts of the axis clear of the edges of the bands, and of the words on them.
func (b *bandsPicture) figure(value float64, t *rx.Track) (wide, small figureAt) {
	lines, flags, names := b.strokes(t), b.flags(t), b.tags(t)
	text, s := b.money(value, t), b.scaleOf(t)
	wide, _ = widePrint.amount(s, value, text, append(widePrint.taken(flags, wideBerth), widePrint.tagged(names)...), lines)
	small, _ = smallPrint.amount(s, value, text, append(smallPrint.taken(flags, smallBerth), smallPrint.tagged(names)...), lines)
	return wide, small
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

// inUse are the boxes of all words of a drawing but the name of the line.
func (b *bandsPicture) inUse(t *rx.Track, p print, pick func(flag) berth) []box {
	out, lines, s := append(p.taken(b.flags(t), pick), p.tagged(b.tags(t))...), b.strokes(t), b.scaleOf(t)
	words := slices.Clone(out)
	for _, value := range rules(s) {
		if at, own := p.amount(s, value, b.money(value, t), words, lines); at != leftOut {
			out = append(out, own)
		}
	}
	return out
}

// named returns the place for the name of the line, where it is clear of all other words in a wide
// and in a narrow window. Where there is none the line has no name: the marks say enough.
func (b *bandsPicture) named(t *rx.Track) (x, y float64, found bool) {
	line, name := b.days(t), b.LineName.Resolve(b.words)
	if len(line) == 0 {
		return 0, 0, false
	}
	wide, small := b.inUse(t, widePrint, wideBerth), b.inUse(t, smallPrint, smallBerth)
	for _, share := range []float64{0.33, 0.42, 0.6, 0.5, 0.2, 0.75} {
		x, y, _ = b.spot(t, dayID(line[int(share*float64(len(line)-1))].Day))
		free := func(p print, taken []box) bool {
			own := p.words(name, 0.5, y, 0)
			shift := (x - 0.5) * p.width
			own.left, own.right = own.left+shift, own.right+shift
			return own.top >= 0 && own.left >= 0 && own.right <= p.width && !slices.ContainsFunc(taken, own.meets)
		}
		if free(widePrint, wide) && free(smallPrint, small) {
			return x, y, true
		}
	}
	return 0, 0, false
}
