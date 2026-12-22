// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// figureAt is where the amount of a rule stands.
type figureAt string

const (
	underRule figureAt = ""
	aboveRule figureAt = "above"
	leftOut   figureAt = "none" // something that says more stands on both sides of the rule
)

// lineInset and bandInset are how far from the left edge of the drawing the amounts begin, in pixels.
const (
	lineInset = 24
	bandInset = 8
)

// paper is the ruled paper of a drawing, with the amounts at the rules. figure says where an amount
// stands in a wide and in a narrow window.
func paper(scaleOf rx.Getter[scale], words func(value float64, t *rx.Track) string, figure func(value float64, t *rx.Track) (wide, small figureAt)) h.Node {
	return h.ForSlice(func(t *rx.Track) []float64 { return rules(scaleOf(t)) },
		func(at float64) float64 { return at }, func(a, b float64) bool { return a == b },
		func(_ context.Context, at rx.Read[float64], _ rx.Read[int]) h.Node {
			value := at.Peek()
			return h.Div(layerStyle.Sheet(), across0(func(t *rx.Track) float64 { return scaleOf(t).down(value) }), h.Aria("hidden", "true"),
				h.Div(ruleStyle.Sheet(), h.Data("zero", boolText(value == 0)), h.Span(ruleText.Sheet(),
					h.BindAttr("data-wide", func(t *rx.Track) string { wide, _ := figure(value, t); return string(wide) }),
					h.BindAttr("data-small", func(t *rx.Track) string { _, small := figure(value, t); return string(small) }),
					h.Text(func(t *rx.Track) string {
						// An amount at the very foot would hang into the days.
						if atFoot(scaleOf(t), value) {
							return ""
						}
						return words(value, t)
					}))))
		})
}

func atFoot(s scale, value float64) bool { return s.down(value) > 0.93 }

// rules are the amounts that get a rule. One at the very foot has no room for its amount.
func rules(s scale) []float64 {
	return slices.DeleteFunc(ruling(s.low, s.high), func(value float64) bool { return value != 0 && atFoot(s, value) })
}

// figure is the box of an amount beside its rule.
func (p print) figure(text string, inset, y float64, at figureAt) box {
	top := y*p.height + 3
	if at == aboveRule {
		top = y*p.height - 17
	}
	return box{left: inset, right: inset + p.letter*float64(len([]rune(text))+1), top: top, bottom: top + 14}
}

// free finds the side of a rule where its amount lies neither on something that is taken nor on one of
// the lines of the drawing, and returns its box there.
func (p print) free(text string, inset, y float64, taken []box, lines [][]float64) (figureAt, box) {
	for _, at := range []figureAt{underRule, aboveRule} {
		own := p.figure(text, inset, y, at)
		crossed := func(line []float64) bool {
			ink, there := p.stroke(line, own.left/p.width, own.right/p.width)
			return there && ink.meets(own)
		}
		if own.top >= 0 && !slices.ContainsFunc(taken, own.meets) && !slices.ContainsFunc(lines, crossed) {
			return at, own
		}
	}
	return leftOut, box{}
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
	lines := [][]float64{l.outline(t, l.Line(t), l.stepped()), l.wake(t)}
	if l.Other != nil {
		lines = append(lines, l.outline(t, l.Other(t), false))
	}
	text, y := l.money(value, t), l.scaleOf(t).down(value)
	wide, _ = widePrint.free(text, lineInset, y, nil, lines)
	small, _ = smallPrint.free(text, lineInset, y, nil, lines)
	return wide, small
}

// figure keeps the amounts of the axis clear of the edges of the bands, and of the words on them.
func (b *bandsPicture) figure(value float64, t *rx.Track) (wide, small figureAt) {
	lines, flags, names := b.strokes(t), b.flags(t), b.tags(t)
	text, y := b.money(value, t), b.scaleOf(t).down(value)
	wide, _ = widePrint.free(text, bandInset, y, append(widePrint.taken(flags, wideBerth), widePrint.tagged(names)...), lines)
	small, _ = smallPrint.free(text, bandInset, y, append(smallPrint.taken(flags, smallBerth), smallPrint.tagged(names)...), lines)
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
		if at, own := p.free(b.money(value, t), bandInset, s.down(value), words, lines); at != leftOut {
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
