// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// namePlace is where the name of a line stands: at a point of it, on one of its sides.
type namePlace struct {
	x, y float64
	at   side
}

// namePlaces are the places of the two names.
type namePlaces struct{ line, other namePlace }

// names stand beside the lines, so that nobody has to look them up in a legend.
func (l *linePicture) names(ctx context.Context) h.Node {
	if l.Other == nil {
		return h.Fragment()
	}
	line := func(t *rx.Track) string { line, _ := l.called(t); return line }
	other := func(t *rx.Track) string { _, other := l.called(t); return other }
	name := func(text rx.Getter[string], quiet bool, place func(namePlaces) namePlace) h.Node {
		at := func(t *rx.Track) namePlace { return place(l.named(t)) }
		return h.Div(layerStyle.Sheet(), placedStyle.Sheet(), h.Aria("hidden", "true"),
			placed(func(t *rx.Track) float64 { return at(t).x }, func(t *rx.Track) float64 { return at(t).y }),
			h.Div(markPoint.Sheet(), h.Span(endText.Sheet(), h.Data("other", boolText(quiet)), h.BindAttr("data-side", func(t *rx.Track) string { return string(at(t).at) }), h.Text(text))))
	}
	return h.Fragment(name(other, true, func(p namePlaces) namePlace { return p.other }), name(line, false, func(p namePlaces) namePlace { return p.line }))
}

// called are the names of the two lines. A line that is not there has none.
func (l *linePicture) called(t *rx.Track) (line, other string) {
	if len(l.Other(t)) > 0 {
		other = l.OtherName.Getter(l.words)(t)
	}
	return l.Name.Getter(l.words)(t), other
}

func (l *linePicture) naming(t *rx.Track) namePlaces {
	if l.Other == nil {
		return namePlaces{}
	}
	line, other := l.called(t)
	return l.nameThem(t, line, other)
}

// nameThem finds a place for each name that is clear of the lines and of all other words, in a wide and
// in a narrow window. Where there is none, a name goes before the amounts of the axis: they make room for
// it, see figures.
func (l *linePicture) nameThem(t *rx.Track, line, other string) namePlaces {
	prints := []print{widePrint, midPrint, smallPrint}
	lines, s := l.strokes(t), l.scaleOf(t)
	taken, things := make([][]box, len(prints)), make([][]box, len(prints))
	for i, p := range prints {
		things[i] = l.things(t, p)
		if _, words := l.beside(t, p); words != (box{}) {
			things[i] = append(things[i], words)
		}
		taken[i] = p.withAmounts(slices.Clone(things[i]), p.amounts(s, func(value float64) string { return l.money(value, t) }, things[i], lines))
	}
	place := func(points []DayAmount, text string, share float64, over bool) namePlace {
		at, free := l.nameAt(t, points, text, share, over, prints, taken, lines)
		if !free {
			at, _ = l.nameAt(t, points, text, share, over, prints, things, lines)
		}
		return at
	}
	above := l.above(t)
	var out namePlaces
	out.other = place(l.Other(t), other, 0.6, above)
	for i, p := range prints {
		own := p.named(other, out.other)
		taken[i], things[i] = append(taken[i], own), append(things[i], own)
	}
	out.line = place(l.known(t), line, 0.4, !above)
	return out
}

// nameAt looks for the place of a name along its line, first near share and on the outer side: above a
// line that falls there is room to the right, and above one that climbs to the left. When no day has a
// free place, as on a picture of three days, it looks between the days too. Where nothing is
// free it takes the first place where the whole name is on the drawing, and says so.
func (l *linePicture) nameAt(t *rx.Track, points []DayAmount, text string, share float64, over bool, prints []print, taken [][]box, lines [][]float64) (at namePlace, free bool) {
	if len(points) == 0 || text == "" {
		return namePlace{at: aboveRight}, true
	}
	climbs := points[0].Amount.Amount < points[len(points)-1].Amount.Amount
	sides := []side{aboveRight, underLeft, aboveLeft, underRight}
	switch {
	case over && climbs:
		sides = []side{aboveLeft, underRight, aboveRight, underLeft}
	case !over && climbs:
		sides = []side{underRight, aboveLeft, underLeft, aboveRight}
	case !over:
		sides = []side{underLeft, aboveRight, underRight, aboveLeft}
	}
	along, down := l.across(t), l.scaleOf(t)
	spot := func(share float64, at side, between bool) namePlace {
		way := share * float64(len(points)-1)
		i := int(way)
		x, y := along(points[i].Day, i), down.down(PlotValue(points[i].Amount))
		if next, part := i+1, way-float64(i); between && next < len(points) {
			x += part * (along(points[next].Day, next) - x)
			y += part * (down.down(PlotValue(points[next].Amount)) - y)
		}
		return namePlace{x, y, at}
	}
	first, whole := spot(share, sides[0], false), false
	clear := func(place namePlace) bool {
		out := true
		for i, p := range prints {
			own := p.named(text, place)
			if own.left < 0 || own.right > p.width || own.top < 0 || own.bottom > p.height {
				return false
			}
			out = out && !slices.ContainsFunc(taken[i], own.meets) && !slices.ContainsFunc(lines, func(line []float64) bool { return p.crosses(line, own) })
		}
		if !whole {
			first, whole = place, true
		}
		return out
	}
	for _, between := range []bool{false, true} {
		if between && l.stepped() {
			break // a line in steps does not run straight from one day to the next
		}
		for _, away := range []float64{0, 0.1, 0.2, 0.3, 0.4, 0.5, 0.6} {
			for _, now := range []float64{share + away, share - away} {
				for _, side := range sides {
					if place := spot(math.Min(math.Max(now, 0), 1), side, between); clear(place) {
						return place, true
					}
				}
			}
		}
	}
	return first, false
}

// named is the box of the name of a line.
func (p print) named(text string, place namePlace) box {
	width, out := p.letter*float64(len([]rune(text))+1), box{left: place.x*p.width + 4, top: place.y*p.height + 4}
	if place.at == aboveLeft || place.at == underLeft {
		out.left = place.x*p.width - 4 - width
	}
	if place.at == aboveLeft || place.at == aboveRight {
		out.top = place.y*p.height - 21
	}
	out.right, out.bottom = out.left+width, out.top+17
	return out
}

// crosses reports that a line runs through a box, or along one of its ends: an upright line has a width
// too, and in a window of another size it moves a little against the words.
func (p print) crosses(line []float64, own box) bool {
	const berth = 4
	ink, there := p.stroke(line, (own.left-berth)/p.width, (own.right+berth)/p.width)
	return there && ink.meets(own)
}

// above reports whether the other line runs above this one, so that the two names go to the two
// outer sides.
func (l *linePicture) above(t *rx.Track) bool {
	line, other := l.known(t), l.Other(t)
	i := min(len(line), len(other)) / 2
	return i < len(line) && i < len(other) && other[i].Amount.Amount > line[i].Amount.Amount
}
