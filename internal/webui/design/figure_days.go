// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// dayLabel is a day under the drawing.
type dayLabel struct {
	day  time.Time // tells two labels with the same text apart
	text string
	at   float64
	rank float64 // the higher ones go first when there is no room for all
}

// apart is the room a day needs under the drawing on a phone, as a share of its width.
const apart = 0.16

// days writes the days worth a name under a drawing. Large text on a phone has room for fewer.
func days(labels rx.Getter[[]dayLabel]) h.Node {
	stays := func(t *rx.Track, d dayLabel) string { return boolText(slices.Contains(thinnedFor(labels(t), 2), d)) }
	return h.Div(daysStyle.Sheet(), h.Aria("hidden", "true"), h.ForSlice(labels,
		func(d dayLabel) string { return dayID(d.day) + d.text }, func(a, b dayLabel) bool { return a == b }, func(_ context.Context, item rx.Read[dayLabel], _ rx.Read[int]) h.Node {
			return h.Span(dayStyle.Sheet(), h.BindAttr("data-slim", func(t *rx.Track) string { return stays(t, item.Get(t)) }), css.BindProp("--at", func(t *rx.Track) string { return percent(item.Get(t).at) }),
				css.BindProp("--back", func(t *rx.Track) string { return "-" + percent(item.Get(t).at) }), h.Text(func(t *rx.Track) string { return item.Get(t).text }))
		}))
}

// dayLabels are the first and the last day, and between them those with the largest payments, or the
// starts of months or years.
func (l *linePicture) dayLabels(t *rx.Track, today string) []dayLabel {
	line, place := l.known(t), l.across(t)
	if l.Other != nil {
		if other := l.Other(t); len(other) > len(line) {
			line = other
		}
	}
	if len(line) == 0 {
		return nil
	}
	if l.stepped() {
		var out []dayLabel
		if past := l.before(t); len(past) > 0 {
			out = append(out, dayLabel{day: past[0].Day, text: DateWords(past[0].Day, DayShort), at: place(past[0].Day, -len(past)), rank: 0.75})
		}
		out = append(out, dayLabel{day: line[0].Day, text: dayText(line[0].Day, todayOf(l.Today, t), today), at: place(line[0].Day, 0), rank: math.Inf(1)})
		falls := l.fallsOf(t)
		for i, p := range line[1:] {
			id := dayID(p.Day)
			d := dayLabel{day: p.Day, text: DateWords(p.Day, DayShort), at: place(p.Day, i+1)}
			for _, f := range falls {
				if f.day == id {
					d.rank = max(d.rank, f.big)
				}
			}
			if d.rank == 0 && i == len(line)-2 {
				d.rank = 0.5
			}
			out = append(out, d)
		}
		return out
	}
	return calendar(line[0].Day, line[len(line)-1].Day, func(day time.Time) float64 { return place(day, 0) })
}

// todayOf is the day of a picture, and zero for one without.
func todayOf(today rx.Getter[time.Time], t *rx.Track) time.Time {
	if today == nil {
		return time.Time{}
	}
	return today(t)
}

func dayText(day, today time.Time, word string) string {
	if !today.IsZero() && sameDay(day, today) {
		return word
	}
	return DateWords(day, DayShort)
}

// calendar returns the starts of years, months or weeks between two days, whichever makes at most
// six of them.
func calendar(first, last time.Time, place func(time.Time) float64) []dayLabel {
	var out []dayLabel
	add := func(day time.Time, format string) {
		if !day.Before(first) && !day.After(last) {
			out = append(out, dayLabel{day: day, text: DateWords(day, format), at: place(day)})
		}
	}
	months := (last.Year()-first.Year())*12 + int(last.Month()) - int(first.Month())
	switch days := int(last.Sub(first).Hours() / 24); {
	case months > 24:
		by := 1 + (last.Year()-first.Year())/6
		for year := first.Year(); year <= last.Year(); year += by {
			add(time.Date(year, time.January, 1, 0, 0, 0, 0, first.Location()), "2006")
		}
	case months > 2:
		for by := 1 + months/6; by <= months; by++ {
			if out = monthsOf(first, last, months, by, place); len(thinned(out)) == len(out) {
				break
			}
		}
	default:
		by := 1 + days/5
		for i := 0; i <= days; i += by {
			add(first.AddDate(0, 0, i), "Jan 2")
		}
	}
	return out
}

// monthsOf are the starts of months between two days, by months apart. The first one that is written of each year has
// the year, unless all are of one.
func monthsOf(first, last time.Time, months, by int, place func(time.Time) float64) []dayLabel {
	var out []dayLabel
	said := 0
	if first.Year() == last.Year() {
		said = first.Year()
	}
	for m := range months/by + 1 {
		day := time.Date(first.Year(), first.Month()+time.Month(m*by), 1, 0, 0, 0, 0, first.Location())
		if day.Before(first) || day.After(last) {
			continue
		}
		text := DateWords(day, MonthShort)
		if day.Year() != said {
			text, said = DateWords(day, MonthAndYear), day.Year()
		}
		out = append(out, dayLabel{day: day, text: text, at: place(day)})
	}
	return out
}

// near reports that two labels would touch in a narrow window, or stand closer than looks tidy. size
// is how many times as large as usual the text is.
func (d dayLabel) near(o dayLabel, size float64) bool {
	if math.Abs(o.at-d.at) < apart*size {
		return true
	}
	if o.at < d.at {
		d, o = o, d
	}
	// Larger letters come with larger margins, beside the drawing and beside each day.
	room, margins := smallPrint.width-64*(size-1), 32*(size-1)
	// Each reaches back by its own place, so that the first and the last stay on the drawing.
	width := func(l dayLabel) float64 { return 7*size*float64(len([]rune(l.text))) + margins }
	return o.at*(room-width(o))-d.at*(room-width(d))-width(d) < 6
}

// thinned leaves out the days that have no room beside a more important one.
func thinned(all []dayLabel) []dayLabel { return thinnedFor(all, 1) }

func thinnedFor(all []dayLabel, size float64) []dayLabel {
	ranked := slices.Clone(all)
	slices.SortStableFunc(ranked, func(a, b dayLabel) int {
		switch {
		case a.rank > b.rank:
			return -1
		case a.rank < b.rank:
			return 1
		}
		return 0
	})
	var out []dayLabel
	for _, d := range ranked {
		if !slices.ContainsFunc(out, func(o dayLabel) bool { return d.near(o, size) }) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b dayLabel) int { return int(math.Copysign(1, a.at-b.at)) })
	return out
}
