// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Ink is one of the eight colours of charts, 1 to 8. What people own and what they owe keep theirs
// on every page.
type Ink int

// OwnedInk and OwedInk are the colours of what people own and of what they owe.
const (
	OwnedInk Ink = 5
	OwedInk  Ink = 3
)

// TimeBand is one part of a whole over time: a debt, an account, a kind of investment.
type TimeBand struct {
	ID, Name string
	// Amounts has one for each day of the line, none of them below zero.
	Amounts []money.Money
	// Note stands beside the name in the list of bands that a slim picture has, such as "February 2031".
	Note string
	// Ink is the colour. 0 takes the next one that is free.
	Ink Ink
}

// BandsOpts parameterises BandsPicture. All amounts are in one currency.
type BandsOpts struct {
	// Line is the sum: of the bands, or what those above zero leave after those below it. Its days
	// are the days of the picture.
	Line     rx.Getter[[]DayAmount]
	LineName kit.Text
	// Other is what the sum would be otherwise, such as without what a slider adds. It is a quiet line
	// that may be longer, and keeps the paper as wide as it needs, so that a shorter way is a shorter
	// shape while the slider moves.
	Other     rx.Getter[[]DayAmount]
	OtherName kit.Text
	// Bands lie on each other, the first one on zero. Below hang under zero. While there are none
	// the line is alone, on an axis that fits it, and a small change can be seen.
	Bands, Below rx.Getter[[]TimeBand]
	// Marks are days worth a word, such as "Car paid off". Where there is no room for all the words
	// the last day has its word first, and then the others in this order. Pointing at the day says it
	// in any case.
	Marks rx.Getter[[]LineMark]
	// Today is the day read out while nobody points. Nil: the last one.
	Today rx.Getter[time.Time]
	// Stretch lets people choose a stretch of time. Nil: they cannot.
	Stretch *Stretch
}

// BandsPicture draws a whole and its parts over time, as layers of ink with the sum as a line.
func BandsPicture(o BandsOpts) Picture {
	b := &bandsPicture{BandsOpts: o, words: context.Background()}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days, Other: o.Other}}
	return Picture{parts: b.parts, rest: b.resting, draw: b.draw, stretch: o.Stretch, begin: func(ctx context.Context) { b.words = ctx }}
}

// SidesPoint is a day with what is above the line, what is below it, and what is left.
type SidesPoint struct {
	Day            time.Time
	Up, Down, Line money.Money
}

// SidesOpts parameterises SidesPicture.
type SidesOpts struct {
	Points                     rx.Getter[[]SidesPoint]
	UpName, DownName, LineName kit.Text
	Marks                      rx.Getter[[]LineMark]
	Today                      rx.Getter[time.Time]
	Stretch                    *Stretch
}

// SidesPicture draws what is owned above zero, what is owed below it, and what that leaves as a
// line.
func SidesPicture(o SidesOpts) Picture {
	words := context.Background()
	side := func(id string, ink Ink, name kit.Text, pick func(SidesPoint) money.Money) rx.Getter[[]TimeBand] {
		return func(t *rx.Track) []TimeBand {
			points := o.Points(t)
			band := TimeBand{ID: id, Name: name.Resolve(words), Ink: ink, Amounts: make([]money.Money, len(points))}
			for i, p := range points {
				band.Amounts[i] = pick(p)
			}
			return []TimeBand{band}
		}
	}
	p := BandsPicture(BandsOpts{
		Line: func(t *rx.Track) []DayAmount {
			var out []DayAmount
			for _, p := range o.Points(t) {
				out = append(out, DayAmount{Day: p.Day, Amount: p.Line})
			}
			return out
		},
		LineName: o.LineName, Marks: o.Marks, Today: o.Today, Stretch: o.Stretch,
		Bands: side("up", OwnedInk, o.UpName, func(p SidesPoint) money.Money { return p.Up }),
		Below: side("down", OwedInk, o.DownName, func(p SidesPoint) money.Money { return p.Down }),
	})
	begin := p.begin
	p.begin = func(ctx context.Context) {
		words = ctx
		begin(ctx)
	}
	return p
}

type bandsPicture struct {
	BandsOpts
	line  linePicture
	words context.Context // the language of the frame
}

// days are the days that are drawn. A line that has come to zero ends soon after.
func (b *bandsPicture) days(t *rx.Track) []DayAmount {
	line := b.Line(t)
	end := len(line)
	for end > 0 && line[end-1].Amount.IsZero() {
		end--
	}
	if end == 0 || end == len(line) {
		return line
	}
	return line[:min(end+1+end/20, len(line))]
}

// resting is the day read out while nobody points: today, or the last one before it.
func (b *bandsPicture) resting(t *rx.Track) string {
	line := b.days(t)
	if len(line) == 0 {
		return ""
	}
	today := todayOf(b.Today, t)
	if today.IsZero() {
		return dayID(line[len(line)-1].Day)
	}
	i := slices.IndexFunc(line, func(p DayAmount) bool { return p.Day.After(today) })
	switch {
	case i < 0:
		i = len(line)
	case i == 0:
		i = 1
	}
	return dayID(line[i-1].Day)
}

// layer is a band with its two edges, as amounts for each day.
type layer struct {
	band        TimeBand
	lower, uppr []float64
}

func bandsOf(bands rx.Getter[[]TimeBand], t *rx.Track) []TimeBand {
	if bands == nil {
		return nil
	}
	return bands(t)
}

// layers puts the bands on each other. Those below zero grow downwards.
func (b *bandsPicture) layers(t *rx.Track) []layer {
	n := len(b.days(t))
	var out []layer
	stack := func(bands []TimeBand, sign float64) {
		edge := make([]float64, n)
		for _, band := range bands {
			next := slices.Clone(edge)
			for i := range min(n, len(band.Amounts)) {
				next[i] += sign * max(PlotValue(band.Amounts[i]), 0)
			}
			if band.Ink == 0 {
				band.Ink = Ink(len(out)%8 + 1)
			}
			out = append(out, layer{band: band, lower: edge, uppr: next})
			edge = next
		}
	}
	stack(bandsOf(b.Bands, t), 1)
	stack(bandsOf(b.Below, t), -1)
	return out
}

// scaleOf shows zero, on which the bands stand. A line that is alone gets paper that fits it.
func (b *bandsPicture) scaleOf(t *rx.Track) scale {
	layers := b.layers(t)
	if len(layers) == 0 {
		return b.line.scaleOf(t)
	}
	low, high := 0.0, 0.0
	for _, l := range layers {
		for i := range l.uppr {
			low, high = min(low, l.uppr[i]), max(high, l.uppr[i])
		}
	}
	for _, p := range append(slices.Clone(b.days(t)), b.other(t)...) {
		low, high = min(low, PlotValue(p.Amount)), max(high, PlotValue(p.Amount))
	}
	if high == low {
		return scale{0, 1}
	}
	room := (high - low) * 0.14
	if low < 0 {
		return scale{low - room/2, high + room}
	}
	return scale{0, high + room}
}

func (b *bandsPicture) parts(t *rx.Track) []PicturePart {
	line, place := b.days(t), b.line.across(t)
	bands := append(slices.Clone(bandsOf(b.Bands, t)), bandsOf(b.Below, t)...)
	marks := b.marks(t)
	out := make([]PicturePart, len(line))
	for i, p := range line {
		var note []string
		for _, m := range marks {
			// A mark that only writes the amount says nothing new here.
			if dayID(m.Day) == dayID(p.Day) && !strings.Contains(m.Text, AmountText(p.Amount)) {
				note = append(note, m.Text)
			}
		}
		if b.Other != nil {
			if other := b.line.otherOn(t, p.Day); other != nil && *other != p.Amount {
				note = append(note, b.OtherName.Resolve(b.words)+" "+FullAmount(*other))
			}
		}
		for _, band := range bands {
			if i < len(band.Amounts) && !band.Amounts[i].IsZero() {
				note = append(note, Isolated(band.Name)+" "+FullAmount(band.Amounts[i]))
			}
		}
		out[i] = PicturePart{ID: dayID(p.Day), Name: b.line.dayName(line, p.Day), Value: FullAmount(p.Amount), Note: strings.Join(note, ", "), at: place(p.Day, i)}
	}
	return out
}

func (b *bandsPicture) marks(t *rx.Track) []LineMark {
	if b.Marks == nil {
		return nil
	}
	return b.Marks(t)
}

// edges is the outline of a layer: its outer edge from left to right, and its inner one back.
func (b *bandsPicture) edges(t *rx.Track, id string) []float64 {
	s, line, place := b.scaleOf(t), b.days(t), b.line.across(t)
	layers := b.layers(t)
	i := slices.IndexFunc(layers, func(l layer) bool { return l.band.ID == id })
	if i < 0 {
		return nil
	}
	out := make([]float64, 0, 4*len(line))
	for k, p := range line {
		out = append(out, place(p.Day, k), s.down(layers[i].uppr[k]))
	}
	for k := len(line) - 1; k >= 0; k-- {
		out = append(out, place(line[k].Day, k), s.down(layers[i].lower[k]))
	}
	return out
}

func (b *bandsPicture) other(t *rx.Track) []DayAmount {
	if b.Other == nil {
		return nil
	}
	return b.Other(t)
}

func (b *bandsPicture) outline(t *rx.Track) []float64 { return b.along(t, b.days(t)) }

// along is the outline of a line on the paper of the picture.
func (b *bandsPicture) along(t *rx.Track, line []DayAmount) []float64 {
	s, place := b.scaleOf(t), b.line.across(t)
	var out []float64
	for i, p := range line {
		out = append(out, place(p.Day, i), s.down(PlotValue(p.Amount)))
	}
	return out
}

// spot is where the line is on a day.
func (b *bandsPicture) spot(t *rx.Track, day string) (x, y float64, found bool) {
	line := b.days(t)
	i := slices.IndexFunc(line, func(p DayAmount) bool { return dayID(p.Day) == day })
	if i < 0 {
		return 0, 0, false
	}
	return b.line.across(t)(line[i].Day, i), b.scaleOf(t).down(PlotValue(line[i].Amount)), true
}

// tag is a name on the drawing, with its middle at x and y.
type tag struct {
	id, text string
	ink      Ink
	x, y     float64
	// room is false when the band is too thin for a name, or the name too long for the drawing. It is then named under the drawing.
	room bool
}

// roomy is how thick a band has to be for its name, as a share of the drawing.
const roomy = 0.1

// briefName reports whether a name takes no more than half of the narrowest drawing with names on its bands.
// A longer one would hide the bands and the amounts of the axis, or be cut off at both edges.
func briefName(name string) bool {
	return midPrint.letter*float64(len([]rune(name))+1) <= midPrint.width/2
}

// tags puts the name of each band where the band is thickest, away from the two edges.
func (b *bandsPicture) tags(t *rx.Track) []tag {
	line, place, s := b.days(t), b.line.across(t), b.scaleOf(t)
	var out []tag
	for _, l := range b.layers(t) {
		best := tag{id: l.band.ID, text: l.band.Name, ink: l.band.Ink}
		most := 0.0
		for i, p := range line {
			x := place(p.Day, i)
			thick := math.Abs(s.down(l.uppr[i]) - s.down(l.lower[i]))
			if x >= 0.22 && x <= 0.82 && thick > most {
				most, best.x, best.y = thick, x, s.down((l.uppr[i]+l.lower[i])/2)
			}
		}
		best.room = most >= roomy && briefName(best.text)
		out = append(out, best)
	}
	return out
}

func (b *bandsPicture) dayLabels(t *rx.Track) []dayLabel {
	line, place := b.days(t), b.line.across(t)
	if len(line) == 0 {
		return nil
	}
	return thinned(calendar(line[0].Day, line[len(line)-1].Day, func(day time.Time) float64 { return place(day, 0) }))
}

// flag is a mark with its place, and where its words stand in wide, mid and narrow windows.
type flag struct {
	mark             LineMark
	x, y             float64
	wide, mid, small berth
	last             bool // the only one with words in a slim picture
}

// berth is where the words of a mark stand: on which line above their point, and whether there is
// any place for them at all.
type berth struct {
	line  int
	there bool
}

// print is how large words are on a drawing of a certain size, in pixels: a letter, a line, and the
// first line above its point.
type print struct{ width, height, letter, line, first float64 }

// A drawing is small below 30rem, mid from 30rem to 50rem (768 and 1024 px tablets/split panes),
// and wide from 50rem. One beside other panels is mid, and grows as high as they are, see tall.
var (
	widePrint    = print{width: 900, height: 300, letter: 7, line: 26, first: 34}
	midBandPrint = print{width: 660, height: 210, letter: 7, line: 26, first: 34}
	midPrint     = print{width: 512, height: 190, letter: 7, line: 26, first: 34}
	smallPrint   = print{width: 296, height: 190, letter: 7, line: 26, first: 34}
)

// tall is the same drawing where the panels beside it stretch it. On a phone nothing does.
func (p print) tall() print {
	if p.width > smallPrint.width {
		p.height = 380
	}
	return p
}

// slim is the same drawing in the drawer of the narrowest phone, as high as it really is there.
func (p print) slim() print {
	if p.width == smallPrint.width {
		p.width, p.height = 270, 192
	}
	return p
}

// box is the room some words take, in pixels from the upper left corner.
type box struct{ left, right, top, bottom float64 }

func (b box) meets(o box) bool {
	return b.left < o.right && o.left < b.right && b.top < o.bottom && o.top < b.bottom
}

// words is the box of a text above a point. It reaches to both sides so that it stays on the drawing.
func (p print) words(text string, x, y float64, line int) box {
	width := p.letter * float64(len([]rune(text))+1)
	left, foot := (p.width-width)*x, y*p.height-p.first+p.line-float64(line)*p.line
	return box{left: left, right: left + width, top: foot - 20, bottom: foot}
}

// worded is how many marks of a picture have words. More of them stand in each other's way, and the points
// of the others say their day when somebody points at them.
const worded = 2

// highest is how many lines above its point the words of a mark may stand to keep off the lines, see
// berthRules. A line that falls steeply to its end runs through the first ones.
const highest = 4

// settle finds a place for the words of the marks. The last day comes first, since it is what a line
// leads to, and then the first of the others in the order they were given. Names on the bands, rules and
// lines are ground that the words keep off where they can.
func (p print) settle(flags []flag, ground []box, lines [][]float64) []berth {
	out := make([]berth, len(flags))
	order := make([]int, len(flags))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		last := func(i int) bool { return !slices.ContainsFunc(flags, func(f flag) bool { return f.x > flags[i].x }) }
		switch {
		case last(a) && !last(b):
			return -1
		case last(b) && !last(a):
			return 1
		}
		return 0
	})
	var points, taken []box
	for _, f := range flags {
		// The points themselves stay free too, unless the last day would then have no words.
		points = append(points, box{left: f.x*p.width - 7, right: f.x*p.width + 7, top: f.y*p.height - 7, bottom: f.y*p.height + 7})
	}
	for rank, i := range order[:min(worded, len(order))] {
		full := append(slices.Clone(points), taken...)
		at, b := p.berth(flags[i], append(slices.Clone(full), ground...), lines, 2)
		if !at.there {
			at, b = p.berth(flags[i], full, lines, highest)
		}
		if !at.there {
			at, b = p.berth(flags[i], full, nil, 3)
		}
		if !at.there && rank == 0 {
			at, b = p.berth(flags[i], nil, nil, 3)
		}
		if out[i] = at; at.there {
			taken = append(taken, b)
		}
	}
	return out
}

// berth finds one of some lines above the point of a mark where its words lie on nothing that is taken,
// and no line of the drawing runs through them.
func (p print) berth(f flag, taken []box, lines [][]float64, up int) (berth, box) {
	for line := range up {
		b := p.words(f.mark.Text, f.x, f.y, line)
		crossed := func(line []float64) bool { return p.crosses(line, b) }
		if b.top >= 0 && !slices.ContainsFunc(taken, b.meets) && !slices.ContainsFunc(lines, crossed) {
			return berth{line: line, there: true}, b
		}
	}
	return berth{}, box{}
}

// flags are the marks with their places.
func (b *bandsPicture) flags(t *rx.Track) []flag {
	var out []flag
	for _, m := range b.marks(t) {
		twice := slices.ContainsFunc(out, func(f flag) bool { return f.mark.Text == m.Text && dayID(f.mark.Day) == dayID(m.Day) })
		if x, y, found := b.spot(t, dayID(m.Day)); found && !twice {
			out = append(out, flag{mark: m, x: x, y: y})
		}
	}
	lines, names, s := b.strokes(t), b.tags(t), b.scaleOf(t)
	settled := func(p print, withTags bool) []berth {
		ground := p.ruled(s)
		if withTags {
			ground = append(p.tagged(names), ground...)
		}
		return p.settle(out, ground, lines)
	}
	wide, mid, small := settled(widePrint, true), settled(midBandPrint, true), settled(smallPrint, false)
	for i := range out {
		out[i].wide, out[i].mid, out[i].small = wide[i], mid[i], small[i]
	}
	out = uncovered(out)
	if len(out) > 0 {
		end := 0
		for i := range out {
			if out[i].x > out[end].x {
				end = i
			}
		}
		out[end].last = true
	}
	return out
}

// uncovered leaves out the points without words that lie on another one: two points on each other look
// like a mistake, and the one with words says more.
func uncovered(flags []flag) []flag {
	quiet := func(f flag) bool { return !f.wide.there && !f.mid.there && !f.small.there }
	var out []flag
	for i, f := range flags {
		covers := func(o flag) bool { return math.Hypot((f.x-o.x)*widePrint.width, (f.y-o.y)*widePrint.height) < 14 }
		if quiet(f) && (slices.ContainsFunc(out, covers) || slices.ContainsFunc(flags[i+1:], func(o flag) bool { return !quiet(o) && covers(o) })) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// ruled are the boxes of the rules.
func (p print) ruled(s scale) []box {
	var out []box
	for _, value := range rules(s) {
		out = append(out, box{right: p.width, top: s.down(value)*p.height - 1, bottom: s.down(value)*p.height + 1})
	}
	return out
}

// taken are the boxes of the words of all marks.
func (p print) taken(flags []flag, pick func(flag) berth) []box {
	var out []box
	for _, f := range flags {
		if at := pick(f); at.there {
			out = append(out, p.words(f.mark.Text, f.x, f.y, at.line))
		}
	}
	return out
}

func wideBerth(f flag) berth  { return f.wide }
func midBerth(f flag) berth   { return f.mid }
func smallBerth(f flag) berth { return f.small }

// money writes an amount of the axis.
func (b *bandsPicture) money(value float64, t *rx.Track) string {
	line := b.days(t)
	if len(line) == 0 {
		return ""
	}
	code := line[0].Amount.Currency
	return AmountText(money.New(currency.MinorFromMajor(value, code), code))
}
