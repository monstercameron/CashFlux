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
	// Ink is the colour. 0 takes the next one that is free.
	Ink Ink
}

// BandsOpts parameterises BandsPicture. All amounts are in one currency.
type BandsOpts struct {
	// Line is the sum: of the bands, or what those above zero leave after those below it. Its days
	// are the days of the picture.
	Line     rx.Getter[[]DayAmount]
	LineName kit.Text
	// Bands lie on each other, the first one on zero. Below hang under zero.
	Bands, Below rx.Getter[[]TimeBand]
	// Marks are days worth a word, such as "Car paid off". Where there is no room for all the words
	// the last day has its word first, and then the others in this order. Pointing at the day says it
	// in any case.
	Marks rx.Getter[[]LineMark]
	// Today is the day read out while nobody points. Zero: the last one.
	Today time.Time
	// Stretch lets people choose a stretch of time. Nil: they cannot.
	Stretch *Stretch
}

// BandsPicture draws a whole and its parts over time, as layers of ink with the sum as a line.
func BandsPicture(o BandsOpts) Picture {
	b := &bandsPicture{BandsOpts: o, words: context.Background()}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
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
	Today                      time.Time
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
	if b.Today.IsZero() {
		return dayID(line[len(line)-1].Day)
	}
	i := slices.IndexFunc(line, func(p DayAmount) bool { return p.Day.After(b.Today) })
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

func (b *bandsPicture) scaleOf(t *rx.Track) scale {
	low, high := 0.0, 0.0
	for _, l := range b.layers(t) {
		for i := range l.uppr {
			low, high = min(low, l.uppr[i]), max(high, l.uppr[i])
		}
	}
	for _, p := range b.days(t) {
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
		for _, band := range bands {
			if i < len(band.Amounts) && !band.Amounts[i].IsZero() {
				note = append(note, band.Name+" "+FullAmount(band.Amounts[i]))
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

func (b *bandsPicture) outline(t *rx.Track) []float64 {
	s, place := b.scaleOf(t), b.line.across(t)
	var out []float64
	for i, p := range b.days(t) {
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
	// room is false when the band is too thin for a name. It is then named under the drawing.
	room bool
}

// roomy is how thick a band has to be for its name, as a share of the drawing.
const roomy = 0.1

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
		best.room = most >= roomy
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

// flag is a mark with its place, and where its words stand in a wide and in a narrow window.
type flag struct {
	mark        LineMark
	x, y        float64
	wide, small berth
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

var (
	widePrint  = print{width: 900, height: 300, letter: 7, line: 26, first: 34}
	smallPrint = print{width: 310, height: 190, letter: 7, line: 26, first: 34}
)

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

// settle finds a place for the words of each mark. The last day comes first, since it is what a
// line leads to, and then the others in the order they were given.
func (p print) settle(flags []flag) []berth {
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
	for rank, i := range order {
		at, b := p.berth(flags[i], append(slices.Clone(points), taken...))
		if !at.there && rank == 0 {
			at, b = p.berth(flags[i], nil)
		}
		if out[i] = at; at.there {
			taken = append(taken, b)
		}
	}
	return out
}

// berth finds a line above the point of a mark where its words lie on nothing that is taken.
func (p print) berth(f flag, taken []box) (berth, box) {
	for line := range 3 {
		if b := p.words(f.mark.Text, f.x, f.y, line); b.top >= 0 && !slices.ContainsFunc(taken, b.meets) {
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
	wide, small := widePrint.settle(out), smallPrint.settle(out)
	for i := range out {
		out[i].wide, out[i].small = wide[i], small[i]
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

// covered reports that the words of a mark or a band stand where an amount of the axis would.
func (b *bandsPicture) covered(value float64, t *rx.Track) (wide, small bool) {
	text, flags, names := b.money(value, t), b.flags(t), b.tags(t)
	is := func(p print, pick func(flag) berth) bool {
		top := b.scaleOf(t).down(value) * p.height
		figure := box{left: 16, right: 24 + 7*float64(len([]rune(text))), top: top, bottom: top + 20}
		return slices.ContainsFunc(p.taken(flags, pick), figure.meets) || slices.ContainsFunc(names, func(g tag) bool {
			half := p.letter * float64(len([]rune(g.text))+1) / 2
			return g.room && figure.meets(box{left: g.x*p.width - half, right: g.x*p.width + half, top: g.y*p.height - 9, bottom: g.y*p.height + 9})
		})
	}
	return is(widePrint, wideBerth), is(smallPrint, smallBerth)
}

// named returns the place for the name of the line, where it is clear of the words of the marks in
// a wide and in a narrow window. Where there is none the line has no name: the marks say enough.
func (b *bandsPicture) named(t *rx.Track) (x, y float64, found bool) {
	line, flags, name := b.days(t), b.flags(t), b.LineName.Resolve(b.words)
	if len(line) == 0 {
		return 0, 0, false
	}
	for _, share := range []float64{0.33, 0.6, 0.2, 0.47, 0.75} {
		x, y, _ = b.spot(t, dayID(line[int(share*float64(len(line)-1))].Day))
		free := func(p print, pick func(flag) berth) bool {
			own := p.words(name, 0.5, y, 0)
			shift := (x - 0.5) * p.width
			own.left, own.right = own.left+shift, own.right+shift
			return own.top >= 0 && !slices.ContainsFunc(p.taken(flags, pick), own.meets)
		}
		if free(widePrint, wideBerth) && free(smallPrint, smallBerth) {
			return x, y, true
		}
	}
	return 0, 0, false
}
