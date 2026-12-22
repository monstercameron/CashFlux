// SPDX-License-Identifier: MIT

package design

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRulingIsRound(t *testing.T) {
	for _, c := range []struct {
		low, high float64
		want      string
	}{{0, 3300, "[0 1000 2000 3000]"}, {-183, 2300, "[0 1000 2000]"}, {187000, 190100, "[187000 188000 189000 190000]"}, {0, 0, "[]"}} {
		if got := fmt.Sprint(ruling(c.low, c.high)); got != c.want {
			t.Errorf("%v to %v: %s, not %s", c.low, c.high, got, c.want)
		}
	}
}

func TestWheelsTurnToTheNewFigure(t *testing.T) {
	last := func(before, now string) string {
		var out strings.Builder
		for _, w := range wheelsOf(before, now) {
			if len(w.rim) > 0 && w.rim[len(w.rim)-1] != w.text[0] {
				t.Errorf("%s to %s: a wheel stops at %c and shows %s", before, now, w.rim[len(w.rim)-1], w.text)
			}
			out.WriteString(w.text)
		}
		return out.String()
	}
	for _, c := range [][2]string{{"", "$1,204.50"}, {"$1,204.50", "$999"}, {"$999", "$1,204.50"}, {"$0", "−$38"}, {"41", "41"}} {
		if got := last(c[0], c[1]); got != c[1] {
			t.Errorf("%s ends as %s", c[1], got)
		}
	}
	if turns(wheelsOf("41", "41")) {
		t.Error("nothing changed, and still it turns")
	}
}

func TestOnlyWhatChangedMattersToAFigure(t *testing.T) {
	m := &motions{still: rx.Const(false), known: map[string]string{}}
	stay := func(fresh bool) *visit { return &visit{motions: m, path: "/", fresh: fresh, shown: map[string]bool{}} }
	steps := []struct {
		what  string
		v     *visit
		text  string
		moves bool
	}{
		{"it is opened by a link", stay(true), "$1,204.50", true},
		{"Back", stay(false), "$1,204.50", false},
		{"only the cents changed", stay(false), "$1,204.99", false},
		{"it changed", stay(false), "$1,300.00", true},
	}
	for _, s := range steps {
		if _, moves := s.v.since("answer", s.text); moves != s.moves {
			t.Errorf("%s: it moves is %t", s.what, moves)
		}
	}
	once := stay(true)
	once.since("answer", "$1")
	if _, moves := once.since("answer", "$1"); moves {
		t.Error("it counts twice on one visit")
	}
}

func TestHeldFramesStartAfterTheWait(t *testing.T) {
	got := movement{wait: 100 * time.Millisecond, time: 300 * time.Millisecond, frames: []graphics.Keyframe{{"opacity": "0"}, {"opacity": "1"}}}.held()
	var offsets []string
	for _, frame := range got {
		offsets = append(offsets, frame["offset"])
	}
	if want := []string{"0.0000", "0.2500", "1.0000"}; !slices.Equal(offsets, want) {
		t.Errorf("offsets %v, not %v", offsets, want)
	}
}

func bar(id string, limit int64) PaceBar { return PaceBar{ID: id, Limit: money.New(limit, "USD")} }

func TestMoneyPoursOnlyWhenItMoved(t *testing.T) {
	before := []PaceBar{bar("food", 60000), bar("home", 40000), bar("fun", 12000)}
	for _, c := range []struct {
		what string
		now  []PaceBar
		want pour
		is   bool
	}{
		{"money moved", []PaceBar{bar("food", 66000), bar("home", 34000), bar("fun", 12000)}, pour{"home", "food"}, true},
		{"a limit was raised", []PaceBar{bar("food", 66000), bar("home", 40000), bar("fun", 12000)}, pour{}, false},
		{"two limits were set", []PaceBar{bar("food", 66000), bar("home", 39000), bar("fun", 12000)}, pour{}, false},
		{"another month", []PaceBar{bar("food", 70000), bar("home", 30000), bar("fun", 14000)}, pour{}, false},
		{"nothing", before, pour{}, false},
	} {
		if got, is := poured(before, c.now); is != c.is || is && got != c.want {
			t.Errorf("%s: %v %t", c.what, got, is)
		}
	}
}

func TestDaysHaveRoom(t *testing.T) {
	day := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}
	names := func(first, last time.Time) string {
		var out []string
		all := last.Sub(first).Hours()
		for _, d := range thinned(calendar(first, last, func(d time.Time) float64 { return d.Sub(first).Hours() / all })) {
			out = append(out, d.text)
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct{ got, want string }{
		{names(day(2026, 1, 1), day(2032, 6, 1)), "2026, 2028, 2030, 2032"},
		{names(day(2026, 1, 1), day(2026, 12, 22)), "Jan, Mar, May, Jul, Sep, Nov"},
		{names(day(2025, 10, 1), day(2026, 3, 1)), "Oct 2025, Dec, Feb 2026"},
		{names(day(2026, 12, 1), day(2026, 12, 22)), "Dec 1, Dec 6, Dec 11, Dec 16, Dec 21"},
	} {
		if c.got != c.want {
			t.Errorf("%s, not %s", c.got, c.want)
		}
	}
}
