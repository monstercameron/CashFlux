// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// DayRange is a lower and upper amount on one day, for a shaded likely range around a line.
type DayRange struct {
	Day      time.Time
	From, To money.Money
}

// LineOpts parameterises LinePicture. All amounts are in one currency and all lists in the order of
// their days.
type LineOpts struct {
	Line rx.Getter[[]DayAmount]
	// Start makes it a line of steps, for cash: Line holds what is left at the end of each day,
	// and Start what there is before the first one. The line falls on the day, and not over two.
	Start rx.Getter[money.Money]
	// Past is what there was at the end of each day before the first one of a line of steps. It
	// leads up to today, where a rule parts what was from what comes.
	Past rx.Getter[[]DayAmount]
	// Expected goes on where Line ends, dotted. It is not for a line of steps.
	Expected rx.Getter[[]DayAmount]
	// Other is how it would go otherwise, drawn lighter behind the line. It may be longer.
	Other rx.Getter[[]DayAmount]
	// Between fills the space between the two lines, green where Line is above and red where it is
	// below. Both need amounts on the same days.
	Between bool
	// Range shades the likely range around the line for each day it covers.
	Range rx.Getter[[]DayRange]
	// RangeName names Range when a screen reader announces a day.
	RangeName kit.Text
	// Says is a word of the page about a day, first in what is read out. Nil or "": nothing.
	Says func(t *rx.Track, day time.Time) string
	// Name and OtherName stand at the end of the two lines. One line needs no name.
	Name, OtherName kit.Text
	// Whole leaves the cents out of what is read out and of the table, for an estimate.
	Whole bool
	// Keep is the amount that should always be there. What lies below is shaded. Zero draws none.
	Keep rx.Getter[money.Money]
	// Mark is the point the picture is about, such as the lowest one. It is read out at rest.
	Mark rx.Getter[*LineMark]
	// Drops hang on the line on their days: the bills that make it fall.
	Drops rx.Getter[[]LineDrop]
	Today time.Time
	// Ink is the colour of the line: OwedInk for the balance of a debt. Zero is the usual green.
	Ink Ink
	// Stretch lets people choose a stretch of time. Nil: they cannot.
	Stretch *Stretch
}

// LineMark is a point worth a word: "$1,204.00 on Dec 29".
type LineMark struct {
	Day  time.Time
	Text string
	Tone Tone
}

// LineDrop is a payment on a line of cash, or money that comes in. Its sign does not matter, and it may
// be in the currency it is paid in: the line itself says what it costs.
type LineDrop struct {
	Day    time.Time
	Name   string
	Amount money.Money
	// Comes says that it comes in, such as a paycheck. It stands on the line in green.
	Comes bool
}

// LinePicture draws an amount over time: a line in ink with its wash, on ruled paper. Pointing at
// it reads out each day.
func LinePicture(o LineOpts) Picture {
	l := &linePicture{LineOpts: o, words: context.Background()}
	return Picture{parts: l.parts, rest: l.resting, draw: l.draw, stretch: o.Stretch, begin: func(ctx context.Context) { l.words = ctx }}
}

type linePicture struct {
	LineOpts
	words  context.Context       // the language of the frame
	named  rx.Getter[namePlaces] // where the names stand, worked out once while it is drawn
	scaled rx.Getter[scale]      // scaleOf, worked out once while it is drawn
	falled rx.Getter[[]fall]     // falls, worked out once while it is drawn
	marked rx.Getter[markPlaces] // beside for wide/mid/small, worked out once while it is drawn
}

func (l *linePicture) scale(t *rx.Track) scale {
	if l.scaled != nil {
		return l.scaled(t)
	}
	return l.scaleOf(t)
}

func (l *linePicture) fallsOf(t *rx.Track) []fall {
	if l.falled != nil {
		return l.falled(t)
	}
	return l.falls(t)
}

// dayIDLayout is how the id of a day is written.
const dayIDLayout = "20060102"

// DayPart is the id a day has in a picture over time, for ShowpieceOpts.Pointed and Row.Part.
func DayPart(day time.Time) string { return dayID(day) }

type dayKey struct {
	y int
	m time.Month
	d int
}

func keyOfDay(day time.Time) dayKey {
	y, m, d := day.Date()
	return dayKey{y, m, d}
}

func sameDay(a, b time.Time) bool {
	return keyOfDay(a) == keyOfDay(b)
}

func dayID(day time.Time) string {
	y, m, d := day.Date()
	if y < 0 || y > 9999 {
		return day.Format(dayIDLayout)
	}
	const digits = "0123456789"
	var buf [8]byte
	buf[0] = digits[y/1000]
	buf[1] = digits[(y/100)%10]
	buf[2] = digits[(y/10)%10]
	buf[3] = digits[y%10]
	buf[4] = digits[int(m)/10]
	buf[5] = digits[int(m)%10]
	buf[6] = digits[d/10]
	buf[7] = digits[d%10]
	return string(buf[:])
}

func (l *linePicture) stepped() bool { return l.Start != nil }

// before returns the days of Past.
func (l *linePicture) before(t *rx.Track) []DayAmount {
	if l.Past == nil || !l.stepped() {
		return nil
	}
	return l.Past(t)
}

// known returns the days of the line with those that are expected after them.
func (l *linePicture) known(t *rx.Track) []DayAmount {
	if l.Expected == nil || l.stepped() {
		return l.Line(t)
	}
	return append(slices.Clone(l.Line(t)), l.Expected(t)...)
}

// place says where the i-th of n days stands. A line of steps gives every day a column and falls in
// the middle of it.
func (l *linePicture) place(i, n int) float64 {
	if l.stepped() {
		return (float64(i) + 0.5) / float64(max(n, 1))
	}
	return float64(i) / float64(max(n-1, 1))
}

func (l *linePicture) otherOn(t *rx.Track, day time.Time) *money.Money {
	k := keyOfDay(day)
	for _, p := range l.Other(t) {
		if keyOfDay(p.Day) == k {
			return &p.Amount
		}
	}
	return nil
}

func (l *linePicture) parts(t *rx.Track) []PicturePart {
	past := l.before(t)
	line := append(slices.Clone(past), l.known(t)...)
	place := l.across(t)
	var otherByDay map[dayKey]money.Money
	if l.Other != nil {
		other := l.Other(t)
		otherByDay = make(map[dayKey]money.Money, len(other))
		for _, p := range other {
			k := keyOfDay(p.Day)
			if _, exists := otherByDay[k]; !exists {
				otherByDay[k] = p.Amount
			}
		}
	}
	var rangeByDay map[dayKey]DayRange
	if l.Range != nil {
		ranges := l.Range(t)
		rangeByDay = make(map[dayKey]DayRange, len(ranges))
		for _, p := range ranges {
			k := keyOfDay(p.Day)
			if _, exists := rangeByDay[k]; !exists {
				rangeByDay[k] = p
			}
		}
	}
	var dropsByDay map[dayKey][]LineDrop
	if l.Drops != nil {
		allDrops := l.Drops(t)
		dropsByDay = make(map[dayKey][]LineDrop, len(allDrops))
		for _, d := range allDrops {
			k := keyOfDay(d.Day)
			dropsByDay[k] = append(dropsByDay[k], d)
		}
	}
	otherName := ""
	if l.Other != nil {
		otherName = l.OtherName.Resolve(l.words)
	}
	rangeName := ""
	if l.Range != nil {
		rangeName = l.RangeName.Resolve(l.words)
	}
	out := make([]PicturePart, len(line))
	for i, p := range line {
		k := keyOfDay(p.Day)
		var paid []string
		if l.Says != nil {
			if text := l.Says(t, p.Day); text != "" {
				paid = append(paid, text)
			}
		}
		if other, ok := otherByDay[k]; ok {
			paid = append(paid, otherName+" "+l.written(other))
		}
		if r, ok := rangeByDay[k]; ok && r.From != r.To {
			span := i18n.T(l.words, "web.picture.stretch", i18n.Str("from", l.written(r.From)), i18n.Str("to", l.written(r.To)))
			if rangeName != "" {
				paid = append(paid, rangeName+" "+span)
			} else {
				paid = append(paid, span)
			}
		}
		drops, whole := dropsByDay[k], ""
		for _, drop := range drops {
			sign := " \u2212"
			if drop.Comes {
				sign = " +"
			}
			paid = append(paid, drop.Name+sign+l.written(drop.Amount.Abs()))
		}
		// A day with many payments names two, so that the picture below stays where it is.
		if before := len(paid) - len(drops); len(drops) > 3 {
			whole = strings.Join(paid, ", ")
			paid = append(paid[:before+2], i18n.T(l.words, "web.picture.more", i18n.Str("count", strconv.Itoa(len(drops)-2))))
		}
		out[i] = PicturePart{ID: dayID(p.Day), Name: l.dayName(line, p.Day), Value: l.written(p.Amount), Note: strings.Join(paid, ", "), whole: whole, at: place(p.Day, i-len(past))}
	}
	return out
}

// written is an amount as it is read out and stands in the table.
func (l *linePicture) written(m money.Money) string {
	if l.Whole {
		return Whole(m)
	}
	return FullAmount(m)
}

func (l *linePicture) rangeOn(t *rx.Track, day time.Time) *DayRange {
	for _, p := range l.Range(t) {
		if dayID(p.Day) == dayID(day) {
			return &p
		}
	}
	return nil
}

// dayName is a day of the week for the coming days, and a month when there is a point for each.
func (l *linePicture) dayName(line []DayAmount, day time.Time) string {
	switch {
	case monthly(line) && day.Day() == 1:
		return DateText(day, DayLong)
	case l.stepped():
		return DateText(day, DayWeekday)
	}
	return DateText(day, DayFull)
}

// monthly reports that the points are about a month apart or more.
func monthly(line []DayAmount) bool {
	return len(line) > 2 && line[2].Day.Sub(line[1].Day) > 25*24*time.Hour
}

// across returns where a day stands from left to right. Steps have a column for each day. Other
// lines stand where their time is, up to the end of the longer one.
func (l *linePicture) across(t *rx.Track) func(day time.Time, i int) float64 {
	line := l.known(t)
	if l.stepped() {
		// The days of Past have the columns before, with an i below zero.
		past := len(l.before(t))
		return func(_ time.Time, i int) float64 { return l.place(i+past, len(line)+past) }
	}
	if len(line) == 0 {
		return func(time.Time, int) float64 { return 0 }
	}
	first, last := line[0].Day, line[len(line)-1].Day
	if l.Other != nil {
		if other := l.Other(t); len(other) > 0 && other[len(other)-1].Day.After(last) {
			last = other[len(other)-1].Day
		}
	}
	all := max(last.Sub(first).Seconds(), 1)
	return func(day time.Time, _ int) float64 { return day.Sub(first).Seconds() / all }
}

// resting is the day read out while nobody points: the marked one, or the last.
func (l *linePicture) resting(t *rx.Track) string {
	if l.Mark != nil {
		if mark := l.Mark(t); mark != nil {
			return dayID(mark.Day)
		}
	}
	if line := l.Line(t); len(line) > 0 {
		return dayID(line[len(line)-1].Day)
	}
	return ""
}

// scale is the range of amounts a drawing shows, and turns an amount into a place from the top.
type scale struct{ low, high float64 }

func (s scale) down(value float64) float64 {
	return (s.high - value) / max(s.high-s.low, math.SmallestNonzeroFloat64)
}

// scaleOf leaves some paper above the highest and below the lowest amount, where the names stand.
// What lies near zero shows it, so that a small change does not look like a big one.
func (l *linePicture) scaleOf(t *rx.Track) scale {
	low, high := math.Inf(1), math.Inf(-1)
	add := func(value float64) { low, high = min(low, value), max(high, value) }
	for _, p := range l.known(t) {
		add(PlotValue(p.Amount))
	}
	if l.Other != nil {
		for _, p := range l.Other(t) {
			add(PlotValue(p.Amount))
		}
	}
	if l.Range != nil {
		for _, p := range l.Range(t) {
			add(PlotValue(p.From))
			add(PlotValue(p.To))
		}
	}
	if l.stepped() {
		add(PlotValue(l.Start(t)))
	}
	for _, p := range l.before(t) {
		add(PlotValue(p.Amount))
	}
	if math.IsInf(low, 0) {
		return scale{0, 1}
	}
	if keep := l.keeping(t); keep > 0 && keep > low-(high-low) {
		add(keep)
	}
	if low >= 0 && low < high*0.6 {
		low = 0
	}
	room := (high - low) * 0.12
	if room == 0 {
		room = max(math.Abs(high)*0.1, 1)
	}
	head, foot := room, room
	if l.Mark != nil {
		// Above the highest point and under the lowest there is room for its words.
		if mark := l.Mark(t); mark != nil {
			switch y := (high - l.amountOn(t, mark.Day)) / max(high-low, 1); {
			case y < 0.2:
				head = 2 * room
			case y > 0.8:
				foot = 2 * room
			}
		}
	}
	if low == 0 {
		return scale{0, high + head}
	}
	return scale{low - foot, high + head}
}

// amountOn is what the line has on a day, or its first amount when the day is not on it.
func (l *linePicture) amountOn(t *rx.Track, day time.Time) float64 {
	line := append(slices.Clone(l.before(t)), l.known(t)...)
	if len(line) == 0 {
		return 0
	}
	i := slices.IndexFunc(line, func(p DayAmount) bool { return sameDay(p.Day, day) })
	return PlotValue(line[max(i, 0)].Amount)
}

func (l *linePicture) keeping(t *rx.Track) float64 {
	if l.Keep == nil {
		return 0
	}
	return PlotValue(l.Keep(t))
}

// otherByDay indexes Other by day keeping the first entry per day (matching otherOn).
func otherByDay(points []DayAmount) map[dayKey]money.Money {
	out := make(map[dayKey]money.Money, len(points))
	for _, p := range points {
		k := keyOfDay(p.Day)
		if _, exists := out[k]; !exists {
			out[k] = p.Amount
		}
	}
	return out
}

// outline is a line as numbers, x and y in turn, from 0 to 1. They can glide to those of another.
func (l *linePicture) outline(t *rx.Track, points []DayAmount, stepped bool) []float64 {
	s, place := l.scale(t), l.across(t)
	var out []float64
	y := 0.0
	if stepped {
		y = s.down(PlotValue(l.Start(t)))
		out = append(out, l.turn(t), y)
	}
	for i, p := range points {
		x, next := place(p.Day, i), s.down(PlotValue(p.Amount))
		if stepped {
			out = append(out, x, y)
		}
		out = append(out, x, next)
		y = next
	}
	if stepped {
		out = append(out, 1, y)
	}
	return out
}

// otherWay is the outline of the other line. While there is none, it is not a level line of the start.
func (l *linePicture) otherWay(t *rx.Track) []float64 {
	points := l.Other(t)
	if len(points) == 0 {
		return nil
	}
	return l.outline(t, points, l.stepped())
}

// gap is the outline of the space between the two lines, of the part where Line is above the other
// or of the part where it is below. Where it is neither the two edges lie on each other.
func (l *linePicture) gap(t *rx.Track, above bool) []float64 {
	s, place := l.scale(t), l.across(t)
	others := otherByDay(l.Other(t))
	var out, back []float64
	for i, p := range l.Line(t) {
		theirsMoney, ok := others[keyOfDay(p.Day)]
		if !ok {
			continue
		}
		x, own, theirs := place(p.Day, i), PlotValue(p.Amount), PlotValue(theirsMoney)
		edge := min(own, theirs)
		if above {
			edge = max(own, theirs)
		}
		out = append(out, x, s.down(edge))
		back = append(back, s.down(theirs), x) // read from its end
	}
	slices.Reverse(back)
	return append(out, back...)
}

// rangeBand is the closed outline of the shaded range around the line: upper edge left-to-right,
// then lower edge right-to-left.
func (l *linePicture) rangeBand(t *rx.Track) []float64 {
	ranges := l.Range(t)
	first := slices.IndexFunc(ranges, func(r DayRange) bool { return r.From != r.To })
	if first < 0 {
		return nil
	}
	if first > 0 {
		first-- // start from the point where the range opens so it meets the line cleanly
	}
	s, place := l.scale(t), l.across(t)
	line := l.known(t)
	indexByDay := make(map[dayKey]int, len(line))
	for i, p := range line {
		k := keyOfDay(p.Day)
		if _, exists := indexByDay[k]; !exists {
			indexByDay[k] = i
		}
	}
	var out, back []float64
	for _, r := range ranges[first:] {
		idx := indexByDay[keyOfDay(r.Day)]
		x := place(r.Day, idx)
		out = append(out, x, s.down(PlotValue(r.To)))
		back = append(back, s.down(PlotValue(r.From)), x)
	}
	slices.Reverse(back)
	return append(out, back...)
}

// turn is where what was ends and what comes begins.
func (l *linePicture) turn(t *rx.Track) float64 {
	past := len(l.before(t))
	return float64(past) / float64(max(past+len(l.Line(t)), 1))
}

// wake is the outline of Past, up to the turn.
func (l *linePicture) wake(t *rx.Track) []float64 {
	past := l.before(t)
	if len(past) == 0 {
		return nil
	}
	s, place := l.scale(t), l.across(t)
	y := s.down(PlotValue(past[0].Amount))
	out := []float64{0, y}
	for i, p := range past {
		x := place(p.Day, i-len(past))
		out = append(out, x, y)
		y = s.down(PlotValue(p.Amount))
		out = append(out, x, y)
	}
	start := s.down(PlotValue(l.Start(t)))
	return append(out, l.turn(t), y, l.turn(t), start)
}

// path writes an outline for an SVG of 1000 by 1000. closed goes on along the lower edge.
func path(outline []float64, closed bool) string {
	if len(outline) < 4 {
		return ""
	}
	var d strings.Builder
	d.Grow(len(outline)*8 + 24)
	var buf [32]byte
	writeNum := func(v float64) { d.Write(strconv.AppendFloat(buf[:0], v*1000, 'f', 1, 64)) }
	for i := 0; i+1 < len(outline); i += 2 {
		if i == 0 {
			d.WriteByte('M')
		} else {
			d.WriteByte('L')
		}
		writeNum(outline[i])
		d.WriteByte(' ')
		writeNum(outline[i+1])
	}
	if closed {
		d.WriteByte('L')
		writeNum(outline[len(outline)-2])
		d.WriteString(" 1000L")
		writeNum(outline[0])
		d.WriteString(" 1000Z")
	}
	return d.String()
}

func (l *linePicture) draw(ctx context.Context, s *stage) h.Node {
	plot := &h.ElRef{}
	v := visitOf(ctx)
	moves := func() bool { return v.moves(plot) }
	outline := func(t *rx.Track) []float64 { return l.outline(t, l.Line(t), l.stepped()) }
	var match func([]float64, int) []float64
	if l.Other != nil && !l.stepped() {
		match = resampled(1) // it is compared while a slider moves
	}
	line := v.travel(ctx, moves, outline, match)
	l.named = rx.NewMemo(ctx, l.naming).Get
	l.scaled = rx.NewMemo(ctx, l.scaleOf).Get
	if l.Drops != nil {
		l.falled = rx.NewMemoEqual(ctx, slices.Equal[[]fall], l.falls).Get
	}
	if l.Mark != nil {
		l.marked = rx.NewMemo(ctx, l.computeMarkPlaces).Get
	}
	parts := []h.Item{plotStyle.Sheet(), h.Data("plot", ""), inked(l.Ink), h.Ref(plot), paper(l.scale), l.belowKeep(ctx), l.todayRule()}
	ink := []h.Item{h.Group()}
	if l.Between && l.Other != nil {
		for _, above := range []bool{true, false} {
			gap := v.glide(ctx, moves, func(t *rx.Track) []float64 { return l.gap(t, above) })
			ink = append(ink, svgSheet(h.Path(gapStyle.Sheet(), h.Data("above", boolText(above)), h.BindAttr("d", func(t *rx.Track) string { return path(gap(t), false) }))))
		}
	} else {
		// The height of the wash reads as an amount, so there is none where the drawing does not begin at zero.
		ink = append(ink, h.If(func(t *rx.Track) bool { return l.scale(t).low == 0 }, func(ctx context.Context) h.Node { return washOf(ctx, line) }))
	}
	if l.Range != nil {
		band := v.glide(ctx, moves, l.rangeBand)
		ink = append(ink, svgSheet(h.Path(rangeStyle.Sheet(), h.Data("range", "likely"), h.BindAttr("d", func(t *rx.Track) string { return path(band(t), false) }))))
	}
	if l.Other != nil {
		other := v.glide(ctx, moves, l.otherWay)
		ink = append(ink, strokeOf(other, true))
	}
	if l.Expected != nil {
		expected := v.glide(ctx, moves, func(t *rx.Track) []float64 { return l.outline(t, goingOn(l.Line(t), l.Expected(t)), false) })
		ink = append(ink, svgSheet(h.Path(expectedStyle.Sheet(), h.Data("line", "expected"), h.BindAttr("d", func(t *rx.Track) string { return path(expected(t), false) }))))
	}
	if l.Past != nil {
		wake := v.glide(ctx, moves, l.wake)
		ink = append(ink, svgSheet(h.Path(wakeStyle.Sheet(), h.BindAttr("d", func(t *rx.Track) string { return path(wake(t), false) }))))
	}
	ink = append(ink, strokeOf(line, false))
	// Without a line to compare with, another number of days is another picture: it is drawn anew
	// instead of being bent.
	parts = append(parts, h.Div(inkStyle.Sheet(), opened(ctx, s.name+" ink", ink...)), ruleAmounts(ctx, l.scale, l.money, l.figures), l.drops(), l.names(ctx), l.mark(ctx, s), s.veil(l.spot), s.pointer(l.spot), s.reader())
	today := i18n.T(ctx, "web.picture.today")
	return h.Div(h.Div(parts...), days(func(t *rx.Track) []dayLabel { return thinned(l.dayLabels(t, today)) }))
}

// money writes an amount of the axis.
func (l *linePicture) money(value float64, t *rx.Track) string {
	line := l.known(t)
	if len(line) == 0 {
		return ""
	}
	code := line[0].Amount.Currency
	return AmountText(money.New(currency.MinorFromMajor(value, code), code))
}

// belowKeep shades what lies under the amount to keep.
func (l *linePicture) belowKeep(context.Context) h.Node {
	if l.Keep == nil {
		return h.Fragment()
	}
	return h.If(func(t *rx.Track) bool { s := l.scaleOf(t); k := l.keeping(t); return k > s.low && k < s.high }, func(context.Context) h.Node {
		return h.Div(layerStyle.Sheet(), across0(func(t *rx.Track) float64 { return l.scaleOf(t).down(l.keeping(t)) }), h.Aria("hidden", "true"),
			h.Div(keepStyle.Sheet(), h.Span(keepText.Sheet(), h.Text(l.keepWords))))
	})
}
