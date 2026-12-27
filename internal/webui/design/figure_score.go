// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// ScorePart is one thing a score is made of: "Cash to fall back on", "12 of 25", "Would last 2.3
// months".
type ScorePart struct {
	ID, Name, Value, Note string
	// Short is a name of one or two words, such as "Cash", which stands beside the ring.
	Short string
	Tone  Tone
	// Points are the ones it has out of Of. Today are its points now, while a change is tried out,
	// and otherwise the same.
	Points, Of, Today int
}

func (p ScorePart) read() PicturePart {
	return PicturePart{ID: p.ID, Name: p.Name, Value: p.Value, Note: p.Note, Tone: p.Tone}
}

// ScoreReading is the score on a day, with the name of that day: "Nov".
type ScoreReading struct {
	Day    time.Time
	Name   string
	Points int
}

// ScoreOpts parameterises ScorePicture. The Of of all Parts add up to 100, and their Points less
// those of Off to Score.
type ScoreOpts struct {
	Score rx.Getter[int]
	// Today is the score now, while a change is tried out, and otherwise the same.
	Today rx.Getter[int]
	Parts rx.Getter[[]ScorePart]
	// Off is what is taken off on top of the parts. Without points it is not there.
	Off rx.Getter[ScorePart]
	// Chosen is the id of the part that is read out at rest.
	Chosen rx.Getter[string]
	// Months are the scores until today, oldest first. Fewer than two are not drawn.
	Months rx.Getter[[]ScoreReading]
	// Marks are scores that get a notch: where good begins.
	Marks []int
}

// ScorePicture draws a score as a dial that shows what it is made of. On the outer ring each part is
// as wide as its weight and filled as far as its points, so that what is empty is what it costs. The
// inner ring is their sum. What a change would add is drawn in pencil. The months stand beside it.
func ScorePicture(o ScoreOpts) Picture {
	return Picture{bare: true, rest: o.Chosen, draw: o.draw,
		parts: func(t *rx.Track) []PicturePart { return slices.Concat(o.made(t), o.months(t)) }}
}

// The dial is open at the bottom. It starts there on the left and goes round to the right. The
// drawing is 400 wide with the middle of the dial at 200, 200.
const (
	dialFrom, dialTurn             = 135.0, 270.0
	dialMiddle, dialWide, dialHigh = 200.0, 400.0, 340.0
	partRing, sumRing, sayRing     = 142.0, 110.0, 168.0
	// dialHole is the part of the drawing in the middle that belongs to no part.
	dialHole = 92.0
	// dialGap is the room between two parts, in points.
	dialGap = 0.9
)

// largeLetters is a frame that is narrow for the size of its letters, such as a phone at twice the
// size of text.
const largeLetters = "(max-width: 15rem)"

// made are the parts of the score, and what is taken off.
func (o ScoreOpts) made(t *rx.Track) []PicturePart {
	var out []PicturePart
	for _, p := range o.Parts(t) {
		out = append(out, p.read())
	}
	if off := o.Off(t); off.Points > 0 {
		out = append(out, off.read())
	}
	return out
}

func (o ScoreOpts) months(t *rx.Track) []PicturePart {
	list := o.Months(t)
	if len(list) < 2 {
		return nil
	}
	out := make([]PicturePart, len(list))
	for i, m := range list {
		out[i] = PicturePart{ID: "month " + dayID(m.Day), Name: m.Name, Value: strconv.Itoa(m.Points), at: column(i, len(list))}
	}
	return out
}

// column is the middle of the i-th of n columns.
func column(i, n int) float64 { return (float64(i) + 0.5) / float64(max(n, 1)) }

// How the numbers of the dial are laid out, so that they can all glide at once: first the score with
// what is taken off and today's score, then for each part its start, its weight, its points and
// today's points.
const (
	headNumbers = 3
	partNumbers = 4
)

func (o ScoreOpts) numbers(t *rx.Track) []float64 {
	out := []float64{float64(o.Score(t)), float64(o.Off(t).Points), float64(o.Today(t))}
	start := 0
	for _, p := range o.Parts(t) {
		out = append(out, float64(start), float64(p.Of), float64(p.Points), float64(p.Today))
		start += p.Of
	}
	return out
}

// blank is the dial before it is filled: the parts are there and have no points.
func blank(numbers []float64) []float64 {
	out := slices.Clone(numbers)
	for i := range out {
		if i < headNumbers || (i-headNumbers)%partNumbers >= 2 {
			out[i] = 0
		}
	}
	return out
}

// around is a point of the dial at a distance from its middle.
func around(points, distance float64) (x, y float64) {
	sin, cos := math.Sincos((dialFrom + dialTurn*points/100) * math.Pi / 180)
	return dialMiddle + distance*cos, dialMiddle + distance*sin
}

// arc is a piece of a ring, from one number of points to another. Nothing is no piece.
func arc(ring, from, to float64) string {
	if to-from < 0.05 {
		return ""
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	x1, y1 := around(from, ring)
	x2, y2 := around(to, ring)
	large := "0"
	if (to-from)*dialTurn/100 > 180 {
		large = "1"
	}
	return "M" + number(x1) + " " + number(y1) + "A" + number(ring) + " " + number(ring) + " 0 " + large + " 1 " + number(x2) + " " + number(y2)
}

// partArc is a part of the outer ring, from one share of its weight to another.
func partArc(numbers []float64, i int, from, to float64) string {
	start, of := at(numbers, headNumbers+i*partNumbers), at(numbers, headNumbers+i*partNumbers+1)
	if of <= dialGap {
		return ""
	}
	start, of = start+dialGap/2, of-dialGap
	return arc(partRing, start+of*from, start+of*to)
}

// shares are how far a part is filled, now and today.
func shares(numbers []float64, i int) (now, today float64) {
	of := at(numbers, headNumbers+i*partNumbers+1)
	if of <= 0 {
		return 0, 0
	}
	return at(numbers, headNumbers+i*partNumbers+2) / of, at(numbers, headNumbers+i*partNumbers+3) / of
}

// partAt is the id of the part at a place of the drawing, both from 0 to 1, or "" beside the ring.
func (o ScoreOpts) partAt(t *rx.Track, x, y float64) string {
	dx, dy := x*dialWide-dialMiddle, y*dialHigh-dialMiddle
	if math.Hypot(dx, dy) < dialHole {
		return ""
	}
	turned := math.Mod(math.Atan2(dy, dx)*180/math.Pi-dialFrom+720, 360)
	if turned > dialTurn {
		return ""
	}
	points, end := turned/dialTurn*100, 0.0
	for _, p := range o.Parts(t) {
		if end += float64(p.Of); points <= end {
			return p.ID
		}
	}
	return ""
}

var (
	scoreStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--ink: var(--fw-chart-1); display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md) var(--fw-space-xl); align-items: center"),
			css.Container("(min-width: 44rem)", css.Decls("grid-template-columns: minmax(0, 6fr) minmax(0, 5fr)")))
	}}
	// The reading of a part stands under the opening of the dial, that of a month over the months.
	dialPlace = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--read-side: center; --read-text: center; display: grid; grid-template-columns: minmax(0, 1fr); justify-items: center; gap: var(--fw-space-xs); min-width: 0"))
	}}
	monthsHead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--read-width: auto; display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline; gap: 0 var(--fw-space-md)"))
	}}
	monthsTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-weight: var(--fw-weight-semibold)"))
	}}
	dialStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; width: calc(100% - 1.5rem); max-width: 27rem; aspect-ratio: 400 / 340"),
			css.Container(largeLetters, css.Decls("width: 100%")))
	}}
	dialSheet = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; fill: none; pointer-events: none"))
	}}
	// The rest of a part that nobody points at steps back.
	segmentStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("stroke-width: 32"), css.AttrSel(`[data-on="false"]`, css.Decls("opacity: 0.45")),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("opacity var(--fw-duration-fast) var(--fw-ease)")))
	}}
	restStroke = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("stroke: color-mix(in srgb, var(--fw-border-strong) 45%, transparent)"))
	}}
	inkStroke    = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("stroke: var(--ink)")) }}
	pencilStroke = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("stroke: var(--fw-blue)")) }}
	offStroke    = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("stroke: var(--fw-amber)")) }}
	ringStyle    = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("stroke-width: 8")) }}
	notchStyle   = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("stroke: var(--fw-surface-elev); stroke-width: 3")) }}

	// The name and the points of a part begin outside of the ring, however wide they are. Where letters
	// are large and the dial is small they give way: the reading below it has them, and so has the list.
	dialSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline-start: var(--x); inset-block-start: var(--y); translate: var(--back-x) var(--back-y); font-size: var(--fw-text-sm); font-variant-numeric: tabular-nums lining-nums; line-height: 1.1; text-align: center; white-space: nowrap; color: var(--fw-muted); pointer-events: none"),
			css.AttrSel(`[data-now="true"]`, css.Decls("color: var(--fw-fg)")),
			css.AttrSel(`[data-tried="true"]`, css.Decls("font-weight: var(--fw-weight-semibold); color: var(--fw-blue)")),
			css.Container("(max-width: 30rem)", css.AttrSel(`[data-now="false"]`, css.Decls("display: none"))),
			css.Container(largeLetters, css.Decls("display: none")))
	}}
	// On a phone there is room for one name, that of the part that is read out. A name of two words then
	// takes two lines.
	dialName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block"),
			css.Container("(max-width: 52rem)", css.Decls("inline-size: min-content; margin-inline: auto; white-space: normal")),
			css.Container("(max-width: 30rem)", css.AttrSel(`[data-now="false"]`, css.Decls("display: none"))))
	}}
	dialCentre = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline: 25%; inset-block-start: 58.8%; translate: 0 -50%; display: grid; justify-items: center; gap: var(--fw-space-2xs); line-height: 1; text-align: center; pointer-events: none"))
	}}
	dialScore = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-family: var(--fw-font-display); font-size: min(17.5cqi, 4.75rem); font-variant-numeric: lining-nums; color: var(--fw-fg)"))
	}}
	dialUnder = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-size: var(--fw-text-sm); color: var(--fw-muted)"), css.AttrSel(`[data-tried="true"]`, css.Decls("font-weight: var(--fw-weight-semibold); color: var(--fw-blue)")),
			css.Container(largeLetters, css.AttrSel(`[data-tried="false"]`, css.Decls("display: none"))))
	}}

	// The points at the rules stand to the left of the plot, where no line runs through them.
	monthsStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("margin-inline-start: 1.75rem")) }}
	monthsPlot  = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--figure-inset: -1.75rem; position: relative; height: 7.5rem"), css.Container("(min-width: 44rem)", css.Decls("height: 12rem")))
	}}
	monthName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--back: -50%"), css.Container(largeLetters, css.AttrSel(`[data-end="false"]`, css.Decls("display: none"))))
	}}
	triedDot = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("--dot: var(--fw-blue)")) }}
)

func (o ScoreOpts) draw(ctx context.Context, s *stage) h.Node {
	return h.Div(scoreStyle.Sheet(), h.Div(dialPlace.Sheet(), o.dial(ctx, s), s.readout()),
		h.If(func(t *rx.Track) bool { return len(o.Months(t)) > 1 }, func(ctx context.Context) h.Node { return o.line(ctx, s) }))
}

// dial is the two rings with the score in the middle. When the page is opened they fill up.
func (o ScoreOpts) dial(ctx context.Context, s *stage) h.Node {
	plate := &h.ElRef{}
	v := visitOf(ctx)
	filled := rx.New(!v.first(s.name + " dial"))
	numbers := v.glide(ctx, func() bool { return v.moves(plate) }, func(t *rx.Track) []float64 {
		if !filled.Get(t) {
			return blank(o.numbers(t))
		}
		return o.numbers(t)
	})
	ring := (&stage{name: s.name, parts: o.made, rest: s.rest, pointed: s.pointed, label: s.label, choose: s.choose}).once(ctx)
	tried := func(t *rx.Track) bool { return o.Score(t) != o.Today(t) }
	id := func(p ScorePart) string { return p.ID }
	same := func(a, b ScorePart) bool { return a == b }
	sum := func(look h.Item, from, to func([]float64) float64) h.Node {
		return h.Path(ringStyle.Sheet(), look, h.BindAttr("d", func(t *rx.Track) string { n := numbers(t); return arc(sumRing, from(n), to(n)) }))
	}
	none := func([]float64) float64 { return 0 }
	score := func(n []float64) float64 { return at(n, 0) }
	return h.Div(dialStyle.Sheet(), h.Ref(plate), h.Data("dial", ""),
		h.OnMount(func(ctx context.Context, _ *h.ElRef) { rx.After(ctx, drawWait, func() { filled.Set(true) }) }),
		// A finger that lifts has chosen. A mouse chooses with the click that the reader hears.
		h.OnClick(func(h.Event) {
			if now, pointed := ring.active(rx.Untracked()); s.choose != nil && pointed && ring.finger {
				s.choose(now.ID)
			}
		}),
		// Every part has a sheet of its own: one that comes later into a drawing that is there would not
		// be drawn (monstercameron/GoWebFrameWerks#234).
		h.ForSlice(o.Parts, id, same, func(_ context.Context, item rx.Read[ScorePart], index rx.Read[int]) h.Node {
			return dialLayer(o.segment(s, numbers, item, index))
		}),
		dialLayer(
			sum(restStroke.Sheet(), none, func([]float64) float64 { return 100 }),
			sum(offStroke.Sheet(), score, func(n []float64) float64 { return at(n, 0) + at(n, 1) }),
			sum(pencilStroke.Sheet(), none, score),
			sum(inkStroke.Sheet(), none, func(n []float64) float64 { return min(at(n, 0), at(n, 2)) }),
			h.Fragment(o.notches()...)),
		h.ForSlice(o.Parts, id, same, func(_ context.Context, item rx.Read[ScorePart], index rx.Read[int]) h.Node {
			return o.says(s, item, index)
		}),
		h.Div(dialCentre.Sheet(),
			h.Span(dialScore.Sheet(), Counting(ctx, s.name+" score", func(t *rx.Track) string { return strconv.Itoa(o.Score(t)) })),
			h.Span(dialUnder.Sheet(), h.Data("tried", "false"), kit.Msg("web.picture.score.of").Node(ctx)),
			h.If(tried, func(ctx context.Context) h.Node {
				language := i18n.Locale(ctx)
				return h.Span(dialUnder.Sheet(), h.Data("tried", "true"), h.Text(func(t *rx.Track) string {
					language(t)
					return i18n.T(ctx, "web.picture.score.today", i18n.Int("points", o.Today(t)))
				}))
			})),
		ring.readerBy(func(e h.Event, r h.Rect) string {
			return o.partAt(rx.Untracked(), e.OffsetX()/r.Width, e.OffsetY()/r.Height)
		}))
}

func dialLayer(items ...h.Item) h.Node {
	return h.Svg(append([]h.Item{dialSheet.Sheet(), h.Attr("viewBox", "0 0 400 340"), h.Attr("focusable", "false"), h.Aria("hidden", "true")}, items...)...)
}

// segment is one part of the outer ring: what it could have, what a change would add, and what it has.
func (o ScoreOpts) segment(s *stage, numbers rx.Getter[[]float64], item rx.Read[ScorePart], index rx.Read[int]) h.Node {
	on := h.BindAttr("data-on", func(t *rx.Track) string {
		now, pointed := s.active(t)
		return boolText(!pointed || now.ID == item.Get(t).ID)
	})
	piece := func(look h.Item, to func(now, today float64) float64) h.Node {
		return h.Path(look, h.BindAttr("d", func(t *rx.Track) string {
			n := numbers(t)
			return partArc(n, index.Get(t), 0, to(shares(n, index.Get(t))))
		}))
	}
	return h.G(segmentStyle.Sheet(), on, h.Data("segment", item.Peek().ID),
		piece(restStroke.Sheet(), func(float64, float64) float64 { return 1 }),
		piece(pencilStroke.Sheet(), func(now, _ float64) float64 { return now }),
		piece(inkStroke.Sheet(), func(now, today float64) float64 { return min(now, today) }))
}

func (o ScoreOpts) notches() []h.Item {
	var out []h.Item
	for _, mark := range o.Marks {
		out = append(out, h.Path(ringStyle.Sheet(), notchStyle.Sheet(), h.Attr("d", arc(sumRing, float64(mark)-0.3, float64(mark)+0.3))))
	}
	return out
}

// says writes the name and the points of a part beside it.
func (o ScoreOpts) says(s *stage, item rx.Read[ScorePart], index rx.Read[int]) h.Node {
	now := func() h.Item {
		return h.BindAttr("data-now", func(t *rx.Track) string { part, _ := s.active(t); return boolText(part.ID == item.Get(t).ID) })
	}
	place := func(name string, pick func(x, y float64) float64) h.Item {
		return css.BindProp(name, func(t *rx.Track) string {
			all, i := o.Parts(t), index.Get(t)
			start := 0
			for _, p := range all[:min(i, len(all))] {
				start += p.Of
			}
			return percent(pick(around(float64(start)+float64(at(all, i).Of)/2, sayRing)))
		})
	}
	return h.Span(dialSays.Sheet(), h.Aria("hidden", "true"), place("--x", func(x, _ float64) float64 { return x / dialWide }), place("--y", func(_, y float64) float64 { return y / dialHigh }),
		place("--back-x", func(x, y float64) float64 { return pushed(x-dialMiddle, y-dialMiddle) }), place("--back-y", func(x, y float64) float64 { return pushed(y-dialMiddle, x-dialMiddle) }),
		now(),
		h.BindAttr("data-tried", func(t *rx.Track) string { p := item.Get(t); return boolText(p.Points != p.Today) }),
		h.If(func(t *rx.Track) bool { return item.Get(t).Short != "" }, func(context.Context) h.Node {
			return h.Span(dialName.Sheet(), now(), h.Text(func(t *rx.Track) string { return item.Get(t).Short }))
		}),
		h.Span(h.Text(func(t *rx.Track) string { p := item.Get(t); return strconv.Itoa(p.Points) + "/" + strconv.Itoa(p.Of) })))
}

// pushed is how much of its own size a word goes back along one direction, so that it stands outside of
// the ring: at the right it starts at its place, at the left it ends there, and so it does above and
// below. along is how far its place is from the middle of the dial in that direction, and across in the
// other one.
func pushed(along, across float64) float64 {
	far := max(math.Abs(along), math.Abs(across))
	if far == 0 {
		return -0.5
	}
	return (along/far - 1) / 2
}

// scoreScale is the part of 0 to 100 that the months are drawn on: tens, at least twenty points.
func (o ScoreOpts) scoreScale(t *rx.Track) scale {
	low, high := o.Score(t), o.Score(t)
	for _, m := range o.Months(t) {
		low, high = min(low, m.Points), max(high, m.Points)
	}
	low, high = low/10*10, min((high+9)/10*10, 100)
	for high-low < 20 {
		if high < 100 {
			high += 10
		} else {
			low -= 10
		}
	}
	return scale{float64(low), float64(high)}
}

// line is the score over the months. A change that is tried out has a point of its own at the end.
func (o ScoreOpts) line(ctx context.Context, s *stage) h.Node {
	plot := &h.ElRef{}
	v := visitOf(ctx)
	language := i18n.Locale(ctx)
	along := (&stage{name: s.name, parts: o.months, pointed: rx.New(""), label: func(t *rx.Track) string { language(t); return i18n.T(ctx, "web.picture.score.months") },
		rest: func(t *rx.Track) string {
			if all := o.months(t); len(all) > 0 {
				return all[len(all)-1].ID
			}
			return ""
		}}).once(ctx)
	down := func(t *rx.Track, points int) float64 { return o.scoreScale(t).down(float64(points)) }
	ink := v.glide(ctx, func() bool { return v.moves(plot) }, func(t *rx.Track) []float64 {
		list := o.Months(t)
		var out []float64
		for i, m := range list {
			out = append(out, column(i, len(list)), down(t, m.Points))
		}
		return out
	})
	end := func(t *rx.Track) float64 { n := len(o.Months(t)); return column(n-1, n) }
	dot := func(points rx.Getter[int], look ...h.Item) h.Node {
		return h.Div(layerPlace.Sheet(), h.Aria("hidden", "true"), placed(end, func(t *rx.Track) float64 { return down(t, points(t)) }), h.Div(append(look, dotStyle.Sheet())...))
	}
	pointed := func(t *rx.Track) (x, y float64, on bool) {
		now, pointed := along.active(t)
		list := o.Months(t)
		for i, m := range list {
			if now.ID == "month "+dayID(m.Day) {
				return column(i, len(list)), down(t, m.Points), pointed
			}
		}
		return 0, 0, false
	}
	head := h.Div(monthsHead.Sheet(), h.Span(monthsTitle.Sheet(), kit.Msg("web.picture.score.months").Node(ctx)), along.readout())
	return h.Div(h.Data("months", ""), head, h.Div(monthsStyle.Sheet(),
		h.Div(monthsPlot.Sheet(), h.Ref(plot),
			h.ForSlice(func(t *rx.Track) []float64 {
				r := o.scoreScale(t)
				return []float64{r.low, (r.low + r.high) / 2, r.high}
			}, func(v float64) float64 { return v }, func(a, b float64) bool { return a == b },
				func(_ context.Context, item rx.Read[float64], _ rx.Read[int]) h.Node {
					value := item.Peek()
					return h.Div(layerStyle.Sheet(), across0(func(t *rx.Track) float64 { return o.scoreScale(t).down(value) }), h.Aria("hidden", "true"),
						h.Div(ruleStyle.Sheet(), h.Span(ruleText.Sheet(), h.T(strconv.FormatFloat(value, 'f', 0, 64)))))
				}),
			h.Div(inkStyle.Sheet(), opened(ctx, s.name+" months", washOf(ctx, ink), strokeOf(ink, false))),
			dot(o.Today),
			h.If(func(t *rx.Track) bool { return o.Score(t) != o.Today(t) }, func(context.Context) h.Node { return dot(o.Score, triedDot.Sheet()) }),
			h.Div(layerQuick(), h.BindAttr("data-on", func(t *rx.Track) string { _, _, on := pointed(t); return boolText(on) }),
				placed(func(t *rx.Track) float64 { x, _, _ := pointed(t); return x }, func(t *rx.Track) float64 { _, y, _ := pointed(t); return y }), h.Div(dotStyle.Sheet())),
			along.reader()),
		h.Div(daysStyle.Sheet(), h.Aria("hidden", "true"), h.ForSlice(func(t *rx.Track) []dayLabel { language(t); return thinned(o.monthLabels(t)) },
			func(d dayLabel) string { return dayID(d.day) }, func(a, b dayLabel) bool { return a == b }, func(_ context.Context, item rx.Read[dayLabel], _ rx.Read[int]) h.Node {
				return h.Span(dayStyle.Sheet(), css.BindProp("--at", func(t *rx.Track) string { return percent(item.Get(t).at) }), monthName.Sheet(),
					h.BindAttr("data-end", func(t *rx.Track) string { return boolText(math.IsInf(item.Get(t).rank, 1)) }),
					h.Text(func(t *rx.Track) string { return item.Get(t).text }))
			}))))
}

func (o ScoreOpts) monthLabels(t *rx.Track) []dayLabel {
	var out []dayLabel
	list, all := o.Months(t), o.months(t)
	for i, m := range all {
		label := dayLabel{day: list[i].Day, text: m.Name, at: m.at}
		if i == 0 || i == len(all)-1 {
			label.rank = math.Inf(1)
		}
		out = append(out, label)
	}
	return out
}
