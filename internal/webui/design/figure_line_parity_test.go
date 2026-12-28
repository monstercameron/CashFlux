// SPDX-License-Identifier: MIT

package design

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
)

func refFalls(l *linePicture, t *rx.Track) []fall {
	line, s, place := l.Line(t), l.scaleOf(t), l.across(t)
	var out []fall
	largest, before := 0.0, 0.0
	if l.stepped() {
		before = PlotValue(l.Start(t))
	}
	for i, p := range line {
		paid, came := 0.0, 0.0
		var dayDrops []LineDrop
		if l.Drops != nil {
			dayDrops = slices.DeleteFunc(slices.Clone(l.Drops(t)), func(d LineDrop) bool { return dayID(d.Day) != dayID(p.Day) })
		}
		for _, drop := range dayDrops {
			if amount := math.Abs(PlotValue(drop.Amount)); drop.Comes {
				came += amount
			} else {
				paid += amount
			}
		}
		now := PlotValue(p.Amount)
		at := fall{id: dayID(p.Day), day: dayID(p.Day), x: place(p.Day, i), from: s.down(before), to: s.down(now), big: paid}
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

func refGap(l *linePicture, t *rx.Track, above bool) []float64 {
	s, place := l.scaleOf(t), l.across(t)
	var out, back []float64
	for i, p := range l.Line(t) {
		var other *money.Money
		for _, o := range l.Other(t) {
			if dayID(o.Day) == dayID(p.Day) {
				other = &o.Amount
				break
			}
		}
		if other == nil {
			continue
		}
		x, own, theirs := place(p.Day, i), PlotValue(p.Amount), PlotValue(*other)
		edge := min(own, theirs)
		if above {
			edge = max(own, theirs)
		}
		out = append(out, x, s.down(edge))
		back = append(back, s.down(theirs), x)
	}
	slices.Reverse(back)
	return append(out, back...)
}

func refRangeBand(l *linePicture, t *rx.Track) []float64 {
	ranges := l.Range(t)
	first := slices.IndexFunc(ranges, func(r DayRange) bool { return r.From != r.To })
	if first < 0 {
		return nil
	}
	if first > 0 {
		first--
	}
	s, place := l.scaleOf(t), l.across(t)
	line := l.known(t)
	indexOf := func(day time.Time) int {
		if i := slices.IndexFunc(line, func(p DayAmount) bool { return dayID(p.Day) == dayID(day) }); i >= 0 {
			return i
		}
		return 0
	}
	var out, back []float64
	for _, r := range ranges[first:] {
		x := place(r.Day, indexOf(r.Day))
		out = append(out, x, s.down(PlotValue(r.To)))
		back = append(back, s.down(PlotValue(r.From)), x)
	}
	slices.Reverse(back)
	return append(out, back...)
}

func refPath(outline []float64, closed bool) string {
	if len(outline) < 4 {
		return ""
	}
	number := func(v float64) string { return strconv.FormatFloat(v*1000, 'f', 1, 64) }
	var d strings.Builder
	for i := 0; i+1 < len(outline); i += 2 {
		d.WriteString(map[bool]string{true: "M", false: "L"}[i == 0] + number(outline[i]) + " " + number(outline[i+1]))
	}
	if closed {
		d.WriteString("L" + number(outline[len(outline)-2]) + " 1000L" + number(outline[0]) + " 1000Z")
	}
	return d.String()
}

func TestLinePictureParity(t *testing.T) {
	base := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	var line, past, other []DayAmount
	var ranges []DayRange
	var drops []LineDrop
	for i := range 3 {
		past = append(past, DayAmount{Day: base.AddDate(0, 0, i-3), Amount: usd(50_000 + int64(i)*10_000)})
	}
	for i := range 60 {
		d := base.AddDate(0, 0, i)
		amt := int64(100_000 - i*3_000 + (i%7)*12_000)
		line = append(line, DayAmount{Day: d, Amount: usd(amt)})
		if i%2 == 0 || i == 1 {
			other = append(other, DayAmount{Day: d, Amount: usd(amt - int64(i%5)*5_000)})
		}
		if i == 4 {
			// Duplicate day in Other: first entry must win.
			other = append(other, DayAmount{Day: d, Amount: usd(999_999)})
		}
		spread := int64(0)
		if i >= 10 {
			spread = int64(i-9) * 2_000
		}
		ranges = append(ranges, DayRange{Day: d, From: usd(amt - spread), To: usd(amt + spread)})
		if i%3 == 0 {
			drops = append(drops, LineDrop{Day: d, Name: "Bill", Amount: usd(-15_000 - int64(i)*500)})
		}
		if i%5 == 0 {
			drops = append(drops, LineDrop{Day: d, Name: "Pay", Amount: usd(40_000), Comes: true})
		}
		if i == 6 {
			// Multiple drops on same day (both out and in).
			drops = append(drops,
				LineDrop{Day: d, Name: "Coffee", Amount: usd(-500)},
				LineDrop{Day: d, Name: "Rent", Amount: usd(-120_000)},
				LineDrop{Day: d, Name: "Refund", Amount: usd(2_500), Comes: true},
			)
		}
	}
	mark := &LineMark{Day: base.AddDate(0, 0, 21), Text: "$123 on Apr 8", Tone: Watch}
	l := &linePicture{LineOpts: LineOpts{
		Start: rx.Const(usd(80_000)),
		Past:  rx.Const(past),
		Line:  rx.Const(line),
		Other: rx.Const(other),
		Range: rx.Const(ranges),
		Drops: rx.Const(drops),
		Keep:  rx.Const(usd(50_000)),
		Mark:  rx.Const(mark),
		Today: rx.Const(base),
	}}
	tr := rx.Untracked()

	if got, want := l.falls(tr), refFalls(l, tr); !reflect.DeepEqual(got, want) {
		t.Fatalf("falls mismatch:\ngot:  %v\nwant: %v", got, want)
	}
	for _, above := range []bool{false, true} {
		if got, want := l.gap(tr, above), refGap(l, tr, above); !reflect.DeepEqual(got, want) {
			t.Fatalf("gap(%v) mismatch", above)
		}
	}
	if got, want := l.rangeBand(tr), refRangeBand(l, tr); !reflect.DeepEqual(got, want) {
		t.Fatalf("rangeBand mismatch")
	}
	ol := l.outline(tr, l.Line(tr), true)
	for _, closed := range []bool{false, true} {
		if got, want := path(ol, closed), refPath(ol, closed); got != want {
			t.Fatalf("path(%v) mismatch:\ngot:  %s\nwant: %s", closed, got, want)
		}
	}
	// Verify empty and zero-span edge cases.
	empty := &linePicture{LineOpts: LineOpts{Line: rx.Const([]DayAmount(nil)), Drops: rx.Const([]LineDrop(nil)), Range: rx.Const([]DayRange(nil))}}
	if got, want := empty.falls(tr), refFalls(empty, tr); !reflect.DeepEqual(got, want) {
		t.Fatalf("empty falls mismatch")
	}
	if got, want := empty.rangeBand(tr), refRangeBand(empty, tr); !reflect.DeepEqual(got, want) {
		t.Fatalf("empty rangeBand mismatch")
	}
	if got, want := path(nil, false), refPath(nil, false); got != want {
		t.Fatalf("empty path mismatch")
	}
}
