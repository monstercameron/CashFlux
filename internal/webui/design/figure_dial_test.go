// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"math"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

func dialOf(ofs ...int) ScoreOpts {
	var parts []ScorePart
	for i, of := range ofs {
		parts = append(parts, ScorePart{ID: string(rune('a' + i)), Of: of, Points: of / 2, Today: of / 2})
	}
	return ScoreOpts{Parts: rx.Const(parts), Score: rx.Const(50), Today: rx.Const(50), Off: rx.Const(ScorePart{Points: 5})}
}

// Pointing at the middle of a part finds that part, and beside the ring there is none.
func TestThePartUnderThePointer(t *testing.T) {
	o := dialOf(25, 25, 20, 10, 10, 10)
	start := 0
	for _, p := range o.Parts(rx.Untracked()) {
		x, y := around(float64(start)+float64(p.Of)/2, partRing)
		if got := o.partAt(rx.Untracked(), x/dialWide, y/dialHigh); got != p.ID {
			t.Errorf("at %d there is %q, want %q", start, got, p.ID)
		}
		start += p.Of
	}
	for name, at := range map[string][2]float64{"the middle": {0.5, dialMiddle / dialHigh}, "the gap at the bottom": {0.5, 1}} {
		if got := o.partAt(rx.Untracked(), at[0], at[1]); got != "" {
			t.Errorf("%s is %q", name, got)
		}
	}
}

func TestArcs(t *testing.T) {
	if got := arc(100, 0, 0); got != "" {
		t.Errorf("nothing is drawn as %q", got)
	}
	// Half of the dial is 135 degrees and ends at the top.
	if got, want := arc(100, 0, 50), "M129.29 270.71A100.00 100.00 0 0 1 200.00 100.00"; got != want {
		t.Errorf("half is %q, want %q", got, want)
	}
	if got, want := arc(100, 0, 100), "M129.29 270.71A100.00 100.00 0 1 1 270.71 270.71"; got != want {
		t.Errorf("all is %q, want %q", got, want)
	}
}

func TestTheDialStartsEmpty(t *testing.T) {
	o := dialOf(60, 40)
	want := []float64{0, 0, 0, 0, 60, 0, 0, 60, 40, 0, 0}
	got := blank(o.numbers(rx.Untracked()))
	for i := range want {
		if len(got) != len(want) || got[i] != want[i] {
			t.Fatalf("starts as %v, want %v", got, want)
		}
	}
	if now, _ := shares(o.numbers(rx.Untracked()), 1); math.Abs(now-0.5) > 1e-9 {
		t.Errorf("the second part is filled to %v", now)
	}
	if now, today := shares(nil, 3); now != 0 || today != 0 {
		t.Error("a part that is not there has points")
	}
}

func TestTheScaleOfTheMonths(t *testing.T) {
	for _, tt := range []struct {
		points    []int
		low, high float64
	}{{[]int{61, 66}, 60, 80}, {[]int{58, 66}, 50, 70}, {[]int{98, 100}, 80, 100}, {[]int{0, 3}, 0, 20}, {[]int{20, 81}, 20, 90}} {
		var months []ScoreReading
		for _, p := range tt.points {
			months = append(months, ScoreReading{Points: p})
		}
		got := ScoreOpts{Score: rx.Const(tt.points[1]), Months: rx.Const(months)}.scoreScale(rx.Untracked())
		if got.low != tt.low || got.high != tt.high {
			t.Errorf("%v on %v, want %v to %v", tt.points, got, tt.low, tt.high)
		}
	}
}

// Words stand outside of the ring on every side, however wide and high they are.
func TestWordsStandOutsideOfTheRing(t *testing.T) {
	for _, size := range [][2]float64{{34, 14}, {62, 30}, {36, 46}} {
		for points := 0.0; points <= 100; points += 2.5 {
			x, y := around(points, sayRing)
			x, y = x-dialMiddle, y-dialMiddle
			left, top := x+pushed(x, y)*size[0], y+pushed(y, x)*size[1]
			near := math.Hypot(max(left, 0, -left-size[0]), max(top, 0, -top-size[1]))
			if edge := partRing + 16.0; near < edge {
				t.Errorf("at %v a word of %v comes to %.1f, and the ring ends at %v", points, size, near, edge)
			}
		}
	}
	if got := pushed(0, 0); got != -0.5 {
		t.Errorf("in the middle a word is centred, not at %v", got)
	}
}
