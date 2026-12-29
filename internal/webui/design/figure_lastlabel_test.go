// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
)

// aBalance is a line of a balance as it goes: spending every day, and now and then a pay.
func aBalance(r *rand.Rand, from int64, first time.Time, days int) []DayAmount {
	out := make([]DayAmount, days)
	for i := range out {
		from += r.Int64N(90_000) - 48_000
		if r.IntN(15) == 0 {
			from += 500_000
		}
		out[i] = DayAmount{Day: first.AddDate(0, 0, i), Amount: money.New(from, "USD")}
	}
	return out
}

// In the drawer of an account the words of the last day could lie on the dotted line of what is expected, and an amount
// of the axis hung over the foot of the drawing. The sizes are those of the drawing in the drawer of a computer, of a
// phone and of the narrowest phone, and in a panel of a tablet.
func TestTheLastDayKeepsOffTheLineInADrawer(t *testing.T) {
	r, now := rand.New(rand.NewPCG(1, 2)), rx.Untracked()
	for range 1500 {
		past := aBalance(r, 2_000_000, time.Date(2026, 6, 28, 0, 0, 0, 0, time.UTC), 20+r.IntN(180))
		last := past[len(past)-1]
		next := aBalance(r, last.Amount.Amount, last.Day.AddDate(0, 0, 1), 5+r.IntN(90))
		l := &linePicture{LineOpts: LineOpts{Line: rx.Const(past), Expected: rx.Const(next), Mark: rx.Const(lastMark(past))}, words: context.Background()}
		x, y, _ := l.spot(now, dayID(last.Day))
		for _, seen := range []print{{width: 455, height: 192, letter: 6.9}, {width: 302, height: 192, letter: 6.9}, {width: 270, height: 192, letter: 6.9}, {width: 700, height: 238, letter: 6.9}} {
			placed := smallPrint
			if seen.width > 480 {
				placed = midPrint
			}
			at, _ := l.beside(now, placed)
			own := seen.beside(l.Mark(now).Text, x, y, at)
			through := func(line []float64) bool {
				ink, there := seen.stroke(line, own.left/seen.width, own.right/seen.width)
				return there && ink.meets(own)
			}
			if at != nowhere && slices.ContainsFunc(l.strokes(now), through) {
				t.Fatalf("%v wide: the line runs through the words %s the point of %d and %d days", seen.width, at, len(past), len(next))
			}
		}
		for value, place := range l.figures(now).small {
			if place.at != leftOut && place.own.bottom > smallPrint.height {
				t.Fatalf("the amount %v hangs over the foot", value)
			}
		}
	}
}
